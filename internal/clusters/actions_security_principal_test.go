package clusters

import (
	"slices"
	"strings"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/security"

	"github.com/twmb/franz-go/pkg/kfake"
)

const (
	dnApp  = "User:CN=appli-b,OU=Apps+UID=42,O=Société Générale,C=FR"
	dnKon  = "User:CN=koncierge,O=Banc,C=FR"
	dnPlus = "User:CN=appli-a,OU=Apps,O=Banc,C=FR"
)

// The principal of a cluster without SASL is its key, written with or without User:; with SASL,
// the user name wins.
func TestThePrincipalIsTheKeyWithoutSASL(t *testing.T) {
	for name, c := range map[string]*Cluster{
		"sasl":              {Cfg: config.Cluster{SASL: config.SASL{Mechanism: "PLAIN", Username: "kon"}}},
		"sasl over the key": {Cfg: config.Cluster{SASL: config.SASL{Mechanism: "PLAIN", Username: "kon"}, Principal: "other"}},
	} {
		if got := c.principal(); got != "User:kon" {
			t.Errorf("%s: %q", name, got)
		}
	}
	for key, want := range map[string]string{
		"CN=koncierge,O=Banc,C=FR":      dnKon,
		"User:CN=koncierge,O=Banc,C=FR": dnKon,
		"koncierge":                     "User:koncierge",
		"":                              "",
	} {
		if got := (&Cluster{Cfg: config.Cluster{Principal: key}}).principal(); got != want {
			t.Errorf("key %q: %q, want %q", key, got, want)
		}
	}
}

// byCertificate turns the cluster of a test into one reached by a client certificate, without
// SASL, whose principal key is the one given (or none).
func byCertificate(r *rig, key string) {
	r.c.Cfg.SASL = config.SASL{}
	r.c.Cfg.TLS = config.TLS{Enabled: true, CertFile: "koncierge.crt", KeyFile: "koncierge.key"}
	r.c.Cfg.Principal = key
}

// With the key, Koncierge keeps its own rights as with SASL: a DN with commas and a multi-valued
// RDN is the principal, and what takes a right from it is blocked, by an ACL of its own as by a
// denial aimed at it. The quota of its user is seen.
func TestTheKeyProtectsTheCertificateOfKoncierge(t *testing.T) {
	r, _ := secureRig(t, "root")
	own := aclOf(security.Cluster, security.Literal, security.ClusterName, dnApp, security.Alter, security.Allow)
	topics := aclOf(security.Topic, security.Literal, "*", dnApp, security.All, security.Allow)
	r.apply(actionBody{Kind: actACLCreate, ACLs: []security.ACL{own, topics}})
	byCertificate(r, dnApp)

	for name, body := range map[string]actionBody{
		"deleting its ACL on the cluster": {Kind: actACLDelete, ACLs: []security.ACL{own}},
		"deleting its ACL on the topics":  {Kind: actACLDelete, ACLs: []security.ACL{topics}},
		"a denial aimed at it":            {Kind: actACLCreate, ACLs: []security.ACL{aclOf(security.Topic, security.Prefixed, "t", dnApp, security.Read, security.Deny)}},
	} {
		p := r.plan(body)
		if detail, ok := p.blocker("koncierge_loses_right"); !ok || !strings.HasPrefix(detail, dnApp+": ") {
			t.Errorf("%s: %+v", name, p.Blockers)
		}
		if p.blockedBy("koncierge_principal_missing") || p.warns("koncierge_unknown") {
			t.Errorf("%s: the key is given, yet: %+v %+v", name, p.Blockers, p.Warnings)
		}
	}

	// Its user quota is the quota of Koncierge: the part user is guarded.
	q := actionBody{Kind: actQuotaSet, Entity: []security.QuotaEntity{{Type: "user", Name: strings.TrimPrefix(dnApp, "User:")}}, Limits: map[string]float64{"producer_byte_rate": 1000}}
	if p := r.plan(q); len(p.Blockers) != 0 || !p.warns("koncierge_quota") {
		t.Errorf("quota of its user: %+v %+v", p.Blockers, p.Warnings)
	}
	other := actionBody{Kind: actQuotaSet, Entity: []security.QuotaEntity{{Type: "user", Name: "somebody"}}, Limits: map[string]float64{"producer_byte_rate": 1000}}
	if p := r.plan(other); p.warns("koncierge_quota") || p.warns("koncierge_unknown") {
		t.Errorf("quota of another user: %+v", p.Warnings)
	}
}

