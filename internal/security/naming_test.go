package security

import (
	"os"
	"strings"
	"testing"
)

func mustRules(t *testing.T, text string) NameRules {
	t.Helper()
	r, err := ParseNameRules(text)
	if err != nil {
		t.Fatalf("%q: %v", text, err)
	}
	return r
}

// The examples of the documentation of Kafka (ssl.principal.mapping.rules).
const docRules = `RULE:^CN=(.*?),OU=ServiceUsers.*$/$1/,
RULE:^CN=(.*?),OU=(.*?),O=(.*?),L=(.*?),ST=(.*?),C=(.*?)$/$1@$2/L,
RULE:^.*[Cc][Nn]=([a-zA-Z0-9.]*).*$/$1/L,
DEFAULT`

func TestNamingAppliesTheFirstRule(t *testing.T) {
	r := mustRules(t, docRules)
	for _, tc := range []struct {
		dn, want string
		rule     int
	}{
		{"CN=serviceuser,OU=ServiceUsers,O=Unknown,L=Unknown,ST=Unknown,C=Unknown", "serviceuser", 1},
		{"CN=adminUser,OU=Admin,O=Unknown,L=Unknown,ST=Unknown,C=Unknown", "adminuser@admin", 2},
		{"O=Acme,CN=Steve.Weir", "steve.weir", 3},
		{"O=Acme,OU=x", "O=Acme,OU=x", 4},
	} {
		got := r.Apply(tc.dn)
		if got.Outcome != NameGiven || got.Name != tc.want || got.Rule != tc.rule {
			t.Errorf("%s: %+v; want %q by rule %d", tc.dn, got, tc.want, tc.rule)
		}
	}
	// With no DEFAULT, a name that no rule covers is a refused connection; a rule covers the whole name.
	r = mustRules(t, `RULE:^CN=(.*?),.*$/$1/`)
	if got := r.Apply("O=x,CN=a,OU=b"); got.Outcome != NameRefused {
		t.Errorf("a rule that covers a part of the name took it: %+v", got)
	}
	if got := mustRules(t, `RULE:CN=(.*)/$1/`).Apply("O=x,CN=a"); got.Outcome != NameRefused {
		t.Errorf("an expression that does not begin the name took it: %+v", got)
	}
	// The replacement, as Java reads it.
	for _, tc := range []struct{ rules, dn, want string }{
		{`RULE:^CN=(.*?),.*$/$1-\/-$1/U`, "CN=ab,O=c", "AB-/-AB"},
		{`RULE:^CN=(.*?),.*$/$2/`, "CN=ab,O=c", "$2"},
		{`RULE:^CN=(.*?),(.*)$/$2:$1/`, "CN=ab,O=c", "O=c:ab"},
		{`RULE:^CN=(.*?),.*$/x\$y/`, "CN=ab,O=c", ""}, // a backslash before a dollar: not computed
		{`RULE:^CN=(.*?),.*$/$1/,RULE:.*/never/`, "CN=ab,O=c", "ab"},
		{` DEFAULT , , RULE:^CN=a$/b/ `, "CN=a", "CN=a"},
	} {
		got := mustRules(t, tc.rules).Apply(tc.dn)
		if tc.want == "" {
			if got.Outcome != NameUnreadable {
				t.Errorf("%s: %+v; want unreadable", tc.rules, got)
			}
			continue
		}
		if got.Outcome != NameGiven || got.Name != tc.want {
			t.Errorf("%s on %s: %+v; want %q", tc.rules, tc.dn, got, tc.want)
		}
	}
	for _, bad := range []string{"RULE:a/b", "RULE:a/b/X", "DEFAULTX", "RULE:a/b/ L", "nonsense"} {
		if _, err := ParseNameRules(bad); err == nil {
			t.Errorf("%q: Kafka refuses this text, it was read", bad)
		}
	}
	if r := mustRules(t, ""); r.Apply("CN=a").Outcome != NameRefused {
		t.Error("no rule at all gives a name")
	}
}

