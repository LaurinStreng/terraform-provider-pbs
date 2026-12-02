/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package acme_test

import (
	"fmt"
	"maps"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/LaurinStreng/terraform-provider-pbs/fwprovider/test"
	pbsacme "github.com/LaurinStreng/terraform-provider-pbs/pbs/acme"
)

const pluginResourceName = "pbs_acme_plugin.test"

var pluginDigestRegexp = regexp.MustCompile(`^[0-9a-f]{64}$`)

func pluginCheckDestroy(te *test.Environment) func(*terraform.State) error {
	return test.CheckDestroy("pbs_acme_plugin", "plugin_id", func(id string) error {
		_, err := te.Client().ACME.GetPlugin(te.Context(), id)
		return err
	})
}

type pluginWant struct {
	api             string
	data            map[string]string
	disable         bool
	validationDelay *int // nil = not set on the server (PBS default)
}

// pluginCheckOnServer verifies the plugin directly via the PBS API.
func pluginCheckOnServer(te *test.Environment, id string, want pluginWant) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		p, err := te.Client().ACME.GetPlugin(te.Context(), id)
		if err != nil {
			return fmt.Errorf("reading ACME plugin %q from API: %w", id, err)
		}

		if p.Type != "dns" {
			return fmt.Errorf("API type = %q, want %q", p.Type, "dns")
		}

		if p.API != want.api {
			return fmt.Errorf("API api = %q, want %q", p.API, want.api)
		}

		data, err := pbsacme.DecodePluginData(p.Data)
		if err != nil {
			return fmt.Errorf("decoding API data %q: %w", p.Data, err)
		}

		if !maps.Equal(data, want.data) {
			return fmt.Errorf("API data = %v, want %v", data, want.data)
		}

		if p.Disable != want.disable {
			return fmt.Errorf("API disable = %t, want %t", p.Disable, want.disable)
		}

		switch {
		case want.validationDelay == nil && p.ValidationDelay != nil:
			return fmt.Errorf("API validation-delay = %d, want unset", *p.ValidationDelay)
		case want.validationDelay != nil && p.ValidationDelay == nil:
			return fmt.Errorf("API validation-delay unset, want %d", *want.validationDelay)
		case want.validationDelay != nil && *p.ValidationDelay != *want.validationDelay:
			return fmt.Errorf("API validation-delay = %d, want %d", *p.ValidationDelay, *want.validationDelay)
		}

		return nil
	}
}

