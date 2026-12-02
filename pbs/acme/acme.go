/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

// Package acme provides API client functionality for PBS ACME accounts,
// challenge plugins, the node ACME configuration and certificates.
package acme

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/LaurinStreng/terraform-provider-pbs/pbs/api"
)

const (
	// taskNode is the node used to poll config-level tasks (account
	// registration etc.). PBS accepts "localhost" for the local node.
	taskNode = "localhost"

	accountTaskTimeout     = 5 * time.Minute
	certificateTaskTimeout = 10 * time.Minute

	taskPollInterval = 2 * time.Second
)

// Client represents the ACME API client
type Client struct {
	api *api.Client
}

// NewClient creates a new ACME API client
func NewClient(apiClient *api.Client) *Client {
	return &Client{api: apiClient}
}

// Directory is a known ACME directory endpoint (GET /config/acme/directories)
type Directory struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// ListDirectories returns the ACME directories PBS knows by name
func (c *Client) ListDirectories(ctx context.Context) ([]Directory, error) {
	resp, err := c.api.Get(ctx, "/config/acme/directories")
	if err != nil {
		return nil, fmt.Errorf("failed to list ACME directories: %w", err)
	}

	var dirs []Directory
	if err := json.Unmarshal(resp.Data, &dirs); err != nil {
		return nil, fmt.Errorf("failed to unmarshal ACME directories: %w", err)
	}

	return dirs, nil
}

// GetTOS returns the terms of service URL of an ACME directory. An empty
// directory means the PBS default (Let's Encrypt v2). Returns "" when the
// directory has no terms of service.
func (c *Client) GetTOS(ctx context.Context, directory string) (string, error) {
	path := "/config/acme/tos"
	if directory != "" {
		path += "?directory=" + url.QueryEscape(directory)
	}

	resp, err := c.api.Get(ctx, path)
	if err != nil {
		return "", fmt.Errorf("failed to get ACME terms of service: %w", err)
	}

	if isNull(resp.Data) {
		return "", nil
	}

	var tos string
	if err := json.Unmarshal(resp.Data, &tos); err != nil {
		return "", fmt.Errorf("failed to unmarshal ACME terms of service: %w", err)
	}

	return tos, nil
}

// isNull reports whether a response's data is absent or JSON null.
func isNull(data json.RawMessage) bool {
	s := strings.TrimSpace(string(data))
	return s == "" || s == "null"
}

// waitForResponseTask waits for the worker task when a response carries a
// UPID. Responses with null (or any non-UPID) data are treated as completed
// synchronously.
func (c *Client) waitForResponseTask(ctx context.Context, resp *api.APIResponse, node string, timeout time.Duration) error {
	if resp == nil || isNull(resp.Data) {
		return nil
	}

	var upid string
	if err := json.Unmarshal(resp.Data, &upid); err != nil || !strings.HasPrefix(upid, "UPID:") {
		return nil
	}

	return c.waitForTask(ctx, node, upid, timeout)
}

// waitForTask polls a task until it stops. Unlike api.Client.WaitForTask it
// tolerates transient errors while polling: ordering or renewing a
// certificate restarts the PBS proxy, so the API is briefly unreachable.
func (c *Client) waitForTask(ctx context.Context, node, upid string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error

	for time.Now().Before(deadline) {
		status, err := c.api.GetTaskStatus(ctx, node, upid)
		switch {
		case err != nil:
			if !isTransient(err) {
				return fmt.Errorf("failed to check task %s: %w", upid, err)
			}
			lastErr = err
		case status.Status == "running":
			// keep polling
		case status.Status == "stopped":
			if status.GetExitCode() == 0 {
				return nil
			}
			if msg, ok := status.ExitCode.(string); ok && msg != "" {
				return fmt.Errorf("task %s failed: %s", upid, msg)
			}
			return fmt.Errorf("task %s failed with exit code %d", upid, status.GetExitCode())
		default:
			return fmt.Errorf("task %s has unknown status %q", upid, status.Status)
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for task %s: %w", upid, ctx.Err())
		case <-time.After(taskPollInterval):
		}
	}

	if lastErr != nil {
		return fmt.Errorf("task %s did not complete within %v (last error: %w)", upid, timeout, lastErr)
	}
	return fmt.Errorf("task %s did not complete within %v", upid, timeout)
}

// isTransient reports whether a polling error is likely caused by the PBS
// proxy restarting (connection refused/reset, bad gateway, ...).
func isTransient(err error) bool {
	msg := strings.ToLower(err.Error())
	// A certificate the client does not trust will not start working by
	// retrying; fail fast instead of polling until the timeout.
	if strings.Contains(msg, "x509:") || strings.Contains(msg, "tls: failed to verify certificate") {
		return false
	}
	for _, s := range []string{
		"failed to execute request",
		"connection refused",
		"connection reset",
		"eof",
		"status 502",
		"status 503",
		"status 504",
	} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}
