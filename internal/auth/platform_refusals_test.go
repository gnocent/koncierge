package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/store"
)

// audited returns the audit lines of an action, newest first.
func (r *platformRig) audited(action string) []store.AuditEntry {
	r.t.Helper()
	all, err := r.st.Audits(context.Background(), 500, 0)
	if err != nil {
		r.t.Fatal(err)
	}
	var out []store.AuditEntry
	for _, e := range all {
		if e.Action == action {
			out = append(out, e)
		}
	}
	return out
}

// With the secret of an access, from an address that it allows, a person who cannot be represented
// (unknown, in none of the groups) is refused; whoever reads the audit trail must be able to see
// that the secret is being used to ask who is in the groups, once per person and per access in a while,
// so that the table is not filled by a loop.
func TestTheRefusalOfAPersonIsAuditedOncePerWhile(t *testing.T) {
	r := newPlatformRig(t, nil)
	secret := r.access(PlatformOptions{Groups: []string{ldaptest.ReaderGroupDN}})
	for i := 0; i < 3; i++ {
		if _, err := r.resolve(request(secret, "alice")); !errors.Is(err, ErrPersonRefused) { // in none of the groups
			t.Fatalf("alice: %v", err)
		}
	}
	if _, err := r.resolve(request(secret, "nobody")); !errors.Is(err, ErrPersonRefused) {
		t.Fatalf("nobody: %v", err)
	}
	lines := r.audited("platform.refused_person")
	if len(lines) != 2 {
		t.Fatalf("%d lines for 4 refusals of 2 people, wanted 2: %+v", len(lines), lines)
	}
	for _, e := range lines {
		if e.Target != "agent" || e.Actor != "platform" || strings.Contains(string(e.Details)+e.Target+e.Actor, secret) {
			t.Errorf("line: %+v %s", e, e.Details)
		}
	}
	if d := string(lines[0].Details) + string(lines[1].Details); !strings.Contains(d, `"person":"alice"`) || !strings.Contains(d, `"person":"nobody"`) {
		t.Errorf("the people are not named: %s", d)
	}
	// The reason is not recorded: whoever reads the audit trail learns nothing of the directory.
	for _, e := range lines {
		for _, tell := range []string{"group", "disabled", "unknown", "role"} {
			if strings.Contains(string(e.Details), tell) {
				t.Errorf("the line tells why (%s): %s", tell, e.Details)
			}
		}
	}
	// A while later the same person is audited again.
	r.clk.Advance(platformAuditEvery + time.Second)
	r.resolve(request(secret, "alice"))
	if n := len(r.audited("platform.refused_person")); n != 3 {
		t.Errorf("%d lines after the delay, wanted 3", n)
	}
	// Another access has its own lines.
	other := r.access(PlatformOptions{Name: "other", Groups: []string{ldaptest.ReaderGroupDN}})
	r.resolve(request(other, "alice"))
	if n := len(r.audited("platform.refused_person")); n != 4 {
		t.Errorf("%d lines with another access, wanted 4", n)
	}
	// A person who is served is not a refusal.
	if _, err := r.resolve(request(secret, "bob")); err != nil {
		t.Fatal(err)
	}
	if n := len(r.audited("platform.refused_person")); n != 4 {
		t.Errorf("a person who is served is audited: %d", n)
	}
}

// A directory that does not answer refuses the person, as it always did, but is not counted against the access:
// an outage must not brake the agent that the people use.
func TestADirectoryThatDoesNotAnswerDoesNotBrakeTheAccess(t *testing.T) {
	r := newPlatformRig(t, nil)
	secret := r.access(PlatformOptions{})
	r.svc.cfg.LDAP.URL = "ldaps://127.0.0.1:1"
	for i := 0; i < 30; i++ {
		_, err := r.resolve(request(secret, fmt.Sprintf("someone%d", i)))
		if !errors.Is(err, ErrPersonRefused) {
			t.Fatalf("request %d: %v", i, err)
		}
	}
	if n := len(r.audited("platform.refused_person")); n != 0 {
		t.Errorf("%d refusals audited during the outage", n)
	}
}

// The refusals of an address are audited once per access and address in a while, not for each request.
func TestTheRefusalOfAnAddressIsAuditedOncePerWhile(t *testing.T) {
	r := newPlatformRig(t, nil)
	secret := r.access(PlatformOptions{AllowedIPs: []string{"10.1.2.3"}})
	for i := 0; i < 50; i++ {
		if _, err := r.resolve(requestFrom("192.0.2.77:4000", secret, "bob", nil)); !errors.Is(err, ErrUnauthenticated) {
			t.Fatal(err)
		}
	}
	r.resolve(requestFrom("192.0.2.78:4000", secret, "bob", nil))
	if n := len(r.audited("platform.refused_address")); n != 2 {
		t.Fatalf("%d lines for 51 refusals from 2 addresses, wanted 2", n)
	}
	r.clk.Advance(platformAuditEvery + time.Second)
	r.resolve(requestFrom("192.0.2.77:4000", secret, "bob", nil))
	if n := len(r.audited("platform.refused_address")); n != 3 {
		t.Errorf("%d lines after the delay, wanted 3", n)
	}
	// A refused address is not braked: whoever holds the secret from elsewhere must not be able to lock the
	// agent that comes from the right one.
	if _, err := r.resolve(requestFrom("10.1.2.3:1", secret, "bob", nil)); err != nil {
		t.Errorf("the right address after the refusals: %v", err)
	}
}
