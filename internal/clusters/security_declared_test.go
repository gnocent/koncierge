package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/cleanup"
	"koncierge/internal/config"
	"koncierge/internal/security"
	"koncierge/internal/store"

	"github.com/twmb/franz-go/pkg/kfake"
)

type declaredSettings struct {
	SuperUsersKnown bool     `json:"super_users_known"`
	SuperUsers      []string `json:"super_users"`
	AllowEveryone   *bool    `json:"allow_everyone_if_no_acl"`
	Declared        *struct {
		SuperUsers    bool   `json:"super_users"`
		AllowEveryone bool   `json:"allow_everyone"`
		By            string `json:"by"`
		At            int64  `json:"at"`
	} `json:"declared"`
}

// declRig is a cluster on a fake broker that checks ACLs (the brokers tell nothing of super.users), signed in as root, and a
// super administrator, root, to declare as.
type declRig struct {
	*rolesRig
	root *person
	c    *Cluster
}

func declaringRig(t *testing.T) *declRig {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(3, "t"), kfake.EnableSASL(), kfake.EnableACLs(), kfake.Superuser("SCRAM-SHA-256", "root", "root"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	r := serveRoles(t, "auth:\n  mode: local\n  super_admins: [root]\nclusters:\n  - id: demo\n    bootstrap: ["+fc.ListenAddrs()[0]+"]\n    sasl: {mechanism: SCRAM-SHA-256, username: root, password: root}\n    actions: {enabled: true, security: true}\n")
	r.addLocal("root", auth.RoleOperator, nil)
	c, _ := r.reg.Get("demo")
	return &declRig{rolesRig: r, root: r.must("root", localPassword), c: c}
}

// declareSecurity sends the whole declaration of the cluster demo.
func (d *declRig) declareSecurity(body any) (int, declaredSettings, string) {
	d.t.Helper()
	status, out := d.root.do("PUT", "/api/v1/clusters/demo/security/declared", body)
	var s declaredSettings
	if status == 200 {
		if err := json.Unmarshal([]byte(out), &s); err != nil {
			d.t.Fatalf("declared: %v: %s", err, out)
		}
	}
	return status, s, out
}

// byCertificate turns the cluster into one reached by a client certificate whose principal key is the one given.
func (d *declRig) byCertificate(key string) {
	d.c.Cfg.SASL = config.SASL{}
	d.c.Cfg.TLS = config.TLS{Enabled: true, CertFile: "koncierge.crt", KeyFile: "koncierge.key"}
	d.c.Cfg.Principal = key
}

// plan previews an action of the cluster demo.
func (d *declRig) plan(body actionBody) planIn {
	d.t.Helper()
	status, out := d.root.do("POST", "/api/v1/clusters/demo/actions/plan", body)
	var p planIn
	if err := json.Unmarshal([]byte(out), &p); status != 200 || err != nil {
		d.t.Fatalf("plan %s: %d %s %v", body.Kind, status, out, err)
	}
	return p
}

func (d *declRig) apply(body actionBody) {
	d.t.Helper()
	p := d.plan(body)
	if status, out := d.root.do("POST", "/api/v1/clusters/demo/actions/execute", executeBody{actionBody: body, Fingerprint: p.Fingerprint, Confirm: p.Confirm}); status != 200 {
		d.t.Fatalf("execute %s: %d %s", body.Kind, status, out)
	}
}

// The declaration of a cluster whose brokers keep super.users to themselves is shown by the four routes that carry the settings,
// as declared, with who and when; what it says of the default is shown too.
func TestADeclarationIsShownWhereTheBrokersSayNothing(t *testing.T) {
	r := declaringRig(t)
	var before struct {
		Settings declaredSettings `json:"settings"`
	}
	if status := r.root.fetch("GET", "/api/v1/clusters/demo/security", nil, &before); status != 200 || before.Settings.SuperUsersKnown || before.Settings.Declared != nil {
		t.Fatalf("before: %d %+v", status, before.Settings)
	}
	status, got, out := r.declareSecurity(map[string]any{"super_users": []string{"User:alice", " User:CN=a, O=b ", "User:alice"}, "allow_everyone": true})
	if status != 200 || !got.SuperUsersKnown || !slices.Equal(got.SuperUsers, []string{"User:CN=a, O=b", "User:alice"}) ||
		got.AllowEveryone == nil || !*got.AllowEveryone || got.Declared == nil || !got.Declared.SuperUsers || !got.Declared.AllowEveryone || got.Declared.At == 0 {
		t.Fatalf("declared: %d %s", status, out)
	}
	// Kept in one order, whatever the one they come in: the same names again are no change, and the journal has one line.
	if status, _, out := r.declareSecurity(map[string]any{"super_users": []string{"User:CN=a, O=b", "User:alice"}}); status != 200 {
		t.Fatalf("declared again: %d %s", status, out)
	}
	if lines, err := r.st.AuditsOf(t.Context(), "demo/", 10, 0); err != nil || len(lines) != 1 {
		t.Errorf("the journal: %+v, %v", lines, err)
	}
	for _, path := range []string{"/security", "/security/access?principal=User:alice"} {
		var s struct {
			Settings declaredSettings `json:"settings"`
		}
		if status := r.root.fetch("GET", "/api/v1/clusters/demo"+path, nil, &s); status != 200 || !slices.Contains(s.Settings.SuperUsers, "User:alice") || s.Settings.Declared == nil {
			t.Errorf("%s: %d %+v", path, status, s.Settings)
		}
	}
	for _, path := range []string{"/security/rights", "/security/users"} {
		var s struct {
			Declared *struct {
				SuperUsers bool `json:"super_users"`
			} `json:"declared"`
		}
		if status := r.root.fetch("GET", "/api/v1/clusters/demo"+path, nil, &s); status != 200 || s.Declared == nil || !s.Declared.SuperUsers {
			t.Errorf("%s: %d %+v", path, status, s.Declared)
		}
	}
}

// What is declared never reaches a guard: Koncierge declared a super user still cannot lose a right it has, and
// the warning that the super users are not known stays.
func TestADeclarationNeverLiftsTheGuard(t *testing.T) {
	r := declaringRig(t)
	own := aclOf(security.Cluster, security.Literal, security.ClusterName, dnApp, security.Alter, security.Allow)
	r.apply(actionBody{Kind: actACLCreate, ACLs: []security.ACL{own}})
	r.byCertificate(dnApp)
	del := actionBody{Kind: actACLDelete, ACLs: []security.ACL{own}}
	if p := r.plan(del); !p.blockedBy("koncierge_loses_right") {
		t.Fatalf("not blocked before: %+v", p.Blockers)
	}
	if status, _, out := r.declareSecurity(map[string]any{"super_users": []string{dnApp, "User:root"}}); status != 200 {
		t.Fatalf("declare: %d %s", status, out)
	}
	p := r.plan(del)
	if !p.blockedBy("koncierge_loses_right") || !p.warns("super_users_unknown") {
		t.Errorf("declared: blockers %+v, warnings %+v", p.Blockers, p.Warnings)
	}
	// The account of Koncierge is not a super user for the reading of its own rights, nor for the health.
	if su := superUserOf(r.c.coll.Latest().Topology, dnApp); su != nil {
		t.Errorf("superUserOf: %v", *su)
	}
}

// Koncierge declared a super user is no proof that it sees every topic: the flag that makes an ACL on a missing topic
// an accusation stays as the brokers leave it.
func TestADeclarationNeverSaysEveryTopicIsSeen(t *testing.T) {
	r := declaringRig(t)
	r.byCertificate(dnApp)
	allTopics := func() *bool {
		var s struct {
			AllTopics *bool `json:"all_topics"`
		}
		if status := r.root.fetch("GET", "/api/v1/clusters/demo/security/rights", nil, &s); status != 200 {
			t.Fatalf("rights: %d", status)
		}
		return s.AllTopics
	}
	// The review of the accounts counts those with a right on a topic that is gone only when every topic is seen.
	goneToldTo := func() bool {
		var s struct {
			Summary struct {
				Review *struct {
					GoneTopic *int `json:"gone_topic"`
				} `json:"review"`
			} `json:"summary"`
		}
		if status := r.root.fetch("GET", "/api/v1/clusters/demo/security/users", nil, &s); status != 200 || s.Summary.Review == nil {
			t.Fatalf("users: %d %+v", status, s)
		}
		return s.Summary.Review.GoneTopic != nil
	}
	if before := allTopics(); before == nil || *before || goneToldTo() {
		t.Fatalf("before: all_topics %v, a gone topic told: %v", before, goneToldTo())
	}
	if status, _, out := r.declareSecurity(map[string]any{"super_users": []string{dnApp}}); status != 200 {
		t.Fatalf("declare: %d %s", status, out)
	}
	if after := allTopics(); after == nil || *after || goneToldTo() {
		t.Errorf("declared: all_topics %v, a gone topic told: %v", after, goneToldTo())
	}
}

// A broker that answers wins, and the declaration is kept, ready for the day they do not.
func TestABrokerThatAnswersWins(t *testing.T) {
	r := serveRoles(t, "auth:\n  mode: local\n  super_admins: [root]\nclusters:\n  - {id: demo, sim: small}\n")
	r.addLocal("root", auth.RoleOperator, nil)
	d := &declRig{rolesRig: r, root: r.must("root", localPassword)}
	status, got, out := d.declareSecurity(map[string]any{"super_users": []string{"User:zed"}, "allow_everyone": true})
	if status != 200 || got.Declared != nil || slices.Contains(got.SuperUsers, "User:zed") || got.AllowEveryone == nil || *got.AllowEveryone {
		t.Fatalf("declared over a broker that answers: %d %s", status, out)
	}
	kept, err := r.st.SecurityDeclared(context.Background(), "demo")
	if err != nil || !slices.Equal(kept.SuperUsers, []string{"User:zed"}) {
		t.Errorf("the declaration is kept: %+v %v", kept, err)
	}
}

// A setting left out of a declaration stays as it was declared: the screen sends only those that the brokers hide that day.
func TestADeclarationKeepsWhatItLeavesOut(t *testing.T) {
	r := declaringRig(t)
	kept := func() string {
		d, err := r.st.SecurityDeclared(context.Background(), "demo")
		if err != nil {
			t.Fatal(err)
		}
		allow := "unsaid"
		if d.AllowEveryone != nil {
			allow = fmt.Sprint(*d.AllowEveryone)
		}
		return fmt.Sprint(d.SuperUsers, " ", allow)
	}
	for _, step := range []struct {
		body map[string]any
		want string
	}{
		{map[string]any{"super_users": []string{"User:alice"}, "allow_everyone": true}, "[User:alice] true"},
		{map[string]any{"super_users": []string{"User:bob"}}, "[User:bob] true"},
		{map[string]any{"allow_everyone": false}, "[User:bob] false"},
		{map[string]any{}, "[User:bob] false"},
		{map[string]any{"allow_everyone": nil}, "[User:bob] unsaid"},
		{map[string]any{"super_users": []string{}, "allow_everyone": true}, "[] true"},
	} {
		if status, _, out := r.declareSecurity(step.body); status != 200 {
			t.Fatalf("%v: %d %s", step.body, status, out)
		}
		if got := kept(); got != step.want {
			t.Errorf("after %v: %s, not %s", step.body, got, step.want)
		}
	}
	if status, _, out := r.declareSecurity(map[string]any{"allow_everyone": "yes"}); status != 400 {
		t.Errorf("a word for the default: %d %s", status, out)
	}
}

// Everything empty is no declaration: the line is gone, and the journal keeps one line for each change, none for a repeat.
func TestAnEmptyDeclarationIsNone(t *testing.T) {
	r := declaringRig(t)
	r.declareSecurity(map[string]any{"super_users": []string{"User:alice"}})
	r.declareSecurity(map[string]any{"super_users": []string{"User:alice"}})
	r.declareSecurity(map[string]any{"super_users": []string{}, "allow_everyone": nil})
	if _, err := r.st.SecurityDeclared(context.Background(), "demo"); err != store.ErrNotFound {
		t.Errorf("a line is left: %v", err)
	}
	status, got, _ := r.declareSecurity(map[string]any{})
	if status != 200 || got.SuperUsersKnown || got.Declared != nil {
		t.Errorf("after: %d %+v", status, got)
	}
	n := 0
	entries, _ := r.st.AuditsOf(context.Background(), "demo/", 10, 0)
	for _, e := range entries {
		if e.Action == "security.declare" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d lines for a declaration and its removal: %+v", n, entries)
	}
}

// A base that does not answer: the settings are those of the brokers, and the answer says that a declaration may be missing.
func TestADeclarationThatCannotBeReadIsSaid(t *testing.T) {
	r := declaringRig(t)
	r.declareSecurity(map[string]any{"super_users": []string{"User:alice"}})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if s, _ := r.c.shownSettings(ctx, r.st); !s.DeclaredUnread || s.Declared != nil || s.SuperUsersKnown {
		t.Errorf("unread: %+v", s)
	}
	if s, _ := r.c.shownSettings(context.Background(), r.st); s.DeclaredUnread || s.Declared == nil {
		t.Errorf("read: %+v", s)
	}
	// The three other answers that rest on it say so as well.
	if _, err := r.st.Meta.Exec(`ALTER TABLE security_declared RENAME TO security_declared_away`); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/security", "/security/access?principal=User:alice", "/security/rights", "/security/users"} {
		if status, out := r.root.do("GET", "/api/v1/clusters/demo"+path, nil); status != 200 || !strings.Contains(out, `"declared_unread":true`) {
			t.Errorf("%s: %d %s", path, status, out)
		}
	}
}

