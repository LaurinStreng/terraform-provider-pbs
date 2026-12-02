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
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LaurinStreng/terraform-provider-pbs/pbs/api"
)

func TestEncodePluginData(t *testing.T) {
	got := EncodePluginData(map[string]string{"CF_Token": "x", "CF_Account_ID": "abc"})
	raw, err := base64.StdEncoding.DecodeString(got)
	require.NoError(t, err)
	assert.Equal(t, "CF_Account_ID=abc\nCF_Token=x\n", string(raw), "lines sorted by key")

	assert.Empty(t, EncodePluginData(nil))
	assert.Empty(t, EncodePluginData(map[string]string{}))
}

func TestEncodePluginDataUsesPadding(t *testing.T) {
	// "A=b\n" is 4 bytes -> needs padding in standard base64.
	got := EncodePluginData(map[string]string{"A": "b"})
	assert.Equal(t, "QT1iCg==", got)
}

func TestPluginDataRoundTrip(t *testing.T) {
	cases := []map[string]string{
		{"CF_Token": "x"},
		{"A": "b"},       // two padding chars
		{"AB": "cd"},     // one padding char
		{"ABC": "defgh"}, // no padding
		{"TOKEN": "a=b==c"},
		{"KEY": ""},
		{"URL": "https://example.com/?a=1&b=2", "USER": "ü-ñ"},
		{},
	}
	for _, in := range cases {
		got, err := DecodePluginData(EncodePluginData(in))
		require.NoError(t, err)
		assert.Equal(t, in, got)
	}
}

func TestDecodePluginDataPlain(t *testing.T) {
	// PBS returns the data decoded on GET.
	got, err := DecodePluginData("CF_Token=x\nCF_Account_ID=abc\n")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"CF_Token": "x", "CF_Account_ID": "abc"}, got)

	got, err = DecodePluginData("CF_Token=x")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"CF_Token": "x"}, got)

	got, err = DecodePluginData("TOKEN=a=b==\r\n\nOTHER=1")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"TOKEN": "a=b==", "OTHER": "1"}, got)
}

func TestDecodePluginDataVariants(t *testing.T) {
	text := "A=b\n"
	want := map[string]string{"A": "b"}
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	} {
		got, err := DecodePluginData(enc.EncodeToString([]byte(text)))
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}
}

func TestDecodePluginDataEmpty(t *testing.T) {
	for _, s := range []string{"", "  ", "\n"} {
		got, err := DecodePluginData(s)
		require.NoError(t, err)
		assert.Empty(t, got)
	}
}

func TestDecodePluginDataInvalid(t *testing.T) {
	_, err := DecodePluginData("no-equals-sign")
	assert.Error(t, err)

	_, err = DecodePluginData("=value")
	assert.Error(t, err)
}

func TestParseDomain(t *testing.T) {
	cases := []struct {
		in   string
		want DomainConfig
	}{
		{"domain=pbs.example.com", DomainConfig{Domain: "pbs.example.com"}},
		{"pbs.example.com", DomainConfig{Domain: "pbs.example.com"}},
		{"domain=pbs.example.com,plugin=cf", DomainConfig{Domain: "pbs.example.com", Plugin: "cf"}},
		{"pbs.example.com,alias=_acme.other.org,plugin=cf", DomainConfig{Domain: "pbs.example.com", Alias: "_acme.other.org", Plugin: "cf"}},
		{"plugin=cf,alias=a.example,domain=pbs.example.com", DomainConfig{Domain: "pbs.example.com", Alias: "a.example", Plugin: "cf"}},
		{"domain=pbs.example.com,alias=a.example", DomainConfig{Domain: "pbs.example.com", Alias: "a.example"}},
	}
	for _, tc := range cases {
		got, err := ParseDomain(tc.in)
		require.NoError(t, err, tc.in)
		assert.Equal(t, tc.want, *got, tc.in)
	}
}

func TestParseDomainErrors(t *testing.T) {
	for _, in := range []string{"", "plugin=cf", "domain=x,foo=bar"} {
		_, err := ParseDomain(in)
		assert.Error(t, err, in)
	}
}

func TestFormatDomain(t *testing.T) {
	assert.Equal(t, "domain=pbs.example.com", FormatDomain(DomainConfig{Domain: "pbs.example.com"}))
	assert.Equal(t, "domain=pbs.example.com,plugin=cf", FormatDomain(DomainConfig{Domain: "pbs.example.com", Plugin: "cf"}))
	assert.Equal(t, "domain=pbs.example.com,alias=a.example", FormatDomain(DomainConfig{Domain: "pbs.example.com", Alias: "a.example"}))
	assert.Equal(t, "domain=pbs.example.com,alias=a.example,plugin=cf",
		FormatDomain(DomainConfig{Domain: "pbs.example.com", Alias: "a.example", Plugin: "cf"}))
}

