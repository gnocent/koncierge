package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/security"
	"koncierge/internal/source"
)

// A broker with the settings given: the listeners of a cluster that names its clients by certificate, unless `over` says otherwise.
func namedBroker(id int32, over map[string]string) source.Broker {
	s := map[string]string{
		"listeners":                      "PROD://:9093,PARTENAIRES://:29093,REPLICATION://:19093",
		"listener.security.protocol.map": "PROD:SSL,PARTENAIRES:SSL,REPLICATION:PLAINTEXT",
		"inter.broker.listener.name":     "REPLICATION",
		"ssl.client.auth":                "required",
		"listener.name.partenaires.ssl.principal.mapping.rules": "RULE:^CN=(.*?),.*$/$1/,DEFAULT",
	}
	for k, v := range over {
		if v == "-" {
			delete(s, k)
		} else {
			s[k] = v
		}
	}
	b := source.Broker{ID: id}
	for _, k := range slices.Sorted(maps.Keys(s)) {
		b.Settings = append(b.Settings, source.ConfigEntry{Key: k, Value: s[k]})
	}
	return b
}

// plainBroker is namedBroker whose PARTENAIRES has no rule of its own: no listener gives a name that is not one of a certificate.
func plainBroker(id int32, over map[string]string) source.Broker {
	o := map[string]string{"listener.name.partenaires.ssl.principal.mapping.rules": "-"}
	maps.Copy(o, over)
	return namedBroker(id, o)
}

func namedTopology(bs ...source.Broker) *source.Topology { return &source.Topology{At: 1, Brokers: bs} }

// named computes the origin of the names on a cluster whose SCRAM accounts are read and are those given.
func namedOf(t *testing.T, topo *source.Topology, scram []string, names ...string) *named {
	t.Helper()
	in := namedInput{SCRAM: map[string]bool{}, SCRAMRead: true, ACLs: func(string) int { return 2 }}
	for _, n := range scram {
		in.SCRAM[n] = true
	}
	in.Names = append(slices.Clone(scram), names...)
	slices.Sort(in.Names)
	return nameAccounts(topo, in, &ruleSets{})
}

func givesOf(a *accountNamed, listener string) listenerGives {
	for _, g := range a.Names {
		if g.Listener == listener {
			return g
		}
	}
	return listenerGives{}
}

func TestNamingTheOriginOfAMixedCluster(t *testing.T) {
	const spaced, proper = "CN=facturation, OU=Paiement, O=Exemple", "CN=facturation,OU=Paiement,O=Exemple"
	got := namedOf(t, namedTopology(namedBroker(1, nil)), []string{"partenaire-paiement", "svc-scram"},
		proper, spaced, "cn=ops,ou=Plateforme,o=Exemple", "contractor", "ANONYMOUS")
	want := map[string]struct{ origin, why, never, neverWhy string }{
		"partenaire-paiement": {originPassword, "", "", ""}, // a listener gives it, and the cluster lists it: a password
		"svc-scram":           {originPassword, "", "", ""},
		proper:                {originCertificate, "", "", ""},
		spaced:                {originCertificate, "", "never", neverSpaces},
		"contractor":          {originCertificate, "", "", ""}, // PARTENAIRES gives its CN alone
		"ANONYMOUS":           {originUnknown, whyAnonymous, "", ""},
	}
	for name, w := range want {
		a := got.Accounts[name]
		if a == nil || a.Origin != w.origin || a.Why != w.why || a.Never != (w.never != "") || a.NeverWhy != w.neverWhy {
			t.Errorf("%s: %+v, want %+v", name, a, w)
		}
	}
	if a := got.Accounts["cn=ops,ou=Plateforme,o=Exemple"]; a.Origin != originCertificate || !a.Never || a.NeverWhy != neverCase {
		t.Errorf("a name in lower case: %+v", a)
	}
	if got.Origins[originPassword] != 2 || got.Origins[originCertificate] != 4 || got.Origins[originUnknown] != 1 || got.Never[originCertificate] != 2 || got.NeverACLs[originCertificate] != 4 {
		t.Errorf("%v never %v (%v ACLs)", got.Origins, got.Never, got.NeverACLs)
	}
	a := got.Accounts[proper]
	if a.CN != "facturation" || a.OU != "Paiement" {
		t.Errorf("cn %q ou %q", a.CN, a.OU)
	}
	if g := givesOf(a, "PROD"); g.Gives != security.GivesYes || g.Rule != 0 || g.Name != proper {
		t.Errorf("PROD gives %+v", g)
	}
	if g := givesOf(a, "PARTENAIRES"); g.Gives != security.GivesNo || g.Name != "facturation" || g.Rule != 1 {
		t.Errorf("PARTENAIRES gives %+v", g)
	}
	if g := givesOf(got.Accounts[spaced], "PROD"); g.Gives != security.GivesNo || g.Name != proper || g.Rule != 0 {
		t.Errorf("a spaced name on PROD gives %+v", g)
	}
	if g := givesOf(got.Accounts["contractor"], "PARTENAIRES"); g.Gives != security.GivesYes || g.Rule != 1 || g.Name != "contractor" {
		t.Errorf("a short name on PARTENAIRES gives %+v", g)
	}
	if names := got.Accounts["ANONYMOUS"].Names; names != nil {
		t.Errorf("an account of unknown origin has columns: %v", names)
	}
	// Where no listener gives a short name, it is of unknown origin, and never given.
	got = namedOf(t, namedTopology(plainBroker(1, nil)), nil, "alice")
	if a := got.Accounts["alice"]; a.Origin != originUnknown || a.Why != whyNoListener || !a.Never || a.NeverWhy != neverShort || a.Names != nil {
		t.Errorf("%+v", a)
	}
}

