package config

import "testing"

func TestLoopbackListen(t *testing.T) {
	for listen, want := range map[string]bool{
		"127.0.0.1:8080":   true,
		"127.1.2.3:8080":   true,
		"localhost:8080":   true,
		"[::1]:8080":       true,
		":8080":            false,
		"0.0.0.0:8080":     false,
		"[::]:8080":        false,
		"192.0.2.10:80":    false,
		"example.org:8080": false,
		"8080":             false,
		"":                 false,
	} {
		if got := LoopbackListen(listen); got != want {
			t.Errorf("LoopbackListen(%q) = %v, want %v", listen, got, want)
		}
	}
}

// OpenToNetwork holds for auth.mode none (also without an auth section) on an address that
// is not local, and for nothing else.
func TestOpenToNetwork(t *testing.T) {
	for name, tc := range map[string]struct {
		src  string
		want bool
	}{
		"default listen, no auth section": {"", false},
		"none, all interfaces":            {"server: {listen: \"0.0.0.0:8080\"}\n", true},
		"no auth section, empty host":     {"server: {listen: \":8080\"}\n", true},
		"none, IPv6 any":                  {"server: {listen: \"[::]:8080\"}\nauth: {mode: none}\n", true},
		"none, a network address":         {"server: {listen: \"192.0.2.10:8080\"}\nauth: {mode: none}\n", true},
		"none, loopback":                  {"server: {listen: \"127.0.0.1:8080\"}\nauth: {mode: none}\n", false},
		"none, localhost":                 {"server: {listen: \"localhost:8080\"}\nauth: {mode: none}\n", false},
		"none, IPv6 loopback":             {"server: {listen: \"[::1]:8080\"}\nauth: {mode: none}\n", false},
		"local, all interfaces":           {"server: {listen: \"0.0.0.0:8080\"}\nauth: {mode: local}\n", false},
	} {
		cfg, err := Parse([]byte(tc.src))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := cfg.OpenToNetwork(); got != tc.want {
			t.Errorf("%s: OpenToNetwork = %v, want %v", name, got, tc.want)
		}
	}
	cfg, err := Parse([]byte("auth: {mode: none, allow_unauthenticated_network: true}\n"))
	if err != nil || !cfg.Auth.AllowUnauthenticatedNetwork {
		t.Errorf("the key is not read: %v %+v", err, cfg)
	}
}
