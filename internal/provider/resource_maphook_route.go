package provider

import (
	"context"
	"fmt"
	"net/http"

	"github.com/dnoe/terraform-provider-isomerica/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = (*mapHookRouteResource)(nil)
	_ resource.ResourceWithImportState = (*mapHookRouteResource)(nil)
)

type mapHookRouteResource struct{ client *client.Client }

type mapHookRouteModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	ProgramJSON     types.String `tfsdk:"program_json"`
	AuthMode        types.String `tfsdk:"auth_mode"`
	UnmappedPolicy  types.String `tfsdk:"unmapped_policy"`
	UnmatchedPolicy types.String `tfsdk:"unmatched_policy"`
	Enabled         types.Bool   `tfsdk:"enabled"`
	IngestURL       types.String `tfsdk:"ingest_url"`
	InboundSecret   types.String `tfsdk:"inbound_secret"`
	SigningSecret   types.String `tfsdk:"signing_secret"`
}

func NewMapHookRouteResource() resource.Resource { return &mapHookRouteResource{} }

func (r *mapHookRouteResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_maphook_route"
}

func (r *mapHookRouteResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a MapHook transformation, 1->N splitter, and crosswalk routing rule.",
		Attributes: map[string]schema.Attribute{
			"id":               schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name":             schema.StringAttribute{Required: true},
			"program_json":     schema.StringAttribute{Required: true, Description: "MapHook MapSpec program as a JSON object string."},
			"auth_mode":        schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("bearer")},
			"unmapped_policy":  schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("reject_422")},
			"unmatched_policy": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("drop_200")},
			"enabled":          schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
			"ingest_url":       schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"inbound_secret":   schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"signing_secret":   schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		},
	}
}

func (r *mapHookRouteResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *mapHookRouteResource) buildPayload(m *mapHookRouteModel) (map[string]any, error) {
	prog, err := decodeJSONRaw(m.ProgramJSON.ValueString())
	if err != nil {
		return nil, fmt.Errorf("invalid program_json: %w", err)
	}
	return map[string]any{
		"name":             m.Name.ValueString(),
		"program":          prog,
		"auth_mode":        m.AuthMode.ValueString(),
		"unmapped_policy":  m.UnmappedPolicy.ValueString(),
		"unmatched_policy": m.UnmatchedPolicy.ValueString(),
		"enabled":          m.Enabled.ValueBool(),
	}, nil
}

func (r *mapHookRouteResource) applyResp(raw map[string]any, m *mapHookRouteModel) {
	obj := unwrapNestedObj(raw, "route")
	if v := strOrNull(obj, "id"); !v.IsNull() {
		m.ID = v
	}
	if v := strOrNull(obj, "name"); !v.IsNull() {
		m.Name = v
	}
	if v := strOrNull(obj, "auth_mode"); !v.IsNull() {
		m.AuthMode = v
	}
	if v := strOrNull(obj, "unmapped_policy"); !v.IsNull() {
		m.UnmappedPolicy = v
	}
	if v := strOrNull(obj, "unmatched_policy"); !v.IsNull() {
		m.UnmatchedPolicy = v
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
}

func (r *mapHookRouteResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan mapHookRouteModel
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
	if err := r.client.DoJSON(ctx, "maphook", http.MethodPost, "/v1/routes", payload, &raw); err != nil {
		resp.Diagnostics.AddError("Create MapHook Route Failed", err.Error())
		return
	}
	r.applyResp(raw, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *mapHookRouteResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state mapHookRouteModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var raw map[string]any
	if err := r.client.DoJSON(ctx, "maphook", http.MethodGet, "/v1/routes/"+state.ID.ValueString(), nil, &raw); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read MapHook Route Failed", err.Error())
		return
	}
	r.applyResp(raw, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *mapHookRouteResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan mapHookRouteModel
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
	if err := r.client.DoJSON(ctx, "maphook", http.MethodPatch, "/v1/routes/"+plan.ID.ValueString(), payload, &raw); err != nil {
		resp.Diagnostics.AddError("Update MapHook Route Failed", err.Error())
		return
	}
	r.applyResp(raw, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *mapHookRouteResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state mapHookRouteModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DoJSON(ctx, "maphook", http.MethodDelete, "/v1/routes/"+state.ID.ValueString(), nil, nil); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Delete MapHook Route Failed", err.Error())
	}
}

func (r *mapHookRouteResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
