package security

import (
	"math/rand/v2"
	"os"
	"strings"
	"testing"
)

func TestWhetherAListenerCanGiveAName(t *testing.T) {
	const partners = `RULE:^CN=(.*?),.*$/$1/,DEFAULT`
	const whole = "CN=facturation,OU=Paiement,O=Exemple"
	for _, tc := range []struct {
		why, rules, name string
		want             Gives
		gets             string // what the certificate of that very name gets, or the name that is given
	}{
		{"the group of the rule", partners, "facturation", GivesYes, "facturation"},
		{"DEFAULT gives the whole name of a certificate, never a short one", `DEFAULT`, "facturation", GivesNo, ""},
		{"DEFAULT gives the whole name", `DEFAULT`, whole, GivesYes, whole},
		{"DEFAULT writes no space after a comma", `DEFAULT`, "CN=facturation, OU=Paiement, O=Exemple", GivesNo, whole},
		{"a name with spaces, and a rule that takes the certificate first", partners, "CN=facturation, OU=Paiement, O=Exemple", GivesNo, "facturation"},
		{"a rule takes the certificate before DEFAULT", partners, whole, GivesNo, "facturation"},
		{"nothing takes the certificate: refused", `RULE:^CN=x$/x/`, whole, GivesNo, ""},
		{"the replacement adds a text", `RULE:^CN=(.*?),.*$/$1@x/,DEFAULT`, "facturation", GivesNo, ""},
		{"the replacement adds this text", `RULE:^CN=(.*?),.*$/$1@x/,DEFAULT`, "facturation@x", GivesYes, "facturation@x"},
		{"two groups", `RULE:^CN=(.*?),OU=(.*?),.*$/$1@$2/`, "ana@paris", GivesYes, "ana@paris"},
		{"a rule writes CN= again: the short form of a certificate is given", `RULE:^CN=([^,]+),.*$/CN=$1/`, "CN=facturation", GivesYes, ""},
		{"a rule cuts the end: another certificate gets this name", `RULE:^(CN=.*),L=.*$/$1/`, "CN=facturation,OU=Paiement", GivesYes, ""},
		{"a rule cuts the beginning", `RULE:^O=.*?,(CN=.*)$/$1/`, "CN=facturation,OU=Paiement", GivesYes, ""},
		{"lower case: no capital comes out", `RULE:^CN=(.*?),.*$/$1/L`, "Facturation", GivesNo, ""},
		{"lower case", `RULE:^CN=(.*?),.*$/$1/L`, "facturation", GivesYes, "facturation"},
		{"the group does not take a digit", `RULE:^CN=([a-z]+),.*$/$1/`, "svc2", GivesNo, ""},
		{"an earlier rule takes the first certificate tried, another is found", `RULE:^CN=([a-z]*)$/first/,RULE:^CN=(.*?),OU=(.*)$/$2/`, "second", GivesYes, "second"},
		{"an earlier rule takes them all: not proven", `RULE:^CN=.*$/first/,RULE:^CN=(.*?),.*$/$1/`, "second", GivesUnproven, ""},
		{"a comma in a name: Java writes a backslash before it", `RULE:^CN=(.*?),.*$/$1/`, "a,b", GivesUnproven, ""},
		{"what the expression leaves stays in the name", `RULE:CN=(.*?)(,.*)?/$1/`, "O=a", GivesUnproven, ""},
		{"a rule that is not computed", `RULE:^(.)\1$/x/,DEFAULT`, "facturation", GivesUnknown, ""},
		{"a rule that is not computed, after one that takes the certificate", `RULE:^CN=(.*?),.*$/$1/,RULE:^(.)\1$/x/`, whole, GivesUnknown, "facturation"},
		{"a rule that is not computed, and one that gives the name", `RULE:^CN=(.*?),.*$/$1/,RULE:^(.)\1$/x/`, "facturation", GivesYes, "facturation"},
		{"the rules of the documentation", docRules, "steve.weir", GivesYes, "steve.weir"},
		{"the rules of the documentation, a name with spaces", docRules, "CN=facturation, OU=Paiement, O=Exemple", GivesNo, "facturation"},
		{"an equals sign that is not read as the name of a certificate", `DEFAULT`, "IP=1.2.3.4,CN=b", GivesUnproven, ""},
		{"a line break is out of the proof", `DEFAULT`, "a\nb", GivesUnproven, ""},
		{"no rule at all", ``, "facturation", GivesNo, ""},
		// What Java reads in another way than Go: each of these names is given by Kafka to a certificate.
		{"the case is ignored: Go takes the Kelvin sign for a k, Java does not", `RULE:(?i)^CN=([^k]+)$/$1/`, "\u212a", GivesUnproven, ""},
		{"the case is ignored, and the expression has a letter that is not ASCII", `RULE:(?i)^CN=(é+)$/$1/`, "é", GivesUnknown, ""},
		{"a capital that Java writes with two letters", `RULE:^CN=(.*)$/straße-$1/U`, "STRASSE-A", GivesUnproven, ""},
		{"an octal character", `RULE:^CN=(\0101)$/$1/`, "A", GivesUnknown, ""},
		{"a group that is repeated on nothing: Java leaves it empty", `RULE:^CN=([a-z]*,?)*$/x$1/`, "x", GivesUnknown, ""},
		{"a dot stops at a line break, and what follows stays", `RULE:^CN=(a).*/$1/`, "a\u2028b", GivesUnproven, ""},
		{"an empty name: a certificate without a subject has it", `DEFAULT`, "", GivesUnproven, ""},
		{"the certificate of that very name is not computed", `RULE:^(.*)$/$1/U`, "CN=é,O=x", GivesUnknown, ""},
	} {
		if p := mustRules(t, tc.rules).CanGive(tc.name); p.Gives != tc.want || p.Name != tc.gets {
			t.Errorf("%s: %q by %q: %+v; want %s %q", tc.why, tc.name, tc.rules, p, tc.want, tc.gets)
		}
	}
}

