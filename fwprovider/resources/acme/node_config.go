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

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/LaurinStreng/terraform-provider-pbs/fwprovider/config"
	"github.com/LaurinStreng/terraform-provider-pbs/pbs"
	pbsacme "github.com/LaurinStreng/terraform-provider-pbs/pbs/acme"
	"github.com/LaurinStreng/terraform-provider-pbs/pbs/api"
)

var (
	_ resource.Resource                     = &nodeConfigResource{}
	_ resource.ResourceWithConfigure        = &nodeConfigResource{}
	_ resource.ResourceWithImportState      = &nodeConfigResource{}
	_ resource.ResourceWithConfigValidators = &nodeConfigResource{}
)

// Patterns taken from the PBS API schema of the node config.
var (
	nodeConfigNodeRegex   = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9\-]*[a-zA-Z0-9])?$`)
	nodeConfigDomainRegex = regexp.MustCompile(`^(?:(?:[a-zA-Z0-9](?:[a-zA-Z0-9\-]*[a-zA-Z0-9])?)\.)*[a-zA-Z0-9](?:[a-zA-Z0-9\-]*[a-zA-Z0-9])?$`)
	nodeConfigAliasRegex  = regexp.MustCompile(`^(?:(?:[a-zA-Z0-9_](?:[a-zA-Z0-9\-]*[a-zA-Z0-9])?)\.)*[a-zA-Z0-9_](?:[a-zA-Z0-9\-]*[a-zA-Z0-9])?$`)
	nodeConfigSafeIDRegex = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._\-]*$`)
)

// nodeConfigDomainAttrTypes are the attribute types of one domains element.
var nodeConfigDomainAttrTypes = map[string]attr.Type{
	"domain": types.StringType,
	"alias":  types.StringType,
	"plugin": types.StringType,
}

// NewACMENodeConfigResource is a helper function to simplify the provider implementation.
func NewACMENodeConfigResource() resource.Resource {
	return &nodeConfigResource{}
}

// nodeConfigResource manages the ACME part of a node's config (singleton per node).
type nodeConfigResource struct {
	client *pbs.Client
}

// nodeConfigResourceModel maps the resource schema data.
type nodeConfigResourceModel struct {
	Node    types.String `tfsdk:"node"`
	Account types.String `tfsdk:"account"`
	Domains types.List   `tfsdk:"domains"`
}

// nodeConfigDomainModel maps one element of domains.
type nodeConfigDomainModel struct {
	Domain types.String `tfsdk:"domain"`
	Alias  types.String `tfsdk:"alias"`
	Plugin types.String `tfsdk:"plugin"`
}

// Metadata returns the resource type name.
func (r *nodeConfigResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_acme_node_config"
}

