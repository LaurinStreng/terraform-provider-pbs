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
	_ datasource.DataSource              = &accountsDataSource{}
	_ datasource.DataSourceWithConfigure = &accountsDataSource{}
)

// NewACMEAccountsDataSource returns the pbs_acme_accounts data source.
func NewACMEAccountsDataSource() datasource.DataSource {
	return &accountsDataSource{}
}

type accountsDataSource struct {
	client *pbs.Client
}

type accountsDataSourceModel struct {
	Names []string `tfsdk:"names"`
}

// Metadata returns the data source type name.
func (d *accountsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_acme_accounts"
}

// Schema defines the schema for the data source.
func (d *accountsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description:         "Lists the ACME accounts registered on Proxmox Backup Server.",
		MarkdownDescription: "Lists the ACME accounts registered on Proxmox Backup Server. Use `pbs_acme_account` to read the details of one account.",
		Attributes: map[string]schema.Attribute{
			"names": schema.ListAttribute{
				Description: "Names of the registered ACME accounts.",
				ElementType: types.StringType,
				Computed:    true,
			},
		},
	}
}

// Configure adds the provider configured client to the data source.
func (d *accountsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureClient(req, resp); c != nil {
		d.client = c
	}
}

// Read lists the ACME accounts from PBS.
func (d *accountsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	names, err := d.client.ACME.ListAccounts(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error Reading ACME Accounts", "Could not list ACME accounts: "+err.Error())
		return
	}

	state := accountsDataSourceModel{Names: append([]string{}, names...)}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