// Without the key, a cluster reached by a certificate cannot tell which principal is Koncierge:
// whatever takes a right on the cluster or on the wildcard of a type is blocked, with the key to
// give, and not executed; a loss on one topic only warns.
func TestWithoutTheKeyACertificateClusterBlocksTheWideLosses(t *testing.T) {
	r, _ := secureRig(t, "root")
	cluster := aclOf(security.Cluster, security.Literal, security.ClusterName, dnApp, security.Describe, security.Allow)
	wildcard := aclOf(security.Group, security.Literal, "*", dnKon, security.Read, security.Allow)
	one := aclOf(security.Topic, security.Literal, "t-0", dnPlus, security.Read, security.Allow)
	prefix := aclOf(security.Topic, security.Prefixed, "t", dnPlus, security.Write, security.Allow)
	r.apply(actionBody{Kind: actACLCreate, ACLs: []security.ACL{cluster, wildcard, one, prefix}})
	byCertificate(r, "")

	for name, body := range map[string]actionBody{
		"an ACL on the cluster":            {Kind: actACLDelete, ACLs: []security.ACL{cluster}},
		"an ACL on the wildcard of groups": {Kind: actACLDelete, ACLs: []security.ACL{wildcard}},
		"a denial on the wildcard":         {Kind: actACLCreate, ACLs: []security.ACL{aclOf(security.Topic, security.Literal, "*", "User:*", security.Describe, security.Deny)}},
	} {
		p := r.plan(body)
		if detail, ok := p.blocker("koncierge_principal_missing"); !ok || !strings.Contains(detail, " on ") {
			t.Errorf("%s: %+v", name, p.Blockers)
		}
		if !p.warns("koncierge_unknown") {
			t.Errorf("%s: no warning: %+v", name, p.Warnings)
		}
		if status, out := r.execute(body, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_blocked") {
			t.Errorf("%s: executed %d %s", name, status, out)
		}
	}
	if left, _ := r.c.src.ACLs(r.ctx); len(left) != 4 {
		t.Errorf("an ACL went: %+v", left)
	}
	// A loss on one topic or on a prefix is not a wide one.
	for name, body := range map[string]actionBody{
		"one topic": {Kind: actACLDelete, ACLs: []security.ACL{one}},
		"a prefix":  {Kind: actACLDelete, ACLs: []security.ACL{prefix}},
	} {
		if p := r.plan(body); len(p.Blockers) != 0 || !p.warns("koncierge_unknown") {
			t.Errorf("%s: %+v %+v", name, p.Blockers, p.Warnings)
		}
	}
	// A user quota may be the one of Koncierge: warned of, since nothing says it is not.
	q := actionBody{Kind: actQuotaSet, Entity: []security.QuotaEntity{{Type: "user", Name: "somebody"}}, Limits: map[string]float64{"producer_byte_rate": 1000}}
	if p := r.plan(q); len(p.Blockers) != 0 || !p.warns("koncierge_unknown") {
		t.Errorf("quota of a user without the key: %+v %+v", p.Blockers, p.Warnings)
	}
	// The cluster that is not reached by a certificate (plaintext, TLS alone) keeps the warning only.
	r.c.Cfg.TLS = config.TLS{}
	if p := r.plan(actionBody{Kind: actACLDelete, ACLs: []security.ACL{cluster}}); len(p.Blockers) != 0 || !p.warns("koncierge_unknown") {
		t.Errorf("without certificate: %+v %+v", p.Blockers, p.Warnings)
	}
}

// The audit entry of an action on several DN names each of them, whole: the target says the first
// and how many follow, the details list them all.
func TestTheAuditTargetOfSeveralDNIsNotAJoinedString(t *testing.T) {
	r, _ := secureRig(t, "root")
	a := aclOf(security.Topic, security.Literal, "t-0", dnApp, security.Read, security.Allow)
	b := aclOf(security.Topic, security.Literal, "t-0", dnPlus, security.Read, security.Allow)
	p := r.plan(actionBody{Kind: actACLCreate, ACLs: []security.ACL{a, b}})
	if want := "User:CN=appli-a,OU=Apps,O=Banc,C=FR (+1)"; p.Target != want {
		t.Errorf("target %q, want %q", p.Target, want)
	}
	r.apply(actionBody{Kind: actACLCreate, ACLs: []security.ACL{a, b}})
	audit := r.lastAudit()
	if audit.Target != "demo/User:CN=appli-a,OU=Apps,O=Banc,C=FR (+1)" {
		t.Errorf("audit target %q", audit.Target)
	}
	for _, want := range []string{`"principals"`, dnApp, dnPlus} {
		if !strings.Contains(string(audit.Details), want) && !strings.Contains(string(audit.Details), strings.ReplaceAll(want, "é", `é`)) {
			t.Errorf("the details do not hold %s: %s", want, audit.Details)
		}
	}
}

// openBrokers makes the brokers say allow.everyone.if.no.acl.found=true: a resource without ACL is
// open to everyone, and its first ACL closes it to all but the principals it names.
var openBrokers = kfake.BrokerConfigs(map[string]string{"allow.everyone.if.no.acl.found": "true"})

