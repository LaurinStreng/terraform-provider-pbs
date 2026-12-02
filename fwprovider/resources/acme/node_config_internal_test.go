/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package acme

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"

	pbsacme "github.com/LaurinStreng/terraform-provider-pbs/pbs/acme"
)

func TestNodeConfigStateRoundTrip(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	var cfg pbsacme.NodeACMEConfig
	cfg.Account = "acct"
	cfg.Domains[0] = &pbsacme.DomainConfig{Domain: "a.example.test"}
	cfg.Domains[1] = &pbsacme.DomainConfig{Domain: "b.example.test", Alias: "alias.example.test", Plugin: "dns1"}

	state, diags := nodeConfigToState("localhost", &cfg)
	if diags.HasError() {
		t.Fatalf("nodeConfigToState: %v", diags)
	}

	var domains []nodeConfigDomainModel
	if d := state.Domains.ElementsAs(ctx, &domains, false); d.HasError() {
		t.Fatalf("ElementsAs: %v", d)
	}

	if len(domains) != 2 || !domains[0].Alias.IsNull() || !domains[0].Plugin.IsNull() {
		t.Fatalf("absent alias/plugin must be null, got %+v", domains)
	}

	back, diags := nodeConfigFromPlan(ctx, &state)
	if diags.HasError() {
		t.Fatalf("nodeConfigFromPlan: %v", diags)
	}

	back.Digest = cfg.Digest
	if back.Account != cfg.Account || *back.Domains[0] != *cfg.Domains[0] || *back.Domains[1] != *cfg.Domains[1] || back.Domains[2] != nil {
		t.Errorf("round trip = %+v, want %+v", back, cfg)
	}
}

func TestNodeConfigEmpty(t *testing.T) {
	t.Parallel()

	var cfg pbsacme.NodeACMEConfig
	if !nodeConfigIsEmpty(&cfg) {
		t.Error("empty config not detected")
	}

	state, diags := nodeConfigToState("localhost", &cfg)
	if diags.HasError() {
		t.Fatalf("nodeConfigToState: %v", diags)
	}
	if !state.Account.IsNull() || !state.Domains.IsNull() {
		t.Errorf("empty config must map to null account/domains, got %+v", state)
	}

	cfg.Domains[3] = &pbsacme.DomainConfig{Domain: "d.example.test"}
	if nodeConfigIsEmpty(&cfg) {
		t.Error("config with a domain in slot 3 reported empty")
	}

	cfg = pbsacme.NodeACMEConfig{Account: "acct"}
	if nodeConfigIsEmpty(&cfg) {
		t.Error("config with an account reported empty")
	}

}

func TestNodeConfigToStateCompactsGaps(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	var cfg pbsacme.NodeACMEConfig
	cfg.Domains[1] = &pbsacme.DomainConfig{Domain: "b.example.test"}
	cfg.Domains[4] = &pbsacme.DomainConfig{Domain: "e.example.test", Plugin: "dns1"}

	state, diags := nodeConfigToState("pbs", &cfg)
	if diags.HasError() {
		t.Fatalf("nodeConfigToState: %v", diags)
	}

	if state.Node.ValueString() != "pbs" || !state.Account.IsNull() {
		t.Errorf("node/account = %s/%s", state.Node, state.Account)
	}

	var domains []nodeConfigDomainModel
	if d := state.Domains.ElementsAs(ctx, &domains, false); d.HasError() {
		t.Fatalf("ElementsAs: %v", d)
	}
	if len(domains) != 2 || domains[0].Domain.ValueString() != "b.example.test" ||
		domains[1].Domain.ValueString() != "e.example.test" || domains[1].Plugin.ValueString() != "dns1" {
		t.Errorf("domains = %+v", domains)
	}

	// Writing the state back fills the slots from 0 and clears the rest.
	back, diags := nodeConfigFromPlan(ctx, &state)
	if diags.HasError() {
		t.Fatalf("nodeConfigFromPlan: %v", diags)
	}
	if back.Domains[0] == nil || back.Domains[0].Domain != "b.example.test" ||
		back.Domains[1] == nil || back.Domains[1].Domain != "e.example.test" ||
		back.Domains[2] != nil || back.Domains[3] != nil || back.Domains[4] != nil {
		t.Errorf("slots = %+v", back.Domains)
	}
}

func TestNodeConfigFromPlanTooManyDomains(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	var cfg pbsacme.NodeACMEConfig
	for i := range cfg.Domains {
		cfg.Domains[i] = &pbsacme.DomainConfig{Domain: "d.example.test"}
	}
	state, diags := nodeConfigToState("localhost", &cfg)
	if diags.HasError() {
		t.Fatalf("nodeConfigToState: %v", diags)
	}

	elems := append(state.Domains.Elements(), state.Domains.Elements()[0])
	state.Domains = types.ListValueMust(types.ObjectType{AttrTypes: nodeConfigDomainAttrTypes}, elems)

	if _, diags := nodeConfigFromPlan(ctx, &state); !diags.HasError() {
		t.Error("more than MaxDomains domains must be an error")
	}
}

func TestNodeConfigFromPlanNullAndUnknown(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	elemType := types.ObjectType{AttrTypes: nodeConfigDomainAttrTypes}

	for _, m := range []nodeConfigResourceModel{
		{Account: types.StringNull(), Domains: types.ListNull(elemType)},
		{Account: types.StringUnknown(), Domains: types.ListUnknown(elemType)},
	} {
		cfg, diags := nodeConfigFromPlan(ctx, &m)
		if diags.HasError() {
			t.Fatalf("nodeConfigFromPlan: %v", diags)
		}
		if !nodeConfigIsEmpty(&cfg) {
			t.Errorf("null/unknown plan must give an empty config, got %+v", cfg)
		}
	}
}

func TestNodeConfigRegexes(t *testing.T) {
	t.Parallel()

	check := func(name string, re interface{ MatchString(string) bool }, valid, invalid []string) {
		for _, s := range valid {
			if !re.MatchString(s) {
				t.Errorf("%s: %q should be valid", name, s)
			}
		}
		for _, s := range invalid {
			if re.MatchString(s) {
				t.Errorf("%s: %q should be rejected", name, s)
			}
		}
	}

	check("node", nodeConfigNodeRegex,
		[]string{"localhost", "pbs", "pbs-01", "a"},
		[]string{"", "-pbs", "pbs-", "pbs.example.com", "pbs_1"})
	check("domain", nodeConfigDomainRegex,
		[]string{"example.com", "pbs.example.com", "a", "x-1.y-2.example"},
		[]string{"", "-a.example.com", "a-.example.com", "_acme.example.com", "a..b", "a.example.com.", "a b"})
	check("alias", nodeConfigAliasRegex,
		[]string{"example.net", "_acme-challenge.example.net", "a.b"},
		[]string{"", "-a.example.net", "a..b", "a b"})
	check("plugin", nodeConfigSafeIDRegex,
		[]string{"cf", "_x", "a.b-c"},
		[]string{"", "-x", "a b", "a,b", "a=b"})
}
