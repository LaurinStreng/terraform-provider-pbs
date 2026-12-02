/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package acme

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/LaurinStreng/terraform-provider-pbs/pbs"
	pbsacme "github.com/LaurinStreng/terraform-provider-pbs/pbs/acme"
)

var (
	_ datasource.DataSource              = &pluginDataSource{}
	_ datasource.DataSourceWithConfigure = &pluginDataSource{}
)

// NewACMEPluginDataSource returns the pbs_acme_plugin data source.
func NewACMEPluginDataSource() datasource.DataSource {
	return &pluginDataSource{}
}

type pluginDataSource struct {
	client *pbs.Client
}

type pluginDataSourceModel struct {
	PluginID        types.String      `tfsdk:"plugin_id"`
	Type            types.String      `tfsdk:"type"`
	API             types.String      `tfsdk:"api"`
	Disable         types.Bool        `tfsdk:"disable"`
	ValidationDelay types.Int64       `tfsdk:"validation_delay"`
	Data            map[string]string `tfsdk:"data"`
}

// Metadata returns the data source type name.
func (d *pluginDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_acme_plugin"
}

// Schema defines the schema for the data source.
func (d *pluginDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := pluginSummaryAttributes(true)
	attrs["data"] = schema.MapAttribute{
		Description: "Plugin data (DNS API credentials and options) as KEY = VALUE pairs. Sensitive.",
		MarkdownDescription: "Plugin data (DNS API credentials and options, e.g. `CF_Token`) as `KEY = VALUE` pairs. " +
			"Marked sensitive because it usually contains API credentials; it is stored in the state.",
		ElementType: types.StringType,
		Computed:    true,
		Sensitive:   true,
	}

	resp.Schema = schema.Schema{
		Description:         "Reads an ACME challenge plugin configured on Proxmox Backup Server.",
		MarkdownDescription: "Reads an ACME challenge plugin configured on Proxmox Backup Server. Fails if the plugin does not exist.",
		Attributes:          attrs,
	}
}

// Configure adds the provider configured client to the data source.
func (d *pluginDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureClient(req, resp); c != nil {
		d.client = c
	}
}

// Read reads the ACME plugin from PBS.
func (d *pluginDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg pluginDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := cfg.PluginID.ValueString()
	plugin, err := d.client.ACME.GetPlugin(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading ACME Plugin",
			"Could not read ACME plugin "+id+": "+err.Error(),
		)
		return
	}

	data, err := pbsacme.DecodePluginData(plugin.Data)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading ACME Plugin",
			"Could not decode data of ACME plugin "+id+": "+err.Error(),
		)
		return
	}

	summary := pluginToSummary(plugin)
	state := pluginDataSourceModel{
		PluginID:        summary.PluginID,
		Type:            summary.Type,
		API:             summary.API,
		Disable:         summary.Disable,
		ValidationDelay: summary.ValidationDelay,
		Data:            data,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
