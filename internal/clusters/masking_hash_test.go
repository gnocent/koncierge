package clusters

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// hashRig has a rule hash on the e-mail of the customers of orders and of payments, with its key.
func hashRig(t *testing.T) *maskRig {
	t.Helper()
	key := filepath.Join(t.TempDir(), "hash.key")
	if err := os.WriteFile(key, []byte("0123456789abcdef0123456789abcdef\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return newMaskRigYAML(t, fmt.Sprintf(`
auth:
  mode: local
masking:
  hash_key_file: %s
  rules:
    - {name: pii-email-hash, topics: [orders, payments], fields: [value.customer.email], method: hash, category: pii}
  exempt:
    users: [carol]
clusters:
  - {id: demo, sim: small, schema_registry: {sim: true}}
`, key))
}

var hashText = regexp.MustCompile(`h:[0-9a-f]{16}`)

// A masked account reads the hashText of the e-mail, the same one in two topics, an exempted account reads the clear
// text, and the filter value finds the message by its hashText (it judges what the caller reads).
func TestMaskedHashIsStableAndSearchable(t *testing.T) {
	m := hashRig(t)
	a := m.produce("orders", "k1", []byte(customerJSON))
	b := m.produce("orders", "k2", []byte(`{"id":"X2","customer":{"email":"other@example.com","name":"Dupont"}}`))
	c := m.produce("payments", "k3", []byte(customerJSON))

	fp := hashText.FindString(m.one(m.alice, "orders", a).Value.Text)
	if fp == "" {
		t.Fatalf("no hashText: %+v", m.one(m.alice, "orders", a).Value)
	}
	if got := m.one(m.alice, "orders", a).Value.Text; strings.Contains(got, "zorglub") {
		t.Errorf("clear e-mail: %s", got)
	}
	if got := hashText.FindString(m.one(m.alice, "payments", c).Value.Text); got != fp {
		t.Errorf("payments: %q, orders: %q", got, fp)
	}
	if other := hashText.FindString(m.one(m.alice, "orders", b).Value.Text); other == "" || other == fp {
		t.Errorf("another e-mail: %q, first %q", other, fp)
	}
	clear := m.one(m.carol, "orders", a)
	if !strings.Contains(clear.Value.Text, "zorglub@example.com") || len(clear.Masked) != 0 {
		t.Errorf("exempted: %+v", clear)
	}
	got := m.one(m.alice, "orders", a)
	if len(got.Masked) != 1 || got.Masked[0].Method != "hash" || got.Masked[0].Path != "value.customer.email" {
		t.Errorf("masked: %+v", got.Masked)
	}
	if n := len(m.page(m.alice, "orders", a, "&value="+fp)); n != 1 {
		t.Errorf("alice, value=%s: %d messages, want 1", fp, n)
	}
	if n := len(m.page(m.carol, "orders", a, "&value="+fp)); n != 0 {
		t.Errorf("carol, value=%s: %d messages, want 0", fp, n)
	}
}
