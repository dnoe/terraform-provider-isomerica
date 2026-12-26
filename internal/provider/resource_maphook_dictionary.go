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
	_ resource.Resource                = (*mapHookDictionaryResource)(nil)
	_ resource.ResourceWithImportState = (*mapHookDictionaryResource)(nil)
)

type mapHookDictionaryResource struct{ client *client.Client }

type mapHookDictionaryModel struct {
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Entries     types.Map    `tfsdk:"entries"`
	Version     types.Int64  `tfsdk:"version"`
	EntryCount  types.Int64  `tfsdk:"entry_count"`
}

func NewMapHookDictionaryResource() resource.Resource { return &mapHookDictionaryResource{} }

func (r *mapHookDictionaryResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_maphook_dictionary"
}

func (r *mapHookDictionaryResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a MapHook shared tenant crosswalk dictionary table.",
		Attributes: map[string]schema.Attribute{
			"name":        schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"description": schema.StringAttribute{Optional: true},
			"entries":     schema.MapAttribute{Required: true, ElementType: types.StringType},
			"version":     schema.Int64Attribute{Computed: true},
			"entry_count": schema.Int64Attribute{Computed: true},
		},
	}
}

func (r *mapHookDictionaryResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *mapHookDictionaryResource) upsert(ctx context.Context, m *mapHookDictionaryModel) error {
	nameSeg, err := safePathSeg(m.Name.ValueString(), "name")
	if err != nil {
		return err
	}
	entries := map[string]string{}
	if diags := m.Entries.ElementsAs(ctx, &entries, false); diags.HasError() {
		return fmt.Errorf("invalid entries map")
	}
	payload := map[string]any{
		"description": m.Description.ValueString(),
		"entries":     entries,
	}
	var raw map[string]any
	if err := r.client.DoJSON(ctx, "maphook", http.MethodPut, "/v1/dictionaries/"+nameSeg, payload, &raw); err != nil {
		return err
	}
	d := unwrapNestedObj(raw, "dictionary")
	m.Version = int64OrDefault(d, "version", 1)
	m.EntryCount = int64OrDefault(d, "entry_count", int64(len(entries)))
	return nil
}

func (r *mapHookDictionaryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan mapHookDictionaryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.upsert(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Create MapHook Dictionary Failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *mapHookDictionaryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state mapHookDictionaryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	nameSeg, err := safePathSeg(state.Name.ValueString(), "name")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Dictionary Name", err.Error())
		return
	}
	var raw map[string]any
	if err := r.client.DoJSON(ctx, "maphook", http.MethodGet, "/v1/dictionaries/"+nameSeg, nil, &raw); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read MapHook Dictionary Failed", err.Error())
		return
	}
	d := unwrapNestedObj(raw, "dictionary")
	if _, ok := d["description"]; ok {
		state.Description = strOrNull(d, "description")
	}
	state.Version = int64OrDefault(d, "version", 1)
	state.EntryCount = int64OrDefault(d, "entry_count", 0)
	if entRaw, ok := raw["entries"].(map[string]any); ok {
		entStr := make(map[string]string, len(entRaw))
		for k, v := range entRaw {
			if s, ok := v.(string); ok {
				entStr[k] = s
			}
		}
		mv, diags := types.MapValueFrom(ctx, types.StringType, entStr)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		state.Entries = mv
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *mapHookDictionaryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan mapHookDictionaryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.upsert(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Update MapHook Dictionary Failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *mapHookDictionaryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state mapHookDictionaryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	nameSeg, err := safePathSeg(state.Name.ValueString(), "name")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Dictionary Name", err.Error())
		return
	}
	if err := r.client.DoJSON(ctx, "maphook", http.MethodDelete, "/v1/dictionaries/"+nameSeg, nil, nil); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Delete MapHook Dictionary Failed", err.Error())
	}
}

func (r *mapHookDictionaryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := safePathSeg(req.ID, "name"); err != nil {
		resp.Diagnostics.AddError("Invalid Import Name", err.Error())
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("name"), req, resp)
}
