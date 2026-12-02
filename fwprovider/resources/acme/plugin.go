/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package acme

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/LaurinStreng/terraform-provider-pbs/fwprovider/config"
	"github.com/LaurinStreng/terraform-provider-pbs/pbs"
	pbsacme "github.com/LaurinStreng/terraform-provider-pbs/pbs/acme"
	"github.com/LaurinStreng/terraform-provider-pbs/pbs/api"
)

var (
	_ resource.Resource                = &pluginResource{}
	_ resource.ResourceWithConfigure   = &pluginResource{}
	_ resource.ResourceWithImportState = &pluginResource{}
)

// pluginDefaultValidationDelay is the validation delay PBS applies when the
// property is absent.
const pluginDefaultValidationDelay = 30

var (
	pluginIDRegex = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._\-]*$`)
	// Plugin data is stored as "KEY=VALUE" lines: keys must not contain '='
	// or line breaks, values must not contain line breaks. Anything else
	// would not survive the round trip through PBS.
	pluginDataKeyRegex   = regexp.MustCompile(`^[^=\r\n]+$`)
	pluginDataValueRegex = regexp.MustCompile(`^[^\r\n]*$`)
)

// NewACMEPluginResource returns the pbs_acme_plugin resource.
func NewACMEPluginResource() resource.Resource {
	return &pluginResource{}
}

type pluginResource struct {
	client *pbs.Client
}

type pluginResourceModel struct {
	PluginID        types.String `tfsdk:"plugin_id"`
	API             types.String `tfsdk:"api"`
	Data            types.Map    `tfsdk:"data"`
	ValidationDelay types.Int64  `tfsdk:"validation_delay"`
	Disable         types.Bool   `tfsdk:"disable"`
	Digest          types.String `tfsdk:"digest"`
}

// Metadata returns the resource type name.
func (r *pluginResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_acme_plugin"
}

// Schema defines the schema for the resource.
func (r *pluginResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an ACME DNS challenge plugin.",
		MarkdownDescription: `Manages an ACME DNS challenge plugin.

