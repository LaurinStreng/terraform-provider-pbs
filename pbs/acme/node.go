/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package acme

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/LaurinStreng/terraform-provider-pbs/pbs/api"
)

// MaxDomains is the number of acmedomainN slots in the PBS node config.
const MaxDomains = 5

// DomainConfig is one acmedomainN entry of the node config
type DomainConfig struct {
	Domain string
	// Alias is the domain used for DNS challenges instead of the default
	// _acme-challenge domain (CNAME delegation).
	Alias string
	// Plugin is the challenge plugin; empty means standalone HTTP validation.
	Plugin string
}

// NodeACMEConfig is the ACME part of a node's config. Domains[i] corresponds
// to the acmedomain<i> slot; nil means the slot is unset.
type NodeACMEConfig struct {
	Account string
	Domains [MaxDomains]*DomainConfig
	Digest  string
}

func nodeConfigPath(node string) string {
	return api.BuildPath("nodes", node, "config")
}

// GetNodeACMEConfig reads the ACME account and domains of a node
func (c *Client) GetNodeACMEConfig(ctx context.Context, node string) (*NodeACMEConfig, error) {
	resp, err := c.api.Get(ctx, nodeConfigPath(node))
	if err != nil {
		return nil, fmt.Errorf("failed to get node config of %s: %w", node, err)
	}

	var raw map[string]interface{}
	if err := json.Unmarshal(resp.Data, &raw); err != nil {
		return nil, fmt.Errorf("failed to unmarshal node config of %s: %w", node, err)
	}

	cfg := &NodeACMEConfig{Digest: resp.Digest}
	if d, ok := raw["digest"].(string); ok && d != "" {
		cfg.Digest = d
	}

	if s, ok := raw["acme"].(string); ok {
		cfg.Account = ParseAccountProp(s)
	}

	for i := 0; i < MaxDomains; i++ {
		s, ok := raw[fmt.Sprintf("acmedomain%d", i)].(string)
		if !ok || s == "" {
			continue
		}
		d, err := ParseDomain(s)
		if err != nil {
			return nil, fmt.Errorf("failed to parse acmedomain%d of node %s: %w", i, node, err)
		}
		cfg.Domains[i] = d
	}

	return cfg, nil
}

// SetNodeACMEConfig writes the ACME account and all domain slots of a node.
// An empty account and nil slots are removed via the delete list. Non-ACME
// keys of the node config are never sent, and neither is the digest.
func (c *Client) SetNodeACMEConfig(ctx context.Context, node string, cfg NodeACMEConfig) error {
	if _, err := c.api.Put(ctx, nodeConfigPath(node), nodeACMEConfigBody(cfg)); err != nil {
		return fmt.Errorf("failed to update ACME config of node %s: %w", node, err)
	}

	return nil
}

// nodeACMEConfigBody builds the PUT body for SetNodeACMEConfig. It only ever
// contains "acme", "acmedomain0".."acmedomain4" and "delete" (listing only
// those keys), so other node settings are left untouched.
func nodeACMEConfigBody(cfg NodeACMEConfig) map[string]interface{} {
	body := map[string]interface{}{}
	var del []string

	if cfg.Account != "" {
		body["acme"] = FormatAccountProp(cfg.Account)
	} else {
		del = append(del, "acme")
	}

	for i, d := range cfg.Domains {
		key := fmt.Sprintf("acmedomain%d", i)
		if d == nil || d.Domain == "" {
			del = append(del, key)
			continue
		}
		body[key] = FormatDomain(*d)
	}

	if len(del) > 0 {
		body["delete"] = del
	}

	return body
}

// ParseDomain parses an acmedomainN property string
// ("domain=x[,alias=y][,plugin=z]"). A value without key is the domain
// (default_key).
func ParseDomain(s string) (*DomainConfig, error) {
	d := &DomainConfig{}

	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}

		k, v, ok := strings.Cut(part, "=")
		if !ok {
			k, v = "domain", part
		}

		switch k {
		case "domain":
			d.Domain = v
		case "alias":
			d.Alias = v
		case "plugin":
			d.Plugin = v
		default:
			return nil, fmt.Errorf("unknown key %q in ACME domain %q", k, s)
		}
	}

	if d.Domain == "" {
		return nil, fmt.Errorf("ACME domain %q has no domain", s)
	}

	return d, nil
}

// FormatDomain formats a domain as acmedomainN property string
func FormatDomain(d DomainConfig) string {
	s := "domain=" + d.Domain
	if d.Alias != "" {
		s += ",alias=" + d.Alias
	}
	if d.Plugin != "" {
		s += ",plugin=" + d.Plugin
	}
	return s
}

// ParseAccountProp returns the account name from the node config's "acme"
// property string ("account=name"); a bare value is taken as the name.
func ParseAccountProp(s string) string {
	for _, part := range strings.Split(s, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			if k != "" {
				return k
			}
			continue
		}
		if k == "account" {
			return v
		}
	}
	return ""
}

// FormatAccountProp formats the node config's "acme" property string
func FormatAccountProp(name string) string {
	return "account=" + name
}
