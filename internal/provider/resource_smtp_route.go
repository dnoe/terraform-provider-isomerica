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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = (*smtpRouteResource)(nil)
	_ resource.ResourceWithImportState = (*smtpRouteResource)(nil)
)

type smtpRouteResource struct{ client *client.Client }

type smtpRouteModel struct {
	ID              types.String `tfsdk:"id"`
	Service         types.String `tfsdk:"service"`
	Name            types.String `tfsdk:"name"`
	WebhookURL      types.String `tfsdk:"webhook_url"`
	OutputFormat    types.String `tfsdk:"output_format"`
	AllowedSenders  types.List   `tfsdk:"allowed_senders"`
	StitchTimelines types.Bool   `tfsdk:"stitch_timelines"`
	DerivedEvents   types.Bool   `tfsdk:"derived_events"`
	Enabled         types.Bool   `tfsdk:"enabled"`
	EmailAddress    types.String `tfsdk:"email_address"`
	WebhookSecret   types.String `tfsdk:"webhook_secret"`
}

func NewSMTPRouteResource() resource.Resource { return &smtpRouteResource{} }

func (r *smtpRouteResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_smtp_route"
}

func (r *smtpRouteResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an inbound route on protocol *hook.dev services (cargohook, edifacthook, ledeshook, xerhook, cxmlhook, gpshook, ocpphook).",
		Attributes: map[string]schema.Attribute{
			"id":               schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"service":          schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"name":             schema.StringAttribute{Optional: true},
			"webhook_url":      schema.StringAttribute{Required: true},
			"output_format":    schema.StringAttribute{Optional: true},
			"allowed_senders":  schema.ListAttribute{Optional: true, ElementType: types.StringType},
			"stitch_timelines": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false), Description: "CargoHook opt-in live AWB timeline stitching."},
			"derived_events":   schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false), Description: "GPSHook opt-in derived trip/idle/dwell events."},
			"enabled":          schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
			"email_address":    schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"webhook_secret":   schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		},
	}
}

func (r *smtpRouteResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *smtpRouteResource) buildPayload(ctx context.Context, m *smtpRouteModel, isUpdate bool) (map[string]any, error) {
	body := map[string]any{
		"webhook_url": m.WebhookURL.ValueString(),
	}
	if !m.Name.IsNull() && !m.Name.IsUnknown() {
		body["name"] = m.Name.ValueString()
	}
	if !m.OutputFormat.IsNull() && !m.OutputFormat.IsUnknown() {
		body["output_format"] = m.OutputFormat.ValueString()
	}
	if !m.AllowedSenders.IsNull() && !m.AllowedSenders.IsUnknown() {
		var senders []string
		if diags := m.AllowedSenders.ElementsAs(ctx, &senders, false); diags.HasError() {
			return nil, fmt.Errorf("invalid allowed_senders")
		}
		body["allowed_senders"] = senders
	}
	if m.Service.ValueString() == "cargohook" && !m.StitchTimelines.IsNull() {
		body["stitch_timelines"] = m.StitchTimelines.ValueBool()
	}
	if m.Service.ValueString() == "gpshook" && !m.DerivedEvents.IsNull() {
		body["derived_events"] = m.DerivedEvents.ValueBool()
	}
	if isUpdate {
		body["enabled"] = m.Enabled.ValueBool()
	}
	return body, nil
}

func (r *smtpRouteResource) applyResp(raw map[string]any, m *smtpRouteModel) {
	obj := unwrapNestedObj(raw, "route")
	if v := strOrNull(obj, "route_id"); !v.IsNull() {
		m.ID = v
	} else if v := strOrNull(obj, "id"); !v.IsNull() {
		m.ID = v
	}
	if v := strOrNull(obj, "name"); !v.IsNull() {
		m.Name = v
	}
	if v := strOrNull(obj, "webhook_url"); !v.IsNull() {
		m.WebhookURL = v
	}
	if v := strOrNull(obj, "output_format"); !v.IsNull() {
		m.OutputFormat = v
	}
	if v := strOrNull(obj, "email_address"); !v.IsNull() {
		m.EmailAddress = v
	}
	if _, ok := obj["stitch_timelines"]; ok {
		m.StitchTimelines = boolOrDefault(obj, "stitch_timelines", false)
	}
	if _, ok := obj["derived_events"]; ok {
		m.DerivedEvents = boolOrDefault(obj, "derived_events", false)
	}
	if _, ok := obj["enabled"]; ok {
		m.Enabled = boolOrDefault(obj, "enabled", true)
	}
	if v := strOrNull(obj, "webhook_secret"); !v.IsNull() {
		m.WebhookSecret = v
	}
}

func (r *smtpRouteResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan smtpRouteModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	payload, err := r.buildPayload(ctx, &plan, false)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Configuration", err.Error())
		return
	}
	var raw map[string]any
	if err := r.client.DoJSON(ctx, plan.Service.ValueString(), http.MethodPost, "/v1/routes", payload, &raw); err != nil {
		resp.Diagnostics.AddError("Create SMTP Route Failed", err.Error())
		return
	}
	r.applyResp(raw, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *smtpRouteResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state smtpRouteModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var raw map[string]any
	if err := r.client.DoJSON(ctx, state.Service.ValueString(), http.MethodGet, "/v1/routes/"+state.ID.ValueString(), nil, &raw); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read SMTP Route Failed", err.Error())
		return
	}
	r.applyResp(raw, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *smtpRouteResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan smtpRouteModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	payload, err := r.buildPayload(ctx, &plan, true)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Configuration", err.Error())
		return
	}
	var raw map[string]any
	if err := r.client.DoJSON(ctx, plan.Service.ValueString(), http.MethodPatch, "/v1/routes/"+plan.ID.ValueString(), payload, &raw); err != nil {
		resp.Diagnostics.AddError("Update SMTP Route Failed", err.Error())
		return
	}
	r.applyResp(raw, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *smtpRouteResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state smtpRouteModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DoJSON(ctx, state.Service.ValueString(), http.MethodDelete, "/v1/routes/"+state.ID.ValueString(), nil, nil); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Delete SMTP Route Failed", err.Error())
	}
}

func (r *smtpRouteResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	svc, id, ok := parseCompositeID(req.ID)
	if !ok {
		resp.Diagnostics.AddError("Invalid Import ID", "Expected format <service>/<route_id> (e.g. cargohook/rt_123).")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("service"), svc)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
