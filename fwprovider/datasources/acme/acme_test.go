/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package acme_test

import (
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/LaurinStreng/terraform-provider-pbs/fwprovider/datasources/acme"
	"github.com/LaurinStreng/terraform-provider-pbs/fwprovider/test"
)

func TestDataSourceConstructors(t *testing.T) {
	t.Parallel()

	for name, ctor := range map[string]func() datasource.DataSource{
		"accounts":    acme.NewACMEAccountsDataSource,
		"account":     acme.NewACMEAccountDataSource,
		"plugins":     acme.NewACMEPluginsDataSource,
		"plugin":      acme.NewACMEPluginDataSource,
		"directories": acme.NewACMEDirectoriesDataSource,
	} {
		if _, ok := ctor().(datasource.DataSourceWithConfigure); !ok {
			t.Errorf("%s data source does not implement datasource.DataSourceWithConfigure", name)
		}
	}
}

// pluginsConfig creates a fully configured and a minimal DNS plugin. PBS does
// not contact the DNS API when a plugin is created, so the credentials are fake.
const pluginsConfig = `
resource "pbs_acme_plugin" "full" {
  plugin_id        = "{{.FullPlugin}}"
  api              = "cf"
  validation_delay = 120
  disable          = true
  data = {
    CF_Token      = "tfacc-token"
    CF_Account_ID = "tfacc-account"
  }
}

resource "pbs_acme_plugin" "minimal" {
  plugin_id = "{{.MinimalPlugin}}"
  api       = "cf"
  data = {
    CF_Token = "tfacc-minimal-token"
  }
}
`

// pluginCheckDestroy verifies via the API that the plugins created by a test
// are gone after destroy.
func pluginCheckDestroy(te *test.Environment) func(*terraform.State) error {
	return test.CheckDestroy("pbs_acme_plugin", "plugin_id", func(id string) error {
		_, err := te.Client().ACME.GetPlugin(te.Context(), id)
		return err
	})
}

// accountCheckDestroy verifies via the API that the accounts created by a
// test are gone after destroy.
func accountCheckDestroy(te *test.Environment) func(*terraform.State) error {
	return test.CheckDestroy("pbs_acme_account", "name", func(name string) error {
		_, err := te.Client().ACME.GetAccount(te.Context(), name)
		return err
	})
}

//testacc:tier=light
//testacc:resource=acme
func TestAccDataSourceACMEPlugin(t *testing.T) {
	te := test.InitEnvironment(t)

	fullPlugin := te.RandomName("acme")
	minimalPlugin := te.RandomName("acme")
	te.AddTemplateVars(map[string]any{"FullPlugin": fullPlugin, "MinimalPlugin": minimalPlugin})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.ProviderFactories,
		CheckDestroy:             pluginCheckDestroy(te),
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(pluginsConfig + `
data "pbs_acme_plugin" "full" {
  plugin_id = pbs_acme_plugin.full.plugin_id
}

data "pbs_acme_plugin" "minimal" {
  plugin_id = pbs_acme_plugin.minimal.plugin_id
}`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.pbs_acme_plugin.full", "plugin_id", fullPlugin),
					resource.TestCheckResourceAttr("data.pbs_acme_plugin.full", "type", "dns"),
					resource.TestCheckResourceAttr("data.pbs_acme_plugin.full", "api", "cf"),
					resource.TestCheckResourceAttr("data.pbs_acme_plugin.full", "validation_delay", "120"),
					resource.TestCheckResourceAttr("data.pbs_acme_plugin.full", "disable", "true"),
					resource.TestCheckResourceAttr("data.pbs_acme_plugin.full", "data.%", "2"),
					resource.TestCheckResourceAttr("data.pbs_acme_plugin.full", "data.CF_Token", "tfacc-token"),
					resource.TestCheckResourceAttr("data.pbs_acme_plugin.full", "data.CF_Account_ID", "tfacc-account"),

					// PBS omits defaults; the data source must map them back.
					resource.TestCheckResourceAttr("data.pbs_acme_plugin.minimal", "plugin_id", minimalPlugin),
					resource.TestCheckResourceAttr("data.pbs_acme_plugin.minimal", "type", "dns"),
					resource.TestCheckResourceAttr("data.pbs_acme_plugin.minimal", "validation_delay", "30"),
					resource.TestCheckResourceAttr("data.pbs_acme_plugin.minimal", "disable", "false"),
					resource.TestCheckResourceAttr("data.pbs_acme_plugin.minimal", "data.%", "1"),
					resource.TestCheckResourceAttr("data.pbs_acme_plugin.minimal", "data.CF_Token", "tfacc-minimal-token"),

					checkPluginMatchesServer(te, "data.pbs_acme_plugin.full"),
					checkPluginMatchesServer(te, "data.pbs_acme_plugin.minimal"),
				),
			},
		},
	})
}

