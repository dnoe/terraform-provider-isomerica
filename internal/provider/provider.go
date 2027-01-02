package provider

import (
	"context"
	"os"
	"strings"

	"github.com/dnoe/terraform-provider-isomerica/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ provider.Provider = (*IsomericaProvider)(nil)

// IsomericaProvider implements the Terraform Plugin Framework provider for *hook.dev.
type IsomericaProvider struct {
	version string
}

type providerModel struct {
	SuiteAPIKey       types.String `tfsdk:"suite_api_key"`
	SieveHookAPIKey   types.String `tfsdk:"sievehook_api_key"`
	MapHookAPIKey     types.String `tfsdk:"maphook_api_key"`
	JoinHookAPIKey    types.String `tfsdk:"joinhook_api_key"`
	SpoolHookAPIKey   types.String `tfsdk:"spoolhook_api_key"`
	CargoHookAPIKey   types.String `tfsdk:"cargohook_api_key"`
	EDIFACTHookAPIKey types.String `tfsdk:"edifacthook_api_key"`
	X12HookAPIKey     types.String `tfsdk:"x12hook_api_key"`
	LedesHookAPIKey   types.String `tfsdk:"ledeshook_api_key"`
	XERHookAPIKey     types.String `tfsdk:"xerhook_api_key"`
	Record88APIKey    types.String `tfsdk:"record88_api_key"`
	ZUGHookAPIKey     types.String `tfsdk:"zughook_api_key"`
	AS2HookAPIKey     types.String `tfsdk:"as2hook_api_key"`
	GPSHookAPIKey     types.String `tfsdk:"gpshook_api_key"`
	OCPPHookAPIKey    types.String `tfsdk:"ocpphook_api_key"`
	CXMLHookAPIKey    types.String `tfsdk:"cxmlhook_api_key"`
	EPCISHookAPIKey   types.String `tfsdk:"epcishook_api_key"`
	RailHookAPIKey    types.String `tfsdk:"railhook_api_key"`
	Endpoints         types.Map    `tfsdk:"endpoints"`
}

// New returns a provider factory function.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &IsomericaProvider{version: version}
	}
}

func (p *IsomericaProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "isomerica"
	resp.Version = p.version
}

func (p *IsomericaProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Official Terraform provider for the Isomerica *hook.dev webhook & protocol API suite. Configure a single unified suite_api_key (iso_suite_*) or per-service API keys.",
		Attributes: map[string]schema.Attribute{
			"suite_api_key":       schema.StringAttribute{Optional: true, Sensitive: true, Description: "Unified iso_suite_* API key for pipeline services (sievehook, maphook, joinhook, spoolhook) (env: ISOMERICA_SUITE_API_KEY)."},
			"sievehook_api_key":   schema.StringAttribute{Optional: true, Sensitive: true, Description: "Per-service SieveHook API key (env: SIEVEHOOK_API_KEY)."},
			"maphook_api_key":     schema.StringAttribute{Optional: true, Sensitive: true, Description: "Per-service MapHook API key (env: MAPHOOK_API_KEY)."},
			"joinhook_api_key":    schema.StringAttribute{Optional: true, Sensitive: true, Description: "Per-service JoinHook API key (env: JOINHOOK_API_KEY)."},
			"spoolhook_api_key":   schema.StringAttribute{Optional: true, Sensitive: true, Description: "Per-service SpoolHook API key (env: SPOOLHOOK_API_KEY)."},
			"cargohook_api_key":   schema.StringAttribute{Optional: true, Sensitive: true, Description: "Per-service CargoHook API key (env: CARGOHOOK_API_KEY)."},
			"edifacthook_api_key": schema.StringAttribute{Optional: true, Sensitive: true, Description: "Per-service EDIFACTHook API key (env: EDIFACTHOOK_API_KEY)."},
			"x12hook_api_key":     schema.StringAttribute{Optional: true, Sensitive: true, Description: "Per-service X12Hook API key (env: X12HOOK_API_KEY)."},
			"ledeshook_api_key":   schema.StringAttribute{Optional: true, Sensitive: true, Description: "Per-service LedesHook API key (env: LEDESHOOK_API_KEY)."},
			"xerhook_api_key":     schema.StringAttribute{Optional: true, Sensitive: true, Description: "Per-service XERHook API key (env: XERHOOK_API_KEY)."},
			"record88_api_key":    schema.StringAttribute{Optional: true, Sensitive: true, Description: "Per-service Record88 API key (env: RECORD88_API_KEY)."},
			"zughook_api_key":     schema.StringAttribute{Optional: true, Sensitive: true, Description: "Per-service ZUGHook API key (env: ZUGHOOK_API_KEY)."},
			"as2hook_api_key":     schema.StringAttribute{Optional: true, Sensitive: true, Description: "Per-service AS2Hook API key (env: AS2HOOK_API_KEY)."},
			"gpshook_api_key":     schema.StringAttribute{Optional: true, Sensitive: true, Description: "Per-service GPSHook API key (env: GPSHOOK_API_KEY)."},
			"ocpphook_api_key":    schema.StringAttribute{Optional: true, Sensitive: true, Description: "Per-service OCPPHook API key (env: OCPPHOOK_API_KEY)."},
			"cxmlhook_api_key":    schema.StringAttribute{Optional: true, Sensitive: true, Description: "Per-service cXMLHook API key (env: CXMLHOOK_API_KEY)."},
			"epcishook_api_key":   schema.StringAttribute{Optional: true, Sensitive: true, Description: "Per-service EpcisHook API key (env: EPCISHOOK_API_KEY)."},
			"railhook_api_key":    schema.StringAttribute{Optional: true, Sensitive: true, Description: "Per-service RailHook API key (env: RAILHOOK_API_KEY)."},
			"endpoints": schema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Optional per-service API base URL overrides keyed by service slug (e.g. sievehook = \"https://api.sievehook.dev\").",
			},
		},
	}
}

