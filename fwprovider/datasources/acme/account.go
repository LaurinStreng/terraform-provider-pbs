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
	_ datasource.DataSource              = &accountDataSource{}
	_ datasource.DataSourceWithConfigure = &accountDataSource{}
)

// NewACMEAccountDataSource returns the pbs_acme_account data source.
func NewACMEAccountDataSource() datasource.DataSource {
	return &accountDataSource{}
}

type accountDataSource struct {
	client *pbs.Client
}

type accountDataSourceModel struct {
	Name      types.String `tfsdk:"name"`
	Directory types.String `tfsdk:"directory"`
	Location  types.String `tfsdk:"location"`
	TOSURL    types.String `tfsdk:"tos_url"`
	Status    types.String `tfsdk:"status"`
	Contact   []string     `tfsdk:"contact"`
}

// Metadata returns the data source type name.
func (d *accountDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_acme_account"
}

// Schema defines the schema for the data source.
func (d *accountDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description:         "Reads an ACME account registered on Proxmox Backup Server.",
		MarkdownDescription: "Reads an ACME account registered on Proxmox Backup Server. Fails if the account does not exist.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				Description: "Name of the ACME account in PBS.",
				Required:    true,
			},
			"directory": schema.StringAttribute{
				Description: "URL of the ACME directory the account is registered with.",
				Computed:    true,
			},
			"location": schema.StringAttribute{
				Description: "Account URL at the ACME server.",
				Computed:    true,
			},
			"tos_url": schema.StringAttribute{
				Description: "URL of the terms of service the account agreed to, if any.",
				Computed:    true,
			},
			"status": schema.StringAttribute{
				Description:         "Account status reported by the ACME server (e.g. valid, deactivated).",
				MarkdownDescription: "Account status reported by the ACME server (e.g. `valid`, `deactivated`).",
				Computed:            true,
			},
			"contact": schema.ListAttribute{
				Description:         "Contact e-mail addresses of the account, without the mailto: prefix.",
				MarkdownDescription: "Contact e-mail addresses of the account, without the `mailto:` prefix.",
				ElementType:         types.StringType,
				Computed:            true,
			},
		},
	}
}

// Configure adds the provider configured client to the data source.
func (d *accountDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureClient(req, resp); c != nil {
		d.client = c
	}
}

// Read reads the ACME account from PBS.
func (d *accountDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg accountDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := cfg.Name.ValueString()
	account, err := d.client.ACME.GetAccount(ctx, name)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading ACME Account",
			"Could not read ACME account "+name+": "+err.Error(),
		)
		return
	}

	state := accountDataSourceModel{
		Name:      types.StringValue(name),
		Directory: stringOrNull(account.Directory),
		Location:  stringOrNull(account.Location),
		TOSURL:    stringOrNull(account.TOS),
		Status:    stringOrNull(account.Status),
		Contact:   append([]string{}, account.Contact...),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
