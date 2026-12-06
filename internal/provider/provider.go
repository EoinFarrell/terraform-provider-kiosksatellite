package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/EoinFarrell/terraform-provider-kiosksatellite/internal/client"
)

var _ provider.Provider = &kioskProvider{}

type kioskProvider struct {
	version string
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &kioskProvider{version: version}
	}
}

type providerModel struct {
	URL                  types.String `tfsdk:"url"`
	Password             types.String `tfsdk:"password"`
	AdditionalSecretKeys types.Set    `tfsdk:"additional_secret_keys"`
}

// providerData is what resources receive from Configure.
type providerData struct {
	client *client.Client
	// extraSecrets holds settings to treat as secret even though the device
	// doesn't flag them (e.g. btproxy.key).
	extraSecrets map[string]bool
}

func (p *kioskProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "kiosksatellite"
	resp.Version = p.version
}

func (p *kioskProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the settings of [Kiosk Satellite](https://kiosksatellite.com/) tablets through their remote API. " +
			"Use one aliased provider block per tablet.",
		Attributes: map[string]schema.Attribute{
			"url": schema.StringAttribute{
				Description: "Base URL of the tablet's remote API, e.g. `http://kiosk.example.lan:2324`. " +
					"Can also be set with `KIOSKSATELLITE_URL`.",
				Optional: true,
			},
			"password": schema.StringAttribute{
				Description: "The tablet's remote admin password. The provider logs in with it on each run. " +
					"Can also be set with `KIOSKSATELLITE_PASSWORD`.",
				Optional:  true,
				Sensitive: true,
			},
			"additional_secret_keys": schema.SetAttribute{
				Description: "Settings to treat as secret even though the tablet doesn't flag them " +
					"(for example `btproxy.key`). Their values are never read back from the tablet.",
				Optional:    true,
				ElementType: types.StringType,
			},
		},
	}
}

func (p *kioskProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if cfg.URL.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("url"), "Unknown device URL",
			"The url must be known when Terraform plans, because the provider reads the device's settings then.")
	}
	if cfg.Password.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("password"), "Unknown password",
			"The password must be known when Terraform plans, because the provider reads the device's settings then.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	url := os.Getenv("KIOSKSATELLITE_URL")
	if !cfg.URL.IsNull() {
		url = cfg.URL.ValueString()
	}
	password := os.Getenv("KIOSKSATELLITE_PASSWORD")
	if !cfg.Password.IsNull() {
		password = cfg.Password.ValueString()
	}
	if url == "" {
		resp.Diagnostics.AddAttributeError(path.Root("url"), "Missing device URL",
			"Set url in the provider block or KIOSKSATELLITE_URL.")
	}
	if password == "" {
		resp.Diagnostics.AddAttributeError(path.Root("password"), "Missing password",
			"Set password in the provider block or KIOSKSATELLITE_PASSWORD.")
	}

	extra := map[string]bool{}
	if !cfg.AdditionalSecretKeys.IsNull() && !cfg.AdditionalSecretKeys.IsUnknown() {
		var keys []string
		resp.Diagnostics.Append(cfg.AdditionalSecretKeys.ElementsAs(ctx, &keys, false)...)
		for _, k := range keys {
			extra[k] = true
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	data := &providerData{client: client.New(url, password), extraSecrets: extra}
	resp.ResourceData = data
	resp.DataSourceData = data
}

func (p *kioskProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{newSettingsResource}
}

func (p *kioskProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return nil
}