// checkPluginMatchesServer compares the data source attributes with the
// plugin as PBS returns it.
func checkPluginMatchesServer(te *test.Environment, name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[name]
		if !ok {
			return fmt.Errorf("%s not found in state", name)
		}
		attrs := rs.Primary.Attributes

		p, err := te.Client().ACME.GetPlugin(te.Context(), attrs["plugin_id"])
		if err != nil {
			return fmt.Errorf("reading plugin from PBS: %w", err)
		}

		if p.API != attrs["api"] {
			return fmt.Errorf("api: PBS has %q, data source has %q", p.API, attrs["api"])
		}
		if got := strconv.FormatBool(p.Disable); got != attrs["disable"] {
			return fmt.Errorf("disable: PBS has %s, data source has %s", got, attrs["disable"])
		}
		if p.ValidationDelay != nil && strconv.Itoa(*p.ValidationDelay) != attrs["validation_delay"] {
			return fmt.Errorf("validation_delay: PBS has %d, data source has %s", *p.ValidationDelay, attrs["validation_delay"])
		}

		return nil
	}
}

//testacc:tier=light
//testacc:resource=acme
func TestAccDataSourceACMEPluginNotFound(t *testing.T) {
	te := test.InitEnvironment(t)

	te.AddTemplateVars(map[string]any{"Missing": te.RandomName("acme")})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
data "pbs_acme_plugin" "missing" {
  plugin_id = "{{.Missing}}"
}`),
				ExpectError: regexp.MustCompile(`Error Reading ACME Plugin`),
			},
		},
	})
}

//testacc:tier=light
//testacc:resource=acme
func TestAccDataSourceACMEPlugins(t *testing.T) {
	te := test.InitEnvironment(t)

	fullPlugin := te.RandomName("acme")
	minimalPlugin := te.RandomName("acme")
	te.AddTemplateVars(map[string]any{"FullPlugin": fullPlugin, "MinimalPlugin": minimalPlugin})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.ProviderFactories,
		CheckDestroy:             pluginCheckDestroy(te),
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(pluginsConfig + `
data "pbs_acme_plugins" "all" {
  depends_on = [pbs_acme_plugin.full, pbs_acme_plugin.minimal]
}`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckTypeSetElemNestedAttrs("data.pbs_acme_plugins.all", "plugins.*", map[string]string{
						"plugin_id":        fullPlugin,
						"type":             "dns",
						"api":              "cf",
						"validation_delay": "120",
						"disable":          "true",
					}),
					resource.TestCheckTypeSetElemNestedAttrs("data.pbs_acme_plugins.all", "plugins.*", map[string]string{
						"plugin_id":        minimalPlugin,
						"type":             "dns",
						"api":              "cf",
						"validation_delay": "30",
						"disable":          "false",
					}),
				),
			},
		},
	})
}

//testacc:tier=light
//testacc:resource=acme
func TestAccDataSourceACMEDirectories(t *testing.T) {
	te := test.InitEnvironment(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `data "pbs_acme_directories" "all" {}`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckTypeSetElemNestedAttrs("data.pbs_acme_directories.all", "directories.*", map[string]string{
						"url": "https://acme-v02.api.letsencrypt.org/directory",
					}),
					resource.TestCheckTypeSetElemNestedAttrs("data.pbs_acme_directories.all", "directories.*", map[string]string{
						"url": "https://acme-staging-v02.api.letsencrypt.org/directory",
					}),
					checkDirectoriesMatchServer(te, "data.pbs_acme_directories.all"),
				),
			},
		},
	})
}

// checkDirectoriesMatchServer compares the listed directories with PBS.
func checkDirectoriesMatchServer(te *test.Environment, name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		dirs, err := te.Client().ACME.ListDirectories(te.Context())
		if err != nil {
			return fmt.Errorf("listing ACME directories from PBS: %w", err)
		}

		checks := []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(name, "directories.#", strconv.Itoa(len(dirs))),
		}
		for i, d := range dirs {
			checks = append(checks,
				resource.TestCheckResourceAttr(name, fmt.Sprintf("directories.%d.name", i), d.Name),
				resource.TestCheckResourceAttr(name, fmt.Sprintf("directories.%d.url", i), d.URL),
			)
		}
		return resource.ComposeTestCheckFunc(checks...)(s)
	}
}

//testacc:tier=light
//testacc:resource=acme
func TestAccDataSourceACMEAccount(t *testing.T) {
	// TF_ACC is checked here because the ToS lookup below talks to PBS before
	// resource.Test would skip the test.
	test.SkipUnlessEnv(t, "TF_ACC", "PBS_TEST_ACME_DIRECTORY")
	te := test.InitEnvironment(t)

	dir := te.RenderConfig("{{.ACMEDirectory}}")
	tos, err := te.Client().ACME.GetTOS(te.Context(), dir)
	if err != nil {
		t.Fatalf("reading ACME terms of service: %v", err)
	}

	account := te.RandomName("acme")
	te.AddTemplateVars(map[string]any{"Account": account, "TOS": tos})

	dsName := "data.pbs_acme_account.test"

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.ProviderFactories,
		CheckDestroy:             accountCheckDestroy(te),
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
resource "pbs_acme_account" "test" {
  name      = "{{.Account}}"
  contact   = ["tfacc-one@example.com", "tfacc-two@example.com"]
  directory = "{{.ACMEDirectory}}"
  tos_url   = "{{.TOS}}"
}

data "pbs_acme_account" "test" {
  name = pbs_acme_account.test.name
}

data "pbs_acme_accounts" "all" {
  depends_on = [pbs_acme_account.test]
}`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(dsName, "name", account),
					resource.TestCheckResourceAttr(dsName, "directory", dir),
					resource.TestCheckResourceAttr(dsName, "status", "valid"),
					resource.TestCheckResourceAttr(dsName, "contact.#", "2"),
					resource.TestCheckResourceAttr(dsName, "contact.0", "tfacc-one@example.com"),
					resource.TestCheckResourceAttr(dsName, "contact.1", "tfacc-two@example.com"),
					resource.TestCheckResourceAttr(dsName, "tos_url", tos),
					resource.TestCheckResourceAttrSet(dsName, "location"),
					resource.TestCheckResourceAttrPair(dsName, "location", "pbs_acme_account.test", "location"),
					checkAccountMatchesServer(te, dsName),

					resource.TestCheckTypeSetElemAttr("data.pbs_acme_accounts.all", "names.*", account),
				),
			},
		},
	})
}