func TestDomainRoundTrip(t *testing.T) {
	for _, d := range []DomainConfig{
		{Domain: "pbs.example.com"},
		{Domain: "pbs.example.com", Plugin: "cf"},
		{Domain: "pbs.example.com", Alias: "_acme-challenge.other.org"},
		{Domain: "pbs.example.com", Alias: "a.example", Plugin: "my_plugin-1"},
	} {
		got, err := ParseDomain(FormatDomain(d))
		require.NoError(t, err)
		assert.Equal(t, d, *got)
	}
}

func TestAccountProp(t *testing.T) {
	assert.Equal(t, "account=default", FormatAccountProp("default"))
	assert.Equal(t, "default", ParseAccountProp("account=default"))
	assert.Equal(t, "default", ParseAccountProp("default"))
	assert.Equal(t, "my-acc.1", ParseAccountProp(" account=my-acc.1 "))
	assert.Equal(t, "", ParseAccountProp(""))
	assert.Equal(t, "", ParseAccountProp("other=x"))

	for _, name := range []string{"default", "le_staging", "a.b-c"} {
		assert.Equal(t, name, ParseAccountProp(FormatAccountProp(name)))
	}
}

func TestIsNull(t *testing.T) {
	assert.True(t, isNull(nil))
	assert.True(t, isNull([]byte("null")))
	assert.True(t, isNull([]byte(" null ")))
	assert.False(t, isNull([]byte(`"UPID:x"`)))
}

func TestIsTransient(t *testing.T) {
	transient := []string{
		`failed to get task status: failed to execute request: dial tcp 127.0.0.1:8007: connect: connection refused`,
		`failed to get task status: failed to execute request: read tcp: connection reset by peer`,
		`failed to get task status: failed to execute request: Get "https://pbs:8007/...": EOF`,
		`failed to get task status: API request failed with status 502: Bad Gateway`,
		`failed to get task status: API request failed with status 503: Service Unavailable`,
		`failed to get task status: API request failed with status 504: Gateway Timeout`,
	}
	for _, msg := range transient {
		assert.True(t, isTransient(errors.New(msg)), msg)
	}

	permanent := []string{
		`failed to get task status: API request failed with status 400: {"errors":{"upid":"unable to parse UPID"}}`,
		`failed to get task status: API request failed with status 401: authentication failure`,
		`failed to get task status: API request failed with status 403: permission check failed`,
		`failed to get task status: API request failed with status 500: no such task`,
		`failed to get task status: failed to unmarshal task status: invalid character`,
		// Untrusted certificates do not fix themselves; these also contain
		// "failed to execute request", which alone would count as transient.
		`failed to get task status: failed to execute request: Get "https://pbs:8007/...": tls: failed to verify certificate: x509: certificate signed by unknown authority`,
		`failed to get task status: failed to execute request: Get "https://pbs:8007/...": x509: certificate has expired or is not yet valid`,
		`failed to get task status: failed to execute request: Get "https://10.0.0.1:8007/...": x509: certificate is valid for pbs, not 10.0.0.1`,
		`failed to get task status: failed to execute request: Get "https://pbs:8007/...": TLS: Failed To Verify Certificate: EOF`,
	}
	for _, msg := range permanent {
		assert.False(t, isTransient(errors.New(msg)), msg)
	}
}

func TestIsMalformedAccountKey(t *testing.T) {
	for _, msg := range []string{
		`task UPID:pbs:...:acme-register:a:admin@pbs: failed: urn:ietf:params:acme:error:malformed: Parse error reading JWS: failed to unmarshal JWK: go-jose/go-jose: invalid EC public key, wrong length for y`,
		`task UPID:pbs:...:acme-register:a:admin@pbs: failed: urn:ietf:params:acme:error:malformed: Parse error reading JWS: failed to unmarshal JWK: go-jose/go-jose: invalid EC public key, wrong length for x`,
	} {
		assert.True(t, isMalformedAccountKey(errors.New(msg)), msg)
	}

	for _, msg := range []string{
		`task UPID:pbs:...:acme-register:a:admin@pbs: failed: urn:ietf:params:acme:error:malformed: must agree to terms of service`,
		`task UPID:pbs:...:acme-register:a:admin@pbs: failed: account 'a' already exists`,
		`API request failed with status 400: {"errors":{"contact":"value does not match the regex pattern"}}`,
	} {
		assert.False(t, isMalformedAccountKey(errors.New(msg)), msg)
	}
}