// Schema defines the schema for the resource.
func (r *nodeConfigResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the ACME account and domains of a PBS node.",
		MarkdownDescription: `Manages the ACME account and domains of a PBS node, used by ` + "`pbs_acme_certificate`" + ` to order a certificate.

This is a singleton per node: declare at most one ` + "`pbs_acme_node_config`" + ` per node. Only the ACME keys
(` + "`acme`" + ` and ` + "`acmedomain0`" + `..` + "`acmedomain4`" + `) of the node config are managed; all other node settings are left untouched.
Destroying the resource clears the ACME account and all domains.`,
		Attributes: map[string]schema.Attribute{
			"node": schema.StringAttribute{
				Description:         "The node to configure. Defaults to `localhost`.",
				MarkdownDescription: "The node to configure. Defaults to `localhost`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("localhost"),
				Validators: []validator.String{
					stringvalidator.RegexMatches(nodeConfigNodeRegex, "must be a valid node name"),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"account": schema.StringAttribute{
				Description:         "Name of the ACME account used to order certificates on this node.",
				MarkdownDescription: "Name of the ACME account (`pbs_acme_account`) used to order certificates on this node.",
				Optional:            true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"domains": schema.ListNestedAttribute{
				Description: "Domains to include in the certificate (at most 5). The list index is the acmedomainN slot.",
				MarkdownDescription: "Domains to include in the certificate (at most 5). The list index is the `acmedomainN` slot; " +
					"removing entries clears the trailing slots.",
				Optional: true,
				Validators: []validator.List{
					listvalidator.SizeBetween(1, pbsacme.MaxDomains),
				},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"domain": schema.StringAttribute{
							Description:         "The domain to certify.",
							MarkdownDescription: "The domain to certify.",
							Required:            true,
							Validators: []validator.String{
								stringvalidator.RegexMatches(nodeConfigDomainRegex, "must be a valid domain name"),
							},
						},
						"alias": schema.StringAttribute{
							Description:         "Domain used for the DNS challenge instead of the default _acme-challenge domain (CNAME delegation).",
							MarkdownDescription: "Domain used for the DNS challenge instead of the default `_acme-challenge` domain (CNAME delegation).",
							Optional:            true,
							Validators: []validator.String{
								stringvalidator.RegexMatches(nodeConfigAliasRegex, "must be a valid domain name"),
							},
						},
						"plugin": schema.StringAttribute{
							Description:         "ID of the ACME DNS challenge plugin. Unset means standalone HTTP validation.",
							MarkdownDescription: "ID of the ACME DNS challenge plugin (`pbs_acme_plugin`). Unset means standalone HTTP validation.",
							Optional:            true,
							Validators: []validator.String{
								stringvalidator.RegexMatches(nodeConfigSafeIDRegex, "must be a valid plugin ID"),
							},
						},
					},
				},
			},
		},
	}
}

// ConfigValidators requires at least an account or a domain: an empty ACME
// config is indistinguishable from a deleted one.
func (r *nodeConfigResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.AtLeastOneOf(
			path.MatchRoot("account"),
			path.MatchRoot("domains"),
		),
	}
}

// Configure adds the provider configured client to the resource.
func (r *nodeConfigResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// Create writes the ACME node config and sets the initial Terraform state.
func (r *nodeConfigResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan nodeConfigResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.write(ctx, &plan, "creating", &resp.State, &resp.Diagnostics)
}

// Read refreshes the Terraform state with the latest data.
func (r *nodeConfigResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state nodeConfigResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	node := state.Node.ValueString()
	if node == "" {
		node = "localhost"
	}

	cfg, err := r.client.ACME.GetNodeACMEConfig(ctx, node)
	if err != nil {
		if api.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}

		resp.Diagnostics.AddError(
			"Error reading ACME node config",
			fmt.Sprintf("Could not read ACME config of node %s: %s", node, err.Error()),
		)
		return
	}

	// No account and no domains: the config was removed out of band.
	if nodeConfigIsEmpty(cfg) {
		resp.State.RemoveResource(ctx)
		return
	}

	newState, diags := nodeConfigToState(node, cfg)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

// Update rewrites the ACME node config and sets the updated Terraform state.
func (r *nodeConfigResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan nodeConfigResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.write(ctx, &plan, "updating", &resp.State, &resp.Diagnostics)
}

// Delete clears the ACME account and all domain slots of the node.
func (r *nodeConfigResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state nodeConfigResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	node := state.Node.ValueString()

	// An empty config sends acme and every acmedomainN in the delete list.
	if err := r.client.ACME.SetNodeACMEConfig(ctx, node, pbsacme.NodeACMEConfig{}); err != nil {
		if api.IsNotFound(err) {
			return
		}

		resp.Diagnostics.AddError(
			"Error deleting ACME node config",
			fmt.Sprintf("Could not clear ACME config of node %s: %s", node, err.Error()),
		)
	}
}

// ImportState imports the resource by node name.
func (r *nodeConfigResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("node"), req, resp)
}

