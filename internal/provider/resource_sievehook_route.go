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
	_ resource.Resource                = (*sieveHookRouteResource)(nil)
	_ resource.ResourceWithImportState = (*sieveHookRouteResource)(nil)
)

type sieveHookRouteResource struct{ client *client.Client }

type sieveHookRouteModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	TargetURL       types.String `tfsdk:"target_url"`
	AuthMode        types.String `tfsdk:"auth_mode"`
	Mode            types.String `tfsdk:"mode"`
	DedupeJSONPath  types.String `tfsdk:"dedupe_jsonpath"`
	DedupeWindowSec types.Int64  `tfsdk:"dedupe_window_sec"`
	RulesJSON       types.String `tfsdk:"rules_json"`
	Enabled         types.Bool   `tfsdk:"enabled"`
	IngestURL       types.String `tfsdk:"ingest_url"`
	InboundSecret   types.String `tfsdk:"inbound_secret"`
	SigningSecret   types.String `tfsdk:"signing_secret"`
}

func NewSieveHookRouteResource() resource.Resource { return &sieveHookRouteResource{} }

func (r *sieveHookRouteResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sievehook_route"
}

func (r *sieveHookRouteResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a SieveHook JSON webhook filtering and deduplication route.",
		Attributes: map[string]schema.Attribute{
			"id":                schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name":              schema.StringAttribute{Required: true},
			"target_url":        schema.StringAttribute{Required: true},
			"auth_mode":         schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("bearer")},
			"mode":              schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("filter_out")},
			"dedupe_jsonpath":   schema.StringAttribute{Optional: true},
			"dedupe_window_sec": schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(0)},
			"rules_json":        schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("[]"), Description: "JSON array of filter rule objects."},
			"enabled":           schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
			"ingest_url":        schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"inbound_secret":    schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"signing_secret":    schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		},
	}
}

func (r *sieveHookRouteResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *sieveHookRouteResource) buildPayload(m *sieveHookRouteModel, isUpdate bool) (map[string]any, error) {
	body := map[string]any{
		"name":              m.Name.ValueString(),
		"target_url":        m.TargetURL.ValueString(),
		"auth_mode":         m.AuthMode.ValueString(),
		"mode":              m.Mode.ValueString(),
		"dedupe_window_sec": m.DedupeWindowSec.ValueInt64(),
		"enabled":           m.Enabled.ValueBool(),
	}
	if !m.DedupeJSONPath.IsNull() && !m.DedupeJSONPath.IsUnknown() {
		body["dedupe_jsonpath"] = m.DedupeJSONPath.ValueString()
	} else if isUpdate {
		body["dedupe_jsonpath"] = ""
	}
	if !m.InboundSecret.IsNull() && !m.InboundSecret.IsUnknown() && m.InboundSecret.ValueString() != "" {
		body["inbound_secret"] = m.InboundSecret.ValueString()
	}
	if !m.RulesJSON.IsNull() && !m.RulesJSON.IsUnknown() && m.RulesJSON.ValueString() != "" {
		rules, err := decodeJSONRaw(m.RulesJSON.ValueString())
		if err != nil {
			return nil, fmt.Errorf("invalid rules_json: %w", err)
		}
		body["rules"] = rules
	}
	return body, nil
}

func (r *sieveHookRouteResource) applyResp(raw map[string]any, m *sieveHookRouteModel) {
	obj := unwrapNestedObj(raw, "route")
	if v := strOrNull(obj, "id"); !v.IsNull() {
		m.ID = v
	}
	if v := strOrNull(obj, "name"); !v.IsNull() {
		m.Name = v
	}
	if v := strOrNull(obj, "target_url"); !v.IsNull() {
		m.TargetURL = v
	}
	if v := strOrNull(obj, "auth_mode"); !v.IsNull() {
		m.AuthMode = v
	}
	if v := strOrNull(obj, "mode"); !v.IsNull() {
		m.Mode = v
	}
	if _, ok := obj["dedupe_jsonpath"]; ok {
		m.DedupeJSONPath = strOrNull(obj, "dedupe_jsonpath")
	}
	if _, ok := obj["dedupe_window_sec"]; ok {
		m.DedupeWindowSec = int64OrDefault(obj, "dedupe_window_sec", 0)
	}
	if _, ok := obj["enabled"]; ok {
		m.Enabled = boolOrDefault(obj, "enabled", true)
	}
	if rules, ok := obj["rules"]; ok && rules != nil {
		if b, err := json.Marshal(rules); err == nil && (m.RulesJSON.IsNull() || m.RulesJSON.IsUnknown() || m.RulesJSON.ValueString() == "") {
			m.RulesJSON = types.StringValue(string(b))
		}
	}
	if m.RulesJSON.IsUnknown() {
		m.RulesJSON = types.StringValue("[]")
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
	} else if v := strOrNull(raw, "outbound_secret"); !v.IsNull() {
		m.SigningSecret = v
	}
	resolveUnknownString(&m.ID)
	resolveUnknownString(&m.IngestURL)
	resolveUnknownString(&m.InboundSecret)
	resolveUnknownString(&m.SigningSecret)
}

func (r *sieveHookRouteResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan sieveHookRouteModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	payload, err := r.buildPayload(&plan, false)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Configuration", err.Error())
		return
	}
	var raw map[string]any
	if err := r.client.DoJSON(ctx, "sievehook", http.MethodPost, "/v1/routes", payload, &raw); err != nil {
		resp.Diagnostics.AddError("Create SieveHook Route Failed", err.Error())
		return
	}
	r.applyResp(raw, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *sieveHookRouteResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state sieveHookRouteModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	idSeg, err := safePathSeg(state.ID.ValueString(), "id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Route ID", err.Error())
		return
	}
	var raw map[string]any
	if err := r.client.DoJSON(ctx, "sievehook", http.MethodGet, "/v1/routes/"+idSeg, nil, &raw); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read SieveHook Route Failed", err.Error())
		return
	}
	r.applyResp(raw, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *sieveHookRouteResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan sieveHookRouteModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	idSeg, err := safePathSeg(plan.ID.ValueString(), "id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Route ID", err.Error())
		return
	}
	payload, err := r.buildPayload(&plan, true)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Configuration", err.Error())
		return
	}
	var raw map[string]any
	if err := r.client.DoJSON(ctx, "sievehook", http.MethodPatch, "/v1/routes/"+idSeg, payload, &raw); err != nil {
		resp.Diagnostics.AddError("Update SieveHook Route Failed", err.Error())
		return
	}
	r.applyResp(raw, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *sieveHookRouteResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state sieveHookRouteModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	idSeg, err := safePathSeg(state.ID.ValueString(), "id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Route ID", err.Error())
		return
	}
	if err := r.client.DoJSON(ctx, "sievehook", http.MethodDelete, "/v1/routes/"+idSeg, nil, nil); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Delete SieveHook Route Failed", err.Error())
	}
}

func (r *sieveHookRouteResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := safePathSeg(req.ID, "id"); err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
