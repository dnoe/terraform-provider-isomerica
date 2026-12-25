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
	_ resource.Resource                = (*sftpInboxResource)(nil)
	_ resource.ResourceWithImportState = (*sftpInboxResource)(nil)
)

type sftpInboxResource struct{ client *client.Client }

type sftpInboxModel struct {
	ID                   types.String `tfsdk:"id"`
	Service              types.String `tfsdk:"service"`
	Slug                 types.String `tfsdk:"slug"`
	Label                types.String `tfsdk:"label"`
	WebhookURL           types.String `tfsdk:"webhook_url"`
	OutputFormat         types.String `tfsdk:"output_format"`
	DefaultRouteID       types.String `tfsdk:"default_route_id"`
	AllowedCIDRs         types.List   `tfsdk:"allowed_cidrs"`
	SyncRejectInvalid    types.Bool   `tfsdk:"sync_reject_invalid"`
	HoldTempFiles        types.Bool   `tfsdk:"hold_temp_files"`
	RejectEmptyFiles     types.Bool   `tfsdk:"reject_empty_files"`
	PasswordAuthDisabled types.Bool   `tfsdk:"password_auth_disabled"`
	Username             types.String `tfsdk:"username"`
	SFTPHost             types.String `tfsdk:"sftp_host"`
	WebhookSecret        types.String `tfsdk:"webhook_secret"`
}

func NewSFTPInboxResource() resource.Resource { return &sftpInboxResource{} }

func (r *sftpInboxResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sftp_inbox"
}

func (r *sftpInboxResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a zero-disk SFTP push inbox across supported *hook.dev services (maphook, cargohook, edifacthook, x12hook, ledeshook, xerhook, record88, zughook).",
		Attributes: map[string]schema.Attribute{
			"id":                     schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"service":                schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"slug":                   schema.StringAttribute{Optional: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"label":                  schema.StringAttribute{Optional: true},
			"webhook_url":            schema.StringAttribute{Optional: true},
			"output_format":          schema.StringAttribute{Optional: true},
			"default_route_id":       schema.StringAttribute{Optional: true},
			"allowed_cidrs":          schema.ListAttribute{Optional: true, ElementType: types.StringType},
			"sync_reject_invalid":    schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false)},
			"hold_temp_files":        schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
			"reject_empty_files":     schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
			"password_auth_disabled": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false)},
			"username":               schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"sftp_host":              schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"webhook_secret":         schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		},
	}
}

func (r *sftpInboxResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *sftpInboxResource) buildPayload(ctx context.Context, m *sftpInboxModel) (map[string]any, error) {
	body := map[string]any{
		"sync_reject_invalid":    m.SyncRejectInvalid.ValueBool(),
		"hold_temp_files":        m.HoldTempFiles.ValueBool(),
		"reject_empty_files":     m.RejectEmptyFiles.ValueBool(),
		"password_auth_disabled": m.PasswordAuthDisabled.ValueBool(),
	}
	if !m.Slug.IsNull() && !m.Slug.IsUnknown() {
		body["slug"] = m.Slug.ValueString()
	}
	if !m.Label.IsNull() && !m.Label.IsUnknown() {
		body["label"] = m.Label.ValueString()
	}
	if !m.WebhookURL.IsNull() && !m.WebhookURL.IsUnknown() {
		body["webhook_url"] = m.WebhookURL.ValueString()
	}
	if !m.OutputFormat.IsNull() && !m.OutputFormat.IsUnknown() {
		body["output_format"] = m.OutputFormat.ValueString()
	}
	if !m.DefaultRouteID.IsNull() && !m.DefaultRouteID.IsUnknown() {
		body["default_route_id"] = m.DefaultRouteID.ValueString()
	}
	if !m.AllowedCIDRs.IsNull() && !m.AllowedCIDRs.IsUnknown() {
		var cidrs []string
		diags := m.AllowedCIDRs.ElementsAs(ctx, &cidrs, false)
		if diags.HasError() {
			return nil, fmt.Errorf("invalid allowed_cidrs")
		}
		body["allowed_cidrs"] = cidrs
	}
	return body, nil
}