func TestNamingListenersAreReadAsKafkaReadsThem(t *testing.T) {
	got := namedOf(t, namedTopology(namedBroker(1, nil)), nil)
	want := []listenerOut{
		{Name: "PROD", Auth: "certificate", State: "ok", Rules: "DEFAULT"},
		{Name: "PARTENAIRES", Auth: "certificate", State: "ok", Rules: "RULE:^CN=(.*?),.*$/$1/,DEFAULT"},
		{Name: "REPLICATION", Auth: "none", Inter: true, State: "ok"},
	}
	if !slices.Equal(got.Listeners, want) {
		t.Errorf("%+v", got.Listeners)
	}
	// The default map names the four protocols: none of them is a listener that exists. The listener of the controllers has no column.
	got = namedOf(t, namedTopology(namedBroker(1, map[string]string{
		"listeners": "BROKER://:9092,CONTROLLER://:9093", "listener.security.protocol.map": "-", "controller.listener.names": "CONTROLLER",
		"inter.broker.listener.name": "BROKER",
	})), nil)
	if len(got.Listeners) != 1 || got.Listeners[0].Name != "BROKER" || got.Listeners[0].Auth != "none" {
		t.Errorf("a protocol map that is missing: %+v", got.Listeners)
	}
	// ssl.client.auth=requested gives ANONYMOUS to a client without certificate: said, and the name stays a certificate's.
	got = namedOf(t, namedTopology(namedBroker(1, map[string]string{"ssl.client.auth": "requested"})), nil, "CN=a,O=b")
	if l := got.Listeners[0]; l.Auth != "certificate" || !strings.Contains(l.Why, "ANONYMOUS") || l.State != "ok" {
		t.Errorf("%+v", l)
	}
	// A listener that asks for no certificate names no one.
	got = namedOf(t, namedTopology(namedBroker(1, map[string]string{"ssl.client.auth": "none"})), nil, "CN=a,O=b")
	if got.Listeners[0].Auth != "none" || got.Accounts["CN=a,O=b"].Origin != originCertificate || got.Accounts["CN=a,O=b"].Names == nil || len(got.Accounts["CN=a,O=b"].Names) != 0 || !got.Accounts["CN=a,O=b"].Never {
		t.Errorf("%+v %+v", got.Listeners, got.Accounts["CN=a,O=b"])
	}
	// Rules that cannot be computed, and a class that names the clients in its own way.
	got = namedOf(t, namedTopology(namedBroker(1, map[string]string{"listener.name.prod.ssl.principal.mapping.rules": `RULE:^CN=(?=a)(.*)$/$1/`})), nil)
	if l := got.Listeners[0]; l.State != "unknown" || !strings.Contains(l.Why, "rule 1") {
		t.Errorf("%+v", l)
	}
	got = namedOf(t, namedTopology(namedBroker(1, map[string]string{"principal.builder.class": "com.acme.Builder"})), nil)
	if l := got.Listeners[1]; l.State != "unknown" || !strings.Contains(l.Why, "com.acme.Builder") {
		t.Errorf("%+v", l)
	}
	got = namedOf(t, namedTopology(namedBroker(1, map[string]string{"principal.builder.class": "org.apache.kafka.common.security.authenticator.DefaultKafkaPrincipalBuilder"})), nil)
	if got.Listeners[1].State != "ok" {
		t.Errorf("Kafka's own class: %+v", got.Listeners[1])
	}
	got = namedOf(t, namedTopology(namedBroker(1, map[string]string{"principal.builder.class": "com.acme.MyDefaultKafkaPrincipalBuilder"})), nil)
	if got.Listeners[1].State != "unknown" {
		t.Errorf("a class whose name ends as Kafka's: %+v", got.Listeners[1])
	}
}

func TestNamingListenersThatDifferBetweenBrokers(t *testing.T) {
	// Broker 2 has no rule on PARTENAIRES, and one more listener.
	b2 := namedBroker(2, map[string]string{
		"listener.name.partenaires.ssl.principal.mapping.rules": "-", "listeners": "PROD://:9093,PARTENAIRES://:29093,REPLICATION://:19093,EXTRA://:39093",
		"listener.security.protocol.map": "PROD:SSL,PARTENAIRES:SSL,REPLICATION:PLAINTEXT,EXTRA:PLAINTEXT",
	})
	got := namedOf(t, namedTopology(namedBroker(1, nil), b2, namedBroker(3, nil)), nil, "contractor")
	differs := map[string]bool{}
	for _, l := range got.Listeners {
		differs[l.Name] = l.Differs
	}
	if !maps.Equal(differs, map[string]bool{"PROD": false, "PARTENAIRES": true, "REPLICATION": false, "EXTRA": true}) {
		t.Errorf("%v", differs)
	}
	// One variant that can give the name is enough; the brokers that cannot do not say "no" for it.
	if g := givesOf(got.Accounts["contractor"], "PARTENAIRES"); g.Gives != security.GivesYes {
		t.Errorf("%+v", g)
	}
	// All of them say no: no.
	got = namedOf(t, namedTopology(namedBroker(1, nil), b2), nil, "CN=a, OU=b, O=c")
	if g := givesOf(got.Accounts["CN=a, OU=b, O=c"], "PARTENAIRES"); g.Gives != security.GivesNo {
		t.Errorf("a name that neither rule of PARTENAIRES gives: %+v", g)
	}
	// A class of its own on one broker alone is a difference; so is a listener that is not read, or not a certificate's, on one of
	// them: what that broker may give counts in the column.
	got = namedOf(t, namedTopology(namedBroker(1, nil), namedBroker(2, map[string]string{"listener.name.prod.principal.builder.class": "com.acme.Builder"})), nil, "alice")
	if l, g := got.Listeners[0], givesOf(got.Accounts["alice"], "PROD"); l.Name != "PROD" || !l.Differs || l.State != "unknown" || g.Gives == security.GivesNo {
		t.Errorf("a class on broker 2 alone: %+v gives %+v", l, g)
	}
	for proto, want := range map[string]security.Gives{"SASL_SSL": security.GivesUnproven, "ODD": security.GivesUnknown} {
		other := namedBroker(2, map[string]string{"listener.security.protocol.map": "PROD:" + proto + ",PARTENAIRES:SSL,REPLICATION:PLAINTEXT", "sasl.enabled.mechanisms": "PLAIN"})
		got = namedOf(t, namedTopology(namedBroker(1, nil), other), nil, "CN=a, O=b")
		if g := givesOf(got.Accounts["CN=a, O=b"], "PROD"); g.Gives != want || !got.Listeners[0].Differs {
			t.Errorf("PROD in %s on broker 2: %+v, want %s", proto, g, want)
		}
	}
	// A broker that is not read leaves the listener in doubt, and no name "never given".
	b3 := namedBroker(3, nil)
	b3.ConfigErr = &source.ConfigFailure{Reason: source.ConfigDenied}
	got = namedOf(t, namedTopology(namedBroker(1, nil), b3), nil, "alice")
	if a := got.Accounts["alice"]; a.Never || !slices.Equal(got.Unread, []int32{3}) || got.Listeners[0].State != "unknown" {
		t.Errorf("%+v %v %+v", a, got.Unread, got.Listeners[0])
	}
}

