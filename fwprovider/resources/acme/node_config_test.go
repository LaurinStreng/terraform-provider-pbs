/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package acme_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/LaurinStreng/terraform-provider-pbs/fwprovider/test"
	pbsacme "github.com/LaurinStreng/terraform-provider-pbs/pbs/acme"
)

// The ACME node config is a singleton per node: tests touching it use
// resource.Test (never ParallelTest) and leave it cleared behind.

const (
	nodeConfigResourceName = "pbs_acme_node_config.test"
	nodeConfigNode         = "localhost"
)

// nodeConfigCheckOnServer verifies the node's ACME account and all five
// domain slots directly via the PBS API. want[i] is slot acmedomain<i>;
// slots beyond len(want) must be unset.
func nodeConfigCheckOnServer(te *test.Environment, account string, want ...pbsacme.DomainConfig) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		cfg, err := te.Client().ACME.GetNodeACMEConfig(te.Context(), nodeConfigNode)
		if err != nil {
			return fmt.Errorf("reading ACME config of node %q from API: %w", nodeConfigNode, err)
		}

		if cfg.Account != account {
			return fmt.Errorf("API account = %q, want %q", cfg.Account, account)
		}

		for i, got := range cfg.Domains {
			if i >= len(want) {
				if got != nil {
					return fmt.Errorf("API acmedomain%d = %+v, want unset", i, *got)
				}
				continue
			}

			if got == nil {
				return fmt.Errorf("API acmedomain%d unset, want %+v", i, want[i])
			}

			if *got != want[i] {
				return fmt.Errorf("API acmedomain%d = %+v, want %+v", i, *got, want[i])
			}
		}

		return nil
	}
}

// nodeConfigCheckCleared asserts that the node has no ACME account and no
// domains left (used as CheckDestroy).
func nodeConfigCheckCleared(te *test.Environment) func(*terraform.State) error {
	return func(s *terraform.State) error {
		return nodeConfigCheckOnServer(te, "")(s)
	}
}

