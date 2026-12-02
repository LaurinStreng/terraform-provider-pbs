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
)

var (
	_ datasource.DataSource              = &directoriesDataSource{}
	_ datasource.DataSourceWithConfigure = &directoriesDataSource{}
)

// NewACMEDirectoriesDataSource returns the pbs_acme_directories data source.
func NewACMEDirectoriesDataSource() datasource.DataSource {
	return &directoriesDataSource{}
}

type directoriesDataSource struct {
	client *pbs.Client
}

type directoriesDataSourceModel struct {
	Directories []directoryModel `tfsdk:"directories"`
}

type directoryModel struct {
	Name types.String `tfsdk:"name"`
	URL  types.String `tfsdk:"url"`
}

// Metadata returns the data source type name.
func (d *directoriesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_acme_directories"
}

// Schema defines the schema for the data source.
func (d *directoriesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description:         "Lists the ACME directories known to Proxmox Backup Server (e.g. Let's Encrypt production and staging).",
		MarkdownDescription: "Lists the ACME directories known to Proxmox Backup Server (e.g. Let's Encrypt production and staging). Use a directory's `url` as `directory` of `pbs_acme_account`.",
		Attributes: map[string]schema.Attribute{
			"directories": schema.ListNestedAttribute{
				Description: "Known ACME directories.",
				Computed:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Description: "Display name of the directory.",
							Computed:    true,
						},
						"url": schema.StringAttribute{
							Description: "ACME directory URL.",
							Computed:    true,
						},
					},
				},
			},
		},
	}
}

// Configure adds the provider configured client to the data source.
func (d *directoriesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureClient(req, resp); c != nil {
		d.client = c
	}
}

// Read lists the known ACME directories from PBS.
func (d *directoriesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	dirs, err := d.client.ACME.ListDirectories(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error Reading ACME Directories", "Could not list ACME directories: "+err.Error())
		return
	}

	state := directoriesDataSourceModel{Directories: make([]directoryModel, 0, len(dirs))}
	for _, dir := range dirs {
		state.Directories = append(state.Directories, directoryModel{
			Name: types.StringValue(dir.Name),
			URL:  types.StringValue(dir.URL),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