// A name is said never given only when every listener of every broker, those of the controllers and the brokers included, says
// no: each doubt leaves it as it is.
func TestNamingNeverStopsAtEachDoubt(t *testing.T) {
	run := func(t *testing.T, topo *source.Topology, scramRead bool, name string) *accountNamed {
		in := namedInput{SCRAM: map[string]bool{}, SCRAMRead: scramRead, Names: []string{name}}
		return nameAccounts(topo, in, &ruleSets{}).Accounts[name]
	}
	control := run(t, namedTopology(plainBroker(1, nil)), true, "alice")
	if !control.Never || control.NeverWhy != neverShort {
		t.Fatalf("the control: %+v", control)
	}
	unread := namedBroker(2, nil)
	unread.Settings = nil // a broker that did not answer
	denied := namedBroker(2, nil)
	denied.ConfigErr = &source.ConfigFailure{Reason: source.ConfigDenied} // one that answered before, and keeps its old settings
	sasl := func(mech string, more ...string) map[string]string {
		s := map[string]string{
			"listeners": "PROD://:9093,REPLICATION://:19093,SASL://:9094", "listener.security.protocol.map": "PROD:SSL,REPLICATION:PLAINTEXT,SASL:SASL_SSL",
			"sasl.enabled.mechanisms": mech,
		}
		for i := 0; i+1 < len(more); i += 2 {
			s[more[i]] = more[i+1]
		}
		return s
	}
	// What Kafka answers of a secret: no value, and where it comes from when it is set.
	secret := func(key, from string) source.Broker {
		b := plainBroker(1, sasl("SCRAM-SHA-512"))
		b.Settings = append(b.Settings, source.ConfigEntry{Key: key, Source: from, Sensitive: true})
		return b
	}
	holds := func(topo *source.Topology, replicas ...int32) *source.Topology {
		topo.Topics = []source.Topic{{Name: "orders", Partitions: []source.Partition{{Replicas: replicas}}}}
		return topo
	}
	const verifier = ".sasl.server.callback.handler.class"
	for _, c := range []struct {
		name      string
		topo      *source.Topology
		scramRead bool
		name2     string
	}{
		{"unproven", namedTopology(namedBroker(1, map[string]string{"listener.name.partenaires.ssl.principal.mapping.rules": "RULE:^CN=(.*?),.*$/$1/"})), true, "a,b"},
		{"rules that are not computed", namedTopology(namedBroker(1, map[string]string{"listener.name.partenaires.ssl.principal.mapping.rules": `RULE:^CN=(?=a)(.*)$/$1/`})), true, "alice"},
		{"a broker that is silent", namedTopology(plainBroker(1, nil), unread), true, "alice"},
		{"a broker that keeps old settings", namedTopology(plainBroker(1, nil), denied), true, "alice"},
		{"SASL PLAIN", namedTopology(plainBroker(1, sasl("SCRAM-SHA-512,PLAIN"))), true, "alice"},
		{"SASL OAUTHBEARER", namedTopology(plainBroker(1, sasl("OAUTHBEARER"))), true, "alice"},
		{"SASL GSSAPI by default", namedTopology(plainBroker(1, sasl(""))), true, "alice"},
		{"SCRAM that is not read", namedTopology(plainBroker(1, sasl("SCRAM-SHA-256"))), false, "alice"},
		{"a class of its own", namedTopology(plainBroker(1, map[string]string{"principal.builder.class": "com.acme.Builder"})), true, "alice"},
		{"a class of its own on one listener", namedTopology(plainBroker(1, map[string]string{"listener.name.prod.principal.builder.class": "com.acme.Builder"})), true, "alice"},
		{"a controller that is not read", namedTopology(plainBroker(1, map[string]string{"controller.listener.names": "CONTROLLER", "listener.security.protocol.map": "PROD:SSL,PARTENAIRES:SSL,REPLICATION:PLAINTEXT,CONTROLLER:SSL"})), true, "alice"},
		{"a protocol that is not read", namedTopology(plainBroker(1, map[string]string{"listener.security.protocol.map": "PROD:SSL,PARTENAIRES:SSL"})), true, "alice"},
		{"a stopped broker that holds replicas", holds(namedTopology(plainBroker(1, nil)), 1, 2), true, "alice"},
		{"SCRAM checked by a class of its own", namedTopology(plainBroker(1, sasl("SCRAM-SHA-512", "listener.name.sasl.scram-sha-512"+verifier, "com.acme.Vault"))), true, "alice"},
		{"SCRAM with delegation tokens", namedTopology(secret("delegation.token.secret.key", "STATIC_BROKER_CONFIG")), true, "alice"},
		{"SCRAM with delegation tokens, as 3.9 names them", namedTopology(secret("delegation.token.master.key", "STATIC_BROKER_CONFIG")), true, "alice"},
		{"rules that the broker hides", namedTopology(secret("listener.name.prod.ssl.principal.mapping.rules", "STATIC_BROKER_CONFIG")), true, "alice"},
		{"no broker", namedTopology(), true, "alice"},
		{"no topology", nil, true, "alice"},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := run(t, c.topo, c.scramRead, c.name2)
			if a.Never {
				t.Errorf("said never given: %+v", a)
			}
		})
	}
	// SCRAM alone beside the certificates is no doubt: the names that the cluster does not list are given to no one by it. Nor is a
	// secret that is not set, the class that checks another mechanism, or a broker whose replicas are all listed.
	for name, topo := range map[string]*source.Topology{
		"SCRAM only":               namedTopology(plainBroker(1, sasl("SCRAM-SHA-256,SCRAM-SHA-512"))),
		"no delegation token":      namedTopology(secret("delegation.token.secret.key", source.ConfigDefault)),
		"a class that is not read": namedTopology(plainBroker(1, sasl("SCRAM-SHA-512", "listener.name.sasl.plain"+verifier, "com.acme.Vault"))),
		"every broker listed":      holds(namedTopology(plainBroker(1, nil)), 1),
	} {
		if got := run(t, topo, true, "alice"); !got.Never {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// Each name that no listener gives says why, and the reason is the one that a person can act on.
func TestNamingSaysWhyANameIsNeverGiven(t *testing.T) {
	named := namedTopology(plainBroker(1, nil))
	password := namedTopology(namedBroker(1, map[string]string{"listeners": "SASL://:9094", "listener.security.protocol.map": "SASL:SASL_SSL",
		"inter.broker.listener.name": "SASL", "sasl.enabled.mechanisms": "SCRAM-SHA-512"}))
	ruled := namedTopology(namedBroker(1, map[string]string{"ssl.principal.mapping.rules": "RULE:^CN=(.*?),.*$/$1/"}))
	for _, c := range []struct {
		topo       *source.Topology
		name, want string
	}{
		{named, "alice", neverShort},
		{named, "CN=alice, O=Exemple", neverSpaces},
		{named, "cn=alice,O=Exemple", neverCase},
		{named, `CN=alice,O="Exemple"`, neverWritten},
		{named, "CN=alice,EMAILADDRESS=a@b", neverWritten}, // Kafka writes the number of this attribute
		{ruled, "CN=alice,O=Exemple", neverRule},
		{password, "CN=alice,O=Exemple", neverNoListener},
		{password, "CN=alice, O=Exemple", neverNoListener},
		{password, "alice", neverShort},
	} {
		if a := namedOf(t, c.topo, nil, c.name).Accounts[c.name]; !a.Never || a.NeverWhy != c.want {
			t.Errorf("%s: never %v, %q; want %q", c.name, a.Never, a.NeverWhy, c.want)
		}
	}
}

// An account that another tool makes, with its ACL, between two readings is in the ACLs and not in the older list of the SCRAM
// accounts: it is not taken for a name that nobody has. Neither is any name while that list is being read again.
func TestNamingReadsTheSCRAMAccountsAfterTheNames(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	ctx := context.Background()
	r.c.readUsers(ctx)
	r.clk.Advance(10 * time.Second)
	r.c.coll.CollectTopology(ctx) // the settings are as recent as the readings: a topology that is not proves nothing
	if err := r.c.src.SCRAMUpsert(ctx, "late", "SCRAM-SHA-512", 4096, "late-password"); err != nil {
		t.Fatal(err)
	}
	if err := r.c.src.ACLsCreate(ctx, []security.ACL{{ResourceType: security.Topic, Pattern: security.Literal, Name: "late", Principal: "User:late", Host: "*", Operation: security.Read, Permission: security.Allow}}); err != nil {
		t.Fatal(err)
	}
	acls, users, quotas := r.c.readNaming(ctx)
	if a := r.c.namedAccounts(ctx, acls, users, quotas).Accounts["late"]; a == nil || a.Origin != originPassword {
		t.Errorf("an account made between two readings: %+v", a)
	}
	known := r.c.namedAccounts(ctx, acls, users, quotas)
	users.err, users.pending, users.kept = pendingError(), true, true
	again := r.c.namedAccounts(ctx, acls, users, quotas)
	if known.Never[originUnknown] == 0 || len(again.Never) != 0 || again.Accounts["late"].Origin != originPassword {
		t.Errorf("never given: %v, then %v while the list is read again; %+v", known.Never, again.Never, again.Accounts["late"])
	}
}

// meanwhileACLs reads the SCRAM accounts while the reading of the ACLs goes on, then an account is made with its ACL before it ends.
type meanwhileACLs struct {
	source.Source
	during func()
}

func (s meanwhileACLs) ACLs(ctx context.Context) ([]security.ACL, error) {
	s.during()
	return s.Source.ACLs(ctx)
}

// A list of the SCRAM accounts that another page read while the ACLs were being read does not know an account made before their end.
func TestNamingReadsTheSCRAMAccountsOnceTheNamesAreOver(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	ctx := context.Background()
	src := r.c.src
	r.c.readQuotas(ctx) // read already, as another page leaves them: the names that they give are known before the ACLs end
	r.c.src = meanwhileACLs{src, func() {
		r.clk.Advance(100 * time.Millisecond)
		r.c.readUsers(ctx)
		r.clk.Advance(time.Second)
		if err := src.SCRAMUpsert(ctx, "late", "SCRAM-SHA-512", 4096, "late-password"); err != nil {
			t.Error(err)
		}
		if err := src.ACLsCreate(ctx, []security.ACL{{ResourceType: security.Topic, Pattern: security.Literal, Name: "late", Principal: "User:late", Host: "*", Operation: security.Read, Permission: security.Allow}}); err != nil {
			t.Error(err)
		}
		r.clk.Advance(time.Second)
	}}
	if a := namedNow(ctx, r.c).Accounts["late"]; a == nil || a.Origin != originPassword || a.Never {
		t.Errorf("an account made while the ACLs were read: %+v", a)
	}
}

// The accounts are listed on a cluster whose ACLs take longer than the page waits.
func TestNamingListsTheAccountsWhenTheACLsAreSlow(t *testing.T) {
	was := readBudget
	readBudget = 2 * time.Second
	t.Cleanup(func() { readBudget = was })
	r := rigWith(t, securitySim)
	r.run(2)
	r.c.src = slowACLs{r.c.src, 5 * time.Second, new(atomic.Int32)}
	var got usersOut
	r.get("/api/v1/clusters/demo/security/users", &got)
	if got.State != security.StateOK || got.Total == 0 || got.ACLs == nil || got.ACLs.State != security.StatePending {
		t.Errorf("%s, %d accounts, ACLs %+v", got.State, got.Total, got.ACLs)
	}
}

// ACLs that are slower than the delay leave the quotas read: the two are asked together, not one after the other.
func TestNamingReadsTheQuotasWhileTheACLsAreSlow(t *testing.T) {
	was := readBudget
	readBudget = 2 * time.Second
	t.Cleanup(func() { readBudget = was })
	r := rigWith(t, securitySim)
	r.run(2)
	r.c.src = slowACLs{r.c.src, 5 * time.Second, new(atomic.Int32)}
	acls, _, quotas := r.c.readNaming(context.Background())
	if acls.usable() || !quotas.usable() || quotas.pending {
		t.Errorf("ACLs usable %v, quotas usable %v pending %v", acls.usable(), quotas.usable(), quotas.pending)
	}
}

func TestNamingAnyNameOfASaslListenerIsUnknown(t *testing.T) {
	topo := namedTopology(namedBroker(1, map[string]string{
		"listeners": "PROD://:9093,SASL://:9094", "listener.security.protocol.map": "PROD:SSL,SASL:SASL_SSL", "sasl.enabled.mechanisms": "PLAIN",
	}))
	got := namedOf(t, topo, nil, "contractor", "CN=a,O=b")
	if a := got.Accounts["contractor"]; a.Origin != originUnknown || a.Why != whySaslAny {
		t.Errorf("a short name: %+v", a)
	}
	if a := got.Accounts["CN=a,O=b"]; a.Origin != originCertificate || a.Never {
		t.Errorf("a certificate name: %+v", a)
	}
	// SCRAM accounts that are not read: a short name may be one of them.
	in := namedInput{Names: []string{"contractor"}, SCRAM: map[string]bool{}}
	if a := nameAccounts(namedTopology(namedBroker(1, nil)), in, &ruleSets{}).Accounts["contractor"]; a.Origin != originUnknown || a.Why != whyScramUnread {
		t.Errorf("%+v", a)
	}
}

func TestNamingAControllerNameIsNeverAccused(t *testing.T) {
	never := func(over map[string]string, name string) *named {
		over["controller.listener.names"] = "CONTROLLER"
		return namedOf(t, namedTopology(plainBroker(1, over)), nil, name)
	}
	const protocols = "PROD:SSL,PARTENAIRES:SSL,REPLICATION:PLAINTEXT,CONTROLLER:"
	// Dedicated controllers on SSL: their rules are not read, the names of the brokers may be theirs.
	if got := never(map[string]string{"listener.security.protocol.map": protocols + "SSL"}, "alice"); got.Accounts["alice"].Never {
		t.Error("said never given while the listener of the controllers is SSL and not read")
	}
	// On PLAINTEXT the controllers name every client ANONYMOUS, which no other name is.
	if got := never(map[string]string{"listener.security.protocol.map": protocols + "PLAINTEXT"}, "alice"); !got.Accounts["alice"].Never {
		t.Error("the controllers on PLAINTEXT give no name")
	}
	// A combined node serves its listener of the controllers: its rules are read, and it has no column. PROD and PARTENAIRES give
	// this name to no one; the controllers do.
	const broker = "CN=broker-1,O=Exemple"
	got := never(map[string]string{
		"listeners":                      "PROD://:9093,PARTENAIRES://:29093,REPLICATION://:19093,CONTROLLER://:9095",
		"listener.security.protocol.map": protocols + "SSL", "listener.name.prod.ssl.principal.mapping.rules": "RULE:^CN=nobody$/x/",
		"listener.name.partenaires.ssl.principal.mapping.rules": "RULE:^CN=nobody$/x/",
	}, broker)
	if a := got.Accounts[broker]; a.Never || givesOf(a, "PROD").Gives != security.GivesNo || givesOf(a, "PARTENAIRES").Gives != security.GivesNo {
		t.Errorf("%+v", a)
	}
	if slices.ContainsFunc(got.Listeners, func(l listenerOut) bool { return l.Name == "CONTROLLER" }) {
		t.Errorf("a column for the controllers: %+v", got.Listeners)
	}
	// Without their listener, the same cluster gives the name to no one.
	got = never(map[string]string{
		"listener.security.protocol.map": protocols + "PLAINTEXT", "listener.name.prod.ssl.principal.mapping.rules": "RULE:^CN=nobody$/x/",
		"listener.name.partenaires.ssl.principal.mapping.rules": "RULE:^CN=nobody$/x/",
	}, broker)
	if !got.Accounts[broker].Never {
		t.Errorf("%+v", got.Accounts[broker])
	}
}

func TestNamingAnonymousIsNeverAccused(t *testing.T) {
	got := namedOf(t, namedTopology(namedBroker(1, nil)), nil, "ANONYMOUS")
	if a := got.Accounts["ANONYMOUS"]; a.Never || a.Why != whyAnonymous || len(got.Never) != 0 {
		t.Errorf("%+v", a)
	}
}

func TestNamingAReversedNameIsNotAccused(t *testing.T) {
	// Made with openssl -subj "/CN=…/O=…": Java writes the name in that order, and PROD gives it whole.
	got := namedOf(t, namedTopology(namedBroker(1, nil)), nil, "O=Exemple,OU=Paiement,CN=facturation")
	a := got.Accounts["O=Exemple,OU=Paiement,CN=facturation"]
	if a.Never || a.Origin != originCertificate || givesOf(a, "PROD").Gives != security.GivesYes {
		t.Errorf("%+v", a)
	}
}

// What a name lacks of the way Kafka writes it says why it is never given.
func TestNamingASpacedNameIsNeverGiven(t *testing.T) {
	for name, why := range map[string]string{
		"CN=a, OU=b, O=c": neverSpaces,
		"cn=a,ou=b,o=c":   neverCase,
		"CN=a,OU=b,O=c":   "", // given whole
	} {
		a := namedOf(t, namedTopology(namedBroker(1, nil)), nil, name).Accounts[name]
		if a.Never != (why != "") || a.NeverWhy != why {
			t.Errorf("%s: %+v", name, a)
		}
	}
	// The rules give another name to the certificate of that name.
	topo := namedTopology(namedBroker(1, map[string]string{"listener.name.prod.ssl.principal.mapping.rules": "RULE:^CN=(.*?),.*$/$1/", "listener.name.partenaires.ssl.principal.mapping.rules": "RULE:^CN=(.*?),.*$/$1/"}))
	if a := namedOf(t, topo, nil, "CN=a,O=b").Accounts["CN=a,O=b"]; !a.Never || a.NeverWhy != neverRule || givesOf(a, "PROD").Name != "a" {
		t.Errorf("%+v", a)
	}
}

// 10 000 names on 3 listeners: the rules are read once each, whatever the brokers and the names.
func TestNamingNamesOfALargeCluster(t *testing.T) {
	var names []string
	for i := range 10000 {
		if i%5 == 0 {
			names = append(names, fmt.Sprintf("short-%d", i))
		} else {
			names = append(names, fmt.Sprintf("CN=app-%d,OU=Team-%d,O=Exemple", i, i%7))
		}
	}
	slices.Sort(names)
	rs := &ruleSets{}
	in := namedInput{Names: names, SCRAM: map[string]bool{}, SCRAMRead: true}
	got := nameAccounts(namedTopology(namedBroker(1, nil), namedBroker(2, nil), namedBroker(3, nil)), in, rs)
	if len(got.Accounts) != 10000 || got.Origins[originCertificate] != 10000 || len(got.Never) != 0 {
		t.Errorf("%v never %v", got.Origins, got.Never)
	}
	if rs.parsed != 2 { // DEFAULT, and the rule of PARTENAIRES
		t.Errorf("%d sets of rules were read", rs.parsed)
	}
	// The names are computed once per set of readings, not at each request.
	var cache namedCache
	compute := func(rs *ruleSets) *named { return nameAccounts(namedTopology(namedBroker(1, nil)), in, rs) }
	first := cache.get(namedKey{topo: 1, acls: 1}, compute)
	if again := cache.get(namedKey{topo: 1, acls: 1}, compute); again != first || cache.runs != 1 {
		t.Errorf("computed %d times", cache.runs)
	}
	cache.get(namedKey{topo: 1, acls: 2}, compute)
	if cache.runs != 2 || cache.rules.parsed != 2 {
		t.Errorf("computed %d times, %d sets of rules read", cache.runs, cache.rules.parsed)
	}
}

// The rig of the certificates: the preset gives the screen its three kinds of accounts, and the readings that they rest on date them.
func TestNamingOfTheCertificatesPreset(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: certificates\n")
	r.run(2)
	ctx := context.Background()
	named := func() *named {
		return r.c.namedAccounts(ctx, r.c.readACLs(ctx), r.c.readUsers(ctx), r.c.readQuotas(ctx))
	}
	got := named()
	if got.Origins[originCertificate] < 15 || got.Origins[originPassword] != 0 || !maps.Equal(got.Never, map[string]int{originCertificate: 1}) || !maps.Equal(got.NeverACLs, map[string]int{originCertificate: 2}) {
		t.Errorf("%v never %v (%v ACLs)", got.Origins, got.Never, got.NeverACLs)
	}
	spaced := got.Accounts["CN=facturation, OU=Paiement, O=Exemple"]
	if spaced == nil || !spaced.Never || spaced.NeverWhy != neverSpaces {
		t.Errorf("%+v", spaced)
	}
	if g := givesOf(spaced, "PARTENAIRES"); g.Name != "facturation" {
		t.Errorf("%+v", g)
	}
	if again := named(); again != got || r.c.sec.named.runs != 1 {
		t.Errorf("computed %d times for the same readings", r.c.sec.named.runs)
	}
	r.clk.Advance(securityTTL + 1)
	named()
	if r.c.sec.named.runs != 2 {
		t.Errorf("computed %d times after the readings were made again", r.c.sec.named.runs)
	}
	// A change of the security drops them, whatever the clock says.
	r.c.sec.invalidate(r.clk.Now())
	named()
	if r.c.sec.named.runs != 3 {
		t.Errorf("computed %d times after a change", r.c.sec.named.runs)
	}
	// The small preset lists SCRAM accounts, and its clients are not named by certificates.
	small := newRig(t)
	small.run(2)
	sm := small.c.namedAccounts(ctx, small.c.readACLs(ctx), small.c.readUsers(ctx), small.c.readQuotas(ctx))
	if sm.Origins[originPassword] == 0 || sm.Origins[originCertificate] != 0 {
		t.Errorf("%v", sm.Origins)
	}
}

// protectKoncierge and principal are the guards of Koncierge's own account: no name that the listeners compute reaches them.
func TestNamingTheComputedNameNeverReachesTheGuard(t *testing.T) {
	fset := token.NewFileSet()
	files, err := parser.ParseDir(fset, ".", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	bodies := map[string][]*ast.FuncDecl{}
	home := map[*ast.FuncDecl]bool{} // declared in security_names.go
	ours := map[string]bool{}        // what security_names.go declares
	for _, f := range files["clusters"].Files {
		name := fset.File(f.Pos()).Name()
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok {
				bodies[fn.Name.Name] = append(bodies[fn.Name.Name], fn)
				home[fn] = strings.HasSuffix(name, "security_names.go")
				if strings.HasSuffix(name, "security_names.go") && (fn.Recv == nil || fn.Name.Name == "namedAccounts") {
					ours[fn.Name.Name] = true // the methods of its own types are named as others are: only the functions say it
				}
			}
		}
	}
	for _, root := range []string{"protectKoncierge", "principal"} {
		if len(bodies[root]) == 0 {
			t.Fatalf("%s is not found", root)
		}
	}
	seen := map[string]bool{}
	var walk func(name string)
	walk = func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		if ours[name] {
			t.Errorf("the guard reaches %s, which is of security_names.go", name)
		}
		for _, fn := range bodies[name] {
			if home[fn] {
				continue // a method of the same name as one of the guards' calls, not a call that it makes
			}
			if name == "registerSecurity" {
				continue // the table of the routes, which the guards reach only by the name Register: its handlers serve the names, they are not called by a guard
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.Ident:
					if len(bodies[x.Name]) > 0 {
						walk(x.Name)
					}
				case *ast.SelectorExpr:
					if p, ok := x.X.(*ast.Ident); ok && p.Name == "security" && (strings.Contains(x.Sel.Name, "NameRules") || strings.HasPrefix(x.Sel.Name, "ParseCertName")) {
						t.Errorf("the guard calls security.%s", x.Sel.Name)
					}
					if len(bodies[x.Sel.Name]) > 0 {
						walk(x.Sel.Name)
					}
				}
				return true
			})
		}
	}
	for _, root := range []string{"protectKoncierge", "principal"} {
		walk(root)
	}
}

