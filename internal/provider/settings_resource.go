package provider

import (
	"context"
	"fmt"
	"math/big"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/EoinFarrell/terraform-provider-kiosksatellite/internal/client"
)

var (
	_ resource.Resource               = &settingsResource{}
	_ resource.ResourceWithConfigure  = &settingsResource{}
	_ resource.ResourceWithModifyPlan = &settingsResource{}
)

func newSettingsResource() resource.Resource { return &settingsResource{} }

type settingsResource struct {
	data *providerData
}

type settingsModel struct {
	ID       types.String  `tfsdk:"id"`
	Settings types.Dynamic `tfsdk:"settings"`
}

func (r *settingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_settings"
}

func (r *settingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Settings on a Kiosk Satellite tablet. Only the keys listed in `settings` are managed: " +
			"other settings are left alone, and removing a key (or destroying the resource) changes nothing on the tablet.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The tablet's URL.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"settings": schema.DynamicAttribute{
				Description: "An object of setting key = value, using the dotted keys from the tablet's " +
					"`GET /api/settings` (e.g. `\"screensaver.mode\" = \"immich\"`). Lists and objects are " +
					"accepted for settings the tablet stores as JSON strings (e.g. `\"voice.wake_words\" = [\"ok_nabu\"]`). " +
					"`remote.*` and `fleet.*` settings can't be managed. Secret settings are write-only: " +
					"drift is reported only if the tablet says the secret is unset.",
				Required: true,
			},
		},
	}
}

func (r *settingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	data, ok := req.ProviderData.(*providerData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("got %T", req.ProviderData))
		return
	}
	r.data = data
}

func (r *settingsResource) isSecret(key string, def client.Definition) bool {
	return def.Secret || r.data.extraSecrets[key]
}

// ModifyPlan validates every configured key against the device's setting
// definitions, so typos, renamed keys and bad values fail at plan time.
func (r *settingsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || r.data == nil {
		return // destroy, or provider not configured yet
	}
	var plan settingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || plan.Settings.IsUnknown() {
		return
	}
	elems, err := elements(plan.Settings)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("settings"), "Invalid settings", err.Error())
		return
	}
	defs, err := r.data.client.Settings(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading device settings", err.Error())
		return
	}
	for _, key := range sortedKeys(elems) {
		def, ok := defs[key]
		if msg := validateSetting(key, elems[key], def, ok); msg != "" {
			resp.Diagnostics.AddAttributeError(path.Root("settings"), "Invalid setting "+key, msg)
		}
	}
}

func validateSetting(key string, v attr.Value, def client.Definition, known bool) string {
	if strings.HasPrefix(key, "remote.") {
		return "remote.* settings control the connection this provider uses, so changing them could lock it out. Set them on the device."
	}
	if !known {
		return "The device has no setting with this key. Check the spelling, or whether an app update renamed it."
	}
	if strings.HasPrefix(key, "fleet.") {
		return "fleet.* settings belong to the app's fleet sync, so they can't be managed."
	}
	if v.IsNull() || v.IsUnknown() {
		return ""
	}
	u := underlying(v)
	switch def.Type {
	case "boolean":
		if _, ok := u.(basetypes.BoolValue); !ok {
			return "Expected a bool."
		}
	case "number":
		n, ok := u.(basetypes.NumberValue)
		if !ok {
			return "Expected a number."
		}
		f := n.ValueBigFloat()
		if def.Min != nil && f.Cmp(big.NewFloat(*def.Min)) < 0 {
			return fmt.Sprintf("Must be at least %v.", *def.Min)
		}
		if def.Max != nil && f.Cmp(big.NewFloat(*def.Max)) > 0 {
			return fmt.Sprintf("Must be at most %v.", *def.Max)
		}
	case "select":
		s, ok := u.(basetypes.StringValue)
		if !ok {
			return "Expected a string."
		}
		if len(def.Options) > 0 && !contains(def.Options, s.ValueString()) {
			return fmt.Sprintf("Must be one of: %s.", strings.Join(def.Options, ", "))
		}
	case "password":
		if _, ok := u.(basetypes.StringValue); !ok {
			return "Expected a string."
		}
	case "string":
		if _, ok := u.(basetypes.StringValue); !ok && !isCollection(u) {
			return "Expected a string, or a list or object to store as JSON."
		}
	}
	return ""
}

