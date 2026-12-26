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
	PublicKeys           types.List   `tfsdk:"public_keys"`
	SyncRejectInvalid    types.Bool   `tfsdk:"sync_reject_invalid"`
	HoldTempFiles        types.Bool   `tfsdk:"hold_temp_files"`
	RejectEmptyFiles     types.Bool   `tfsdk:"reject_empty_files"`
	PasswordAuthDisabled types.Bool   `tfsdk:"password_auth_disabled"`
	Username             types.String `tfsdk:"username"`
	SFTPHost             types.String `tfsdk:"sftp_host"`
	Password             types.String `tfsdk:"password"`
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
			"public_keys":            schema.ListAttribute{Optional: true, ElementType: types.StringType, Description: "Optional SSH authorized_keys entries to attach on inbox creation."},
			"sync_reject_invalid":    schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false)},
			"hold_temp_files":        schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
			"reject_empty_files":     schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
			"password_auth_disabled": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false)},
			"username":               schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()}},
			"sftp_host":              schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"password":               schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}, Description: "One-time generated SFTP password returned on creation (when password auth is enabled)."},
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

func (r *sftpInboxResource) buildPayload(ctx context.Context, m *sftpInboxModel, isUpdate bool) (map[string]any, error) {
	svc := m.Service.ValueString()
	body := map[string]any{
		"sync_reject_invalid": m.SyncRejectInvalid.ValueBool(),
		"hold_temp_files":     m.HoldTempFiles.ValueBool(),
		"reject_empty_files":  m.RejectEmptyFiles.ValueBool(),
	}
	if svc == "record88" {
		if !isUpdate {
			body["enable_password"] = !m.PasswordAuthDisabled.ValueBool()
			if !m.Username.IsNull() && !m.Username.IsUnknown() && m.Username.ValueString() != "" {
				body["username"] = m.Username.ValueString()
			}
		}
	} else {
		body["password_auth_disabled"] = m.PasswordAuthDisabled.ValueBool()
		if !isUpdate && !m.Username.IsNull() && !m.Username.IsUnknown() && m.Username.ValueString() != "" {
			body["username"] = m.Username.ValueString()
		}
	}
	if !isUpdate && !m.Slug.IsNull() && !m.Slug.IsUnknown() {
		body["slug"] = m.Slug.ValueString()
	}
	if !m.Label.IsNull() && !m.Label.IsUnknown() {
		body["label"] = m.Label.ValueString()
	} else if isUpdate && svc != "record88" {
		body["label"] = ""
	}
	if svc == "maphook" {
		if !m.WebhookURL.IsNull() && !m.WebhookURL.IsUnknown() {
			body["error_webhook_url"] = m.WebhookURL.ValueString()
		} else if isUpdate {
			body["error_webhook_url"] = ""
		}
	} else {
		if !m.WebhookURL.IsNull() && !m.WebhookURL.IsUnknown() {
			body["webhook_url"] = m.WebhookURL.ValueString()
		} else if isUpdate {
			body["webhook_url"] = ""
		}
	}
	if !m.OutputFormat.IsNull() && !m.OutputFormat.IsUnknown() {
		body["output_format"] = m.OutputFormat.ValueString()
	} else if isUpdate && svc != "record88" && svc != "maphook" {
		body["output_format"] = ""
	}
	if !m.DefaultRouteID.IsNull() && !m.DefaultRouteID.IsUnknown() {
		body["default_route_id"] = m.DefaultRouteID.ValueString()
	} else if isUpdate && svc == "maphook" {
		body["default_route_id"] = ""
	}
	if !m.AllowedCIDRs.IsNull() && !m.AllowedCIDRs.IsUnknown() {
		var cidrs []string
		if diags := m.AllowedCIDRs.ElementsAs(ctx, &cidrs, false); diags.HasError() {
			return nil, fmt.Errorf("invalid allowed_cidrs")
		}
		body["allowed_cidrs"] = cidrs
	} else if isUpdate {
		body["allowed_cidrs"] = []string{}
	}
	if !isUpdate && !m.PublicKeys.IsNull() && !m.PublicKeys.IsUnknown() {
		var keys []string
		if diags := m.PublicKeys.ElementsAs(ctx, &keys, false); diags.HasError() {
			return nil, fmt.Errorf("invalid public_keys")
		}
		if len(keys) > 0 {
			if svc == "record88" {
				keyObjs := make([]map[string]string, 0, len(keys))
				for _, k := range keys {
					keyObjs = append(keyObjs, map[string]string{"public_key": k})
				}
				body["public_keys"] = keyObjs
			} else {
				body["public_keys"] = keys
			}
		}
	}
	return body, nil
}