// checkAccountMatchesServer compares the data source attributes with the
// account as PBS returns it.
func checkAccountMatchesServer(te *test.Environment, name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[name]
		if !ok {
			return fmt.Errorf("%s not found in state", name)
		}
		attrs := rs.Primary.Attributes

		a, err := te.Client().ACME.GetAccount(te.Context(), attrs["name"])
		if err != nil {
			return fmt.Errorf("reading ACME account from PBS: %w", err)
		}

		for attr, want := range map[string]string{
			"directory": a.Directory,
			"location":  a.Location,
			"tos_url":   a.TOS,
			"status":    a.Status,
			"contact.#": strconv.Itoa(len(a.Contact)),
		} {
			if attrs[attr] != want {
				return fmt.Errorf("%s: PBS has %q, data source has %q", attr, want, attrs[attr])
			}
		}

		return nil
	}
}

//testacc:tier=light
//testacc:resource=acme
func TestAccDataSourceACMEAccountNotFound(t *testing.T) {
	te := test.InitEnvironment(t)

	te.AddTemplateVars(map[string]any{"Missing": te.RandomName("acme")})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: te.ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: te.RenderConfig(`
data "pbs_acme_account" "missing" {
  name = "{{.Missing}}"
}`),
				ExpectError: regexp.MustCompile(`Error Reading ACME Account`),
			},
		},
	})
}