func TestWaitForResponseTaskWithoutUPID(t *testing.T) {
	// Responses without a UPID complete synchronously; the API client is
	// never used, so a Client without one must not be touched.
	c := &Client{}
	ctx := context.Background()

	for _, data := range []string{"", "null", " null ", `"not-a-upid"`, `{"foo":1}`, `42`} {
		err := c.waitForResponseTask(ctx, &api.APIResponse{Data: json.RawMessage(data)}, taskNode, time.Second)
		assert.NoError(t, err, data)
	}
	assert.NoError(t, c.waitForResponseTask(ctx, nil, taskNode, time.Second))
}

func TestForceBody(t *testing.T) {
	assert.Equal(t, map[string]interface{}{}, forceBody(false))
	assert.Equal(t, map[string]interface{}{"force": true}, forceBody(true))
}

// nodeACMEKeys are the only node config keys SetNodeACMEConfig may touch.
var nodeACMEKeys = []string{"acme", "acmedomain0", "acmedomain1", "acmedomain2", "acmedomain3", "acmedomain4"}

func TestNodeACMEConfigBody(t *testing.T) {
	var cfg NodeACMEConfig
	cfg.Account = "acct"
	cfg.Digest = "0123456789abcdef"
	cfg.Domains[0] = &DomainConfig{Domain: "a.example.com"}
	cfg.Domains[2] = &DomainConfig{Domain: "c.example.com", Alias: "alias.example.net", Plugin: "cf"}
	cfg.Domains[3] = &DomainConfig{} // empty domain counts as unset

	body := nodeACMEConfigBody(cfg)
	assert.Equal(t, map[string]interface{}{
		"acme":        "account=acct",
		"acmedomain0": "domain=a.example.com",
		"acmedomain2": "domain=c.example.com,alias=alias.example.net,plugin=cf",
		"delete":      []string{"acmedomain1", "acmedomain3", "acmedomain4"},
	}, body)
	assert.NotContains(t, body, "digest", "the digest must never be sent")
}

func TestNodeACMEConfigBodyEmptyOnlyDeletesACMEKeys(t *testing.T) {
	body := nodeACMEConfigBody(NodeACMEConfig{})
	assert.Equal(t, map[string]interface{}{"delete": nodeACMEKeys}, body)
}

func TestNodeACMEConfigBodyFull(t *testing.T) {
	var cfg NodeACMEConfig
	cfg.Account = "acct"
	for i := range cfg.Domains {
		cfg.Domains[i] = &DomainConfig{Domain: "d.example.com"}
	}

	body := nodeACMEConfigBody(cfg)
	assert.NotContains(t, body, "delete", "nothing to delete when every key is set")
	for k := range body {
		assert.Contains(t, nodeACMEKeys, k)
	}
	assert.Len(t, body, len(nodeACMEKeys))
}

func TestPluginUpdateBody(t *testing.T) {
	disable := true
	delay := 0
	body := pluginUpdateBody(PluginRequest{
		ID:              "ignored",
		API:             "cf",
		Data:            "QT1iCg==",
		Disable:         &disable,
		ValidationDelay: &delay,
	}, nil)
	assert.Equal(t, map[string]interface{}{
		"api":              "cf",
		"data":             "QT1iCg==",
		"disable":          true,
		"validation-delay": 0, // zero is a real value and must be sent
	}, body)

	body = pluginUpdateBody(PluginRequest{API: "cf", Data: "QT1iCg=="}, []string{"disable", "validation-delay"})
	assert.Equal(t, map[string]interface{}{
		"api":    "cf",
		"data":   "QT1iCg==",
		"delete": []string{"disable", "validation-delay"},
	}, body)
	assert.NotContains(t, body, "digest")
	assert.NotContains(t, body, "id")
}

func TestDecodePluginDataPlainThatLooksLikeBase64(t *testing.T) {
	// Valid base64 whose decoded text is not KEY=VALUE falls back to the
	// plain interpretation.
	got, err := DecodePluginData("AB==")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"AB": "="}, got)

	got, err = DecodePluginData("ABC=")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"ABC": ""}, got)
}

func TestDecodePluginDataPBSStorageEncoding(t *testing.T) {
	// PBS stores the data as URL-safe base64 without padding and returns
	// it undecoded if it cannot decode it.
	text := "TOKEN=a+b/c?\nURL=https://x.example/?q=1\n"
	got, err := DecodePluginData(base64.RawURLEncoding.EncodeToString([]byte(text)))
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"TOKEN": "a+b/c?", "URL": "https://x.example/?q=1"}, got)
}

func TestParseDomainWhitespace(t *testing.T) {
	got, err := ParseDomain(" domain=pbs.example.com , plugin=cf ,")
	require.NoError(t, err)
	assert.Equal(t, DomainConfig{Domain: "pbs.example.com", Plugin: "cf"}, *got)
}

func TestParseAccountPropIgnoresOtherKeys(t *testing.T) {
	assert.Equal(t, "acct", ParseAccountProp("foo=bar,account=acct"))
	assert.Equal(t, "acct", ParseAccountProp(",account=acct"))
}
