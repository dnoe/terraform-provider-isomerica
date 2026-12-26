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

func spendCapWriteEndpoint(service string) (method, path, field string) {
	switch service {
	case "sievehook":
		return http.MethodPatch, "/v1/billing/spend-controls", "spend_cap_cents"
	case "maphook", "joinhook", "spoolhook":
		return http.MethodPatch, "/v1/account/spend-controls", "spend_cap_cents"
	case "zughook":
		return http.MethodPost, "/v1/tenant/profile", "hard_invoice_cap"
	default:
		return http.MethodPut, "/v1/usage/cap", "hard_spend_cap_cents"
	}
}

func spendCapReadEndpoint(service string) string {
	switch service {
	case "sievehook", "maphook", "joinhook", "spoolhook":
		return "/v1/suite/status"
	case "zughook":
		return "/v1/tenant/me"
	default:
		return "/v1/usage"
	}
}

func (r *spendCapResource) applyCap(ctx context.Context, m *spendCapModel, clear bool) error {
	svc := m.Service.ValueString()
	method, ep, field := spendCapWriteEndpoint(svc)
	payload := map[string]any{}
	if clear {
		if field == "spend_cap_cents" || field == "hard_invoice_cap" {
			payload[field] = 0
		} else {
			payload[field] = nil
		}
		if svc != "zughook" {
			payload["alert_webhook_url"] = ""
		}
	} else {
		if !m.HardSpendCapCents.IsNull() && !m.HardSpendCapCents.IsUnknown() {
			payload[field] = m.HardSpendCapCents.ValueInt64()
		} else if field == "hard_spend_cap_cents" {
			payload[field] = nil
		}
		if svc != "zughook" {
			if !m.AlertWebhookURL.IsNull() && !m.AlertWebhookURL.IsUnknown() {
				payload["alert_webhook_url"] = m.AlertWebhookURL.ValueString()
			} else {
				payload["alert_webhook_url"] = ""
			}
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
	svc := state.Service.ValueString()
	var raw map[string]any
	if err := r.client.DoJSON(ctx, svc, http.MethodGet, spendCapReadEndpoint(svc), nil, &raw); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read Spend Cap Failed", err.Error())
		return
	}
	switch svc {
	case "sievehook", "maphook", "joinhook", "spoolhook":
		if _, ok := raw["spend_cap_cents"]; ok {
			state.HardSpendCapCents = int64OrNull(raw, "spend_cap_cents")
		}
		if _, ok := raw["alert_webhook_url"]; ok {
			state.AlertWebhookURL = strOrNull(raw, "alert_webhook_url")
		}
	case "zughook":
		bill := unwrapNestedObj(raw, "billing")
		if _, ok := bill["hard_invoice_cap"]; ok {
			state.HardSpendCapCents = int64OrNull(bill, "hard_invoice_cap")
		}
	default:
		if _, ok := raw["hard_spend_cap_cents"]; ok {
			state.HardSpendCapCents = int64OrNull(raw, "hard_spend_cap_cents")
		}
		if _, ok := raw["alert_webhook_url"]; ok {
			state.AlertWebhookURL = strOrNull(raw, "alert_webhook_url")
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
	if _, err := safePathSeg(req.ID, "service"); err != nil {
		resp.Diagnostics.AddError("Invalid Service Slug", err.Error())
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("service"), req, resp)
}
