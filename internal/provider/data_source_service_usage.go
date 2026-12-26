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

var _ datasource.DataSource = (*serviceUsageDataSource)(nil)

type serviceUsageDataSource struct{ client *client.Client }

type serviceUsageModel struct {
	Service           types.String `tfsdk:"service"`
	Plan              types.String `tfsdk:"plan"`
	UnitsUsed         types.Int64  `tfsdk:"units_used"`
	HardSpendCapCents types.Int64  `tfsdk:"hard_spend_cap_cents"`
	PeriodKey         types.String `tfsdk:"period_key"`
}

func NewServiceUsageDataSource() datasource.DataSource { return &serviceUsageDataSource{} }

func (d *serviceUsageDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service_usage"
}

func (d *serviceUsageDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads plan, current period usage, and spend cap settings for any *hook.dev service.",
		Attributes: map[string]schema.Attribute{
			"service":              schema.StringAttribute{Required: true},
			"plan":                 schema.StringAttribute{Computed: true},
			"units_used":           schema.Int64Attribute{Computed: true},
			"hard_spend_cap_cents": schema.Int64Attribute{Computed: true},
			"period_key":           schema.StringAttribute{Computed: true},
		},
	}
}

func (d *serviceUsageDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func serviceUsageEndpoint(service string) string {
	switch service {
	case "sievehook", "maphook", "joinhook", "spoolhook":
		return "/v1/suite/status"
	case "zughook":
		return "/v1/tenant/me"
	default:
		return "/v1/usage"
	}
}

func (d *serviceUsageDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg serviceUsageModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	svc := cfg.Service.ValueString()
	var raw map[string]any
	if err := d.client.DoJSON(ctx, svc, http.MethodGet, serviceUsageEndpoint(svc), nil, &raw); err != nil {
		resp.Diagnostics.AddError("Read Service Usage Failed", err.Error())
		return
	}
	if svc == "zughook" {
		bill := unwrapNestedObj(raw, "billing")
		cfg.Plan = strOrNull(bill, "plan")
		cfg.UnitsUsed = int64OrDefault(bill, "current_period_usage", 0)
		cfg.HardSpendCapCents = int64OrNull(bill, "hard_invoice_cap")
		cfg.PeriodKey = strOrNull(bill, "period_month")
		resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
		return
	}
	ten := unwrapNestedObj(raw, "tenant")
	if v := strOrNull(raw, "plan"); !v.IsNull() {
		cfg.Plan = v
	} else {
		cfg.Plan = strOrNull(ten, "plan")
	}
	if _, ok := raw["units_used"]; ok {
		cfg.UnitsUsed = int64OrDefault(raw, "units_used", 0)
	} else if u, ok := raw["usage"].(map[string]any); ok {
		cfg.UnitsUsed = int64OrDefault(u, "units_used", 0)
	} else if _, ok := ten["monthly_delivered"]; ok {
		cfg.UnitsUsed = int64OrDefault(ten, "monthly_delivered", 0)
	} else {
		cfg.UnitsUsed = types.Int64Value(0)
	}
	if _, ok := raw["hard_spend_cap_cents"]; ok {
		cfg.HardSpendCapCents = int64OrNull(raw, "hard_spend_cap_cents")
	} else if _, ok := raw["spend_cap_cents"]; ok {
		cfg.HardSpendCapCents = int64OrNull(raw, "spend_cap_cents")
	} else {
		cfg.HardSpendCapCents = int64OrNull(ten, "spend_cap_cents")
	}
	if v := strOrNull(raw, "period_key"); !v.IsNull() {
		cfg.PeriodKey = v
	} else if v := strOrNull(raw, "current_period_key"); !v.IsNull() {
		cfg.PeriodKey = v
	} else {
		cfg.PeriodKey = strOrNull(ten, "monthly_period")
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
