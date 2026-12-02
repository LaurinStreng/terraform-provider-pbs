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

	"github.com/LaurinStreng/terraform-provider-pbs/pbs"
)

var (
	_ datasource.DataSource              = &pluginsDataSource{}
	_ datasource.DataSourceWithConfigure = &pluginsDataSource{}
)

// NewACMEPluginsDataSource returns the pbs_acme_plugins data source.
func NewACMEPluginsDataSource() datasource.DataSource {
	return &pluginsDataSource{}
}

type pluginsDataSource struct {
	client *pbs.Client
}

type pluginsDataSourceModel struct {
	Plugins []pluginSummaryModel `tfsdk:"plugins"`
}

// Metadata returns the data source type name.
func (d *pluginsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_acme_plugins"
}

// Schema defines the schema for the data source. The plugin data (DNS API
// credentials) is deliberately not exposed here, so that listing plugins does
// not copy every plugin's secrets into the state; use pbs_acme_plugin for that.
func (d *pluginsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the ACME challenge plugins configured on Proxmox Backup Server. " +
			"The plugin data (DNS API credentials) is not included; use pbs_acme_plugin to read it.",
		MarkdownDescription: "Lists the ACME challenge plugins configured on Proxmox Backup Server. " +
			"The plugin `data` (DNS API credentials) is not included, so listing plugins does not copy " +
			"secrets into the state; use `pbs_acme_plugin` to read it for a single plugin.",
		Attributes: map[string]schema.Attribute{
			"plugins": schema.ListNestedAttribute{
				Description: "Configured ACME plugins.",
				Computed:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: pluginSummaryAttributes(false),
				},
			},
		},
	}
}

// Configure adds the provider configured client to the data source.
func (d *pluginsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureClient(req, resp); c != nil {
		d.client = c
	}
}

// Read lists the ACME plugins from PBS.
func (d *pluginsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	plugins, err := d.client.ACME.ListPlugins(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error Reading ACME Plugins", "Could not list ACME plugins: "+err.Error())
		return
	}

	state := pluginsDataSourceModel{Plugins: make([]pluginSummaryModel, 0, len(plugins))}
	for i := range plugins {
		state.Plugins = append(state.Plugins, pluginToSummary(&plugins[i]))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// pluginSummaryAttributes returns the schema of the non-secret plugin
// attributes; plugin_id is Required when idRequired is set (single lookup).
func pluginSummaryAttributes(idRequired bool) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"plugin_id": schema.StringAttribute{
			Description: "ID of the ACME plugin.",
			Required:    idRequired,
			Computed:    !idRequired,
		},
		"type": schema.StringAttribute{
			Description:         "Plugin type: dns, or standalone for the built-in HTTP-01 plugin.",
			MarkdownDescription: "Plugin type: `dns`, or `standalone` for the built-in HTTP-01 plugin.",
			Computed:            true,
		},
		"api": schema.StringAttribute{
			Description:         "DNS API (acme.sh dnsapi name, e.g. cf for Cloudflare). Null for the standalone plugin.",
			MarkdownDescription: "DNS API (acme.sh dnsapi name, e.g. `cf` for Cloudflare). Null for the standalone plugin.",
			Computed:            true,
		},
		"disable": schema.BoolAttribute{
			Description: "Whether the plugin is disabled.",
			Computed:    true,
		},
		"validation_delay": schema.Int64Attribute{
			Description:         "Seconds to wait before requesting validation (PBS default 30).",
			MarkdownDescription: "Seconds to wait before requesting validation (PBS default `30`).",
			Computed:            true,
		},
	}
}
