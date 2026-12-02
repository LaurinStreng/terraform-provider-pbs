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

func TestStringOrNull(t *testing.T) {
	t.Parallel()

	if !stringOrNull("").IsNull() {
		t.Error(`stringOrNull("") must be null`)
	}
	if got := stringOrNull("x"); got.IsNull() || got.ValueString() != "x" {
		t.Errorf(`stringOrNull("x") = %s`, got)
	}
}

func TestPluginToSummaryDefaults(t *testing.T) {
	t.Parallel()

	// The built-in standalone plugin has no api, PBS omits defaults.
	m := pluginToSummary(&pbsacme.Plugin{ID: "standalone", Type: "standalone"})
	if m.PluginID.ValueString() != "standalone" || m.Type.ValueString() != "standalone" {
		t.Errorf("id/type = %s/%s", m.PluginID, m.Type)
	}
	if !m.API.IsNull() {
		t.Errorf("absent api must be null, got %s", m.API)
	}
	if m.Disable.IsNull() || m.Disable.ValueBool() {
		t.Errorf("absent disable = %s, want false", m.Disable)
	}
	if m.ValidationDelay.ValueInt64() != defaultValidationDelay {
		t.Errorf("absent validation-delay = %s, want %d", m.ValidationDelay, defaultValidationDelay)
	}

	delay := 0
	m = pluginToSummary(&pbsacme.Plugin{ID: "cf", Type: "dns", API: "cf", Disable: true, ValidationDelay: &delay})
	if m.API.ValueString() != "cf" || !m.Disable.ValueBool() || m.ValidationDelay.ValueInt64() != 0 {
		t.Errorf("explicit values not copied: %+v", m)
	}
}