// A cluster that takes the whole budget of a page says nothing of the base: the declaration is still shown, and not said unread.
func TestASlowClusterDoesNotHideTheDeclaration(t *testing.T) {
	r := declaringRig(t)
	if status, _, out := r.declareSecurity(map[string]any{"super_users": []string{"User:alice"}}); status != 200 {
		t.Fatalf("declare: %d %s", status, out)
	}
	shortBudget(t, 200*time.Millisecond)
	r.c.src = blocking{r.c.src}
	for _, path := range []string{"/security", "/security/access?principal=User:alice"} {
		var s struct {
			Settings struct {
				declaredSettings
				Unread bool `json:"declared_unread"`
			} `json:"settings"`
		}
		if status := r.root.fetch("GET", "/api/v1/clusters/demo"+path, nil, &s); status != 200 || s.Settings.Unread || s.Settings.Declared == nil || !slices.Contains(s.Settings.SuperUsers, "User:alice") {
			t.Errorf("%s: %d %+v", path, status, s.Settings)
		}
	}
	var users struct {
		Declared *struct{} `json:"declared"`
	}
	if status := r.root.fetch("GET", "/api/v1/clusters/demo/security/users", nil, &users); status != 200 || users.Declared == nil {
		t.Errorf("/security/users: %d %+v", status, users)
	}
}