func (r *sftpInboxResource) applyResp(raw map[string]any, m *sftpInboxModel) {
	obj := unwrapNestedObj(raw, "inbox")
	if v := strOrNull(obj, "id"); !v.IsNull() {
		m.ID = v
	} else if v := strOrNull(obj, "inbox_id"); !v.IsNull() {
		m.ID = v
	}
	if v := strOrNull(obj, "username"); !v.IsNull() {
		m.Username = v
	}
	if v := strOrNull(obj, "sftp_host"); !v.IsNull() {
		m.SFTPHost = v
	} else if v := strOrNull(obj, "host"); !v.IsNull() {
		m.SFTPHost = v
	}
	if v := strOrNull(obj, "label"); !v.IsNull() {
		m.Label = v
	}
	if v := strOrNull(obj, "webhook_url"); !v.IsNull() {
		m.WebhookURL = v
	}
	if v := strOrNull(obj, "output_format"); !v.IsNull() {
		m.OutputFormat = v
	}
	if v := strOrNull(obj, "default_route_id"); !v.IsNull() {
		m.DefaultRouteID = v
	}
	if _, ok := obj["sync_reject_invalid"]; ok {
		m.SyncRejectInvalid = boolOrDefault(obj, "sync_reject_invalid", false)
	}
	if _, ok := obj["hold_temp_files"]; ok {
		m.HoldTempFiles = boolOrDefault(obj, "hold_temp_files", true)
	}
	if _, ok := obj["reject_empty_files"]; ok {
		m.RejectEmptyFiles = boolOrDefault(obj, "reject_empty_files", true)
	}
	if _, ok := obj["password_auth_disabled"]; ok {
		m.PasswordAuthDisabled = boolOrDefault(obj, "password_auth_disabled", false)
	}
	if v := strOrNull(raw, "webhook_secret"); !v.IsNull() {
		m.WebhookSecret = v
	} else if v := strOrNull(obj, "webhook_secret"); !v.IsNull() {
		m.WebhookSecret = v
	}
}

func (r *sftpInboxResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan sftpInboxModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	payload, err := r.buildPayload(ctx, &plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Configuration", err.Error())
		return
	}
	var raw map[string]any
	if err := r.client.DoJSON(ctx, plan.Service.ValueString(), http.MethodPost, "/v1/sftp/inboxes", payload, &raw); err != nil {
		resp.Diagnostics.AddError("Create SFTP Inbox Failed", err.Error())
		return
	}
	r.applyResp(raw, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *sftpInboxResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state sftpInboxModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var raw map[string]any
	if err := r.client.DoJSON(ctx, state.Service.ValueString(), http.MethodGet, "/v1/sftp/inboxes/"+state.ID.ValueString(), nil, &raw); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read SFTP Inbox Failed", err.Error())
		return
	}
	r.applyResp(raw, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *sftpInboxResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan sftpInboxModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	payload, err := r.buildPayload(ctx, &plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Configuration", err.Error())
		return
	}
	delete(payload, "slug")
	var raw map[string]any
	if err := r.client.DoJSON(ctx, plan.Service.ValueString(), http.MethodPatch, "/v1/sftp/inboxes/"+plan.ID.ValueString(), payload, &raw); err != nil {
		resp.Diagnostics.AddError("Update SFTP Inbox Failed", err.Error())
		return
	}
	r.applyResp(raw, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *sftpInboxResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state sftpInboxModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DoJSON(ctx, state.Service.ValueString(), http.MethodDelete, "/v1/sftp/inboxes/"+state.ID.ValueString(), nil, nil); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Delete SFTP Inbox Failed", err.Error())
	}
}

func (r *sftpInboxResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	svc, id, ok := parseCompositeID(req.ID)
	if !ok {
		resp.Diagnostics.AddError("Invalid Import ID", "Expected format <service>/<inbox_id> (e.g. cargohook/inb_123).")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("service"), svc)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