// A doubt that keeps a name from being judged is said: a count of none never given, beside a listener that answers "unknown", says nothing.
func TestNamingJudgesNothingWhileAListenerIsUnknown(t *testing.T) {
	scram := namedTopology(plainBroker(1, map[string]string{
		"listeners": "PROD://:9093,REPLICATION://:19093,SASL://:9094", "listener.security.protocol.map": "PROD:SSL,REPLICATION:PLAINTEXT,SASL:SASL_SSL",
		"sasl.enabled.mechanisms": "SCRAM-SHA-512",
	}))
	lookahead := namedTopology(namedBroker(1, map[string]string{"listener.name.partenaires.ssl.principal.mapping.rules": `RULE:^CN=(?=a)(.*)$/$1/`}))
	// A rule whose end is open ('.*' before the missing '$') cannot be proven either way: "unproven", not "unknown".
	unproven := namedTopology(namedBroker(1, map[string]string{"listener.name.partenaires.ssl.principal.mapping.rules": `RULE:^CN=([^,]+).*/$1/`}))
	for name, c := range map[string]struct {
		topo      *source.Topology
		scramRead bool
	}{
		"SCRAM accounts that are not read": {scram, false},
		"a rule that is not computed":      {lookahead, true},
		"a rule that proves nothing":       {unproven, true},
	} {
		in := namedInput{SCRAM: map[string]bool{}, SCRAMRead: c.scramRead, Names: []string{"CN=alice, O=Exemple"}}
		got := nameAccounts(c.topo, in, &ruleSets{})
		if a := got.Accounts[in.Names[0]]; a.Never || got.Judged[originCertificate] {
			t.Errorf("%s: never %v, judged %v", name, a.Never, got.Judged)
		}
	}
	// Everything is read, and the name is given to no one: judged.
	in := namedInput{SCRAM: map[string]bool{}, SCRAMRead: true, Names: []string{"CN=alice, O=Exemple"}}
	if got := nameAccounts(namedTopology(namedBroker(1, nil)), in, &ruleSets{}); !got.Judged[originCertificate] {
		t.Errorf("judged %v", got.Judged)
	}
}

