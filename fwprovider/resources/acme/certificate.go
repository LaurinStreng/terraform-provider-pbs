/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package acme

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/LaurinStreng/terraform-provider-pbs/fwprovider/config"
	"github.com/LaurinStreng/terraform-provider-pbs/pbs"
	pbsacme "github.com/LaurinStreng/terraform-provider-pbs/pbs/acme"
	"github.com/LaurinStreng/terraform-provider-pbs/pbs/api"
)

var (
	_ resource.Resource                = &certificateResource{}
	_ resource.ResourceWithConfigure   = &certificateResource{}
	_ resource.ResourceWithImportState = &certificateResource{}
)

// NewACMECertificateResource is a helper function to simplify the provider implementation.
func NewACMECertificateResource() resource.Resource {
	return &certificateResource{}
}

// certificateResource orders the ACME certificate of a node.
type certificateResource struct {
	client *pbs.Client
}

// certificateResourceModel maps the resource schema data.
type certificateResourceModel struct {
	Node           types.String `tfsdk:"node"`
	Force          types.Bool   `tfsdk:"force"`
	Triggers       types.Map    `tfsdk:"triggers"`
	Fingerprint    types.String `tfsdk:"fingerprint"`
	Issuer         types.String `tfsdk:"issuer"`
	Subject        types.String `tfsdk:"subject"`
	SAN            types.List   `tfsdk:"san"`
	NotBefore      types.String `tfsdk:"not_before"`
	NotAfter       types.String `tfsdk:"not_after"`
	CertificatePEM types.String `tfsdk:"certificate_pem"`
}

// Metadata returns the resource type name.
func (r *certificateResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_acme_certificate"
}