// write sends the planned config (every slot, unset ones via the delete
// list), reads it back and stores it in state.
func (r *nodeConfigResource) write(ctx context.Context, plan *nodeConfigResourceModel, verb string, state *tfsdk.State, diags *diag.Diagnostics) {
	node := plan.Node.ValueString()

	cfg, d := nodeConfigFromPlan(ctx, plan)
	diags.Append(d...)
	if diags.HasError() {
		return
	}

	if err := r.client.ACME.SetNodeACMEConfig(ctx, node, cfg); err != nil {
		diags.AddError(
			"Error "+verb+" ACME node config",
			fmt.Sprintf("Could not write ACME config of node %s: %s", node, err.Error()),
		)
		return
	}

	current, err := r.client.ACME.GetNodeACMEConfig(ctx, node)
	if err != nil {
		diags.AddError(
			"Error reading ACME node config",
			fmt.Sprintf("Could not read ACME config of node %s after %s it: %s", node, verb, err.Error()),
		)
		return
	}

	newState, d := nodeConfigToState(node, current)
	diags.Append(d...)
	if diags.HasError() {
		return
	}

	diags.Append(state.Set(ctx, &newState)...)
}

// nodeConfigFromPlan converts the plan into the API representation; list
// index i becomes slot acmedomain<i>.
func nodeConfigFromPlan(ctx context.Context, plan *nodeConfigResourceModel) (pbsacme.NodeACMEConfig, diag.Diagnostics) {
	var cfg pbsacme.NodeACMEConfig
	var diags diag.Diagnostics

	if !plan.Account.IsNull() && !plan.Account.IsUnknown() {
		cfg.Account = plan.Account.ValueString()
	}

	if plan.Domains.IsNull() || plan.Domains.IsUnknown() {
		return cfg, diags
	}

	var domains []nodeConfigDomainModel
	diags.Append(plan.Domains.ElementsAs(ctx, &domains, false)...)
	if diags.HasError() {
		return cfg, diags
	}

	if len(domains) > pbsacme.MaxDomains {
		diags.AddError(
			"Too many ACME domains",
			fmt.Sprintf("PBS supports at most %d ACME domains per node, got %d.", pbsacme.MaxDomains, len(domains)),
		)
		return cfg, diags
	}

	for i, d := range domains {
		cfg.Domains[i] = &pbsacme.DomainConfig{
			Domain: d.Domain.ValueString(),
			Alias:  d.Alias.ValueString(),
			Plugin: d.Plugin.ValueString(),
		}
	}

	return cfg, diags
}

// nodeConfigToState maps the API config to state. Unset slots are skipped,
// so a gap in the slots (only possible when edited outside Terraform)
// compacts the list; the next apply rewrites the slots in list order.
func nodeConfigToState(node string, cfg *pbsacme.NodeACMEConfig) (nodeConfigResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	state := nodeConfigResourceModel{
		Node:    types.StringValue(node),
		Account: nodeConfigOptionalString(cfg.Account),
	}

	elemType := types.ObjectType{AttrTypes: nodeConfigDomainAttrTypes}

	var elems []attr.Value
	for _, dom := range cfg.Domains {
		if dom == nil || dom.Domain == "" {
			continue
		}

		obj, d := types.ObjectValue(nodeConfigDomainAttrTypes, map[string]attr.Value{
			"domain": types.StringValue(dom.Domain),
			"alias":  nodeConfigOptionalString(dom.Alias),
			"plugin": nodeConfigOptionalString(dom.Plugin),
		})
		diags.Append(d...)
		elems = append(elems, obj)
	}

	if len(elems) == 0 {
		state.Domains = types.ListNull(elemType)
		return state, diags
	}

	list, d := types.ListValue(elemType, elems)
	diags.Append(d...)
	state.Domains = list

	return state, diags
}

// nodeConfigIsEmpty reports whether the node has neither an ACME account nor
// any domain configured.
func nodeConfigIsEmpty(cfg *pbsacme.NodeACMEConfig) bool {
	if cfg.Account != "" {
		return false
	}

	for _, d := range cfg.Domains {
		if d != nil && d.Domain != "" {
			return false
		}
	}

	return true
}

// nodeConfigOptionalString maps PBS's omitted (empty) values to null.
func nodeConfigOptionalString(s string) types.String {
	if s == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
}