// Settings that may be older than the readings of the accounts prove nothing: no name is never given, and the reason is the one of
// settings that are not read. The collection that comes back again gives the proof back.
func TestNamingAStaleTopologyProvesNothing(t *testing.T) {
	in := namedInput{SCRAM: map[string]bool{}, SCRAMRead: true, Names: []string{"alice"}, Stale: true}
	got := nameAccounts(namedTopology(plainBroker(1, nil)), in, &ruleSets{})
	if a := got.Accounts["alice"]; a.Never || a.Why != whyNotRead || got.Judged[originUnknown] || len(got.Never) != 0 {
		t.Errorf("%+v %v", a, got.Judged)
	}
	// A reason that is already established stays the first: a listener that takes any name is said so, stale settings or not.
	any := namedTopology(plainBroker(1, map[string]string{
		"listeners": "SASL://:9094", "listener.security.protocol.map": "SASL:SASL_SSL", "inter.broker.listener.name": "SASL", "sasl.enabled.mechanisms": "PLAIN",
	}))
	if a := nameAccounts(any, in, &ruleSets{}).Accounts["alice"]; a.Why != whySaslAny {
		t.Errorf("stale settings and a listener that takes any name: %q", a.Why)
	}
	// The collection fails for real: the settings of the brokers may have changed meanwhile, and nothing is asked of them.
	r := rigWith(t, securitySim)
	r.run(2)
	ctx := context.Background()
	r.c.coll.SetSource(failingTopology{r.c.src})
	r.c.coll.CollectTopology(ctx)
	if r.c.coll.Health().LastTopologyOK {
		t.Fatal("the collection should have failed")
	}
	stale := namedNow(ctx, r.c)
	if len(stale.Never) != 0 || stale.Judged[originUnknown] {
		t.Errorf("never %v, judged %v with a topology that failed", stale.Never, stale.Judged)
	}
	r.c.coll.SetSource(r.c.src)
	r.c.coll.CollectTopology(ctx)
	fresh := namedNow(ctx, r.c)
	if fresh.Never[originUnknown] == 0 || !fresh.Judged[originUnknown] {
		t.Errorf("never %v, judged %v once the collection came back", fresh.Never, fresh.Judged)
	}
}

