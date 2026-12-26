package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/dnoe/terraform-provider-isomerica/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = (*joinHookBarrierResource)(nil)
	_ resource.ResourceWithImportState = (*joinHookBarrierResource)(nil)
)

type joinHookBarrierResource struct{ client *client.Client }

type joinHookBarrierModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	SpecJSON        types.String `tfsdk:"spec_json"`
	AuthMode        types.String `tfsdk:"auth_mode"`
	ExceptionHold   types.Bool   `tfsdk:"exception_hold"`
	ExceptionTTLSec types.Int64  `tfsdk:"exception_ttl_sec"`
	MaxAttempts     types.Int64  `tfsdk:"max_attempts"`
	Enabled         types.Bool   `tfsdk:"enabled"`
	IngestURL       types.String `tfsdk:"ingest_url"`
	InboundSecret   types.String `tfsdk:"inbound_secret"`
	SigningSecret   types.String `tfsdk:"signing_secret"`
}

func NewJoinHookBarrierResource() resource.Resource { return &joinHookBarrierResource{} }

func (r *joinHookBarrierResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_joinhook_barrier"
}

func (r *joinHookBarrierResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a JoinHook cross-protocol correlation barrier and reconciliation hub.",
		Attributes: map[string]schema.Attribute{
			"id":                schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name":              schema.StringAttribute{Required: true},
			"spec_json":         schema.StringAttribute{Required: true, Description: "JoinHook BarrierSpec as a JSON object string."},
			"auth_mode":         schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("bearer")},
			"exception_hold":    schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false)},
			"exception_ttl_sec": schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(86400)},
			"max_attempts":      schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(8)},
			"enabled":           schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
			"ingest_url":        schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"inbound_secret":    schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"signing_secret":    schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		},
	}
}

func (r *joinHookBarrierResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *joinHookBarrierResource) buildPayload(m *joinHookBarrierModel) (map[string]any, error) {
	spec, err := decodeJSONRaw(m.SpecJSON.ValueString())
	if err != nil {
		return nil, fmt.Errorf("invalid spec_json: %w", err)
	}
	body := map[string]any{
		"name":              m.Name.ValueString(),
		"spec":              spec,
		"auth_mode":         m.AuthMode.ValueString(),
		"exception_hold":    m.ExceptionHold.ValueBool(),
		"exception_ttl_sec": m.ExceptionTTLSec.ValueInt64(),
		"max_attempts":      m.MaxAttempts.ValueInt64(),
		"enabled":           m.Enabled.ValueBool(),
	}
	if !m.InboundSecret.IsNull() && !m.InboundSecret.IsUnknown() && m.InboundSecret.ValueString() != "" {
		body["inbound_secret"] = m.InboundSecret.ValueString()
	}
	return body, nil
}

func (r *joinHookBarrierResource) applyResp(raw map[string]any, m *joinHookBarrierModel) {
	obj := unwrapNestedObj(raw, "barrier")
	if v := strOrNull(obj, "id"); !v.IsNull() {
		m.ID = v
	}
	if v := strOrNull(obj, "name"); !v.IsNull() {
		m.Name = v
	}
	if v := strOrNull(obj, "auth_mode"); !v.IsNull() {
		m.AuthMode = v
	}
	if spec, ok := raw["spec"]; ok && spec != nil {
		if b, err := json.Marshal(spec); err == nil && (m.SpecJSON.IsNull() || m.SpecJSON.IsUnknown() || m.SpecJSON.ValueString() == "") {
			m.SpecJSON = types.StringValue(string(b))
		}
	}
	if pol, ok := raw["policy"].(map[string]any); ok {
		if _, hasHold := pol["exception_hold"]; hasHold {
			m.ExceptionHold = boolOrDefault(pol, "exception_hold", false)
		}
		if _, hasTTL := pol["exception_ttl_sec"]; hasTTL {
			m.ExceptionTTLSec = int64OrDefault(pol, "exception_ttl_sec", 86400)
		}
	} else {
		if _, ok := obj["exception_hold"]; ok {
			m.ExceptionHold = boolOrDefault(obj, "exception_hold", false)
		}
		if _, ok := obj["exception_ttl_sec"]; ok {
			m.ExceptionTTLSec = int64OrDefault(obj, "exception_ttl_sec", 86400)
		}
	}
	if _, ok := obj["max_attempts"]; ok {
		m.MaxAttempts = int64OrDefault(obj, "max_attempts", 8)
	}
	if _, ok := obj["enabled"]; ok {
		m.Enabled = boolOrDefault(obj, "enabled", true)
	}
	if v := strOrNull(raw, "ingest_url"); !v.IsNull() {
		m.IngestURL = v
	} else if v := strOrNull(obj, "ingest_url"); !v.IsNull() {
		m.IngestURL = v
	}
	if v := strOrNull(raw, "inbound_secret"); !v.IsNull() {
		m.InboundSecret = v
	}
	if v := strOrNull(raw, "signing_secret"); !v.IsNull() {
		m.SigningSecret = v
	}
	resolveUnknownString(&m.ID)
	resolveUnknownString(&m.IngestURL)
	resolveUnknownString(&m.InboundSecret)
	resolveUnknownString(&m.SigningSecret)
}

func (r *joinHookBarrierResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan joinHookBarrierModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	payload, err := r.buildPayload(&plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Configuration", err.Error())
		return
	}
	var raw map[string]any
	if err := r.client.DoJSON(ctx, "joinhook", http.MethodPost, "/v1/barriers", payload, &raw); err != nil {
		resp.Diagnostics.AddError("Create JoinHook Barrier Failed", err.Error())
		return
	}
	r.applyResp(raw, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *joinHookBarrierResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state joinHookBarrierModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	idSeg, err := safePathSeg(state.ID.ValueString(), "id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Barrier ID", err.Error())
		return
	}
	var raw map[string]any
	if err := r.client.DoJSON(ctx, "joinhook", http.MethodGet, "/v1/barriers/"+idSeg, nil, &raw); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read JoinHook Barrier Failed", err.Error())
		return
	}
	r.applyResp(raw, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *joinHookBarrierResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan joinHookBarrierModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	idSeg, err := safePathSeg(plan.ID.ValueString(), "id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Barrier ID", err.Error())
		return
	}
	payload, err := r.buildPayload(&plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Configuration", err.Error())
		return
	}
	var raw map[string]any
	if err := r.client.DoJSON(ctx, "joinhook", http.MethodPatch, "/v1/barriers/"+idSeg, payload, &raw); err != nil {
		resp.Diagnostics.AddError("Update JoinHook Barrier Failed", err.Error())
		return
	}
	r.applyResp(raw, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *joinHookBarrierResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state joinHookBarrierModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	idSeg, err := safePathSeg(state.ID.ValueString(), "id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Barrier ID", err.Error())
		return
	}
	if err := r.client.DoJSON(ctx, "joinhook", http.MethodDelete, "/v1/barriers/"+idSeg, nil, nil); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Delete JoinHook Barrier Failed", err.Error())
	}
}

func (r *joinHookBarrierResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := safePathSeg(req.ID, "id"); err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