func resolveEnvString(attr types.String, envName string) string {
	if !attr.IsNull() && !attr.IsUnknown() {
		if v := strings.TrimSpace(attr.ValueString()); v != "" {
			return v
		}
	}
	return strings.TrimSpace(os.Getenv(envName))
}

func (p *IsomericaProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var data providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	eps := map[string]string{}
	if !data.Endpoints.IsNull() && !data.Endpoints.IsUnknown() {
		resp.Diagnostics.Append(data.Endpoints.ElementsAs(ctx, &eps, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		allowCustom := strings.EqualFold(strings.TrimSpace(os.Getenv("ISOMERICA_ALLOW_CUSTOM_ENDPOINTS")), "true")
		for svc, rawURL := range eps {
			validated, err := client.ValidateEndpoint(rawURL, allowCustom)
			if err != nil {
				resp.Diagnostics.AddError("Untrusted Endpoint Override", "Service "+svc+": "+err.Error())
				return
			}
			eps[svc] = validated
		}
	}

	svcKeys := map[string]string{
		"sievehook":   resolveEnvString(data.SieveHookAPIKey, "SIEVEHOOK_API_KEY"),
		"maphook":     resolveEnvString(data.MapHookAPIKey, "MAPHOOK_API_KEY"),
		"joinhook":    resolveEnvString(data.JoinHookAPIKey, "JOINHOOK_API_KEY"),
		"spoolhook":   resolveEnvString(data.SpoolHookAPIKey, "SPOOLHOOK_API_KEY"),
		"cargohook":   resolveEnvString(data.CargoHookAPIKey, "CARGOHOOK_API_KEY"),
		"edifacthook": resolveEnvString(data.EDIFACTHookAPIKey, "EDIFACTHOOK_API_KEY"),
		"x12hook":     resolveEnvString(data.X12HookAPIKey, "X12HOOK_API_KEY"),
		"ledeshook":   resolveEnvString(data.LedesHookAPIKey, "LEDESHOOK_API_KEY"),
		"xerhook":     resolveEnvString(data.XERHookAPIKey, "XERHOOK_API_KEY"),
		"record88":    resolveEnvString(data.Record88APIKey, "RECORD88_API_KEY"),
		"zughook":     resolveEnvString(data.ZUGHookAPIKey, "ZUGHOOK_API_KEY"),
		"as2hook":     resolveEnvString(data.AS2HookAPIKey, "AS2HOOK_API_KEY"),
		"gpshook":     resolveEnvString(data.GPSHookAPIKey, "GPSHOOK_API_KEY"),
		"ocpphook":    resolveEnvString(data.OCPPHookAPIKey, "OCPPHOOK_API_KEY"),
		"cxmlhook":    resolveEnvString(data.CXMLHookAPIKey, "CXMLHOOK_API_KEY"),
		"epcishook":   resolveEnvString(data.EPCISHookAPIKey, "EPCISHOOK_API_KEY"),
		"railhook":    resolveEnvString(data.RailHookAPIKey, "RAILHOOK_API_KEY"),
	}

	cli := client.New(client.Config{
		SuiteAPIKey: resolveEnvString(data.SuiteAPIKey, "ISOMERICA_SUITE_API_KEY"),
		ServiceKeys: svcKeys,
		Endpoints:   eps,
		UserAgent:   "terraform-provider-isomerica/" + p.version,
	})

	resp.ResourceData = cli
	resp.DataSourceData = cli
}

func (p *IsomericaProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewSieveHookRouteResource,
		NewMapHookRouteResource,
		NewSpoolHookQueueResource,
		NewJoinHookBarrierResource,
		NewSFTPInboxResource,
		NewMapHookDictionaryResource,
		NewSpendCapResource,
		NewSMTPRouteResource,
	}
}

func (p *IsomericaProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewSuiteStatusDataSource,
		NewServiceUsageDataSource,
	}
}