// failingTopology is a source whose topology cannot be read.
type failingTopology struct{ source.Source }

func (failingTopology) Topology(context.Context) (*source.Topology, error) {
	return nil, errors.New("the brokers do not answer")
}

// namedNow reads the names and judges them, as a page does.
func namedNow(ctx context.Context, c *Cluster) *named {
	acls, users, quotas := c.readNaming(ctx)
	return c.namedAccounts(ctx, acls, users, quotas)
}

// Listeners that ask for a certificate, and rules that give that certificate no name at all: nothing to copy the rights to.
func TestNamingACertificateThatEveryListenerRefuses(t *testing.T) {
	only := map[string]string{"ssl.principal.mapping.rules": "RULE:^CN=nobody$/x/", "listener.name.partenaires.ssl.principal.mapping.rules": "RULE:^CN=nobody$/x/"}
	const name = "CN=alice,O=Exemple"
	got := namedOf(t, namedTopology(namedBroker(1, only)), nil, name, "CN=alice, O=Exemple", "cn=alice,O=Exemple")
	for n, a := range got.Accounts {
		if !a.Never || a.NeverWhy != neverRefused {
			t.Errorf("%s: %+v", n, a)
		}
	}
	// One listener that names it is enough for the usual reasons to say more.
	a := namedOf(t, namedTopology(namedBroker(1, map[string]string{"listener.name.prod.ssl.principal.mapping.rules": "RULE:^CN=nobody$/x/", "listener.name.partenaires.ssl.principal.mapping.rules": "-"})), nil, "CN=alice, O=Exemple").Accounts["CN=alice, O=Exemple"]
	if !a.Never || a.NeverWhy != neverSpaces {
		t.Errorf("%+v", a)
	}
}

