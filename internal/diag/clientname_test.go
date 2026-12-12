package diag

import "testing"

func TestClientName(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"orders-enricher-4", "orders-enricher-4"},
		{"payments-ledger-writer-4", "payments-ledger-writer-4"},
		{"app-3f2b8c1e-1111-4222-8333-444455556666-StreamThread-2-consumer", "app"},
		{"app-3f2b8c1e-1111-4222-8333-444455556666-StreamThread-2-restore-consumer", "app"},
		{"worker_3f2b8c1e-1111-4222-8333-444455556666", "worker"},
		{"3f2b8c1e-1111-4222-8333-444455556666", "3f2b8c1e-1111-4222-8333-444455556666"},
		{"42", "42"},
		{"", NoClientID},
	} {
		if got := ClientName(c.in); got != c.want {
			t.Errorf("ClientName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