func (r *settingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan settingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	elems, err := elements(plan.Settings)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("settings"), "Invalid settings", err.Error())
		return
	}
	resp.Diagnostics.Append(r.patch(ctx, elems, sortedKeys(elems))...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(r.data.client.BaseURL())
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *settingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state settingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	elems, err := elements(state.Settings)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("settings"), "Invalid settings in state", err.Error())
		return
	}
	defs, err := r.data.client.Settings(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading device settings", err.Error())
		return
	}

	refreshed := make(map[string]attr.Value, len(elems))
	for key, prior := range elems {
		def, ok := defs[key]
		if !ok {
			// The app no longer has this setting. Dropping it makes the next
			// plan try to add it back, and plan-time validation then explains.
			continue
		}
		if prior.IsNull() {
			refreshed[key] = prior
			continue
		}
		if r.isSecret(key, def) {
			// Secrets read back masked ("__set__"), so only an unset secret is drift.
			if def.Value == nil || def.Value == "" {
				refreshed[key] = types.StringValue("")
			} else {
				refreshed[key] = prior
			}
			continue
		}
		same, err := sameValue(prior, def.Value)
		if err != nil {
			resp.Diagnostics.AddError("Comparing setting "+key, err.Error())
			return
		}
		if same {
			refreshed[key] = prior
			continue
		}
		v, err := deviceValue(prior, def.Value)
		if err != nil {
			resp.Diagnostics.AddError("Reading setting "+key, err.Error())
			return
		}
		refreshed[key] = v
	}

	state.Settings, err = rebuild(state.Settings, refreshed)
	if err != nil {
		resp.Diagnostics.AddError("Building refreshed settings", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *settingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state settingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	planned, err := elements(plan.Settings)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("settings"), "Invalid settings", err.Error())
		return
	}
	current, err := elements(state.Settings)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("settings"), "Invalid settings in state", err.Error())
		return
	}

	// Send only keys whose value changed. Keys removed from config are left
	// as they are on the device.
	var changed []string
	for _, key := range sortedKeys(planned) {
		old, ok := current[key]
		if !ok || !equalValues(planned[key], old) {
			changed = append(changed, key)
		}
	}
	resp.Diagnostics.Append(r.patch(ctx, planned, changed)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(r.data.client.BaseURL())
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete only forgets the settings: the device keeps its current values.
func (r *settingsResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *settingsResource) patch(ctx context.Context, elems map[string]attr.Value, keys []string) diag.Diagnostics {
	var diags diag.Diagnostics
	defs, err := r.data.client.Settings(ctx)
	if err != nil {
		diags.AddError("Reading device settings", err.Error())
		return diags
	}
	values := map[string]any{}
	for _, key := range keys {
		v := elems[key]
		if v.IsNull() {
			continue // null means "don't manage", not "clear"
		}
		pv, err := patchValue(v, defs[key].Type)
		if err != nil {
			diags.AddError("Encoding setting "+key, err.Error())
			return diags
		}
		values[key] = pv
	}
	if len(values) == 0 {
		return diags
	}
	if err := r.data.client.PatchSettings(ctx, values); err != nil {
		diags.AddError("Writing device settings", err.Error())
	}
	return diags
}

func equalValues(a, b attr.Value) bool {
	if a.IsNull() || b.IsNull() {
		return a.IsNull() == b.IsNull()
	}
	gb, err := toGo(b)
	if err != nil {
		return false
	}
	same, err := sameValue(a, gb)
	return err == nil && same
}

func sortedKeys(m map[string]attr.Value) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