// The principal that the ACL names keeps every right (All), so that the only thing it changes is
// that everyone else is shut out.
// Without the key, a first ACL on the cluster or on the wildcard of a type closes it to everyone it
// does not name, Koncierge included: it is blocked like a loss, since nothing says Koncierge is named.
// An ACL on one topic that closes only that topic warns.
func TestWithoutTheKeyAFirstACLThatClosesTheClusterOrAWildcardIsBlocked(t *testing.T) {
	r, _ := secureRig(t, "root", openBrokers)
	byCertificate(r, "")
	for name, body := range map[string]actionBody{
		"the first ACL on the cluster": {Kind: actACLCreate, ACLs: []security.ACL{aclOf(security.Cluster, security.Literal, security.ClusterName, dnPlus, security.All, security.Allow)}},
		"the first ACL on every topic": {Kind: actACLCreate, ACLs: []security.ACL{aclOf(security.Topic, security.Literal, "*", dnPlus, security.All, security.Allow)}},
		"the cluster among other ACL":  {Kind: actACLCreate, ACLs: []security.ACL{aclOf(security.Topic, security.Literal, "t-0", dnPlus, security.All, security.Allow), aclOf(security.Cluster, security.Literal, security.ClusterName, dnPlus, security.All, security.Allow)}},
	} {
		p := r.plan(body)
		if detail, ok := p.blocker("koncierge_principal_missing"); !ok || !strings.Contains(detail, " on ") {
			t.Errorf("%s: %+v", name, p.Blockers)
		}
		if status, out := r.execute(body, p.Fingerprint, p.Confirm); status != 409 || !strings.Contains(string(out), "plan_blocked") {
			t.Errorf("%s: executed %d %s", name, status, out)
		}
	}
	if left, _ := r.c.src.ACLs(r.ctx); len(left) != 0 {
		t.Errorf("an ACL went in: %+v", left)
	}
	// One topic only, or a prefix: warned of (first_acl_closes), not blocked.
	for name, acl := range map[string]security.ACL{
		"one topic": aclOf(security.Topic, security.Literal, "t-0", dnPlus, security.All, security.Allow),
		"a prefix":  aclOf(security.Topic, security.Prefixed, "t", dnPlus, security.All, security.Allow),
	} {
		if p := r.plan(actionBody{Kind: actACLCreate, ACLs: []security.ACL{acl}}); len(p.Blockers) != 0 || !p.warns("first_acl_closes") {
			t.Errorf("%s: %+v %+v", name, p.Blockers, p.Warnings)
		}
	}
	// Where the brokers refuse everyone without an ACL, nothing is closed: no block.
	r2, _ := secureRig(t, "root", kfake.BrokerConfigs(map[string]string{"allow.everyone.if.no.acl.found": "false"}))
	byCertificate(r2, "")
	if p := r2.plan(actionBody{Kind: actACLCreate, ACLs: []security.ACL{aclOf(security.Cluster, security.Literal, security.ClusterName, dnPlus, security.All, security.Allow)}}); p.blockedBy("koncierge_principal_missing") {
		t.Errorf("closed brokers: %+v", p.Blockers)
	}
}

// With the key, a first ACL that closes the cluster to Koncierge (which it does not name) is blocked
// as a loss of its own; one that names it is let through.
func TestWithTheKeyAFirstACLThatClosesTheClusterToKonciergeIsBlocked(t *testing.T) {
	r, _ := secureRig(t, "root", openBrokers)
	byCertificate(r, dnKon)
	for name, acl := range map[string]security.ACL{
		"the cluster":    aclOf(security.Cluster, security.Literal, security.ClusterName, dnPlus, security.All, security.Allow),
		"every topic":    aclOf(security.Topic, security.Literal, "*", dnPlus, security.All, security.Allow),
		"a topic prefix": aclOf(security.Topic, security.Prefixed, "t", dnPlus, security.All, security.Allow),
	} {
		p := r.plan(actionBody{Kind: actACLCreate, ACLs: []security.ACL{acl}})
		if detail, ok := p.blocker("koncierge_loses_right"); !ok || !strings.HasPrefix(detail, dnKon+": ") {
			t.Errorf("%s: %+v", name, p.Blockers)
		}
	}
	named := aclOf(security.Cluster, security.Literal, security.ClusterName, dnKon, security.All, security.Allow)
	if p := r.plan(actionBody{Kind: actACLCreate, ACLs: []security.ACL{named, aclOf(security.Cluster, security.Literal, security.ClusterName, dnPlus, security.All, security.Allow)}}); len(p.Blockers) != 0 {
		t.Errorf("Koncierge named: %+v", p.Blockers)
	}
}

