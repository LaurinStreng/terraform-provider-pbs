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
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/LaurinStreng/terraform-provider-pbs/fwprovider/test"
	pbsacme "github.com/LaurinStreng/terraform-provider-pbs/pbs/acme"
)

// Certificate tests order real certificates from Pebble and change the TLS
// certificate of the PBS under test. They also own the singleton node
// config, so they use resource.Test and revert to self-signed on destroy.

const certificateResourceName = "pbs_acme_certificate.test"

var certificatePEMRegexp = regexp.MustCompile(`^-----BEGIN CERTIFICATE-----`)

// certificateConfig is the full stack: account, node config and certificate.
// triggers order a new certificate whenever account or domains change.
const certificateConfig = `
resource "pbs_acme_account" "test" {
  name      = "{{.Account}}"
  contact   = ["tfacc@example.com"]
  directory = "{{.ACMEDirectory}}"
  tos_url   = "{{.TOS}}"
}

resource "pbs_acme_node_config" "test" {
  account = pbs_acme_account.test.name
  domains = [
{{- range .Domains}}
    { domain = "{{.}}" },
{{- end}}
  ]
}

resource "pbs_acme_certificate" "test" {
  force = {{.Force}}

  triggers = {
    account = pbs_acme_node_config.test.account
    domains = join(",", pbs_acme_node_config.test.domains[*].domain)
  }
}`

// certificateInitEnvironment skips unless Pebble is configured and registers
// the template variables shared by the certificate tests.
func certificateInitEnvironment(t *testing.T) *test.Environment {
	t.Helper()

	// Checked before resource.Test, because the ToS lookup below already
	// talks to PBS.
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test, set TF_ACC=1")
	}
	test.SkipUnlessEnv(t, "PBS_TEST_ACME_DIRECTORY")

	te := test.InitEnvironment(t)

	// Pebble refuses registrations that do not agree to its ToS.
	tos, err := te.Client().ACME.GetTOS(te.Context(), os.Getenv("PBS_TEST_ACME_DIRECTORY"))
	if err != nil {
		t.Fatalf("reading ToS of the ACME directory: %v", err)
	}

	te.AddTemplateVars(map[string]any{
		"Account": te.RandomName("acme"),
		"TOS":     tos,
		"Force":   false,
	})

	return te
}

// certificateProxy reads the proxy certificate from PBS.
func certificateProxy(te *test.Environment) (*pbsacme.CertificateInfo, error) {
	infos, err := te.Client().ACME.GetCertificateInfo(te.Context(), "localhost")
	if err != nil {
		return nil, fmt.Errorf("reading certificate info from API: %w", err)
	}

	for i := range infos {
		if infos[i].Filename == pbsacme.ProxyCertificateFilename {
			return &infos[i], nil
		}
	}

	return nil, fmt.Errorf("no %s in certificate info", pbsacme.ProxyCertificateFilename)
}

// certificateCheckOnServer verifies that PBS serves a Pebble-issued
// certificate for the given domains and that state matches it. If
// fingerprint is non-nil, the server fingerprint is stored there.
func certificateCheckOnServer(te *test.Environment, domains []string, fingerprint *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		info, err := certificateProxy(te)
		if err != nil {
			return err
		}

		if !strings.Contains(info.Issuer, "Pebble") {
			return fmt.Errorf("API issuer = %q, want a Pebble CA", info.Issuer)
		}

		for _, d := range domains {
			if !slices.Contains(info.SAN, d) {
				return fmt.Errorf("API SAN = %v, want it to contain %q", info.SAN, d)
			}
		}

		rs, ok := s.RootModule().Resources[certificateResourceName]
		if !ok {
			return fmt.Errorf("%s not in state", certificateResourceName)
		}

		attrs := rs.Primary.Attributes
		if attrs["fingerprint"] != info.Fingerprint {
			return fmt.Errorf("state fingerprint = %q, API fingerprint = %q", attrs["fingerprint"], info.Fingerprint)
		}

		if attrs["issuer"] != info.Issuer {
			return fmt.Errorf("state issuer = %q, API issuer = %q", attrs["issuer"], info.Issuer)
		}

		if want := time.Unix(info.NotAfter, 0).UTC().Format(time.RFC3339); attrs["not_after"] != want {
			return fmt.Errorf("state not_after = %q, want %q", attrs["not_after"], want)
		}

		if fingerprint != nil {
			*fingerprint = info.Fingerprint
		}

		return nil
	}
}

// certificateCheckFingerprint compares the server's proxy certificate
// fingerprint with a previously recorded one.
func certificateCheckFingerprint(te *test.Environment, recorded *string, wantSame bool) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		info, err := certificateProxy(te)
		if err != nil {
			return err
		}

		if same := info.Fingerprint == *recorded; same != wantSame {
			return fmt.Errorf("API fingerprint = %q, recorded %q, want same=%t", info.Fingerprint, *recorded, wantSame)
		}

		return nil
	}
}

