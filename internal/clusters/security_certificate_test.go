package clusters

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"

	"koncierge/internal/security"
)

const certificateRoute = "/api/v1/clusters/demo/security/certificate"

// A client certificate made in memory and signed by an authority, valid from before to after.
func clientPEM(t *testing.T, cn string, from, to time.Time) string {
	t.Helper()
	return madePEM(t, cn, from, to, &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "Authority"}, IsCA: true, BasicConstraintsValid: true})
}

// madePEM is a certificate that by signs, itself when by is nil.
func madePEM(t *testing.T, cn string, from, to time.Time, by *x509.Certificate) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: from, NotAfter: to,
		Subject: pkix.Name{CommonName: cn, OrganizationalUnit: []string{"Paiement"}, Organization: []string{"Exemple"}}}
	if by == nil {
		by = tpl
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, by, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func privateKeyPEM(t *testing.T) string {
	t.Helper()
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

func certificateRig(t *testing.T) *rig {
	t.Helper()
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: certificates\n")
	r.run(2)
	return r
}

func listenerOf(out CertificateOut, name string) CertificateListener {
	for _, l := range out.Listeners {
		if l.Name == name {
			return l
		}
	}
	return CertificateListener{}
}

func try(t *testing.T, r *rig, in CertificateIn) (int, CertificateOut, []byte) {
	t.Helper()
	status, body := r.post(certificateRoute, in)
	var out CertificateOut
	if status == http.StatusOK {
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatalf("%v: %s", err, body)
		}
	}
	return status, out, body
}

func TestACertificateIsTriedOnTheListenersThatAskForOne(t *testing.T) {
	r := certificateRig(t)
	status, out, _ := try(t, r, CertificateIn{Certificate: clientPEM(t, "partenaire-paiement", t0.Add(-time.Hour), t0.Add(24*time.Hour))})
	if status != 200 || out.Certificate == nil || out.Certificate.State != "valid" || out.Certificate.Subject != "CN=partenaire-paiement,OU=Paiement,O=Exemple" {
		t.Fatalf("%d %+v", status, out.Certificate)
	}
	if !out.ListenersRead || len(out.Listeners) != 2 {
		t.Fatalf("listeners: %+v", out.Listeners)
	}
	// PROD keeps the name whole, and no ACL names it; PARTENAIRES gives the CN alone, which an ACL names.
	prod, partners := listenerOf(out, "PROD"), listenerOf(out, "PARTENAIRES")
	if prod.State != "named" || prod.Principal != out.Certificate.Subject || prod.Rule != 1 || prod.RuleText != "DEFAULT" || prod.Access == nil || prod.Access.ACLCount != 0 || prod.Access.Reads != prod.Access.ReadsEveryone || prod.Access.ReadsEveryone == 0 {
		t.Errorf("PROD: %+v %+v", prod, prod.Access)
	}
	if partners.State != "named" || partners.Principal != "partenaire-paiement" || partners.Rule != 1 || !strings.HasPrefix(partners.RuleText, "RULE:") ||
		partners.Access == nil || !partners.Access.Computed || partners.Access.ACLCount != 2 || partners.Access.Reads != partners.Access.ReadsEveryone+1 || partners.Access.Writes != 0 {
		t.Errorf("PARTENAIRES: %+v %+v", partners, partners.Access)
	}
	if out.ACLs.State != "ok" || !out.TopicsRead || out.Topics == 0 || out.At != r.clk.Now().UnixMilli() {
		t.Errorf("envelope: %+v topics %d at %d", out.ACLs, out.Topics, out.At)
	}
}

func TestAnExpiredCertificateGetsNoRight(t *testing.T) {
	r := certificateRig(t)
	for name, c := range map[string]string{
		"expired": clientPEM(t, "partenaire-paiement", t0.Add(-48*time.Hour), t0.Add(-time.Hour)),
		"not yet": clientPEM(t, "partenaire-paiement", t0.Add(time.Hour), t0.Add(48*time.Hour)),
	} {
		status, out, _ := try(t, r, CertificateIn{Certificate: c})
		if status != 200 || out.Certificate.State == "valid" {
			t.Fatalf("%s: %d %+v", name, status, out.Certificate)
		}
		p := listenerOf(out, "PARTENAIRES")
		if p.State != "named" || p.Principal != "partenaire-paiement" || p.Access != nil {
			t.Errorf("%s: the name stays, the rights are not told: %+v", name, p)
		}
	}
}

// A broker takes a certificate that signs itself from its own store, without a look at its dates.
func TestAnExpiredCertificateThatSignsItselfKeepsItsRights(t *testing.T) {
	r := certificateRig(t)
	status, out, _ := try(t, r, CertificateIn{Certificate: madePEM(t, "partenaire-paiement", t0.Add(-48*time.Hour), t0.Add(-time.Hour), nil)})
	if status != 200 || out.Certificate.State != "expired" || !out.Certificate.SelfSigned {
		t.Fatalf("%d %+v", status, out.Certificate)
	}
	if p := listenerOf(out, "PARTENAIRES"); p.State != "named" || p.Access == nil || p.Access.Reads == 0 {
		t.Errorf("%+v", p)
	}
}

// What is neither the name of a certificate nor a short name may be a secret: it is refused without being repeated.
func TestALineThatIsNotANameIsRefusedAndNeverEchoed(t *testing.T) {
	r := certificateRig(t)
	block, _ := pem.Decode([]byte(privateKeyPEM(t)))
	body := base64.StdEncoding.EncodeToString(block.Bytes)
	for name, c := range map[string]struct {
		text, witness string
		key           bool
	}{
		"a password in a file of properties": {"ssl.key.password=azerty42", "azerty42", false},
		"a key in a file of properties":      {"ssl.keystore.key=" + body, body, true},
		"a key cut of its end":               {strings.TrimRight(body, "=")[:61], body[:20], true},
		"two lines":                          {"alice\nsecond-line", "second-line", false},
		"a path":                             {"etc/kafka/witness", "witness", false},
		"a long word":                        {strings.Repeat("ab-", 22), "ab-ab-", false},
		"a line of a key, of no mark":        {strings.Repeat("Ab1x", 16), "Ab1xAb1xAb1x", true},
	} {
		status, _, answer := try(t, r, CertificateIn{Name: c.text})
		if status != 400 || strings.Contains(string(answer), `"private_key"`) != c.key || strings.Contains(string(answer), c.witness) {
			t.Errorf("%s: %d %s", name, status, answer)
		}
	}
}

func TestAPrivateKeyIsRefusedAndNeverEchoed(t *testing.T) {
	var logs bytes.Buffer
	saved := rigLog
	rigLog = &logs
	t.Cleanup(func() { rigLog = saved })
	r := certificateRig(t)
	key := privateKeyPEM(t)
	body := strings.Fields(strings.SplitN(key, "\n", 3)[1])[0]
	cert := clientPEM(t, "alice", t0.Add(-time.Hour), t0.Add(time.Hour))
	raw, _ := base64.StdEncoding.DecodeString(body)
	for name, in := range map[string]CertificateIn{
		"key":             {Certificate: key},
		"after a cert":    {Certificate: cert + "\n" + key},
		"lower case":      {Certificate: strings.ToLower(key)},
		"as a name":       {Name: key},
		"body of the key": {Name: body},
		"body, one line":  {Name: base64.RawStdEncoding.EncodeToString(raw)},
	} {
		status, _, answer := try(t, r, in)
		if status != 400 || !strings.Contains(string(answer), `"private_key"`) {
			t.Errorf("%s: %d %s", name, status, answer)
		}
		for _, secret := range []string{body, string(raw)} {
			if strings.Contains(string(answer), secret) || strings.Contains(logs.String(), secret) {
				t.Errorf("%s: the key is repeated", name)
			}
		}
	}
	entries, err := r.server.Store().Audits(r.ctx, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Action+e.Target, "certificate") || strings.Contains(string(e.Details), body) {
			t.Errorf("the journal keeps %+v", e)
		}
	}
}

