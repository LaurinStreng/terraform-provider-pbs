/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package acme

import (
	"testing"

	pbsacme "github.com/LaurinStreng/terraform-provider-pbs/pbs/acme"
)

func TestCertificateIsSelfSigned(t *testing.T) {
	t.Parallel()

	pbsName := "O = Proxmox Backup Server, OU = 1A2B3C, CN = pbs"

	tests := []struct {
		name string
		info pbsacme.CertificateInfo
		want bool
	}{
		{
			name: "PBS self-signed",
			info: pbsacme.CertificateInfo{Issuer: pbsName, Subject: pbsName},
			want: true,
		},
		{
			name: "self-signed with surrounding whitespace",
			info: pbsacme.CertificateInfo{Issuer: pbsName + " ", Subject: " " + pbsName},
			want: true,
		},
		{
			name: "Pebble certificate with empty subject",
			info: pbsacme.CertificateInfo{Issuer: "CN = Pebble Intermediate CA 3b1d4a", Subject: ""},
			want: false,
		},
		{
			name: "Let's Encrypt certificate with CN subject",
			info: pbsacme.CertificateInfo{Issuer: "C = US, O = Let's Encrypt, CN = R11", Subject: "CN = pbs.example.com"},
			want: false,
		},
		{
			name: "no issuer",
			info: pbsacme.CertificateInfo{},
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := certificateIsSelfSigned(&tt.info); got != tt.want {
				t.Errorf("certificateIsSelfSigned(issuer=%q, subject=%q) = %t, want %t", tt.info.Issuer, tt.info.Subject, got, tt.want)
			}
		})
	}
}

func TestCertificateFindProxy(t *testing.T) {
	t.Parallel()

	infos := []pbsacme.CertificateInfo{
		{Filename: "proxy.key"},
		{Filename: pbsacme.ProxyCertificateFilename, Fingerprint: "AA"},
	}

	if got := certificateFindProxy(infos); got == nil || got.Fingerprint != "AA" {
		t.Errorf("certificateFindProxy() = %+v, want the proxy.pem entry", got)
	}

	if got := certificateFindProxy(infos[:1]); got != nil {
		t.Errorf("certificateFindProxy() without proxy.pem = %+v, want nil", got)
	}
}

func TestCertificateFormatTime(t *testing.T) {
	t.Parallel()

	if got := certificateFormatTime(0); got != "" {
		t.Errorf("certificateFormatTime(0) = %q, want empty", got)
	}

	if got, want := certificateFormatTime(1767225600), "2026-01-01T00:00:00Z"; got != want {
		t.Errorf("certificateFormatTime() = %q, want %q", got, want)
	}
}