// Schema defines the schema for the resource.
func (r *certificateResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	computedString := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{
			Description:         desc,
			MarkdownDescription: desc,
			Computed:            true,
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		}
	}

	resp.Schema = schema.Schema{
		Description: "Orders an ACME certificate for a PBS node's proxy.",
		MarkdownDescription: `Orders an ACME certificate for the PBS proxy of a node, using the account and domains of
` + "`pbs_acme_node_config`" + `.

Creating the resource orders a certificate; destroying it reverts the node to a self-signed certificate.
PBS renews the certificate on its own, so a renewed certificate is reflected in the computed attributes
without a new order. Use ` + "`triggers`" + ` to order a new certificate when the domains or the account change
(for example ` + "`triggers = { domains = join(\",\", pbs_acme_node_config.this.domains[*].domain) }`" + `).
If the node serves a self-signed certificate again (e.g. the certificate was deleted outside Terraform),
the resource is removed from state and ordered again on the next apply.

**Note:** ordering changes the TLS certificate (and fingerprint) of the PBS API itself.`,
		Attributes: map[string]schema.Attribute{
			"node": schema.StringAttribute{
				Description:         "The node to order the certificate for. Defaults to `localhost`.",
				MarkdownDescription: "The node to order the certificate for. Defaults to `localhost`.",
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
			"force": schema.BoolAttribute{
				Description: "Overwrite an existing custom certificate when ordering. Only used when the certificate is ordered; changing it alone does not order a new certificate.",
				MarkdownDescription: "Overwrite an existing custom certificate when ordering (`force` of the PBS order API). " +
					"Only used when the certificate is ordered; changing it alone does not order a new certificate.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
			},
			"triggers": schema.MapAttribute{
				Description:         "Arbitrary values that, when changed, order a new certificate (replace the resource).",
				MarkdownDescription: "Arbitrary values that, when changed, order a new certificate (replace the resource), like `triggers` of `null_resource`.",
				ElementType:         types.StringType,
				Optional:            true,
				PlanModifiers: []planmodifier.Map{
					mapplanmodifier.RequiresReplace(),
				},
			},
			"fingerprint":     computedString("SHA-256 fingerprint of the certificate."),
			"issuer":          computedString("Issuer of the certificate."),
			"subject":         computedString("Subject of the certificate (may be empty for ACME certificates that only carry SANs)."),
			"not_before":      computedString("Start of the validity period (RFC3339)."),
			"not_after":       computedString("End of the validity period (RFC3339)."),
			"certificate_pem": computedString("The certificate in PEM format."),
			"san": schema.ListAttribute{
				Description:         "Subject alternative names of the certificate.",
				MarkdownDescription: "Subject alternative names of the certificate.",
				ElementType:         types.StringType,
				Computed:            true,
				PlanModifiers: []planmodifier.List{
					listplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

// Configure adds the provider configured client to the resource.
func (r *certificateResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// Create orders the certificate and stores the resulting proxy certificate.
func (r *certificateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan certificateResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	node := plan.Node.ValueString()

	if err := r.client.ACME.OrderCertificate(ctx, node, plan.Force.ValueBool()); err != nil {
		resp.Diagnostics.AddError(
			"Error ordering ACME certificate",
			fmt.Sprintf("Could not order ACME certificate for node %s: %s", node, err.Error()),
		)
		return
	}

	info, err := r.proxyCertificate(ctx, node)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading ACME certificate",
			fmt.Sprintf("Could not read certificate of node %s after ordering: %s", node, err.Error()),
		)
		return
	}

	if info == nil || certificateIsSelfSigned(info) {
		resp.Diagnostics.AddError(
			"Error ordering ACME certificate",
			fmt.Sprintf("The ACME order for node %s succeeded, but the node still serves a self-signed certificate.", node),
		)
		return
	}

	resp.Diagnostics.Append(certificateSetComputed(ctx, &plan, info)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read refreshes the certificate details; a missing or self-signed proxy
// certificate means the ACME certificate is gone.
func (r *certificateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state certificateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	node := state.Node.ValueString()
	if node == "" {
		node = "localhost"
		state.Node = types.StringValue(node)
	}

	info, err := r.proxyCertificate(ctx, node)
	if err != nil {
		if api.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}

		resp.Diagnostics.AddError(
			"Error reading ACME certificate",
			fmt.Sprintf("Could not read certificate of node %s: %s", node, err.Error()),
		)
		return
	}

	if info == nil || certificateIsSelfSigned(info) {
		resp.State.RemoveResource(ctx)
		return
	}

	// force is not stored by PBS; keep the configured value (default on import).
	if state.Force.IsNull() || state.Force.IsUnknown() {
		state.Force = types.BoolValue(false)
	}

	resp.Diagnostics.Append(certificateSetComputed(ctx, &state, info)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update only stores force: every other argument requires replacement (a
// new order), and the computed certificate details are kept from state.
// Renewals done by PBS itself are picked up by Read.
func (r *certificateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state certificateResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	state.Force = plan.Force
	state.Triggers = plan.Triggers

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Delete reverts the node to a self-signed certificate.
func (r *certificateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state certificateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	node := state.Node.ValueString()

	if err := r.client.ACME.DeleteCustomCertificate(ctx, node); err != nil {
		if api.IsNotFound(err) {
			return
		}

		resp.Diagnostics.AddError(
			"Error deleting ACME certificate",
			fmt.Sprintf("Could not revert node %s to a self-signed certificate: %s", node, err.Error()),
		)
	}
}

// ImportState imports the resource by node name.
func (r *certificateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("node"), req, resp)
}

// proxyCertificate returns the certificate the node's proxy serves, or nil
// if the node reports none.
func (r *certificateResource) proxyCertificate(ctx context.Context, node string) (*pbsacme.CertificateInfo, error) {
	infos, err := r.client.ACME.GetCertificateInfo(ctx, node)
	if err != nil {
		return nil, err
	}

	return certificateFindProxy(infos), nil
}

// certificateFindProxy picks the proxy certificate from the node's
// certificate list.
func certificateFindProxy(infos []pbsacme.CertificateInfo) *pbsacme.CertificateInfo {
	for i := range infos {
		if infos[i].Filename == pbsacme.ProxyCertificateFilename {
			return &infos[i]
		}
	}
	return nil
}

// certificateIsSelfSigned reports whether a certificate is not (or no
// longer) an ACME certificate. PBS's self-signed certificate has identical
// issuer and subject names. ACME certificates are issued by a CA, so their
// issuer differs from the subject; the subject itself may be empty (Pebble
// only sets SANs), which must not be mistaken for self-signed. A certificate
// without issuer is treated as not ours either.
func certificateIsSelfSigned(info *pbsacme.CertificateInfo) bool {
	issuer := strings.TrimSpace(info.Issuer)
	if issuer == "" {
		return true
	}

	return issuer == strings.TrimSpace(info.Subject)
}

// certificateSetComputed copies the certificate details into the model.
func certificateSetComputed(ctx context.Context, m *certificateResourceModel, info *pbsacme.CertificateInfo) diag.Diagnostics {
	m.Fingerprint = types.StringValue(info.Fingerprint)
	m.Issuer = types.StringValue(info.Issuer)
	m.Subject = types.StringValue(info.Subject)
	m.NotBefore = types.StringValue(certificateFormatTime(info.NotBefore))
	m.NotAfter = types.StringValue(certificateFormatTime(info.NotAfter))
	m.CertificatePEM = types.StringValue(info.PEM)

	san := info.SAN
	if san == nil {
		san = []string{}
	}

	list, diags := types.ListValueFrom(ctx, types.StringType, san)
	m.SAN = list

	return diags
}

// certificateFormatTime formats a UNIX timestamp as RFC3339 (UTC); 0 (not
// reported) becomes "".
func certificateFormatTime(epoch int64) string {
	if epoch == 0 {
		return ""
	}
	return time.Unix(epoch, 0).UTC().Format(time.RFC3339)
}