// The first ACL on the cluster shuts the brokers out of it, which then stop (seen on Kafka 3.9.2 and 4.4.0, three brokers that
// super.users does not name): warned of when the default is open or not told, and only for the first one on the cluster.
func TestTheFirstACLOnTheClusterWarnsOfTheBrokers(t *testing.T) {
	onCluster := aclOf(security.Cluster, security.Literal, security.ClusterName, dnKon, security.All, security.Allow)
	onTopic := aclOf(security.Topic, security.Literal, "t-0", dnKon, security.All, security.Allow)
	closed := kfake.BrokerConfigs(map[string]string{"allow.everyone.if.no.acl.found": "false"})
	for name, tc := range map[string]struct {
		opts   []kfake.Opt
		before []security.ACL
		acl    security.ACL
		want   bool
	}{
		"open to everyone":           {opts: []kfake.Opt{openBrokers}, acl: onCluster, want: true},
		"a default that is not told": {acl: onCluster, want: true},
		"closed by default":          {opts: []kfake.Opt{closed}, acl: onCluster},
		"a topic only":               {opts: []kfake.Opt{openBrokers}, acl: onTopic},
		"not the first one":          {opts: []kfake.Opt{openBrokers}, before: []security.ACL{aclOf(security.Cluster, security.Literal, security.ClusterName, dnPlus, security.Describe, security.Allow), onCluster}, acl: aclOf(security.Cluster, security.Literal, security.ClusterName, dnApp, security.Describe, security.Allow)},
	} {
		r, _ := secureRig(t, "root", tc.opts...)
		byCertificate(r, dnKon)
		if len(tc.before) > 0 {
			r.apply(actionBody{Kind: actACLCreate, ACLs: tc.before})
		}
		p := r.plan(actionBody{Kind: actACLCreate, ACLs: []security.ACL{tc.acl}})
		if len(p.Blockers) != 0 || p.warns("first_acl_brokers") != tc.want {
			t.Errorf("%s: want the warning %v, warnings %+v, blockers %+v", name, tc.want, p.Warnings, p.Blockers)
		}
	}
}

// A deletion while no ACL names the account of Koncierge warns, as the key is then probably
// misspelt; it never blocks. A super user the brokers show, a key that an ACL names, a SASL
// account and a creation do not warn.
func TestAnAclDeletionWarnsWhenNoACLNamesTheKeyOfKoncierge(t *testing.T) {
	own := aclOf(security.Cluster, security.Literal, security.ClusterName, dnApp, security.Alter, security.Allow)
	topics := aclOf(security.Topic, security.Literal, "*", dnApp, security.All, security.Allow)
	other := aclOf(security.Topic, security.Literal, "t-0", dnPlus, security.Read, security.Allow)
	superUsers := kfake.BrokerConfigs(map[string]string{"super.users": "User:root;" + dnKon})
	cases := map[string]struct {
		opts        []kfake.Opt
		sasl        bool
		key         string
		body        actionBody
		wantWarning bool
	}{
		"a key no ACL names, super users hidden": {key: dnKon, body: actionBody{Kind: actACLDelete, ACLs: []security.ACL{own}}, wantWarning: true},
		"a key an ACL names":                     {key: dnApp, body: actionBody{Kind: actACLDelete, ACLs: []security.ACL{other}}},
		"a super user the brokers show":          {opts: []kfake.Opt{superUsers}, key: dnKon, body: actionBody{Kind: actACLDelete, ACLs: []security.ACL{own}}},
		"a SASL account":                         {sasl: true, body: actionBody{Kind: actACLDelete, ACLs: []security.ACL{own}}},
		"a creation":                             {key: dnKon, body: actionBody{Kind: actACLCreate, ACLs: []security.ACL{aclOf(security.Topic, security.Literal, "t-1", dnPlus, security.Read, security.Allow)}}},
	}
	for name, tc := range cases {
		r, _ := secureRig(t, "root", tc.opts...)
		r.apply(actionBody{Kind: actACLCreate, ACLs: []security.ACL{own, topics, other}})
		if !tc.sasl {
			byCertificate(r, tc.key)
		}
		p := r.plan(tc.body)
		if len(p.Blockers) != 0 {
			t.Errorf("%s: a warning turned into a block: %+v", name, p.Blockers)
		}
		if got := p.warns("koncierge_unnamed"); got != tc.wantWarning {
			t.Errorf("%s: warned %v, warnings %+v", name, got, p.Warnings)
		}
		if tc.wantWarning && !slices.Contains(p.Warnings, note{Code: "koncierge_unnamed", Detail: tc.key}) {
			t.Errorf("%s: the warning does not name the key: %+v", name, p.Warnings)
		}
	}
}
