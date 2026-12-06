package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"reflect"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// The settings attribute is dynamic: an HCL object such as
//
//	{ "screensaver.mode" = "immich", "voice.wake_words" = ["ok_nabu"] }
//
// arrives as an ObjectValue (or a MapValue when passed through a map variable).
// The device stores lists and objects as JSON inside string settings, so the
// helpers here move values between the two and compare them by meaning, not
// by formatting.

// elements returns the key/value pairs of the settings object or map.
func elements(v types.Dynamic) (map[string]attr.Value, error) {
	if v.IsNull() || v.IsUnderlyingValueNull() {
		return map[string]attr.Value{}, nil
	}
	switch u := v.UnderlyingValue().(type) {
	case basetypes.ObjectValue:
		return u.Attributes(), nil
	case basetypes.MapValue:
		return u.Elements(), nil
	default:
		return nil, fmt.Errorf("settings must be an object of setting key = value, got %s", u.Type(context.Background()))
	}
}

// rebuild wraps key/value pairs back into the same kind of container as prior,
// so a refresh doesn't turn an object into a map (which Terraform would show as
// a change). A map whose values no longer share one type falls back to an object.
func rebuild(prior types.Dynamic, elems map[string]attr.Value) (types.Dynamic, error) {
	if _, isMap := prior.UnderlyingValue().(basetypes.MapValue); isMap && len(elems) > 0 {
		var elemType attr.Type
		same := true
		for _, e := range elems {
			if elemType == nil {
				elemType = e.Type(context.Background())
			} else if !elemType.Equal(e.Type(context.Background())) {
				same = false
				break
			}
		}
		if same {
			m, diags := types.MapValue(elemType, elems)
			if diags.HasError() {
				return types.Dynamic{}, fmt.Errorf("%v", diags)
			}
			return types.DynamicValue(m), nil
		}
	}
	attrTypes := make(map[string]attr.Type, len(elems))
	for k, e := range elems {
		attrTypes[k] = e.Type(context.Background())
	}
	o, diags := types.ObjectValue(attrTypes, elems)
	if diags.HasError() {
		return types.Dynamic{}, fmt.Errorf("%v", diags)
	}
	return types.DynamicValue(o), nil
}

// toGo converts a Terraform value into plain Go values: bool, json.Number,
// string, []any, map[string]any or nil.
func toGo(v attr.Value) (any, error) {
	if v == nil || v.IsNull() {
		return nil, nil
	}
	if v.IsUnknown() {
		return nil, fmt.Errorf("value is not known yet")
	}
	switch v := v.(type) {
	case basetypes.DynamicValue:
		return toGo(v.UnderlyingValue())
	case basetypes.BoolValue:
		return v.ValueBool(), nil
	case basetypes.NumberValue:
		return json.Number(v.ValueBigFloat().Text('g', -1)), nil
	case basetypes.StringValue:
		return v.ValueString(), nil
	case basetypes.ListValue:
		return listToGo(v.Elements())
	case basetypes.SetValue:
		return listToGo(v.Elements())
	case basetypes.TupleValue:
		return listToGo(v.Elements())
	case basetypes.MapValue:
		return mapToGo(v.Elements())
	case basetypes.ObjectValue:
		return mapToGo(v.Attributes())
	}
	return nil, fmt.Errorf("unsupported value type %s", v.Type(context.Background()))
}

func listToGo(elems []attr.Value) (any, error) {
	out := make([]any, len(elems))
	for i, e := range elems {
		g, err := toGo(e)
		if err != nil {
			return nil, err
		}
		out[i] = g
	}
	return out, nil
}

func mapToGo(elems map[string]attr.Value) (any, error) {
	out := make(map[string]any, len(elems))
	for k, e := range elems {
		g, err := toGo(e)
		if err != nil {
			return nil, err
		}
		out[k] = g
	}
	return out, nil
}

