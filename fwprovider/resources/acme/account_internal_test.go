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

func TestAccountContactRegex(t *testing.T) {
	t.Parallel()

	for _, s := range []string{"admin@example.com", "a.b+c@sub.example.org", "x@localhost"} {
		if !accountContactRegex.MatchString(s) {
			t.Errorf("%q should be a valid contact", s)
		}
	}

	// PBS splits the contact string on ' ', ';', ',' and NUL: any of them
	// would turn one address into several and cause a perpetual diff.
	for _, s := range []string{
		"", "admin", "@example.com", "admin@", "a@b@c",
		"a@b.com,c@d.com", "a@b.com;c@d.com", "a@b.com c@d.com", "a@b.com\x00c@d.com", "a@b.com\n",
	} {
		if accountContactRegex.MatchString(s) {
			t.Errorf("%q should be rejected", s)
		}
	}
}

func TestAccountNameRegex(t *testing.T) {
	t.Parallel()

	for _, s := range []string{"default", "_x", "le-staging.1"} {
		if !accountNameRegex.MatchString(s) {
			t.Errorf("%q should be a valid name", s)
		}
	}
	for _, s := range []string{"", "-x", ".x", "a b", "a/b"} {
		if accountNameRegex.MatchString(s) {
			t.Errorf("%q should be rejected", s)
		}
	}
}

func TestAccountContactString(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	list, _ := types.ListValueFrom(ctx, types.StringType, []string{"a@example.com", "b@example.com"})

	got, diags := accountContactString(ctx, list)
	if diags.HasError() {
		t.Fatalf("accountContactString: %v", diags)
	}
	if want := "a@example.com,b@example.com"; got != want {
		t.Errorf("accountContactString() = %q, want %q", got, want)
	}
}

func TestAccountSetStateDefaults(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	m := accountResourceModel{
		TOSURL:     types.StringValue("https://old.example/tos"),
		EABKid:     types.StringValue("kid"),
		EABHMACKey: types.StringValue("hmac"),
	}

	// PBS omits directory and tos when they are not set.
	diags := (&accountResource{}).setState(ctx, &pbsacme.Account{
		Name:     "acct",
		Location: "https://ca.example/acct/1",
		Status:   "valid",
		Contact:  []string{"a@example.com"},
	}, &m)
	if diags.HasError() {
		t.Fatalf("setState: %v", diags)
	}

	if got := m.Directory.ValueString(); got != accountDefaultDirectory {
		t.Errorf("absent directory = %q, want default %q", got, accountDefaultDirectory)
	}
	if !m.TOSURL.IsNull() {
		t.Errorf("absent tos must map to null tos_url, got %s", m.TOSURL)
	}
	if m.EABKid.ValueString() != "kid" || m.EABHMACKey.ValueString() != "hmac" {
		t.Errorf("write-only EAB values must be kept, got kid=%s hmac=%s", m.EABKid, m.EABHMACKey)
	}

	var contact []string
	m.Contact.ElementsAs(ctx, &contact, false)
	if len(contact) != 1 || contact[0] != "a@example.com" {
		t.Errorf("contact = %v", contact)
	}

	diags = (&accountResource{}).setState(ctx, &pbsacme.Account{
		Name:      "acct",
		Directory: "https://pebble:14000/dir",
		TOS:       "data:text/plain,tos",
	}, &m)
	if diags.HasError() {
		t.Fatalf("setState: %v", diags)
	}
	if m.Directory.ValueString() != "https://pebble:14000/dir" || m.TOSURL.ValueString() != "data:text/plain,tos" {
		t.Errorf("directory/tos not copied: %s %s", m.Directory, m.TOSURL)
	}
}
