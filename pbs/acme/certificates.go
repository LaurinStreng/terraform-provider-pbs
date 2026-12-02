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

	"github.com/LaurinStreng/terraform-provider-pbs/pbs/api"
)

// ProxyCertificateFilename is the filename of the certificate the PBS proxy
// serves, as reported by GetCertificateInfo.
const ProxyCertificateFilename = "proxy.pem"

// CertificateInfo describes a node certificate (GET /nodes/{node}/certificates/info)
type CertificateInfo struct {
	Filename      string   `json:"filename"`
	Fingerprint   string   `json:"fingerprint,omitempty"`
	Issuer        string   `json:"issuer"`
	Subject       string   `json:"subject"`
	PEM           string   `json:"pem,omitempty"`
	PublicKeyType string   `json:"public-key-type"`
	NotBefore     int64    `json:"notbefore,omitempty"`
	NotAfter      int64    `json:"notafter,omitempty"`
	SAN           []string `json:"san,omitempty"`
	PublicKeyBits int      `json:"public-key-bits,omitempty"`
}

// GetCertificateInfo returns the certificates of a node
func (c *Client) GetCertificateInfo(ctx context.Context, node string) ([]CertificateInfo, error) {
	resp, err := c.api.Get(ctx, api.BuildPath("nodes", node, "certificates", "info"))
	if err != nil {
		return nil, fmt.Errorf("failed to get certificate info of node %s: %w", node, err)
	}

	var infos []CertificateInfo
	if err := json.Unmarshal(resp.Data, &infos); err != nil {
		return nil, fmt.Errorf("failed to unmarshal certificate info of node %s: %w", node, err)
	}

	return infos, nil
}

func acmeCertificatePath(node string) string {
	return api.BuildPath("nodes", node, "certificates", "acme", "certificate")
}

// OrderCertificate orders a new ACME certificate for the node's configured
// domains and waits for the order task. PBS restarts its proxy afterwards.
func (c *Client) OrderCertificate(ctx context.Context, node string, force bool) error {
	resp, err := c.api.Post(ctx, acmeCertificatePath(node), forceBody(force))
	if err != nil {
		return fmt.Errorf("failed to order ACME certificate for node %s: %w", node, err)
	}

	if err := c.waitForResponseTask(ctx, resp, node, certificateTaskTimeout); err != nil {
		return fmt.Errorf("failed to order ACME certificate for node %s: %w", node, err)
	}

	return nil
}

// RenewCertificate renews the node's ACME certificate if it is due (or
// always with force) and waits for the renewal task.
func (c *Client) RenewCertificate(ctx context.Context, node string, force bool) error {
	resp, err := c.api.Put(ctx, acmeCertificatePath(node), forceBody(force))
	if err != nil {
		return fmt.Errorf("failed to renew ACME certificate for node %s: %w", node, err)
	}

	if err := c.waitForResponseTask(ctx, resp, node, certificateTaskTimeout); err != nil {
		return fmt.Errorf("failed to renew ACME certificate for node %s: %w", node, err)
	}

	return nil
}

// DeleteCustomCertificate deletes the node's current certificate; PBS
// regenerates a self-signed one.
func (c *Client) DeleteCustomCertificate(ctx context.Context, node string) error {
	resp, err := c.api.Delete(ctx, api.BuildPath("nodes", node, "certificates", "custom"))
	if err != nil {
		return fmt.Errorf("failed to delete custom certificate of node %s: %w", node, err)
	}

	if err := c.waitForResponseTask(ctx, resp, node, certificateTaskTimeout); err != nil {
		return fmt.Errorf("failed to delete custom certificate of node %s: %w", node, err)
	}

	return nil
}

func forceBody(force bool) map[string]interface{} {
	body := map[string]interface{}{}
	if force {
		body["force"] = true
	}
	return body
}
