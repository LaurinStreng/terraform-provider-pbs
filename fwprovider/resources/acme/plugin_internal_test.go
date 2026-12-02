/*
 * This Source Code Form is subject to the terms of the Mozilla Public
 * License, v. 2.0. If a copy of the MPL was not distributed with this
 * file, You can obtain one at https://mozilla.org/MPL/2.0/.
 */

package acme

import (
	"context"
	"encoding/base64"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"

	pbsacme "github.com/LaurinStreng/terraform-provider-pbs/pbs/acme"
)

func TestPluginDataRegexes(t *testing.T) {
	t.Parallel()

	for _, k := range []string{"CF_Token", "a b", "X-1"} {
		if !pluginDataKeyRegex.MatchString(k) {
			t.Errorf("key %q should be valid", k)
		}
	}
	for _, k := range []string{"", "A=B", "A\nB", "A\r"} {
		if pluginDataKeyRegex.MatchString(k) {
			t.Errorf("key %q should be rejected", k)
		}
	}

	for _, v := range []string{"", "a=b==", "https://x.example/?a=1&b=2"} {
		if !pluginDataValueRegex.MatchString(v) {
			t.Errorf("value %q should be valid", v)
		}
	}
	for _, v := range []string{"a\nb", "a\r"} {
		if pluginDataValueRegex.MatchString(v) {
			t.Errorf("value %q should be rejected", v)
		}
	}
}

func TestPluginIDRegex(t *testing.T) {
	t.Parallel()

	for _, s := range []string{"cf", "_dns", "my.plugin-1"} {
		if !pluginIDRegex.MatchString(s) {
			t.Errorf("%q should be valid", s)
		}
	}
	for _, s := range []string{"", "-x", "a b", "a/b"} {
		if pluginIDRegex.MatchString(s) {
			t.Errorf("%q should be rejected", s)
		}
	}
}

func TestPluginRequestFromModel(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	data, _ := types.MapValueFrom(ctx, types.StringType, map[string]string{"B": "2", "A": "1="})
	m := pluginResourceModel{
		PluginID:        types.StringValue("cf"),
		API:             types.StringValue("cf"),
		Data:            data,
		ValidationDelay: types.Int64Value(0),
		Disable:         types.BoolValue(true),
	}

	req, diags := pluginRequestFromModel(ctx, &m)
	if diags.HasError() {
		t.Fatalf("pluginRequestFromModel: %v", diags)
	}

	raw, err := base64.StdEncoding.DecodeString(req.Data)
	if err != nil {
		t.Fatalf("data must be standard base64 with padding: %v", err)
	}
	if got, want := string(raw), "A=1=\nB=2\n"; got != want {
		t.Errorf("decoded data = %q, want %q", got, want)
	}
	if req.ID != "cf" || req.API != "cf" || req.Disable == nil || !*req.Disable || req.ValidationDelay == nil || *req.ValidationDelay != 0 {
		t.Errorf("unexpected request %+v", req)
	}
}

func TestPluginSetStateDefaults(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	var m pluginResourceModel

	// PBS omits disable=false and the default validation delay, and
	// returns the data decoded.
	diags := pluginSetState(ctx, &pbsacme.Plugin{
		ID:     "cf",
		Type:   "dns",
		API:    "cf",
		Data:   "CF_Token=x\nCF_Account_ID=y\n",
		Digest: "abc",
	}, &m)
	if diags.HasError() {
		t.Fatalf("pluginSetState: %v", diags)
	}

	if m.ValidationDelay.ValueInt64() != pluginDefaultValidationDelay {
		t.Errorf("absent validation-delay = %d, want %d", m.ValidationDelay.ValueInt64(), pluginDefaultValidationDelay)
	}
	if m.Disable.IsNull() || m.Disable.ValueBool() {
		t.Errorf("absent disable = %s, want false", m.Disable)
	}
	if m.PluginID.ValueString() != "cf" || m.API.ValueString() != "cf" || m.Digest.ValueString() != "abc" {
		t.Errorf("unexpected model %+v", m)
	}

	data := map[string]string{}
	m.Data.ElementsAs(ctx, &data, false)
	if len(data) != 2 || data["CF_Token"] != "x" || data["CF_Account_ID"] != "y" {
		t.Errorf("data = %v", data)
	}

	delay := 0
	diags = pluginSetState(ctx, &pbsacme.Plugin{ID: "cf", API: "cf", Data: "A=b", ValidationDelay: &delay, Disable: true}, &m)
	if diags.HasError() {
		t.Fatalf("pluginSetState: %v", diags)
	}
	if m.ValidationDelay.ValueInt64() != 0 || !m.Disable.ValueBool() {
		t.Errorf("explicit values not copied: delay=%s disable=%s", m.ValidationDelay, m.Disable)
	}

	if diags := pluginSetState(ctx, &pbsacme.Plugin{ID: "cf", Data: "garbage"}, &m); !diags.HasError() {
		t.Error("undecodable data must be an error")
	}
}