// The names that no listener gives come first, so that a screen that shows the beginning of a long list shows them.
func TestNamingTheNamesNeverGivenComeFirst(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: certificates\n")
	r.run(2)
	var got usersOut
	r.get("/api/v1/clusters/demo/security/users?origin=certificate&limit=1", &got)
	if len(got.Items) != 1 || !got.Items[0].Never || got.Total < 15 {
		t.Fatalf("a page of one: %+v of %d", got.Items, got.Total)
	}
	var all usersOut
	r.get("/api/v1/clusters/demo/security/users?origin=certificate&limit=1000", &all)
	seenAlive := false
	for i, u := range all.Items {
		if seenAlive && u.Never {
			t.Fatalf("%s comes after a name that is given, at %d", u.Name, i)
		}
		seenAlive = seenAlive || !u.Never
		if i > 0 && u.Never == all.Items[i-1].Never && u.Name < all.Items[i-1].Name {
			t.Errorf("%s is out of order", u.Name)
		}
	}
}

// askedSettings answers the settings of the brokers as the cluster has them now, and counts the questions.
type askedSettings struct {
	source.Source
	by    map[int32][]source.ConfigEntry
	fail  map[int32]bool
	calls *atomic.Int32
}

func (s askedSettings) BrokerConfig(_ context.Context, id int32) ([]source.ConfigEntry, error) {
	s.calls.Add(1)
	if s.fail[id] {
		return nil, fmt.Errorf("broker %d does not answer", id)
	}
	return slices.Clone(s.by[id]), nil
}

// ruleAdded makes the brokers answer a rule that gives "newcomer" a name (the settings of the collection have none), and gives the
// name an ACL. It counts the questions, and a broker in fail answers an error.
func ruleAdded(t *testing.T, r *rig, fail ...int32) (askedSettings, []int32) {
	t.Helper()
	topo := r.c.coll.Latest().Topology
	s := askedSettings{Source: r.c.src, by: map[int32][]source.ConfigEntry{}, fail: map[int32]bool{}, calls: new(atomic.Int32)}
	var ids []int32
	for i := range topo.Brokers {
		b := &topo.Brokers[i]
		b.Settings, b.ConfigErr = plainBroker(b.ID, nil).Settings, nil
		s.by[b.ID] = namedBroker(b.ID, nil).Settings
		ids = append(ids, b.ID)
	}
	for _, id := range fail {
		s.fail[id] = true
	}
	if err := r.c.src.ACLsCreate(context.Background(), []security.ACL{{ResourceType: security.Topic, Pattern: security.Literal, Name: "t", Principal: "User:newcomer", Host: "*", Operation: security.Read, Permission: security.Allow}}); err != nil {
		t.Fatal(err)
	}
	r.c.src = s
	return s, ids
}

// A rule added since the collection, even a second ago: the name that it gives is not said never given, and the accounts of the list
// and the panel "try a certificate" judge on the same settings. Before the brokers were asked, the collection accused the name.
func TestNamingAsksTheBrokersAgainBeforeAccusing(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	ctx := context.Background()
	s, ids := ruleAdded(t, r)
	acls, users, quotas := r.c.readNaming(ctx)
	if s.calls.Load() != 0 {
		t.Fatalf("reading the names asked the brokers %d times", s.calls.Load())
	}
	r.clk.Advance(time.Second)
	got := r.c.namedAccounts(ctx, acls, users, quotas)
	if s.calls.Load() != int32(len(ids)) {
		t.Errorf("%d questions for %d brokers", s.calls.Load(), len(ids))
	}
	if a := got.Accounts["newcomer"]; a == nil || a.Never || a.Origin != originCertificate {
		t.Errorf("a name that the new rule gives: %+v", a)
	}
	if shared := r.c.coll.Latest().Topology.Brokers[0].Settings; len(shared) != len(plainBroker(ids[0], nil).Settings) {
		t.Errorf("the shared topology was changed: %d settings", len(shared))
	}
	if again := r.c.namedAccounts(ctx, acls, users, quotas); again != got || s.calls.Load() != int32(len(ids)) {
		t.Errorf("the same readings were judged again: %d questions", s.calls.Load())
	}
	// The panel takes the same settings.
	var out CertificateOut
	st, body := r.post(certificateRoute, CertificateIn{Name: "newcomer"})
	if st != 200 || json.Unmarshal(body, &out) != nil {
		t.Fatalf("status %d: %s", st, body)
	}
	named := 0
	for _, l := range out.Listeners {
		if l.Auth == "certificate" && l.State == "named" {
			named++
		}
	}
	if named == 0 || !out.ListenersRead {
		t.Errorf("the panel does not read the settings again: %+v", out.Listeners)
	}
}

// Page read at T0 (someone is accused, so the brokers are asked), a rule changed at T0+5, the ACLs of the new name written by
// Koncierge at T0+10: the name is not accused at T0+11, whatever the settings read at T0 say.
func TestNamingAnACLWrittenAfterARuleChangeIsNotAccused(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	ctx := context.Background()
	topo := r.c.coll.Latest().Topology
	for i := range topo.Brokers {
		topo.Brokers[i].Settings, topo.Brokers[i].ConfigErr = plainBroker(topo.Brokers[i].ID, nil).Settings, nil
	}
	s := askedSettings{Source: r.c.src, by: map[int32][]source.ConfigEntry{}, fail: map[int32]bool{}, calls: new(atomic.Int32)}
	for _, b := range topo.Brokers {
		s.by[b.ID] = plainBroker(b.ID, nil).Settings // as the collection has them
	}
	r.c.src = s
	if n := namedNow(ctx, r.c); len(n.Never) == 0 {
		t.Fatalf("someone should be accused on these settings: %v", n.Accounts)
	}
	r.clk.Advance(5 * time.Second)
	for _, b := range topo.Brokers {
		s.by[b.ID] = namedBroker(b.ID, nil).Settings // the rule is changed
	}
	r.clk.Advance(5 * time.Second)
	if err := r.c.src.ACLsCreate(ctx, []security.ACL{{ResourceType: security.Topic, Pattern: security.Literal, Name: "t", Principal: "User:newcomer", Host: "*", Operation: security.Read, Permission: security.Allow}}); err != nil {
		t.Fatal(err)
	}
	r.c.sec.invalidate(r.clk.Now())
	r.clk.Advance(time.Second)
	if a := namedNow(ctx, r.c).Accounts["newcomer"]; a == nil || a.Never || a.Origin != originCertificate {
		t.Errorf("a name that the rule gives, its ACLs written after it: %+v", a)
	}
}