func TestANameIsTriedWithoutDatesAndItsAnswerIsNeverCached(t *testing.T) {
	r := certificateRig(t)
	b, _ := json.Marshal(CertificateIn{Name: "partenaire-paiement"})
	resp, err := http.Post(r.http.URL+certificateRoute, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control %q", cc)
	}
	var out CertificateOut
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Certificate != nil || out.Name != "partenaire-paiement" {
		t.Errorf("%+v", out)
	}
	// A short name is no subject of a certificate: PARTENAIRES gives it by its rule, and PROD, which gives whole names, never does.
	prod, partners := listenerOf(out, "PROD"), listenerOf(out, "PARTENAIRES")
	if prod.State != "not_given" || prod.Principal != "" || prod.Access != nil {
		t.Errorf("PROD: %+v", prod)
	}
	if partners.State != "named" || partners.Principal != "partenaire-paiement" || partners.Rule != 1 || partners.Access == nil || partners.Access.Reads != partners.Access.ReadsEveryone+1 {
		t.Errorf("PARTENAIRES: %+v", partners)
	}
	// A subject written with spaces is given as Kafka writes it.
	_, spaced, _ := try(t, r, CertificateIn{Name: "CN=facturation, OU=Paiement, O=Exemple"})
	if spaced.Name != "CN=facturation,OU=Paiement,O=Exemple" {
		t.Errorf("name %q", spaced.Name)
	}
	if g := listenerOf(spaced, "PARTENAIRES"); g.Principal != "facturation" || g.Access == nil || g.Access.ACLCount != 0 {
		t.Errorf("%+v", g)
	}
}

