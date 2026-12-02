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
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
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
	_ resource.Resource                = &accountResource{}
	_ resource.ResourceWithConfigure   = &accountResource{}
	_ resource.ResourceWithImportState = &accountResource{}
)

// accountDefaultDirectory is the directory PBS uses when none is given
// (Let's Encrypt v2 production).
const accountDefaultDirectory = "https://acme-v02.api.letsencrypt.org/directory"

var (
	accountNameRegex    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._\-]*$`)
	// PBS splits the contact string on ' ', ';', ',' and NUL, so none of
	// them may appear inside one address.
	accountContactRegex = regexp.MustCompile(`^[^\s,;@\x00]+@[^\s,;@\x00]+$`)
)

// NewACMEAccountResource returns the pbs_acme_account resource.
func NewACMEAccountResource() resource.Resource {
	return &accountResource{}
}

type accountResource struct {
	client *pbs.Client
}

type accountResourceModel struct {
	Name       types.String `tfsdk:"name"`
	Contact    types.List   `tfsdk:"contact"`
	Directory  types.String `tfsdk:"directory"`
	TOSURL     types.String `tfsdk:"tos_url"`
	EABKid     types.String `tfsdk:"eab_kid"`
	EABHMACKey types.String `tfsdk:"eab_hmac_key"`
	Location   types.String `tfsdk:"location"`
	Status     types.String `tfsdk:"status"`
}

// Metadata returns the resource type name.
func (r *accountResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_acme_account"
}

// Schema defines the schema for the resource.
func (r *accountResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an ACME account registered with an ACME CA (e.g. Let's Encrypt).",
		MarkdownDescription: `Manages an ACME account registered with an ACME CA (e.g. Let's Encrypt).

Creating the resource registers a new account at the CA; destroying it deactivates the account at the CA
and removes it from PBS (the local data is removed even if the CA refuses the deactivation).
Only ` + "`contact`" + ` can be changed in place; every other argument re-registers the account.`,
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				Description: "Name of the ACME account in PBS.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(accountNameRegex,
						"must start with alphanumeric or underscore, and contain only alphanumeric, underscore, dot, or hyphen"),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"contact": schema.ListAttribute{
				Description: "Contact email addresses of the account.",
				ElementType: types.StringType,
				Required:    true,
				Validators: []validator.List{
					listvalidator.SizeAtLeast(1),
					listvalidator.ValueStringsAre(stringvalidator.RegexMatches(accountContactRegex, "must be an email address")),
				},
			},
			"directory": schema.StringAttribute{
				Description:         "URL of the ACME directory. Defaults to Let's Encrypt v2 production (" + accountDefaultDirectory + ").",
				MarkdownDescription: "URL of the ACME directory. Defaults to Let's Encrypt v2 production (`" + accountDefaultDirectory + "`).",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(accountDefaultDirectory),
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"tos_url": schema.StringAttribute{
				Description: "URL of the CA's terms of service. Setting it means agreeing to them; most CAs require it.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"eab_kid": schema.StringAttribute{
				Description: "Key identifier for External Account Binding. Write-only: PBS does not return it, so it is not imported.",
				Optional:    true,
				Sensitive:   true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.AlsoRequires(path.MatchRoot("eab_hmac_key")),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"eab_hmac_key": schema.StringAttribute{
				Description: "HMAC key for External Account Binding. Write-only: PBS does not return it, so it is not imported.",
				Optional:    true,
				Sensitive:   true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.AlsoRequires(path.MatchRoot("eab_kid")),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"location": schema.StringAttribute{
				Description:   "URL of the account at the CA.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{
				Description:   "Account status reported by the CA (valid, deactivated, revoked).",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

// Configure adds the provider configured client to the resource.
func (r *accountResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// Create registers the account and sets the initial Terraform state.
func (r *accountResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan accountResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	contact, diags := accountContactString(ctx, plan.Contact)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	err := r.client.ACME.CreateAccount(ctx, pbsacme.CreateAccountRequest{
		Name:       name,
		Contact:    contact,
		Directory:  plan.Directory.ValueString(),
		TOSURL:     plan.TOSURL.ValueString(),
		EABKid:     plan.EABKid.ValueString(),
		EABHMACKey: plan.EABHMACKey.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating ACME account",
			fmt.Sprintf("Could not register ACME account %s: %s", name, err.Error()))
		return
	}

	account, err := r.client.ACME.GetAccount(ctx, name)
	if err != nil {
		resp.Diagnostics.AddError("Error reading ACME account",
			fmt.Sprintf("Could not read ACME account %s after creation: %s", name, err.Error()))
		return
	}

	resp.Diagnostics.Append(r.setState(ctx, account, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *accountResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state accountResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	account, err := r.client.ACME.GetAccount(ctx, state.Name.ValueString())
	if err != nil {
		if api.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}

		resp.Diagnostics.AddError("Error reading ACME account",
			fmt.Sprintf("Could not read ACME account %s: %s", state.Name.ValueString(), err.Error()))
		return
	}

	resp.Diagnostics.Append(r.setState(ctx, account, &state)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update changes the contact addresses, the only mutable property.
func (r *accountResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan accountResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	contact, diags := accountContactString(ctx, plan.Contact)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	if err := r.client.ACME.UpdateAccountContact(ctx, name, contact); err != nil {
		resp.Diagnostics.AddError("Error updating ACME account",
			fmt.Sprintf("Could not update ACME account %s: %s", name, err.Error()))
		return
	}

	account, err := r.client.ACME.GetAccount(ctx, name)
	if err != nil {
		resp.Diagnostics.AddError("Error reading ACME account",
			fmt.Sprintf("Could not read ACME account %s after update: %s", name, err.Error()))
		return
	}

	resp.Diagnostics.Append(r.setState(ctx, account, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deactivates the account at the CA and removes it from PBS.
func (r *accountResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state accountResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// force: remove the local account data even if the CA refuses to
	// deactivate the account, otherwise destroy could never succeed.
	if err := r.client.ACME.DeleteAccount(ctx, state.Name.ValueString(), true); err != nil {
		if api.IsNotFound(err) {
			return
		}

		resp.Diagnostics.AddError("Error deleting ACME account",
			fmt.Sprintf("Could not delete ACME account %s: %s", state.Name.ValueString(), err.Error()))
	}
}

// ImportState imports an account by name.
func (r *accountResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("name"), req, resp)
}

// setState copies the server values into m. The EAB credentials are
// write-only and stay as they are in m.
func (r *accountResource) setState(ctx context.Context, account *pbsacme.Account, m *accountResourceModel) diag.Diagnostics {
	contact, diags := types.ListValueFrom(ctx, types.StringType, account.Contact)
	if diags.HasError() {
		return diags
	}

	m.Name = types.StringValue(account.Name)
	m.Contact = contact
	m.Location = types.StringValue(account.Location)
	m.Status = types.StringValue(account.Status)

	if account.Directory != "" {
		m.Directory = types.StringValue(account.Directory)
	} else {
		m.Directory = types.StringValue(accountDefaultDirectory)
	}

	// PBS stores the agreed ToS URL as "tos"; absent means none was agreed.
	if account.TOS != "" {
		m.TOSURL = types.StringValue(account.TOS)
	} else {
		m.TOSURL = types.StringNull()
	}

	return diags
}

// accountContactString joins the contact list the way PBS expects it.
func accountContactString(ctx context.Context, list types.List) (string, diag.Diagnostics) {
	var contact []string
	diags := list.ElementsAs(ctx, &contact, false)

	return strings.Join(contact, ","), diags
}