// When nobody could be accused, nothing is asked.
func TestNamingAsksNothingWhenEveryNameIsGiven(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	ctx := context.Background()
	ruleAdded(t, r)
	s := r.c.src.(askedSettings)
	// The rule that gives the name is in the collection too: the only name that the ACLs add is given.
	topo := r.c.coll.Latest().Topology
	for i := range topo.Brokers {
		topo.Brokers[i].Settings = namedBroker(topo.Brokers[i].ID, nil).Settings
	}
	if n := namedNow(ctx, r.c); len(n.Never) != 0 || s.calls.Load() != 0 {
		t.Errorf("never %v, %d questions", n.Never, s.calls.Load())
	}
}

// A broker that answers an error leaves everyone not accused, and is unread; the panel "try a certificate" still tells what the others
// make of a name, and that one is missing. A broker that never answers: the page does not wait for it, the listeners are those of the
// collection and nobody is accused, and the reading ends after the time that a broker has.
func TestNamingABrokerThatDoesNotAnswerAccusesNoOne(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	ctx := context.Background()
	ruleAdded(t, r, 1)
	if n := namedNow(ctx, r.c); len(n.Never) != 0 || n.Accounts["newcomer"].Never || !slices.Contains(n.Unread, 1) {
		t.Errorf("a broker that answers an error: never %v, unread %v", n.Never, n.Unread)
	}
	var out CertificateOut
	if st, body := r.post(certificateRoute, CertificateIn{Name: "newcomer"}); st != 200 || json.Unmarshal([]byte(body), &out) != nil {
		t.Fatalf("%d: %s", st, body)
	}
	if out.ListenersRead || !slices.ContainsFunc(out.Listeners, func(l CertificateListener) bool { return l.State == "named" && l.Principal == "newcomer" }) {
		t.Errorf("the panel without a broker: all read %v, %+v", out.ListenersRead, out.Listeners)
	}
	// That no broker read gives a short name does not prove that the one missing does not.
	plain := rigWith(t, securitySim)
	plain.run(2)
	same, ids := ruleAdded(t, plain, 1)
	for _, id := range ids {
		same.by[id] = plainBroker(id, nil).Settings
	}
	out = CertificateOut{}
	if st, body := plain.post(certificateRoute, CertificateIn{Name: "newcomer"}); st != 200 || json.Unmarshal([]byte(body), &out) != nil || len(out.Listeners) == 0 {
		t.Fatalf("%d: %s", st, body)
	}
	for _, l := range out.Listeners {
		if l.State != "unknown" || l.WhyCode != lsnUnread || l.WhyN == nil || *l.WhyN != 1 {
			t.Errorf("a name that nobody gives, a broker missing: %+v", l)
		}
	}

	// No broker answers at all: what the collection knows is kept, and accuses nobody.
	none := rigWith(t, securitySim)
	none.run(2)
	mute, ids := ruleAdded(t, none)
	for _, id := range ids {
		mute.fail[id] = true
	}
	if n := namedNow(ctx, none.c); len(n.Never) != 0 || n.Accounts["newcomer"] == nil || len(n.Listeners) == 0 {
		t.Errorf("no broker answers: never %v, %d listeners", n.Never, len(n.Listeners))
	}
	out = CertificateOut{}
	if st, body := none.post(certificateRoute, CertificateIn{Name: "newcomer"}); st != 200 || json.Unmarshal([]byte(body), &out) != nil || out.ListenersRead || len(out.Listeners) == 0 ||
		slices.ContainsFunc(out.Listeners, func(l CertificateListener) bool { return l.State != "unknown" || l.WhyCode != lsnStale }) {
		t.Errorf("the panel when no broker answers: %d, %s", st, body)
	}
	// A whole name that the last rules known refuse, on every broker or on one of them, is not said so either: a rule written since
	// may cover it.
	for _, refusing := range []int{len(ids), 1} {
		refuses := rigWith(t, securitySim)
		refuses.run(2)
		mute, ids := ruleAdded(t, refuses)
		for i, id := range ids {
			mute.fail[id] = true
			if i < refusing {
				refuses.c.coll.Latest().Topology.Brokers[i].Settings = namedBroker(id, map[string]string{"listener.name.partenaires.ssl.principal.mapping.rules": "RULE:^CN=([a-z]+),OU=Paiement$/$1/"}).Settings
			}
		}
		out = CertificateOut{}
		if st, body := refuses.post(certificateRoute, CertificateIn{Name: "CN=x,OU=Y,O=Z"}); st != 200 || json.Unmarshal([]byte(body), &out) != nil {
			t.Fatalf("%d: %s", st, body)
		}
		if p, whole := listenerOf(out, "PARTENAIRES"), listenerOf(out, "PROD"); p.State != "unknown" || p.WhyCode != lsnStale || len(p.ByBroker) != 0 || whole.State != "named" {
			t.Errorf("a name that %d of the last rules known refuse, when no broker answers: %+v, %+v", refusing, p, whole)
		}
	}

	wasBudget, wasStep := readBudget, settingsStep
	defer func() { readBudget, settingsStep = wasBudget, wasStep }()
	readBudget = 2 * time.Second
	for name, step := range map[string]time.Duration{"waits for longer than the page": time.Hour, "has a short time": 10 * time.Millisecond} {
		settingsStep = step
		r := rigWith(t, securitySim)
		r.run(2)
		ruleAdded(t, r)
		silent := &silentBroker{Source: r.c.src, over: make(chan struct{}), stop: make(chan struct{})}
		r.c.src = silent
		page, cancel := context.WithTimeout(ctx, readBudget)
		n := namedNow(page, r.c)
		cancel()
		if len(n.Never) != 0 || n.Accounts["newcomer"] == nil || len(n.Listeners) == 0 {
			t.Errorf("a broker that never answers and %s: never %v, %d listeners", name, n.Never, len(n.Listeners))
		}
		if step == time.Hour {
			close(silent.stop) // the page came back while the broker was still silent
			continue
		}
		select {
		case <-silent.over:
		case <-time.After(time.Minute):
			t.Fatal("the reading of the settings does not end")
		}
	}
}

// silentBroker never answers for the broker 1, until the time that it is given is over or the test lets it go.
type silentBroker struct {
	source.Source
	over, stop chan struct{}
	once       sync.Once
}

func (s *silentBroker) BrokerConfig(ctx context.Context, id int32) ([]source.ConfigEntry, error) {
	if id != 1 {
		return s.Source.BrokerConfig(ctx, id)
	}
	select {
	case <-s.stop:
	case <-ctx.Done():
		s.once.Do(func() { close(s.over) })
	}
	return nil, errors.New("no answer")
}
