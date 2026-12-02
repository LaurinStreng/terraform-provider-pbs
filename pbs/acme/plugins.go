/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package acme

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/LaurinStreng/terraform-provider-pbs/pbs/api"
)

// Plugin is an ACME challenge plugin as returned by GET /config/acme/plugins/{id}
type Plugin struct {
	ID   string `json:"plugin"`
	Type string `json:"type"` // "dns" (or "standalone" for the built-in one)
	API  string `json:"api,omitempty"`
	// Data is the plugin data as returned by PBS. PBS stores it base64
	// encoded but decodes it for the API, so this is normally plain
	// "KEY=VALUE" lines; DecodePluginData accepts both forms.
	Data            string `json:"data,omitempty"`
	Disable         bool   `json:"disable,omitempty"`
	ValidationDelay *int   `json:"validation-delay,omitempty"`
	Digest          string `json:"digest,omitempty"`
}

// PluginRequest holds the parameters to create or update a DNS challenge
// plugin. Empty/nil fields are not sent.
type PluginRequest struct {
	// ID is the plugin ID; only used by CreatePlugin.
	ID string
	// API is the acme.sh DNS API name, e.g. "cf".
	API string
	// Data is the already encoded plugin data, see EncodePluginData.
	Data            string
	Disable         *bool
	ValidationDelay *int
}

func pluginPath(id string) string {
	return api.BuildPath("config", "acme", "plugins", id)
}

// ListPlugins lists all ACME challenge plugins
func (c *Client) ListPlugins(ctx context.Context) ([]Plugin, error) {
	resp, err := c.api.Get(ctx, "/config/acme/plugins")
	if err != nil {
		return nil, fmt.Errorf("failed to list ACME plugins: %w", err)
	}

	var plugins []Plugin
	if err := json.Unmarshal(resp.Data, &plugins); err != nil {
		return nil, fmt.Errorf("failed to unmarshal ACME plugins: %w", err)
	}

	return plugins, nil
}

// GetPlugin returns an ACME challenge plugin by ID
func (c *Client) GetPlugin(ctx context.Context, id string) (*Plugin, error) {
	resp, err := c.api.Get(ctx, pluginPath(id))
	if err != nil {
		return nil, fmt.Errorf("failed to get ACME plugin %s: %w", id, err)
	}

	var plugin Plugin
	if err := json.Unmarshal(resp.Data, &plugin); err != nil {
		return nil, fmt.Errorf("failed to unmarshal ACME plugin %s: %w", id, err)
	}

	if plugin.Digest == "" {
		plugin.Digest = resp.Digest
	}

	return &plugin, nil
}

// CreatePlugin creates a DNS challenge plugin
func (c *Client) CreatePlugin(ctx context.Context, p PluginRequest) error {
	if p.ID == "" {
		return fmt.Errorf("ACME plugin ID is required")
	}
	if p.API == "" {
		return fmt.Errorf("ACME plugin api is required")
	}

	body := map[string]interface{}{
		"id":   p.ID,
		"type": "dns",
		"api":  p.API,
		// PBS requires data on create; an empty value encodes to "".
		"data": p.Data,
	}
	if p.Disable != nil {
		body["disable"] = *p.Disable
	}
	if p.ValidationDelay != nil {
		body["validation-delay"] = *p.ValidationDelay
	}

	if _, err := c.api.Post(ctx, "/config/acme/plugins", body); err != nil {
		return fmt.Errorf("failed to create ACME plugin %s: %w", p.ID, err)
	}

	return nil
}

// UpdatePlugin updates a DNS challenge plugin. del lists properties to reset
// ("disable", "validation-delay"). The digest is never sent: it covers the
// whole plugin config file and would cause false conflicts.
func (c *Client) UpdatePlugin(ctx context.Context, id string, p PluginRequest, del []string) error {
	if _, err := c.api.Put(ctx, pluginPath(id), pluginUpdateBody(p, del)); err != nil {
		return fmt.Errorf("failed to update ACME plugin %s: %w", id, err)
	}

	return nil
}

// pluginUpdateBody builds the PUT body for UpdatePlugin (never a digest).
func pluginUpdateBody(p PluginRequest, del []string) map[string]interface{} {
	body := map[string]interface{}{}
	if p.API != "" {
		body["api"] = p.API
	}
	if p.Data != "" {
		body["data"] = p.Data
	}
	if p.Disable != nil {
		body["disable"] = *p.Disable
	}
	if p.ValidationDelay != nil {
		body["validation-delay"] = *p.ValidationDelay
	}
	if len(del) > 0 {
		body["delete"] = del
	}

	return body
}

// DeletePlugin deletes an ACME challenge plugin
func (c *Client) DeletePlugin(ctx context.Context, id string) error {
	if _, err := c.api.Delete(ctx, pluginPath(id)); err != nil {
		return fmt.Errorf("failed to delete ACME plugin %s: %w", id, err)
	}

	return nil
}

// EncodePluginData encodes plugin data the way PBS expects it on create and
// update: "KEY=VALUE\n" lines sorted by key, base64 standard encoding with
// padding. An empty map encodes to "".
func EncodePluginData(data map[string]string) string {
	if len(data) == 0 {
		return ""
	}

	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(data[k])
		b.WriteByte('\n')
	}

	return base64.StdEncoding.EncodeToString([]byte(b.String()))
}

// DecodePluginData is the inverse of EncodePluginData. It accepts base64
// (standard or URL-safe, with or without padding) as well as plain
// "KEY=VALUE" lines, which is what PBS returns on GET. Values may contain
// '='; the key ends at the first one.
func DecodePluginData(s string) (map[string]string, error) {
	if strings.TrimSpace(s) == "" {
		return map[string]string{}, nil
	}

	if text, ok := decodeBase64Text(s); ok {
		if m, err := parsePluginLines(text); err == nil {
			return m, nil
		}
	}

	return parsePluginLines(s)
}

// decodeBase64Text tries all base64 variants PBS might use and returns the
// decoded text if it is valid UTF-8.
func decodeBase64Text(s string) (string, bool) {
	s = strings.TrimSpace(s)
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	} {
		b, err := enc.DecodeString(s)
		if err == nil && utf8.Valid(b) {
			return string(b), true
		}
	}
	return "", false
}

func parsePluginLines(text string) (map[string]string, error) {
	m := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || k == "" {
			return nil, fmt.Errorf("invalid plugin data line %q: expected KEY=VALUE", line)
		}
		m[k] = v
	}
	return m, nil
}
