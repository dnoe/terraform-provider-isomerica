package provider

import (
	"context"
	"fmt"
	"net/http"

	"github.com/dnoe/terraform-provider-isomerica/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ datasource.DataSource = (*suiteStatusDataSource)(nil)

type suiteStatusDataSource struct{ client *client.Client }

type suiteStatusModel struct {
	Service          types.String `tfsdk:"service"`
	AuthMode         types.String `tfsdk:"auth_mode"`
	SuiteID          types.String `tfsdk:"suite_id"`
	TenantID         types.String `tfsdk:"tenant_id"`
	Plan             types.String `tfsdk:"plan"`
	Bundle           types.String `tfsdk:"bundle"`
	SpendCapCents    types.Int64  `tfsdk:"spend_cap_cents"`
	SuiteAuthEnabled types.Bool   `tfsdk:"suite_auth_enabled"`
}

func NewSuiteStatusDataSource() datasource.DataSource { return &suiteStatusDataSource{} }

func (d *suiteStatusDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_suite_status"
}

func (d *suiteStatusDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the authenticated tenant and unified iso_suite_* bundle status from a bundled pipeline hook service.",
		Attributes: map[string]schema.Attribute{
			"service":            schema.StringAttribute{Optional: true, Description: "Service slug (defaults to sievehook)."},
			"auth_mode":          schema.StringAttribute{Computed: true},
			"suite_id":           schema.StringAttribute{Computed: true},
			"tenant_id":          schema.StringAttribute{Computed: true},
			"plan":               schema.StringAttribute{Computed: true},
			"bundle":             schema.StringAttribute{Computed: true},
			"spend_cap_cents":    schema.Int64Attribute{Computed: true},
			"suite_auth_enabled": schema.BoolAttribute{Computed: true},
		},
	}
}

func (d *suiteStatusDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	cli, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected ProviderData", fmt.Sprintf("Expected *client.Client, got %T", req.ProviderData))
		return
	}
	d.client = cli
}

func (d *suiteStatusDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg suiteStatusModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	svc := "sievehook"
	if !cfg.Service.IsNull() && !cfg.Service.IsUnknown() && cfg.Service.ValueString() != "" {
		svc = cfg.Service.ValueString()
	}
	var raw map[string]any
	if err := d.client.DoJSON(ctx, svc, http.MethodGet, "/v1/suite/status", nil, &raw); err != nil {
		resp.Diagnostics.AddError("Read Suite Status Failed", err.Error())
		return
	}
	cfg.Service = types.StringValue(svc)
	cfg.AuthMode = strOrNull(raw, "auth_mode")
	cfg.SuiteID = strOrNull(raw, "suite_id")
	cfg.TenantID = strOrNull(raw, "tenant_id")
	cfg.Plan = strOrNull(raw, "plan")
	cfg.Bundle = strOrNull(raw, "bundle")
	cfg.SpendCapCents = int64OrDefault(raw, "spend_cap_cents", 0)
	cfg.SuiteAuthEnabled = boolOrDefault(raw, "suite_auth_enabled", false)
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