// fromGo converts a decoded JSON value into a Terraform value. Arrays become
// tuples and objects become objects, matching what HCL literals produce.
func fromGo(v any) (attr.Value, error) {
	switch v := v.(type) {
	case nil:
		return types.StringNull(), nil
	case bool:
		return types.BoolValue(v), nil
	case json.Number:
		f, _, err := big.ParseFloat(string(v), 10, 512, big.ToNearestEven)
		if err != nil {
			return nil, err
		}
		return types.NumberValue(f), nil
	case float64:
		return types.NumberValue(big.NewFloat(v)), nil
	case string:
		return types.StringValue(v), nil
	case []any:
		elems := make([]attr.Value, len(v))
		elemTypes := make([]attr.Type, len(v))
		for i, e := range v {
			a, err := fromGo(e)
			if err != nil {
				return nil, err
			}
			elems[i], elemTypes[i] = a, a.Type(context.Background())
		}
		t, diags := types.TupleValue(elemTypes, elems)
		if diags.HasError() {
			return nil, fmt.Errorf("%v", diags)
		}
		return t, nil
	case map[string]any:
		elems := make(map[string]attr.Value, len(v))
		attrTypes := make(map[string]attr.Type, len(v))
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			a, err := fromGo(v[k])
			if err != nil {
				return nil, err
			}
			elems[k], attrTypes[k] = a, a.Type(context.Background())
		}
		o, diags := types.ObjectValue(attrTypes, elems)
		if diags.HasError() {
			return nil, fmt.Errorf("%v", diags)
		}
		return o, nil
	}
	return nil, fmt.Errorf("unsupported value %T", v)
}

func underlying(v attr.Value) attr.Value {
	if d, ok := v.(basetypes.DynamicValue); ok {
		return d.UnderlyingValue()
	}
	return v
}

// isCollection reports whether v is a list, set, tuple, map or object: a value
// the device stores as a JSON string.
func isCollection(v attr.Value) bool {
	switch underlying(v).(type) {
	case basetypes.ListValue, basetypes.SetValue, basetypes.TupleValue, basetypes.MapValue, basetypes.ObjectValue:
		return true
	}
	return false
}

// normalize turns numbers into float64 so values decoded from Terraform and
// from the device compare equal.
func normalize(v any) any {
	switch v := v.(type) {
	case json.Number:
		f, err := v.Float64()
		if err != nil {
			return string(v)
		}
		return f
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = normalize(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, e := range v {
			out[k] = normalize(e)
		}
		return out
	}
	return v
}

// parseJSONCollection decodes s if it holds a JSON array or object.
func parseJSONCollection(s string) (any, bool) {
	t := bytes.TrimSpace([]byte(s))
	if len(t) == 0 || (t[0] != '[' && t[0] != '{') {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(t))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, false
	}
	return out, true
}

// sameValue reports whether the configured value and the device's value mean
// the same thing. A list or object in config matches the device's JSON string
// for it, and two JSON strings match regardless of key order or whitespace.
func sameValue(configured attr.Value, device any) (bool, error) {
	cfg, err := toGo(configured)
	if err != nil {
		return false, err
	}
	if s, ok := device.(string); ok {
		if parsed, ok := parseJSONCollection(s); ok {
			if isCollection(configured) {
				device = parsed
			} else if cs, ok := cfg.(string); ok {
				if cparsed, ok := parseJSONCollection(cs); ok {
					cfg, device = cparsed, parsed
				}
			}
		} else if isCollection(configured) && s == "" {
			device = nil
		}
	}
	return reflect.DeepEqual(normalize(cfg), normalize(device)), nil
}

// deviceValue converts the device's value into a Terraform value shaped like
// the configured one, so a drifted list still shows as a list in the plan.
func deviceValue(configured attr.Value, device any) (attr.Value, error) {
	if s, ok := device.(string); ok && isCollection(configured) {
		if parsed, ok := parseJSONCollection(s); ok {
			return fromGo(parsed)
		}
	}
	return fromGo(device)
}

// patchValue converts a configured value into what PATCH /api/settings expects:
// lists and objects for string settings are sent as JSON strings.
func patchValue(configured attr.Value, settingType string) (any, error) {
	g, err := toGo(configured)
	if err != nil {
		return nil, err
	}
	if isCollection(configured) && settingType == "string" {
		b, err := json.Marshal(g)
		if err != nil {
			return nil, err
		}
		return string(b), nil
	}
	return g, nil
}
