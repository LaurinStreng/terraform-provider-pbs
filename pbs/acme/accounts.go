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

// Account is an ACME account as returned by GET /config/acme/account/{name}
type Account struct {
	// Name is filled in by the client from the request path.
	Name      string `json:"-"`
	Directory string `json:"directory"`
	Location  string `json:"location"`
	TOS       string `json:"tos,omitempty"`
	// Status is account.status ("valid", "deactivated", "revoked").
	Status string `json:"-"`
	// Contact is account.contact with the "mailto:" prefix stripped.
	Contact []string `json:"-"`
}

// accountResponse mirrors the raw API response of an account
type accountResponse struct {
	Account struct {
		Contact []string `json:"contact"`
		Status  string   `json:"status"`
	} `json:"account"`
	Directory string `json:"directory"`
	Location  string `json:"location"`
	TOS       string `json:"tos,omitempty"`
}

// CreateAccountRequest holds the parameters to register an ACME account.
// Contact is a comma-separated list of email addresses, as PBS expects.
// Empty optional fields are not sent.
type CreateAccountRequest struct {
	Name       string
	Contact    string
	Directory  string
	TOSURL     string
	EABKid     string
	EABHMACKey string
}

func accountPath(name string) string {
	return api.BuildPath("config", "acme", "account", name)
}

// ListAccounts returns the names of all ACME accounts
func (c *Client) ListAccounts(ctx context.Context) ([]string, error) {
	resp, err := c.api.Get(ctx, "/config/acme/account")
	if err != nil {
		return nil, fmt.Errorf("failed to list ACME accounts: %w", err)
	}

	var entries []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(resp.Data, &entries); err != nil {
		return nil, fmt.Errorf("failed to unmarshal ACME accounts: %w", err)
	}

	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name)
	}

	return names, nil
}

// GetAccount returns an ACME account by name
func (c *Client) GetAccount(ctx context.Context, name string) (*Account, error) {
	resp, err := c.api.Get(ctx, accountPath(name))
	if err != nil {
		return nil, fmt.Errorf("failed to get ACME account %s: %w", name, err)
	}

	var raw accountResponse
	if err := json.Unmarshal(resp.Data, &raw); err != nil {
		return nil, fmt.Errorf("failed to unmarshal ACME account %s: %w", name, err)
	}

	contact := make([]string, 0, len(raw.Account.Contact))
	for _, c := range raw.Account.Contact {
		contact = append(contact, strings.TrimPrefix(c, "mailto:"))
	}

	return &Account{
		Name:      name,
		Directory: raw.Directory,
		Location:  raw.Location,
		TOS:       raw.TOS,
		Status:    raw.Account.Status,
		Contact:   contact,
	}, nil
}

// CreateAccount registers an ACME account and waits for the registration task
func (c *Client) CreateAccount(ctx context.Context, req CreateAccountRequest) error {
	if req.Name == "" {
		return fmt.Errorf("ACME account name is required")
	}
	if req.Contact == "" {
		return fmt.Errorf("ACME account contact is required")
	}

	body := map[string]interface{}{
		"name":    req.Name,
		"contact": req.Contact,
	}
	if req.Directory != "" {
		body["directory"] = req.Directory
	}
	if req.TOSURL != "" {
		body["tos_url"] = req.TOSURL
	}
	if req.EABKid != "" {
		body["eab_kid"] = req.EABKid
	}
	if req.EABHMACKey != "" {
		body["eab_hmac_key"] = req.EABHMACKey
	}

	var err error
	for attempt := 1; attempt <= accountRegisterAttempts; attempt++ {
		err = c.registerAccount(ctx, body)
		if err == nil || !isMalformedAccountKey(err) {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("failed to create ACME account %s: %w", req.Name, err)
	}

	return nil
}

// accountRegisterAttempts bounds the retries for isMalformedAccountKey.
const accountRegisterAttempts = 5

// registerAccount starts one registration and waits for its task.
func (c *Client) registerAccount(ctx context.Context, body map[string]interface{}) error {
	resp, err := c.api.Post(ctx, "/config/acme/account", body)
	if err != nil {
		return err
	}

	return c.waitForResponseTask(ctx, resp, taskNode, accountTaskTimeout)
}

// isMalformedAccountKey reports whether a registration failed because the
// ACME server rejected the JWK of the freshly generated account key with
// "invalid EC public key, wrong length for x/y": for some random keys PBS
// sends an EC coordinate shorter than the curve size (presumably with leading
// zero bytes stripped), which go-jose based servers (Pebble, Boulder) refuse.
// PBS stores no account in that case and generates a new key on every
// attempt, so retrying succeeds.
func isMalformedAccountKey(err error) bool {
	return strings.Contains(err.Error(), "invalid EC public key")
}

// UpdateAccountContact updates the contact (comma-separated email addresses)
// of an ACME account
func (c *Client) UpdateAccountContact(ctx context.Context, name, contact string) error {
	resp, err := c.api.Put(ctx, accountPath(name), map[string]interface{}{"contact": contact})
	if err != nil {
		return fmt.Errorf("failed to update ACME account %s: %w", name, err)
	}

	if err := c.waitForResponseTask(ctx, resp, taskNode, accountTaskTimeout); err != nil {
		return fmt.Errorf("failed to update ACME account %s: %w", name, err)
	}

	return nil
}

// DeleteAccount deactivates an ACME account and removes it from PBS. With
// force the local account data is removed even if the ACME server refuses
// the deactivation.
func (c *Client) DeleteAccount(ctx context.Context, name string, force bool) error {
	path := accountPath(name)
	if force {
		path += "?force=1"
	}

	resp, err := c.api.Delete(ctx, path)
	if err != nil {
		return fmt.Errorf("failed to delete ACME account %s: %w", name, err)
	}

	if err := c.waitForResponseTask(ctx, resp, taskNode, accountTaskTimeout); err != nil {
		return fmt.Errorf("failed to delete ACME account %s: %w", name, err)
	}

	return nil
}