func (r *sftpInboxResource) applyResp(ctx context.Context, raw map[string]any, m *sftpInboxModel) {
	obj := unwrapNestedObj(raw, "inbox")
	if v := strOrNull(obj, "id"); !v.IsNull() {
		m.ID = v
	} else if v := strOrNull(obj, "inbox_id"); !v.IsNull() {
		m.ID = v
	}
	if v := strOrNull(obj, "username"); !v.IsNull() {
		m.Username = v
	}
	if v := strOrNull(raw, "sftp_host"); !v.IsNull() {
		m.SFTPHost = v
	} else if v := strOrNull(obj, "sftp_host"); !v.IsNull() {
		m.SFTPHost = v
	} else if v := strOrNull(obj, "host"); !v.IsNull() {
		m.SFTPHost = v
	}
	if _, ok := obj["label"]; ok {
		m.Label = strOrNull(obj, "label")
	}
	if m.Service.ValueString() == "maphook" {
		if _, ok := obj["error_webhook_url"]; ok {
			m.WebhookURL = strOrNull(obj, "error_webhook_url")
		}
	} else if _, ok := obj["webhook_url"]; ok {
		m.WebhookURL = strOrNull(obj, "webhook_url")
	}
	if _, ok := obj["output_format"]; ok {
		m.OutputFormat = strOrNull(obj, "output_format")
	}
	if _, ok := obj["default_route_id"]; ok {
		m.DefaultRouteID = strOrNull(obj, "default_route_id")
	}
	if rawCIDRs, ok := obj["allowed_cidrs"]; ok && rawCIDRs != nil {
		if lv, ok := stringListFromAny(ctx, rawCIDRs); ok {
			m.AllowedCIDRs = lv
		}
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
	} else if pwEnabled, ok := obj["password_enabled"].(bool); ok {
		m.PasswordAuthDisabled = types.BoolValue(!pwEnabled)
	}
	if v := strOrNull(raw, "password"); !v.IsNull() {
		m.Password = v
	}
	if v := strOrNull(raw, "webhook_secret"); !v.IsNull() {
		m.WebhookSecret = v
	} else if v := strOrNull(raw, "error_webhook_secret"); !v.IsNull() {
		m.WebhookSecret = v
	} else if v := strOrNull(obj, "webhook_secret"); !v.IsNull() {
		m.WebhookSecret = v
	}
	resolveUnknownString(&m.ID)
	resolveUnknownString(&m.Username)
	resolveUnknownString(&m.SFTPHost)
	resolveUnknownString(&m.Password)
	resolveUnknownString(&m.WebhookSecret)
}

func (r *sftpInboxResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan sftpInboxModel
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
	if err := r.client.DoJSON(ctx, plan.Service.ValueString(), http.MethodPost, "/v1/sftp/inboxes", payload, &raw); err != nil {
		resp.Diagnostics.AddError("Create SFTP Inbox Failed", err.Error())
		return
	}
	r.applyResp(ctx, raw, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *sftpInboxResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state sftpInboxModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	idSeg, err := safePathSeg(state.ID.ValueString(), "id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Inbox ID", err.Error())
		return
	}
	var raw map[string]any
	if err := r.client.DoJSON(ctx, state.Service.ValueString(), http.MethodGet, "/v1/sftp/inboxes/"+idSeg, nil, &raw); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read SFTP Inbox Failed", err.Error())
		return
	}
	r.applyResp(ctx, raw, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *sftpInboxResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan sftpInboxModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	idSeg, err := safePathSeg(plan.ID.ValueString(), "id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Inbox ID", err.Error())
		return
	}
	payload, err := r.buildPayload(ctx, &plan, true)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Configuration", err.Error())
		return
	}
	var raw map[string]any
	if err := r.client.DoJSON(ctx, plan.Service.ValueString(), http.MethodPatch, "/v1/sftp/inboxes/"+idSeg, payload, &raw); err != nil {
		resp.Diagnostics.AddError("Update SFTP Inbox Failed", err.Error())
		return
	}
	r.applyResp(ctx, raw, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *sftpInboxResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state sftpInboxModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	idSeg, err := safePathSeg(state.ID.ValueString(), "id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Inbox ID", err.Error())
		return
	}
	if err := r.client.DoJSON(ctx, state.Service.ValueString(), http.MethodDelete, "/v1/sftp/inboxes/"+idSeg, nil, nil); err != nil && !client.IsNotFound(err) {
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
