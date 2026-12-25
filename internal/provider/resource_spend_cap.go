package provider

import (
	"context"
	"fmt"
	"net/http"

	"github.com/dnoe/terraform-provider-isomerica/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = (*spendCapResource)(nil)
	_ resource.ResourceWithImportState = (*spendCapResource)(nil)
)

type spendCapResource struct{ client *client.Client }

type spendCapModel struct {
	Service           types.String `tfsdk:"service"`
	HardSpendCapCents types.Int64  `tfsdk:"hard_spend_cap_cents"`
	AlertWebhookURL   types.String `tfsdk:"alert_webhook_url"`
}

func NewSpendCapResource() resource.Resource { return &spendCapResource{} }

func (r *spendCapResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_spend_cap"
}

func (r *spendCapResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the monthly hard spend cap and alert webhook URL for any *hook.dev service.",
		Attributes: map[string]schema.Attribute{
			"service":              schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"hard_spend_cap_cents": schema.Int64Attribute{Optional: true},
			"alert_webhook_url":    schema.StringAttribute{Optional: true},
		},
	}
}

func (r *spendCapResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	cli, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected ProviderData", fmt.Sprintf("Expected *client.Client, got %T", req.ProviderData))
		return
	}
	r.client = cli
}

func spendCapEndpoint(service string) (method, path, field string) {
	switch service {
	case "sievehook":
		return http.MethodPatch, "/v1/billing/spend-controls", "spend_cap_cents"
	case "maphook", "joinhook", "spoolhook":
		return http.MethodPatch, "/v1/account/spend-controls", "spend_cap_cents"
	default:
		return http.MethodPut, "/v1/usage/cap", "hard_spend_cap_cents"
	}
}

func (r *spendCapResource) applyCap(ctx context.Context, m *spendCapModel, clear bool) error {
	svc := m.Service.ValueString()
	method, ep, field := spendCapEndpoint(svc)
	payload := map[string]any{}
	if clear {
		if field == "spend_cap_cents" {
			payload[field] = 0
		} else {
			payload[field] = nil
		}
		payload["alert_webhook_url"] = ""
	} else {
		if !m.HardSpendCapCents.IsNull() && !m.HardSpendCapCents.IsUnknown() {
			payload[field] = m.HardSpendCapCents.ValueInt64()
		} else if field == "hard_spend_cap_cents" {
			payload[field] = nil
		}
		if !m.AlertWebhookURL.IsNull() && !m.AlertWebhookURL.IsUnknown() {
			payload["alert_webhook_url"] = m.AlertWebhookURL.ValueString()
		}
	}
	return r.client.DoJSON(ctx, svc, method, ep, payload, nil)
}

func (r *spendCapResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan spendCapModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.applyCap(ctx, &plan, false); err != nil {
		resp.Diagnostics.AddError("Set Spend Cap Failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *spendCapResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state spendCapModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Preserve state when service does not expose a dedicated spend-cap GET endpoint.
	svc := state.Service.ValueString()
	var usagePath string
	switch svc {
	case "sievehook", "maphook", "joinhook", "spoolhook":
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		return
	default:
		usagePath = "/v1/usage"
	}
	var raw map[string]any
	if err := r.client.DoJSON(ctx, svc, http.MethodGet, usagePath, nil, &raw); err == nil {
		if _, ok := raw["hard_spend_cap_cents"]; ok {
			state.HardSpendCapCents = int64OrNull(raw, "hard_spend_cap_cents")
		}
		if v := strOrNull(raw, "alert_webhook_url"); !v.IsNull() {
			state.AlertWebhookURL = v
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *spendCapResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan spendCapModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.applyCap(ctx, &plan, false); err != nil {
		resp.Diagnostics.AddError("Update Spend Cap Failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *spendCapResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state spendCapModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.applyCap(ctx, &state, true); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Clear Spend Cap Failed", err.Error())
	}
}

func (r *spendCapResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("service"), req, resp)
}