// The cleanup judges an ACL on a topic that is gone only when Koncierge sees every topic, which a declaration does not prove.
func TestADeclarationNeverReachesTheCleanup(t *testing.T) {
	r := declaringRig(t)
	ctx := context.Background()
	r.c.coll.CollectTopology(ctx)
	r.c.coll.CollectACLs(ctx)
	r.byCertificate(dnApp)
	unread := func() string {
		var in cleanup.Input
		r.c.aclInput(ctx, &in)
		return in.ACLsUnread
	}
	if before := unread(); before != aclsTopicsUnseen {
		t.Fatalf("before: %q", before)
	}
	if status, _, out := r.declareSecurity(map[string]any{"super_users": []string{dnApp}}); status != 200 {
		t.Fatalf("declare: %d %s", status, out)
	}
	if after := unread(); after != aclsTopicsUnseen {
		t.Errorf("after: %q", after)
	}
}

// The principals are checked, and nothing is kept of a declaration that is refused.
func TestADeclarationIsChecked(t *testing.T) {
	r := declaringRig(t)
	many := make([]string, 101)
	for i := range many {
		many[i] = "User:u" + strings.Repeat("x", i)
	}
	for name, names := range map[string][]string{
		"empty": {"User:a", " "}, "no type": {"alice"}, "no name": {"User:"}, "everyone": {"User:*"}, "semicolon": {"User:a;User:b"},
		"control": {"User:a\nb"}, "long": {"User:" + strings.Repeat("x", 1030)}, "too many": many,
	} {
		if status, _, out := r.declareSecurity(map[string]any{"super_users": names}); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	if _, err := r.st.SecurityDeclared(context.Background(), "demo"); err != store.ErrNotFound {
		t.Errorf("something was kept: %v", err)
	}
	// The length is counted in characters: a name full of accents takes two bytes for each.
	if status, _, out := r.declareSecurity(map[string]any{"super_users": []string{"User:CN=" + strings.Repeat("é", 1000)}}); status != 200 {
		t.Errorf("1008 characters: %d %s", status, out)
	}
}

// Only a super administrator declares; the line of the journal names the cluster, so that whoever has no role on it does not read it.
func TestOnlyASuperAdministratorDeclares(t *testing.T) {
	r := serveRoles(t, strings.Replace(localClusters, "  mode: local\n", "  mode: local\n  super_admins: [root]\n", 1))
	r.addLocal("root", auth.RoleOperator, nil)
	r.addLocal("olga", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleOperator, "c": auth.RoleNone})
	r.addLocal("sam", auth.RoleNone, map[string]auth.Role{"a": auth.RoleNone, "b": auth.RoleOperator, "c": auth.RoleNone})
	const path = "/api/v1/clusters/a/security/declared"
	body := map[string]any{"super_users": []string{"User:alice"}}
	if status, _ := r.must("olga", localPassword).do("PUT", path, body); status != 404 {
		t.Errorf("an operator of the cluster is told nothing of the route: %d", status)
	}
	if _, err := r.st.SecurityDeclared(context.Background(), "a"); err != store.ErrNotFound {
		t.Errorf("an operator declared: %v", err)
	}
	if status, out := r.must("root", localPassword).do("PUT", path, body); status != 200 {
		t.Fatalf("a super administrator: %d %s", status, out)
	}
	entries, err := r.st.AuditsOf(context.Background(), "a/", 10, 0)
	if err != nil || len(entries) != 1 || entries[0].Action != "security.declare" || entries[0].Actor != "root" {
		t.Fatalf("journal: %+v %v", entries, err)
	}
	if !strings.Contains(string(entries[0].Details), `"before"`) || !strings.Contains(string(entries[0].Details), "User:alice") {
		t.Errorf("details: %s", entries[0].Details)
	}
	seen := func(who string) bool {
		status, out := r.must(who, localPassword).do("GET", "/api/v1/audit?limit=100", nil)
		if status != 200 {
			t.Fatalf("%s reads the journal: %d %s", who, status, out)
		}
		return strings.Contains(out, "security.declare")
	}
	// The journal kept by "ACLs and quotas" holds it, as the gestures on the security of a cluster.
	if status, out := r.must("olga", localPassword).do("GET", "/api/v1/audit?limit=100&kind=acl", nil); status != 200 || !strings.Contains(out, "security.declare") {
		t.Errorf("the family of the ACLs: %d %s", status, out)
	}
	if !seen("olga") || seen("sam") {
		t.Errorf("who reads the line: olga %v, sam %v", seen("olga"), seen("sam"))
	}
}