DNS plugins use the [acme.sh DNS API](https://github.com/acmesh-official/acme.sh/wiki/dnsapi) scripts
shipped with PBS. ` + "`api`" + ` is the acme.sh API name (e.g. ` + "`cf`" + ` for Cloudflare) and ` + "`data`" + `
holds the environment variables the script expects (e.g. ` + "`CF_Token`" + `).`,
		Attributes: map[string]schema.Attribute{
			"plugin_id": schema.StringAttribute{
				Description: "ID of the plugin, referenced by the node's ACME domain configuration.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 32),
					stringvalidator.RegexMatches(pluginIDRegex,
						"must start with alphanumeric or underscore, and contain only alphanumeric, underscore, dot, or hyphen"),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"api": schema.StringAttribute{
				Description:         "acme.sh DNS API name, e.g. cf for Cloudflare.",
				MarkdownDescription: "acme.sh DNS API name, e.g. `cf` for Cloudflare.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"data": schema.MapAttribute{
				Description: "Plugin configuration as KEY = VALUE pairs (the acme.sh environment variables, e.g. CF_Token). " +
					"Keys must not contain '=' or line breaks; values must not contain line breaks.",
				ElementType: types.StringType,
				Required:    true,
				Sensitive:   true,
				Validators: []validator.Map{
					mapvalidator.SizeAtLeast(1),
					mapvalidator.KeysAre(stringvalidator.RegexMatches(pluginDataKeyRegex, "must not contain '=' or line breaks")),
					mapvalidator.ValueStringsAre(stringvalidator.RegexMatches(pluginDataValueRegex, "must not contain line breaks")),
				},
			},
			"validation_delay": schema.Int64Attribute{
				Description: fmt.Sprintf("Extra delay in seconds before requesting validation, to cope with long DNS TTLs (0-172800, default %d).",
					pluginDefaultValidationDelay),
				Optional:   true,
				Computed:   true,
				Default:    int64default.StaticInt64(pluginDefaultValidationDelay),
				Validators: []validator.Int64{int64validator.Between(0, 172800)},
			},
			"disable": schema.BoolAttribute{
				Description: "Disable the plugin.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
			},
			"digest": schema.StringAttribute{
				Description: "SHA-256 digest of the PBS plugin configuration file (acme/plugins.cfg) as of the last read. " +
					"Informational only: it covers all plugins, changes on every write and is not used for locking.",
				Computed: true,
			},
		},
	}
}

// Configure adds the provider configured client to the resource.
func (r *pluginResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	cfg, ok := req.ProviderData.(*config.Resource)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *config.Resource, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	r.client = cfg.Client
}

// Create creates the plugin and sets the initial Terraform state.
func (r *pluginResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan pluginResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	p, diags := pluginRequestFromModel(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Default values are not sent, PBS applies them itself.
	if !plan.Disable.ValueBool() {
		p.Disable = nil
	}
	if plan.ValidationDelay.ValueInt64() == pluginDefaultValidationDelay {
		p.ValidationDelay = nil
	}

	id := plan.PluginID.ValueString()
	if err := r.client.ACME.CreatePlugin(ctx, p); err != nil {
		resp.Diagnostics.AddError("Error creating ACME plugin",
			fmt.Sprintf("Could not create ACME plugin %s: %s", id, err.Error()))
		return
	}

	plugin, err := r.client.ACME.GetPlugin(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading ACME plugin",
			fmt.Sprintf("Could not read ACME plugin %s after creation: %s", id, err.Error()))
		return
	}

	resp.Diagnostics.Append(pluginSetState(ctx, plugin, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *pluginResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state pluginResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.PluginID.ValueString()
	plugin, err := r.client.ACME.GetPlugin(ctx, id)
	if err != nil {
		if api.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}

		resp.Diagnostics.AddError("Error reading ACME plugin",
			fmt.Sprintf("Could not read ACME plugin %s: %s", id, err.Error()))
		return
	}

	resp.Diagnostics.Append(pluginSetState(ctx, plugin, &state)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update updates the plugin in place.
func (r *pluginResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan pluginResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	p, diags := pluginRequestFromModel(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Values back at their default are deleted rather than sent, so a
	// removed attribute is cleared on the server.
	var del []string
	if !plan.Disable.ValueBool() {
		p.Disable = nil
		del = append(del, "disable")
	}
	if plan.ValidationDelay.ValueInt64() == pluginDefaultValidationDelay {
		p.ValidationDelay = nil
		del = append(del, "validation-delay")
	}

	id := plan.PluginID.ValueString()
	if err := r.client.ACME.UpdatePlugin(ctx, id, p, del); err != nil {
		resp.Diagnostics.AddError("Error updating ACME plugin",
			fmt.Sprintf("Could not update ACME plugin %s: %s", id, err.Error()))
		return
	}

	plugin, err := r.client.ACME.GetPlugin(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading ACME plugin",
			fmt.Sprintf("Could not read ACME plugin %s after update: %s", id, err.Error()))
		return
	}

	resp.Diagnostics.Append(pluginSetState(ctx, plugin, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the plugin.
func (r *pluginResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state pluginResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.ACME.DeletePlugin(ctx, state.PluginID.ValueString()); err != nil {
		if api.IsNotFound(err) {
			return
		}

		resp.Diagnostics.AddError("Error deleting ACME plugin",
			fmt.Sprintf("Could not delete ACME plugin %s: %s", state.PluginID.ValueString(), err.Error()))
	}
}

// ImportState imports a plugin by ID.
func (r *pluginResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("plugin_id"), req, resp)
}

// pluginRequestFromModel builds the API request from the plan; disable and
// validation_delay are always set, callers drop them when at their default.
func pluginRequestFromModel(ctx context.Context, m *pluginResourceModel) (pbsacme.PluginRequest, diag.Diagnostics) {
	data := map[string]string{}
	diags := m.Data.ElementsAs(ctx, &data, false)

	disable := m.Disable.ValueBool()
	delay := int(m.ValidationDelay.ValueInt64())

	return pbsacme.PluginRequest{
		ID:              m.PluginID.ValueString(),
		API:             m.API.ValueString(),
		Data:            pbsacme.EncodePluginData(data),
		Disable:         &disable,
		ValidationDelay: &delay,
	}, diags
}

// pluginSetState copies the server values into m, mapping absent values to
// the schema defaults.
func pluginSetState(ctx context.Context, plugin *pbsacme.Plugin, m *pluginResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	data, err := pbsacme.DecodePluginData(plugin.Data)
	if err != nil {
		diags.AddError("Error reading ACME plugin",
			fmt.Sprintf("Could not decode data of ACME plugin %s: %s", plugin.ID, err.Error()))
		return diags
	}

	dataValue, d := types.MapValueFrom(ctx, types.StringType, data)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}

	if plugin.ID != "" {
		m.PluginID = types.StringValue(plugin.ID)
	}
	m.API = types.StringValue(plugin.API)
	m.Data = dataValue
	m.Disable = types.BoolValue(plugin.Disable)
	m.Digest = types.StringValue(plugin.Digest)

	if plugin.ValidationDelay != nil {
		m.ValidationDelay = types.Int64Value(int64(*plugin.ValidationDelay))
	} else {
		m.ValidationDelay = types.Int64Value(pluginDefaultValidationDelay)
	}

	return diags
}