func TestTheInputOfTheCertificateRouteIsChecked(t *testing.T) {
	r := certificateRig(t)
	cert := clientPEM(t, "alice", t0.Add(-time.Hour), t0.Add(time.Hour))
	for name, in := range map[string]CertificateIn{
		"nothing":    {},
		"both":       {Certificate: cert, Name: "alice"},
		"no block":   {Certificate: "CN=alice"},
		"too long":   {Name: strings.Repeat("a", 2000)},
		"not a cert": {Certificate: "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"},
	} {
		if status, _, body := try(t, r, in); status != 400 || strings.Contains(string(body), "private_key") {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
	status, body := r.post(certificateRoute, map[string]string{"certificate": cert, "other": "x"})
	if status != 400 {
		t.Errorf("unknown field: %d %s", status, body)
	}
	status, _ = r.post(certificateRoute, CertificateIn{Certificate: strings.Repeat("A", 70<<10)})
	if status != 400 {
		t.Errorf("a body over 64 KiB: %d", status)
	}
	if status, _ := r.post("/api/v1/clusters/nope/security/certificate", CertificateIn{Name: "alice"}); status != 404 {
		t.Errorf("unknown cluster: %d", status)
	}
}

func TestACertificateIsRefusedWhenNoRuleCoversIt(t *testing.T) {
	r := certificateRig(t)
	for _, b := range r.c.coll.Latest().Topology.Brokers {
		if err := r.sim.SetBrokerConfig(b.ID, "listener.name.partenaires.ssl.principal.mapping.rules", "RULE:^CN=(.*?),OU=Paiement,.*$/$1/"); err != nil {
			t.Fatal(err)
		}
	}
	r.clk.Advance(time.Hour)
	r.run(2)
	_, out, _ := try(t, r, CertificateIn{Name: "CN=alice,OU=Autre,O=Exemple"})
	if p := listenerOf(out, "PARTENAIRES"); p.State != "refused" || p.Principal != "" || p.Access != nil {
		t.Errorf("%+v", p)
	}
	if p := listenerOf(out, "PROD"); p.State != "named" {
		t.Errorf("%+v", p)
	}
	_, out, _ = try(t, r, CertificateIn{Name: "CN=alice,OU=Paiement,O=Exemple"})
	if p := listenerOf(out, "PARTENAIRES"); p.State != "named" || p.Principal != "alice" {
		t.Errorf("%+v", p)
	}
}

// The rule that stops a broker is its own: two brokers that stop on different rules are told apart, whether a third one names the
// certificate or not. They disagree only when one of them gives a name that another does not.
func TestEachBrokerSaysTheRuleThatStopsIt(t *testing.T) {
	read := func(text string, ids ...int32) rulesOf {
		rules, err := security.ParseNameRules(text)
		if err != nil {
			t.Fatal(err)
		}
		return rulesOf{ids, rules, true}
	}
	const lower = "RULE:^CN=(.*)$/$1/L"
	stopped := []rulesOf{read(lower, 1), read("RULE:^O=.*$/x/,"+lower, 2), read(lower+",DEFAULT", 4)}
	out := triedOn(CertificateListener{}, append(stopped, read("DEFAULT", 3)), "CN=\u00c9quipe", false)
	said := func(out CertificateListener) string {
		var l []string
		for _, b := range out.ByBroker {
			n := 0
			if b.WhyN != nil {
				n = *b.WhyN
			}
			l = append(l, fmt.Sprintf("%v %s %s%s %d", b.Brokers, b.State, b.Principal, b.WhyCode, n))
		}
		return strings.Join(l, ", ")
	}
	if got := said(out); out.WhyCode != lsnDisagree || got != "[1 4] unknown rule 1, [2] unknown rule 2, [3] named CN=\u00c9quipe 0" {
		t.Errorf("%s: %s", out.WhyCode, got)
	}
	out = triedOn(CertificateListener{}, stopped, "CN=\u00c9quipe", false)
	if got := said(out); out.State != "unknown" || out.WhyCode != lsnRule || out.WhyN != nil || got != "[1 4] unknown rule 1, [2] unknown rule 2" ||
		!strings.HasPrefix(out.Why, "broker 1 (and 1 alike) does not tell (rule 1: the result has a letter") || !strings.Contains(out.Why, "), broker 2 does not tell (rule 2: ") {
		t.Errorf("all of them stop: %+v: %s", out, got)
	}
	if out = triedOn(CertificateListener{}, stopped[:1], "CN=\u00c9quipe", false); out.WhyCode != lsnRule || out.WhyN == nil || *out.WhyN != 1 || out.ByBroker != nil {
		t.Errorf("all alike: %+v", out)
	}
	// Stopped for two reasons, they give no name that differs: that is no disagreement, and each says its own.
	two := []rulesOf{stopped[0], read("RULE:^CN=(?!x)(.*)$/$1/", 5)}
	a, b := two[0].rules.Apply("CN=\u00c9quipe"), two[1].rules.Apply("CN=\u00c9quipe")
	if a.Why == b.Why || a.Outcome != b.Outcome {
		t.Fatalf("the two reasons: %+v, %+v", a, b)
	}
	if out = triedOn(CertificateListener{}, two, "CN=\u00c9quipe", false); out.State != "unknown" || out.WhyCode != lsnRule || len(out.ByBroker) != 2 || !strings.Contains(out.Why, b.Why) {
		t.Errorf("two reasons: %+v", out)
	}
}

// The brokers may not read a listener the same way: a certificate that they name differently has no name there, and no right is
// told; where they still agree, it has one. A short name is given as soon as one broker can.
func TestACertificateThatTheBrokersNameDifferentlyHasNoName(t *testing.T) {
	r := certificateRig(t)
	set := func(id int32, key, value string) {
		t.Helper()
		if err := r.sim.SetBrokerConfig(id, key, value); err != nil {
			t.Fatal(err)
		}
		r.clk.Advance(time.Hour)
		r.run(2)
	}
	const rules, asks = "listener.name.partenaires.ssl.principal.mapping.rules", "listener.name.partenaires.ssl.client.auth"
	cert := CertificateIn{Name: "CN=partenaire-paiement,OU=Partenaires,O=Exemple"}
	_, out, _ := try(t, r, cert)
	if p := listenerOf(out, "PARTENAIRES"); p.State != "named" || p.Principal != "partenaire-paiement" || p.Differs {
		t.Fatalf("the brokers agree: %+v", p)
	}
	set(2, rules, "DEFAULT")
	_, out, _ = try(t, r, cert)
	p := listenerOf(out, "PARTENAIRES")
	if p.State != "unknown" || p.Principal != "" || p.Access != nil || !p.Differs || !strings.Contains(p.Why, `broker 1 (and 10 alike) names it "partenaire-paiement", broker 2 names it "CN=partenaire-paiement,OU=Partenaires,O=Exemple"`) {
		t.Errorf("two names: %+v", p)
	}
	// What each broker makes of it, for the screen to say it in its language.
	each := func(l CertificateListener) string {
		var out []string
		for _, b := range l.ByBroker {
			out = append(out, fmt.Sprintf("%v %s %s%s", b.Brokers, b.State, b.Principal, b.WhyCode))
		}
		return l.WhyCode + ": " + strings.Join(out, ", ")
	}
	if got := each(p); got != "disagree: [1 3 4 5 6 7 8 9 10 11 12] named partenaire-paiement, [2] named CN=partenaire-paiement,OU=Partenaires,O=Exemple" {
		t.Errorf("by broker: %s", got)
	}
	if p := listenerOf(out, "PROD"); p.State != "named" || p.Access == nil {
		t.Errorf("the other listener: %+v", p)
	}
	// A broker that differs on the other listener alone is not told apart here.
	set(3, "listener.name.prod.ssl.principal.mapping.rules", "RULE:^CN=([^,]*),.*$/$1/")
	_, out, _ = try(t, r, cert)
	if got := each(listenerOf(out, "PARTENAIRES")); got != "disagree: [1 3 4 5 6 7 8 9 10 11 12] named partenaire-paiement, [2] named CN=partenaire-paiement,OU=Partenaires,O=Exemple" {
		t.Errorf("by broker, one of them differing on PROD: %s", got)
	}
	if got := each(listenerOf(out, "PROD")); !strings.HasPrefix(got, "disagree: [1 2 4 5 6 7 8 9 10 11 12] named ") || !strings.HasSuffix(got, ", [3] named partenaire-paiement") {
		t.Errorf("by broker on PROD: %s", got)
	}
	if _, out, _ = try(t, r, CertificateIn{Name: "partenaire-paiement"}); listenerOf(out, "PARTENAIRES").State != "named" {
		t.Errorf("a short name that broker 1 gives: %+v", listenerOf(out, "PARTENAIRES"))
	}
	set(2, rules, "RULE:^CN=(.*?),OU=Paiement,.*$/$1/")
	if _, out, _ = try(t, r, cert); !strings.Contains(listenerOf(out, "PARTENAIRES").Why, "broker 2 refuses it") ||
		each(listenerOf(out, "PARTENAIRES")) != "disagree: [1 3 4 5 6 7 8 9 10 11 12] named partenaire-paiement, [2] refused " {
		t.Errorf("one refuses it: %+v", listenerOf(out, "PARTENAIRES"))
	}
	// Another rule that gives the same name is no disagreement.
	set(2, rules, "RULE:^CN=([^,]*),.*$/$1/")
	if _, out, _ = try(t, r, cert); listenerOf(out, "PARTENAIRES").State != "named" || !listenerOf(out, "PARTENAIRES").Differs {
		t.Errorf("the same name by another rule: %+v", listenerOf(out, "PARTENAIRES"))
	}
	set(2, asks, "none")
	if _, out, _ = try(t, r, cert); !strings.Contains(listenerOf(out, "PARTENAIRES").Why, "broker 2 asks for no certificate") ||
		each(listenerOf(out, "PARTENAIRES")) != "disagree: [1 3 4 5 6 7 8 9 10 11 12] named partenaire-paiement, [2] unknown "+lsnNoCert {
		t.Errorf("one asks for none: %+v", listenerOf(out, "PARTENAIRES"))
	}
}

// A name that is neither proven nor excluded says why it is not known.
func TestANameThatIsNotProvenSaysWhy(t *testing.T) {
	r := certificateRig(t)
	for _, b := range r.c.coll.Latest().Topology.Brokers {
		if err := r.sim.SetBrokerConfig(b.ID, "listener.name.partenaires.ssl.principal.mapping.rules", "RULE:^.*(CN=[a-z]+)?.*$/$1x$1/"); err != nil {
			t.Fatal(err)
		}
	}
	r.clk.Advance(time.Hour)
	r.run(2)
	_, out, _ := try(t, r, CertificateIn{Name: "batch"})
	for _, l := range out.Listeners {
		if l.State == "unknown" && (l.Why == "" || l.WhyCode == "") {
			t.Errorf("unknown, and no word of it: %+v", l)
		}
	}
	if listenerOf(out, "PARTENAIRES").State != "unknown" {
		t.Errorf("the rule was to be undecided: %+v", listenerOf(out, "PARTENAIRES"))
	}
}