// certificateCheckRFC3339 asserts that a state attribute is an RFC3339 time.
func certificateCheckRFC3339(value string) error {
	if _, err := time.Parse(time.RFC3339, value); err != nil {
		return fmt.Errorf("%q is not RFC3339: %w", value, err)
	}
	return nil
}

// certificateCheckDestroy asserts that PBS serves a self-signed certificate
// again, the node config is cleared and the account is gone.
func certificateCheckDestroy(te *test.Environment) func(*terraform.State) error {
	accountGone := test.CheckDestroy("pbs_acme_account", "name", func(id string) error {
		_, err := te.Client().ACME.GetAccount(te.Context(), id)
		return err
	})

	return func(s *terraform.State) error {
		info, err := certificateProxy(te)
		if err != nil {
			return err
		}

		if info.Issuer != info.Subject || strings.Contains(info.Issuer, "Pebble") {
			return fmt.Errorf("proxy certificate is not self-signed: issuer %q, subject %q", info.Issuer, info.Subject)
		}

		if err := nodeConfigCheckCleared(te)(s); err != nil {
			return err
		}

		return accountGone(s)
	}
}

//testacc:tier=heavy
//testacc:resource=acme
func TestAccResourceACMECertificate(t *testing.T) {
	te := certificateInitEnvironment(t)

	domain0 := te.RandomName("cert") + ".example.test"
	domain1 := te.RandomName("cert") + ".example.test"

	render := func(force bool, domains ...string) string {
		te.AddTemplateVars(map[string]any{"Force": force, "Domains": domains})
		return te.RenderConfig(certificateConfig)
	}

	var firstFingerprint string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.ProviderFactories,
		CheckDestroy:             certificateCheckDestroy(te),
		Steps: []resource.TestStep{
			{
				Config: render(false, domain0),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(certificateResourceName, "node", "localhost"),
					resource.TestCheckResourceAttr(certificateResourceName, "force", "false"),
					resource.TestCheckResourceAttr(certificateResourceName, "san.#", "1"),
					resource.TestCheckResourceAttr(certificateResourceName, "san.0", domain0),
					resource.TestCheckResourceAttrWith(certificateResourceName, "not_before", certificateCheckRFC3339),
					resource.TestCheckResourceAttrWith(certificateResourceName, "not_after", certificateCheckRFC3339),
					resource.TestMatchResourceAttr(certificateResourceName, "certificate_pem", certificatePEMRegexp),
					certificateCheckOnServer(te, []string{domain0}, &firstFingerprint),
				),
			},
			{
				// force only matters when ordering: in-place update, no new order.
				Config: render(true, domain0),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(certificateResourceName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(certificateResourceName, "force", "true"),
					certificateCheckFingerprint(te, &firstFingerprint, true),
					certificateCheckOnServer(te, []string{domain0}, nil),
				),
			},
			{
				ResourceName:                         certificateResourceName,
				ImportState:                          true,
				ImportStateId:                        "localhost",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "node",
				// force and triggers are Terraform-side arguments that PBS does
				// not store; import cannot know them.
				ImportStateVerifyIgnore: []string{"force", "triggers"},
			},
			{
				// A new domain changes triggers: a new certificate is ordered.
				Config: render(true, domain0, domain1),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("pbs_acme_node_config.test", plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction(certificateResourceName, plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(certificateResourceName, "san.#", "2"),
					certificateCheckFingerprint(te, &firstFingerprint, false),
					certificateCheckOnServer(te, []string{domain0, domain1}, nil),
				),
			},
		},
	})
}

//testacc:tier=heavy
//testacc:resource=acme
func TestAccResourceACMECertificateDeletedOutOfBand(t *testing.T) {
	te := certificateInitEnvironment(t)

	domain := te.RandomName("cert") + ".example.test"
	te.AddTemplateVars(map[string]any{"Domains": []string{domain}})
	config := te.RenderConfig(certificateConfig)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.ProviderFactories,
		CheckDestroy:             certificateCheckDestroy(te),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					certificateCheckOnServer(te, []string{domain}, nil),
					func(_ *terraform.State) error {
						// Revert to self-signed behind Terraform's back.
						return te.Client().ACME.DeleteCustomCertificate(te.Context(), "localhost")
					},
				),
				// Refresh must drop the certificate from state and plan a new order.
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(certificateResourceName, plancheck.ResourceActionCreate),
						plancheck.ExpectResourceAction("pbs_acme_node_config.test", plancheck.ResourceActionNoop),
					},
				},
				Check: certificateCheckOnServer(te, []string{domain}, nil),
			},
		},
	})
}
