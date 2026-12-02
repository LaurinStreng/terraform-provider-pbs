/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

// Package acme provides Terraform data sources for PBS ACME accounts,
// challenge plugins and known ACME directories.
package acme

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/LaurinStreng/terraform-provider-pbs/fwprovider/config"
	"github.com/LaurinStreng/terraform-provider-pbs/pbs"
	pbsacme "github.com/LaurinStreng/terraform-provider-pbs/pbs/acme"
)

// defaultValidationDelay is the validation delay (seconds) PBS applies when a
// plugin has none configured; PBS omits the key in that case.
const defaultValidationDelay = 30

// configureClient extracts the PBS client from provider data.
func configureClient(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) *pbs.Client {
	if req.ProviderData == nil {
		return nil
	}
	cfg, ok := req.ProviderData.(*config.DataSource)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *config.DataSource, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return nil
	}
	return cfg.Client
}

// stringOrNull maps PBS's omitted (empty) strings to null.
func stringOrNull(s string) types.String {
	if s == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
}

// pluginSummaryModel holds the non-secret attributes of an ACME plugin;
// shared by pbs_acme_plugin and pbs_acme_plugins.
type pluginSummaryModel struct {
	PluginID        types.String `tfsdk:"plugin_id"`
	Type            types.String `tfsdk:"type"`
	API             types.String `tfsdk:"api"`
	Disable         types.Bool   `tfsdk:"disable"`
	ValidationDelay types.Int64  `tfsdk:"validation_delay"`
}

// pluginToSummary converts an API plugin to the data source model. PBS omits
// disable and validation-delay at their defaults (false / 30 s).
func pluginToSummary(p *pbsacme.Plugin) pluginSummaryModel {
	m := pluginSummaryModel{
		PluginID:        types.StringValue(p.ID),
		Type:            stringOrNull(p.Type),
		API:             stringOrNull(p.API),
		Disable:         types.BoolValue(p.Disable),
		ValidationDelay: types.Int64Value(defaultValidationDelay),
	}
	if p.ValidationDelay != nil {
		m.ValidationDelay = types.Int64Value(int64(*p.ValidationDelay))
	}
	return m
}