//testacc:tier=light
//testacc:resource=acme
func TestAccResourceACMENodeConfig(t *testing.T) {
	te := test.InitEnvironment(t)

	// PBS stores account and plugin names as plain references, so neither
	// has to exist for the node config itself.
	account := te.RandomName("acme")
	newAccount := te.RandomName("acme")
	plugin := te.RandomName("plugin")
	domain0 := te.RandomName("d0") + ".example.test"
	domain1 := te.RandomName("d1") + ".example.test"
	domain2 := te.RandomName("d2") + ".example.test"
	alias := te.RandomName("alias") + ".example.test"

	te.AddTemplateVars(map[string]any{
		"Account":    account,
		"NewAccount": newAccount,
		"Plugin":     plugin,
		"Domain0":    domain0,
		"Domain1":    domain1,
		"Domain2":    domain2,
		"Alias":      alias,
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.ProviderFactories,
		CheckDestroy:             nodeConfigCheckCleared(te),
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
resource "pbs_acme_node_config" "test" {
  account = "{{.Account}}"
  domains = [
    { domain = "{{.Domain0}}" },
    { domain = "{{.Domain1}}", alias = "{{.Alias}}", plugin = "{{.Plugin}}" },
    { domain = "{{.Domain2}}" },
  ]
}`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(nodeConfigResourceName, "node", nodeConfigNode),
					resource.TestCheckResourceAttr(nodeConfigResourceName, "account", account),
					resource.TestCheckResourceAttr(nodeConfigResourceName, "domains.#", "3"),
					resource.TestCheckResourceAttr(nodeConfigResourceName, "domains.0.domain", domain0),
					resource.TestCheckNoResourceAttr(nodeConfigResourceName, "domains.0.alias"),
					resource.TestCheckNoResourceAttr(nodeConfigResourceName, "domains.0.plugin"),
					resource.TestCheckResourceAttr(nodeConfigResourceName, "domains.1.domain", domain1),
					resource.TestCheckResourceAttr(nodeConfigResourceName, "domains.1.alias", alias),
					resource.TestCheckResourceAttr(nodeConfigResourceName, "domains.1.plugin", plugin),
					resource.TestCheckResourceAttr(nodeConfigResourceName, "domains.2.domain", domain2),
					nodeConfigCheckOnServer(te, account,
						pbsacme.DomainConfig{Domain: domain0},
						pbsacme.DomainConfig{Domain: domain1, Alias: alias, Plugin: plugin},
						pbsacme.DomainConfig{Domain: domain2},
					),
				),
			},
			{
				// Shrinking the list clears the trailing slots; the account and
				// slot 0 change in place.
				Config: te.RenderConfig(`
resource "pbs_acme_node_config" "test" {
  account = "{{.NewAccount}}"
  domains = [
    { domain = "{{.Domain1}}", plugin = "{{.Plugin}}" },
  ]
}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(nodeConfigResourceName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(nodeConfigResourceName, "account", newAccount),
					resource.TestCheckResourceAttr(nodeConfigResourceName, "domains.#", "1"),
					resource.TestCheckResourceAttr(nodeConfigResourceName, "domains.0.domain", domain1),
					resource.TestCheckNoResourceAttr(nodeConfigResourceName, "domains.0.alias"),
					resource.TestCheckResourceAttr(nodeConfigResourceName, "domains.0.plugin", plugin),
					nodeConfigCheckOnServer(te, newAccount,
						pbsacme.DomainConfig{Domain: domain1, Plugin: plugin},
					),
				),
			},
			{
				ResourceName:                         nodeConfigResourceName,
				ImportState:                          true,
				ImportStateId:                        nodeConfigNode,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "node",
			},
			{
				// Removing the account sends it in the delete list.
				Config: te.RenderConfig(`
resource "pbs_acme_node_config" "test" {
  domains = [
    { domain = "{{.Domain0}}" },
    { domain = "{{.Domain2}}" },
  ]
}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(nodeConfigResourceName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr(nodeConfigResourceName, "account"),
					resource.TestCheckResourceAttr(nodeConfigResourceName, "domains.#", "2"),
					nodeConfigCheckOnServer(te, "",
						pbsacme.DomainConfig{Domain: domain0},
						pbsacme.DomainConfig{Domain: domain2},
					),
				),
			},
			{
				// Removing all domains clears every slot.
				Config: te.RenderConfig(`
resource "pbs_acme_node_config" "test" {
  account = "{{.Account}}"
}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(nodeConfigResourceName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(nodeConfigResourceName, "account", account),
					resource.TestCheckNoResourceAttr(nodeConfigResourceName, "domains"),
					nodeConfigCheckOnServer(te, account),
				),
			},
			{
				// Spelling out the default node is not a change. (Replacing the
				// node cannot be tested: the test PBS has a single node.)
				Config: te.RenderConfig(`
resource "pbs_acme_node_config" "test" {
  node    = "localhost"
  account = "{{.Account}}"
}`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		},
	})
}

//testacc:tier=light
//testacc:resource=acme
func TestAccResourceACMENodeConfigDeletedOutOfBand(t *testing.T) {
	te := test.InitEnvironment(t)

	account := te.RandomName("acme")
	domain := te.RandomName("d0") + ".example.test"
	te.AddTemplateVars(map[string]any{"Account": account, "Domain": domain})

	config := te.RenderConfig(`
resource "pbs_acme_node_config" "test" {
  account = "{{.Account}}"
  domains = [{ domain = "{{.Domain}}" }]
}`)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.ProviderFactories,
		CheckDestroy:             nodeConfigCheckCleared(te),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(_ *terraform.State) error {
					// Clear account and domains behind Terraform's back.
					return te.Client().ACME.SetNodeACMEConfig(te.Context(), nodeConfigNode, pbsacme.NodeACMEConfig{})
				},
				// Refresh must drop the resource from state and plan a re-create.
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(nodeConfigResourceName, plancheck.ResourceActionCreate),
					},
				},
				Check: nodeConfigCheckOnServer(te, account, pbsacme.DomainConfig{Domain: domain}),
			},
		},
	})
}

//testacc:tier=light
//testacc:resource=acme
func TestAccResourceACMENodeConfigValidation(t *testing.T) {
	te := test.InitEnvironment(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.ProviderFactories,
		Steps: []resource.TestStep{
			{
				// An empty ACME config cannot be told apart from a deleted one.
				Config: `
resource "pbs_acme_node_config" "test" {
  node = "localhost"
}`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?i)at least one`),
			},
			{
				Config: `
resource "pbs_acme_node_config" "test" {
  domains = [
    { domain = "a.example.test" },
    { domain = "b.example.test" },
    { domain = "c.example.test" },
    { domain = "d.example.test" },
    { domain = "e.example.test" },
    { domain = "f.example.test" },
  ]
}`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?i)at most 5`),
			},
			{
				Config: `
resource "pbs_acme_node_config" "test" {
  domains = [{ domain = "-invalid-.example.test" }]
}`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must be a valid domain name`),
			},
			{
				Config: `
resource "pbs_acme_node_config" "test" {
  domains = [{ domain = "a.example.test", plugin = "bad plugin" }]
}`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must be a valid plugin ID`),
			},
		},
	})
}
