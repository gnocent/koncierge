package config

import "testing"

// The directory reached without TLS, or without the check of its certificate, is a weakening; the
// other ways of changing it are not (the address that a secret is sent to is the business of the
// test in settings_weaker_test.go).
func TestTheDirectoryWeakenings(t *testing.T) {
	ldap := func(body string) string { return "auth:\n  ldap:\n    bind_dn: cn=k\n" + body }
	const (
		secure = "    url: ldaps://ldap.example:636\n"
		plain  = "    url: ldap://ldap.example:389\n"
	)
	for name, tc := range map[string]struct{ prev, next, want string }{
		"nothing":                    {ldap(secure), ldap(secure), ""},
		"to plain ldap":              {ldap(secure), ldap(plain), "ldap_without_tls:auth.ldap:auth.ldap.url"},
		"a first directory, plain":   {"", ldap(plain), "ldap_without_tls:auth.ldap:auth.ldap.url"},
		"plain stays plain":          {ldap(plain), ldap(plain + "    user_filter: (uid=%s)\n"), ""},
		"plain with start_tls":       {ldap(secure), ldap(plain + "    start_tls: true\n"), ""},
		"start_tls goes":             {ldap(plain + "    start_tls: true\n"), ldap(plain), "ldap_without_tls:auth.ldap:auth.ldap.url"},
		"back to ldaps":              {ldap(plain), ldap(secure), ""},
		"certificate not checked":    {ldap(secure), ldap(secure + "    insecure_skip_verify: true\n"), "ldap_certificate_unchecked:auth.ldap:auth.ldap.insecure_skip_verify"},
		"certificate already off":    {ldap(secure + "    insecure_skip_verify: true\n"), ldap(secure + "    insecure_skip_verify: true\n"), ""},
		"certificate checked again":  {ldap(secure + "    insecure_skip_verify: true\n"), ldap(secure), ""},
		"the directory is taken off": {ldap(plain), "", ""},
	} {
		if got := weak(t, tc.prev, tc.next); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