// What Kafka gave is never said not to be given: on what was measured, then on rules and certificates
// drawn at random. It is the proof that an accusation rests on.
func TestANameThatIsGivenIsNeverDenied(t *testing.T) {
	data, err := os.ReadFile("testdata/naming-java.txt")
	if err != nil {
		t.Fatal(err)
	}
	checked, proven := 0, 0
	check := func(rules NameRules, text, cert, name string) {
		checked++
		switch p := rules.CanGive(name); p.Gives {
		case GivesNo:
			t.Errorf("%q gives %q to %q, and says that it never does: %+v", text, name, cert, p)
		case GivesYes:
			proven++
			if w, ok := strings.CutPrefix(p.Why, "the certificate "); ok {
				if res := rules.Apply(w); res.Name != name || !isCertName(w) {
					t.Errorf("%q: %q is said to get %q, it gets %+v", text, w, name, res)
				}
			}
		}
	}
	for line := range strings.Lines(string(data)) {
		f := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		if name, ok := strings.CutPrefix(f[2], "OK "); ok && isCertName(f[1]) {
			check(mustRules(t, f[0]), f[0], f[1], name)
		}
	}
	if checked < 200 {
		t.Errorf("only %d names measured", checked)
	}
	rnd := rand.New(rand.NewPCG(1, 2))
	one := func(list ...string) string { return list[rnd.IntN(len(list))] }
	group := func() string {
		return one("(.*?)", "(.*)", "([^,]*)", "([^,]+)", "([a-z]+)", "([a-zA-Z0-9.-]*)", "(CN=.*?)", "(OU=.*)", "(.+?)", "(a|ab)", "([^=]*)", "((?:CN|OU)=[^,]*)", "(a)?", "(.)*", "(?:([a-z])+)")
	}
	value := func() string {
		return one("a", "ab", "svc-a", "Facturation", "x.y", `a\,b`, `a\=b`, "CN", "a@b", "12", "paris")
	}
	for range 3_000 {
		var rules []string
		for range 1 + rnd.IntN(2) {
			expr := one("^", "") + one("CN=", "", ".*CN=", "O=.*?,", ".*?", "(?:^|.*,)CN=", "[A-Z]+=") + group() + one(",OU=", ",", ".*", "", ",.*?", "(?:,O=.*)?") + one(group(), "", ".*") + one("$", "", ".*", ".*$")
			repl := one("$1", "$1", "$1@$2", "CN=$1", "$2", "$1,$2", "x-$1", "$1$2", "$1-$1", "$0", "plain", "O=$1,CN=$2")
			rules = append(rules, "RULE:"+expr+"/"+repl+"/"+one("", "", "L", "U"))
		}
		if rnd.IntN(2) == 0 {
			rules = append(rules, "DEFAULT")
		}
		text := strings.Join(rules, ",")
		r, err := ParseNameRules(text)
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		var cert []string
		for range 1 + rnd.IntN(4) {
			cert = append(cert, one("CN", "OU", "O", "L", "DC", "C")+"="+value())
		}
		dn := strings.Join(cert, ",")
		if !isCertName(dn) {
			t.Fatalf("%q is no name", dn)
		}
		if res := r.Apply(dn); res.Outcome == NameGiven {
			check(r, text, dn, res.Name)
		}
	}
	t.Logf("%d names given, %d proven", checked, proven)
	if checked < 1500 || proven < checked/3 {
		t.Errorf("%d names given, %d proven", checked, proven)
	}
}

func BenchmarkCanGive(b *testing.B) {
	r, err := ParseNameRules(docRules)
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		r.CanGive("facturation-de-paris")
		r.CanGive("CN=facturation, OU=Paiement, O=Exemple")
		r.CanGive("Facturation_2")
	}
}

// Three groups that are written one after the other: a name can be cut between them in a thousand ways.
func BenchmarkCanGiveACutName(b *testing.B) {
	r, err := ParseNameRules(`RULE:^CN=([^,]*),OU=([^,]*),O=([a-z]*)$/$1$2$3/`)
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		r.CanGive("facturation-de-paris-et-de-la-region-parisienne-2027_")
	}
}

func BenchmarkParseNameRules(b *testing.B) {
	for b.Loop() {
		if _, err := ParseNameRules(docRules); err != nil {
			b.Fatal(err)
		}
	}
}
