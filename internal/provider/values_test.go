package provider

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func mustFromGo(t *testing.T, v any) attr.Value {
	t.Helper()
	a, err := fromGo(v)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestSameValue(t *testing.T) {
	list := mustFromGo(t, []any{"ok_nabu", "hey_jarvis"})
	obj := mustFromGo(t, map[string]any{"a": json.Number("1"), "b": []any{"x"}})

	cases := []struct {
		name   string
		config attr.Value
		device any
		want   bool
	}{
		{"bool", types.BoolValue(true), true, true},
		{"bool differs", types.BoolValue(true), false, false},
		{"int vs json number", mustFromGo(t, json.Number("60")), json.Number("60"), true},
		{"int vs float", mustFromGo(t, json.Number("60")), json.Number("60.0"), true},
		{"string", types.StringValue("immich"), "immich", true},
		{"list vs json", list, `["ok_nabu","hey_jarvis"]`, true},
		{"list vs reformatted json", list, "[ \"ok_nabu\",\n\"hey_jarvis\" ]", true},
		{"list order matters", list, `["hey_jarvis","ok_nabu"]`, false},
		{"object key order ignored", obj, `{"b":["x"],"a":1}`, true},
		{"object differs", obj, `{"a":2,"b":["x"]}`, false},
		{"empty device string vs list", list, "", false},
		{"json string in config vs reformatted", types.StringValue(`{"a":1}`), `{ "a": 1 }`, true},
		{"plain string not parsed", types.StringValue("[x"), "[x", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := sameValue(tc.config, tc.device)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("sameValue = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPatchValue(t *testing.T) {
	list := mustFromGo(t, []any{"ok_nabu"})

	got, err := patchValue(list, "string")
	if err != nil {
		t.Fatal(err)
	}
	if got != `["ok_nabu"]` {
		t.Errorf("list for string setting = %#v, want JSON string", got)
	}

	got, err = patchValue(mustFromGo(t, json.Number("60")), "number")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(got); string(b) != "60" {
		t.Errorf("number = %s, want 60", b)
	}
}

func TestDeviceValueKeepsShape(t *testing.T) {
	list := mustFromGo(t, []any{"ok_nabu"})
	v, err := deviceValue(list, `["hey_jarvis"]`)
	if err != nil {
		t.Fatal(err)
	}
	if !isCollection(v) {
		t.Errorf("drifted list came back as %s, want a collection", v.Type(context.Background()))
	}
}
