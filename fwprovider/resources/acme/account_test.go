/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package acme_test

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/LaurinStreng/terraform-provider-pbs/fwprovider/test"
)

const accountResourceName = "pbs_acme_account.test"

// accountTestEnvironment prepares an environment for account tests against
// the Pebble test CA and adds the template vars ACMEDirectory and TOSURL.
// Pebble refuses registrations without an agreed ToS, so the URL is fetched
// from the server via PBS.
func accountTestEnvironment(t *testing.T) *test.Environment {
	t.Helper()

	test.SkipUnlessEnv(t, "PBS_TEST_ACME_DIRECTORY")
	// resource.Test would skip anyway; skip before contacting PBS for the ToS.
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("acceptance tests skipped unless env %q set", resource.EnvTfAcc)
	}

	te := test.InitEnvironment(t)

	dir := os.Getenv("PBS_TEST_ACME_DIRECTORY")
	tos, err := te.Client().ACME.GetTOS(te.Context(), dir)
	if err != nil {
		t.Fatalf("fetching ToS of ACME directory %s: %v", dir, err)
	}
	if tos == "" {
		t.Fatalf("ACME directory %s returned no ToS URL", dir)
	}

	te.AddTemplateVars(map[string]any{"TOSURL": tos})

	return te
}

func accountCheckDestroy(te *test.Environment) func(*terraform.State) error {
	return test.CheckDestroy("pbs_acme_account", "name", func(name string) error {
		_, err := te.Client().ACME.GetAccount(te.Context(), name)
		return err
	})
}

// accountCheckOnServer verifies the account directly via the PBS API.
func accountCheckOnServer(te *test.Environment, name string, contact []string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		a, err := te.Client().ACME.GetAccount(te.Context(), name)
		if err != nil {
			return fmt.Errorf("reading ACME account %q from API: %w", name, err)
		}

		if !slices.Equal(a.Contact, contact) {
			return fmt.Errorf("API contact = %v, want %v", a.Contact, contact)
		}

		if want := os.Getenv("PBS_TEST_ACME_DIRECTORY"); a.Directory != want {
			return fmt.Errorf("API directory = %q, want %q", a.Directory, want)
		}

		if a.TOS == "" {
			return fmt.Errorf("API tos is empty, want the agreed ToS URL")
		}

		if a.Status != "valid" {
			return fmt.Errorf("API status = %q, want %q", a.Status, "valid")
		}

		if a.Location == "" {
			return fmt.Errorf("API location is empty")
		}

		return nil
	}
}

//testacc:tier=light
//testacc:resource=acme
func TestAccResourceACMEAccount(t *testing.T) {
	te := accountTestEnvironment(t)

	name := te.RandomName("acmeacct")
	newName := te.RandomName("acmeacct")
	te.AddTemplateVars(map[string]any{"Name": name, "NewName": newName})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.ProviderFactories,
		CheckDestroy:             accountCheckDestroy(te),
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
resource "pbs_acme_account" "test" {
  name      = "{{.Name}}"
  contact   = ["admin@example.org"]
  directory = "{{.ACMEDirectory}}"
  tos_url   = "{{.TOSURL}}"
}`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(accountResourceName, "name", name),
					resource.TestCheckResourceAttr(accountResourceName, "contact.#", "1"),
					resource.TestCheckResourceAttr(accountResourceName, "contact.0", "admin@example.org"),
					resource.TestCheckResourceAttr(accountResourceName, "directory", os.Getenv("PBS_TEST_ACME_DIRECTORY")),
					resource.TestCheckResourceAttrSet(accountResourceName, "tos_url"),
					resource.TestCheckResourceAttr(accountResourceName, "status", "valid"),
					resource.TestMatchResourceAttr(accountResourceName, "location", regexp.MustCompile(`^https://`)),
					resource.TestCheckNoResourceAttr(accountResourceName, "eab_kid"),
					resource.TestCheckNoResourceAttr(accountResourceName, "eab_hmac_key"),
					accountCheckOnServer(te, name, []string{"admin@example.org"}),
				),
			},
			{
				// The contact is the only property updated in place.
				Config: te.RenderConfig(`
resource "pbs_acme_account" "test" {
  name      = "{{.Name}}"
  contact   = ["ops@example.org", "admin@example.org"]
  directory = "{{.ACMEDirectory}}"
  tos_url   = "{{.TOSURL}}"
}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(accountResourceName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(accountResourceName, "contact.#", "2"),
					resource.TestCheckResourceAttr(accountResourceName, "contact.0", "ops@example.org"),
					resource.TestCheckResourceAttr(accountResourceName, "contact.1", "admin@example.org"),
					accountCheckOnServer(te, name, []string{"ops@example.org", "admin@example.org"}),
				),
			},
			{
				ResourceName:                         accountResourceName,
				ImportState:                          true,
				ImportStateId:                        name,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "name",
				// The EAB credentials are only sent on registration; PBS
				// never returns them, so they cannot be imported.
				ImportStateVerifyIgnore: []string{"eab_kid", "eab_hmac_key"},
			},
			{
				// The name is the account's identity: changing it registers a
				// new account and deactivates the old one.
				Config: te.RenderConfig(`
resource "pbs_acme_account" "test" {
  name      = "{{.NewName}}"
  contact   = ["ops@example.org", "admin@example.org"]
  directory = "{{.ACMEDirectory}}"
  tos_url   = "{{.TOSURL}}"
}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(accountResourceName, plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(accountResourceName, "name", newName),
					accountCheckOnServer(te, newName, []string{"ops@example.org", "admin@example.org"}),
					func(_ *terraform.State) error {
						_, err := te.Client().ACME.GetAccount(te.Context(), name)
						if !test.IsNotFound(err) {
							return fmt.Errorf("old ACME account %q should be gone, got err=%v", name, err)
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
func TestAccResourceACMEAccountDeletedOutOfBand(t *testing.T) {
	te := accountTestEnvironment(t)

	name := te.RandomName("acmeacct")
	te.AddTemplateVars(map[string]any{"Name": name})

	config := te.RenderConfig(`
resource "pbs_acme_account" "test" {
  name      = "{{.Name}}"
  contact   = ["admin@example.org"]
  directory = "{{.ACMEDirectory}}"
  tos_url   = "{{.TOSURL}}"
}`)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.ProviderFactories,
		CheckDestroy:             accountCheckDestroy(te),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(_ *terraform.State) error {
					// Remove the account behind Terraform's back.
					return te.Client().ACME.DeleteAccount(te.Context(), name, true)
				},
				// Refresh must drop the resource from state and plan a re-create.
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(accountResourceName, plancheck.ResourceActionCreate),
					},
				},
			},
		},
	})
}