func TestNamingSaysWhatItCannotCompute(t *testing.T) {
	for what, rules := range map[string]string{
		"a look ahead":           `RULE:^CN=(?=a)(.*?),.*$/$1/`,
		"a back reference":       `RULE:^(.)\1,.*$/$1/`,
		"an intersection":        `RULE:^CN=([a-z&&[^b]]*),.*$/$1/`,
		"a class in a class":     `RULE:^CN=([[:alpha:]]*),.*$/$1/`,
		"the empty text":         `RULE:.*/$0/`,
		"a possessive":           `RULE:^CN=(.*+),.*$/$1/`,
		"a flag of Java":         `RULE:(?U)^CN=(.*?),.*$/$1/`,
		"a word boundary":        `RULE:^CN=(\b.*?),.*$/$1/`,
		"a group that is not":    `RULE:^CN=.*$/$1/`,
		"a dollar with no group": `RULE:^CN=(.*)$/$x/`,
	} {
		r := mustRules(t, rules+",DEFAULT")
		n, why := r.Unreadable()
		if n != 1 || why == "" {
			t.Errorf("%s: Unreadable gives %d %q", what, n, why)
		}
	}
	// A rule that is read and takes the name stands before the one that is not: the name is given.
	r := mustRules(t, `RULE:^CN=(.*?),.*$/$1/,RULE:^(.)\1$/x/`)
	if got := r.Apply("CN=a,O=b"); got.Outcome != NameGiven || got.Name != "a" {
		t.Errorf("%+v", got)
	}
	if got := r.Apply("O=b"); got.Outcome != NameUnreadable || got.Rule != 2 {
		t.Errorf("%+v", got)
	}
	// A replacement that cannot be computed matters only when the expression takes the name.
	r = mustRules(t, `RULE:^CN=.*$/$1/,DEFAULT`)
	if got := r.Apply("O=b"); got.Outcome != NameGiven || got.Name != "O=b" {
		t.Errorf("%+v", got)
	}
	if got := r.Apply("CN=b"); got.Outcome != NameUnreadable {
		t.Errorf("%+v", got)
	}
	// The case of a letter that is not ASCII, and a line terminator, are Java's own.
	if got := mustRules(t, `RULE:^CN=(.*)$/$1/L`).Apply("CN=\u00c9cole"); got.Outcome != NameUnreadable {
		t.Errorf("%+v", got)
	}
	if got := mustRules(t, `RULE:^CN=(.*)$/$1/`).Apply("CN=a\rb"); got.Outcome != NameUnreadable {
		t.Errorf("%+v", got)
	}
	if n, _ := mustRules(t, docRules).Unreadable(); n != 0 {
		t.Errorf("the rules of the documentation are not computed: rule %d", n)
	}
}

// naming-java.txt: rules, name and what SslPrincipalMapper of Kafka 4.4.0 answers to them (measured,
// in a container without network: OK <name>, REFUSED, INVALID, or ERR when Java throws). What
// Koncierge reads must be the same; what it does not compute must not be given or refused.
func TestNamingIsWhatKafkaDoes(t *testing.T) {
	data, err := os.ReadFile("testdata/naming-java.txt")
	if err != nil {
		t.Fatal(err)
	}
	read, skipped := 0, 0
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 3 {
			t.Fatalf("line %q", line)
		}
		rules, err := ParseNameRules(f[0])
		if f[2] == "INVALID" {
			if err == nil {
				t.Errorf("%q: Kafka refuses the rules, they were read", f[0])
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v; Kafka says %s", f[0], err, f[2])
			continue
		}
		got := rules.Apply(f[1])
		switch {
		case got.Outcome == NameUnreadable:
			skipped++
		case strings.HasPrefix(f[2], "ERR"):
			t.Errorf("%q on %q: %+v; Kafka throws (%s)", f[0], f[1], got, f[2])
		case f[2] == "REFUSED" && got.Outcome != NameRefused, strings.HasPrefix(f[2], "OK ") && (got.Outcome != NameGiven || "OK "+got.Name != f[2]):
			t.Errorf("%q on %q: %+v; Kafka says %s", f[0], f[1], got, f[2])
		default:
			read++
		}
	}
	if read < 300 || skipped > read/4 {
		t.Errorf("%d cases read and %d not computed", read, skipped)
	}
}
