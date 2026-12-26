package provider

import (
	"context"
	"fmt"
	"net/http"

	"github.com/dnoe/terraform-provider-isomerica/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = (*spoolHookQueueResource)(nil)
	_ resource.ResourceWithImportState = (*spoolHookQueueResource)(nil)
)

type spoolHookQueueResource struct{ client *client.Client }

type spoolHookQueueModel struct {
	ID               types.String `tfsdk:"id"`
	Name             types.String `tfsdk:"name"`
	Mode             types.String `tfsdk:"mode"`
	TargetURL        types.String `tfsdk:"target_url"`
	InboundAuthType  types.String `tfsdk:"inbound_auth_type"`
	DedupeJSONPath   types.String `tfsdk:"dedupe_jsonpath"`
	DedupeWindowSec  types.Int64  `tfsdk:"dedupe_window_sec"`
	OrderingJSONPath types.String `tfsdk:"ordering_jsonpath"`
	MaxConcurrency   types.Int64  `tfsdk:"max_concurrency"`
	RatePerSec       types.Int64  `tfsdk:"rate_per_sec"`
	MaxAttempts      types.Int64  `tfsdk:"max_attempts"`
	DLQTTLSec        types.Int64  `tfsdk:"dlq_ttl_sec"`
	IngestURL        types.String `tfsdk:"ingest_url"`
	IngestToken      types.String `tfsdk:"ingest_token"`
	InboundSecret    types.String `tfsdk:"inbound_secret"`
	OutboundSecret   types.String `tfsdk:"outbound_secret"`
}

func NewSpoolHookQueueResource() resource.Resource { return &spoolHookQueueResource{} }

func (r *spoolHookQueueResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_spoolhook_queue"
}

func (r *spoolHookQueueResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a SpoolHook encrypted store-and-forward webhook queue.",
		Attributes: map[string]schema.Attribute{
			"id":                schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name":              schema.StringAttribute{Required: true},
			"mode":              schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("push"), PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"target_url":        schema.StringAttribute{Optional: true},
			"inbound_auth_type": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("bearer")},
			"dedupe_jsonpath":   schema.StringAttribute{Optional: true},
			"dedupe_window_sec": schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(0)},
			"ordering_jsonpath": schema.StringAttribute{Optional: true},
			"max_concurrency":   schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(4)},
			"rate_per_sec":      schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(25)},
			"max_attempts":      schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(8)},
			"dlq_ttl_sec":       schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(604800)},
			"ingest_url":        schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"ingest_token":      schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"inbound_secret":    schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"outbound_secret":   schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		},
	}
}

func (r *spoolHookQueueResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *spoolHookQueueResource) buildPayload(m *spoolHookQueueModel, isUpdate bool) map[string]any {
	body := map[string]any{
		"name":              m.Name.ValueString(),
		"inbound_auth_type": m.InboundAuthType.ValueString(),
		"dedupe_window_sec": m.DedupeWindowSec.ValueInt64(),
		"max_concurrency":   m.MaxConcurrency.ValueInt64(),
		"rate_per_sec":      m.RatePerSec.ValueInt64(),
		"max_attempts":      m.MaxAttempts.ValueInt64(),
		"dlq_ttl_sec":       m.DLQTTLSec.ValueInt64(),
	}
	if !isUpdate {
		body["mode"] = m.Mode.ValueString()
	}
	if !m.TargetURL.IsNull() && !m.TargetURL.IsUnknown() {
		body["target_url"] = m.TargetURL.ValueString()
	} else if isUpdate {
		body["target_url"] = ""
	}
	if !m.DedupeJSONPath.IsNull() && !m.DedupeJSONPath.IsUnknown() {
		body["dedupe_jsonpath"] = m.DedupeJSONPath.ValueString()
	} else if isUpdate {
		body["dedupe_jsonpath"] = ""
	}
	if !m.OrderingJSONPath.IsNull() && !m.OrderingJSONPath.IsUnknown() {
		body["ordering_jsonpath"] = m.OrderingJSONPath.ValueString()
	} else if isUpdate {
		body["ordering_jsonpath"] = ""
	}
	if !m.InboundSecret.IsNull() && !m.InboundSecret.IsUnknown() && m.InboundSecret.ValueString() != "" {
		body["inbound_secret"] = m.InboundSecret.ValueString()
	}
	if !m.OutboundSecret.IsNull() && !m.OutboundSecret.IsUnknown() && m.OutboundSecret.ValueString() != "" {
		body["outbound_secret"] = m.OutboundSecret.ValueString()
	}
	return body
}