//testacc:tier=light
//testacc:resource=acme
func TestAccResourceACMEPlugin(t *testing.T) {
	te := test.InitEnvironment(t)

	id := te.RandomName("acmeplugin")
	newID := te.RandomName("acmeplugin")
	te.AddTemplateVars(map[string]any{"ID": id, "NewID": newID})

	delay := 120

	// DNS plugins are only invoked when a certificate is ordered, so dummy
	// credentials are fine here.
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.ProviderFactories,
		CheckDestroy:             pluginCheckDestroy(te),
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
resource "pbs_acme_plugin" "test" {
  plugin_id = "{{.ID}}"
  api       = "cf"
  data = {
    CF_Token      = "dummy-token"
    CF_Account_ID = "dummy-account"
  }
}`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(pluginResourceName, "plugin_id", id),
					resource.TestCheckResourceAttr(pluginResourceName, "api", "cf"),
					resource.TestCheckResourceAttr(pluginResourceName, "data.%", "2"),
					resource.TestCheckResourceAttr(pluginResourceName, "data.CF_Token", "dummy-token"),
					resource.TestCheckResourceAttr(pluginResourceName, "data.CF_Account_ID", "dummy-account"),
					resource.TestCheckResourceAttr(pluginResourceName, "validation_delay", "30"),
					resource.TestCheckResourceAttr(pluginResourceName, "disable", "false"),
					resource.TestMatchResourceAttr(pluginResourceName, "digest", pluginDigestRegexp),
					pluginCheckOnServer(te, id, pluginWant{
						api:  "cf",
						data: map[string]string{"CF_Token": "dummy-token", "CF_Account_ID": "dummy-account"},
					}),
				),
			},
			{
				// All mutable fields are updated in place. The value contains
				// '=' (base64 padding), which must survive the KEY=VALUE format.
				Config: te.RenderConfig(`
resource "pbs_acme_plugin" "test" {
  plugin_id        = "{{.ID}}"
  api              = "acmedns"
  validation_delay = 120
  disable          = true
  data = {
    ACMEDNS_BASE_URL  = "https://auth.example.com"
    ACMEDNS_USERNAME  = "dummy-user"
    ACMEDNS_PASSWORD  = "c2VjcmV0=="
    ACMEDNS_SUBDOMAIN = "dummy-subdomain"
  }
}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(pluginResourceName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(pluginResourceName, "api", "acmedns"),
					resource.TestCheckResourceAttr(pluginResourceName, "data.%", "4"),
					resource.TestCheckResourceAttr(pluginResourceName, "data.ACMEDNS_PASSWORD", "c2VjcmV0=="),
					resource.TestCheckResourceAttr(pluginResourceName, "validation_delay", "120"),
					resource.TestCheckResourceAttr(pluginResourceName, "disable", "true"),
					pluginCheckOnServer(te, id, pluginWant{
						api: "acmedns",
						data: map[string]string{
							"ACMEDNS_BASE_URL":  "https://auth.example.com",
							"ACMEDNS_USERNAME":  "dummy-user",
							"ACMEDNS_PASSWORD":  "c2VjcmV0==",
							"ACMEDNS_SUBDOMAIN": "dummy-subdomain",
						},
						disable:         true,
						validationDelay: &delay,
					}),
				),
			},
			{
				ResourceName:                         pluginResourceName,
				ImportState:                          true,
				ImportStateId:                        id,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "plugin_id",
				// digest covers the whole plugins.cfg and changes with parallel tests.
				ImportStateVerifyIgnore: []string{"digest"},
			},
			{
				// Removing optional attributes resets them on the server
				// via the delete list.
				Config: te.RenderConfig(`
resource "pbs_acme_plugin" "test" {
  plugin_id = "{{.ID}}"
  api       = "cf"
  data = {
    CF_Token = "dummy-token-2"
  }
}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(pluginResourceName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(pluginResourceName, "data.%", "1"),
					resource.TestCheckResourceAttr(pluginResourceName, "validation_delay", "30"),
					resource.TestCheckResourceAttr(pluginResourceName, "disable", "false"),
					pluginCheckOnServer(te, id, pluginWant{
						api:  "cf",
						data: map[string]string{"CF_Token": "dummy-token-2"},
					}),
				),
			},
			{
				// The plugin ID is the identity and forces replacement.
				Config: te.RenderConfig(`
resource "pbs_acme_plugin" "test" {
  plugin_id = "{{.NewID}}"
  api       = "cf"
  data = {
    CF_Token = "dummy-token-2"
  }
}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(pluginResourceName, plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					pluginCheckOnServer(te, newID, pluginWant{
						api:  "cf",
						data: map[string]string{"CF_Token": "dummy-token-2"},
					}),
					func(_ *terraform.State) error {
						_, err := te.Client().ACME.GetPlugin(te.Context(), id)
						if !test.IsNotFound(err) {
							return fmt.Errorf("old ACME plugin %q should be gone, got err=%v", id, err)
						}

						return nil
					},
				),
			},
		},
	})
}

//testacc:tier=light
//testacc:resource=acme
func TestAccResourceACMEPluginDeletedOutOfBand(t *testing.T) {
	te := test.InitEnvironment(t)

	id := te.RandomName("acmeplugin")
	te.AddTemplateVars(map[string]any{"ID": id})

	config := te.RenderConfig(`
resource "pbs_acme_plugin" "test" {
  plugin_id = "{{.ID}}"
  api       = "cf"
  data = {
    CF_Token = "dummy-token"
  }
}`)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.ProviderFactories,
		CheckDestroy:             pluginCheckDestroy(te),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(_ *terraform.State) error {
					// Remove the plugin behind Terraform's back.
					return te.Client().ACME.DeletePlugin(te.Context(), id)
				},
				// Refresh must drop the resource from state and plan a re-create.
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(pluginResourceName, plancheck.ResourceActionCreate),
					},
				},
			},
		},
	})
}