func (r *spoolHookQueueResource) applyResp(raw map[string]any, m *spoolHookQueueModel) {
	obj := unwrapNestedObj(raw, "queue")
	if v := strOrNull(obj, "id"); !v.IsNull() {
		m.ID = v
	}
	if v := strOrNull(obj, "name"); !v.IsNull() {
		m.Name = v
	}
	if v := strOrNull(obj, "mode"); !v.IsNull() {
		m.Mode = v
	}
	if _, ok := obj["target_url"]; ok {
		m.TargetURL = strOrNull(obj, "target_url")
	}
	if v := strOrNull(obj, "inbound_auth_type"); !v.IsNull() {
		m.InboundAuthType = v
	}
	if _, ok := obj["dedupe_jsonpath"]; ok {
		m.DedupeJSONPath = strOrNull(obj, "dedupe_jsonpath")
	}
	if _, ok := obj["dedupe_window_sec"]; ok {
		m.DedupeWindowSec = int64OrDefault(obj, "dedupe_window_sec", 0)
	}
	if _, ok := obj["ordering_jsonpath"]; ok {
		m.OrderingJSONPath = strOrNull(obj, "ordering_jsonpath")
	}
	if _, ok := obj["max_concurrency"]; ok {
		m.MaxConcurrency = int64OrDefault(obj, "max_concurrency", 4)
	}
	if _, ok := obj["rate_per_sec"]; ok {
		m.RatePerSec = int64OrDefault(obj, "rate_per_sec", 25)
	}
	if _, ok := obj["max_attempts"]; ok {
		m.MaxAttempts = int64OrDefault(obj, "max_attempts", 8)
	}
	if _, ok := obj["dlq_ttl_sec"]; ok {
		m.DLQTTLSec = int64OrDefault(obj, "dlq_ttl_sec", 604800)
	}
	if v := strOrNull(raw, "ingest_url"); !v.IsNull() {
		m.IngestURL = v
	} else if v := strOrNull(obj, "ingest_url"); !v.IsNull() {
		m.IngestURL = v
	}
	if v := strOrNull(raw, "ingest_token"); !v.IsNull() {
		m.IngestToken = v
	} else if v := strOrNull(obj, "ingest_token"); !v.IsNull() {
		m.IngestToken = v
	}
	if v := strOrNull(raw, "inbound_secret"); !v.IsNull() {
		m.InboundSecret = v
	}
	if v := strOrNull(raw, "outbound_secret"); !v.IsNull() {
		m.OutboundSecret = v
	}
	resolveUnknownString(&m.ID)
	resolveUnknownString(&m.IngestURL)
	resolveUnknownString(&m.IngestToken)
	resolveUnknownString(&m.InboundSecret)
	resolveUnknownString(&m.OutboundSecret)
}

func (r *spoolHookQueueResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan spoolHookQueueModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var raw map[string]any
	if err := r.client.DoJSON(ctx, "spoolhook", http.MethodPost, "/v1/queues", r.buildPayload(&plan, false), &raw); err != nil {
		resp.Diagnostics.AddError("Create SpoolHook Queue Failed", err.Error())
		return
	}
	r.applyResp(raw, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *spoolHookQueueResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state spoolHookQueueModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	idSeg, err := safePathSeg(state.ID.ValueString(), "id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Queue ID", err.Error())
		return
	}
	var raw map[string]any
	if err := r.client.DoJSON(ctx, "spoolhook", http.MethodGet, "/v1/queues/"+idSeg, nil, &raw); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read SpoolHook Queue Failed", err.Error())
		return
	}
	r.applyResp(raw, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *spoolHookQueueResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan spoolHookQueueModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	idSeg, err := safePathSeg(plan.ID.ValueString(), "id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Queue ID", err.Error())
		return
	}
	var raw map[string]any
	if err := r.client.DoJSON(ctx, "spoolhook", http.MethodPatch, "/v1/queues/"+idSeg, r.buildPayload(&plan, true), &raw); err != nil {
		resp.Diagnostics.AddError("Update SpoolHook Queue Failed", err.Error())
		return
	}
	r.applyResp(raw, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *spoolHookQueueResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state spoolHookQueueModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	idSeg, err := safePathSeg(state.ID.ValueString(), "id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Queue ID", err.Error())
		return
	}
	if err := r.client.DoJSON(ctx, "spoolhook", http.MethodDelete, "/v1/queues/"+idSeg, nil, nil); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Delete SpoolHook Queue Failed", err.Error())
	}
}

func (r *spoolHookQueueResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := safePathSeg(req.ID, "id"); err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
