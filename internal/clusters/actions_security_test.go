package clusters

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/sasl/scram"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/export"
	"koncierge/internal/security"
	"koncierge/internal/store"
)

// secureYAML is a cluster on a fake broker that checks ACLs, which Koncierge
// signs in to as a user, and whose security actions are open.
const secureYAML = "clusters:\n  - id: demo\n    name: Demo\n    bootstrap: [%s]\n    sasl: {mechanism: SCRAM-SHA-256, username: %s, password: %s}\n    actions: {enabled: true, security: true}\n"

// secureRig serves a fake broker with ACLs, whose superuser is root, with
// Koncierge signed in as the user: root, or an account whose ACLs are given.
func secureRig(t *testing.T, as string, opts ...kfake.Opt) (*rig, *kfake.Cluster) {
	t.Helper()
	fc, err := kfake.NewCluster(append([]kfake.Opt{
		kfake.NumBrokers(1), kfake.SeedTopics(3, "t"), kfake.EnableSASL(), kfake.EnableACLs(), kfake.Superuser("SCRAM-SHA-256", "root", "root"),
	}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	r := rigWith(t, fmt.Sprintf(secureYAML, fc.ListenAddrs()[0], as, as))
	r.run(1)
	return r, fc
}

// aclOf is an ACL of the tests, from any host.
func aclOf(t security.ResourceType, p security.Pattern, name, principal string, op security.Operation, perm security.Permission) security.ACL {
	return security.ACL{ResourceType: t, Pattern: p, Name: name, Principal: principal, Host: "*", Operation: op, Permission: perm}
}

// signIn is a client of the fake broker signed in as a user, with the mechanism.
func signIn(t *testing.T, fc *kfake.Cluster, user, pass, mechanism string) *kgo.Client {
	t.Helper()
	auth := scram.Auth{User: user, Pass: pass}
	mech := auth.AsSha256Mechanism()
	if mechanism == "SCRAM-SHA-512" {
		mech = auth.AsSha512Mechanism()
	}
	cl, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.SASL(mech), kgo.DisableIdempotentWrite())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return cl
}

func canSignIn(t *testing.T, fc *kfake.Cluster, user, pass, mechanism string) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return signIn(t, fc, user, pass, mechanism).Ping(ctx) == nil
}

// produceAs writes a record to a topic as a user, giving the error of the broker.
func produceAs(t *testing.T, fc *kfake.Cluster, user, pass, mechanism, topic string) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return signIn(t, fc, user, pass, mechanism).ProduceSync(ctx, &kgo.Record{Topic: topic, Value: []byte("x")}).FirstErr()
}

// execDone runs an action that must go through and gives its result.
func (r *rig) execDone(body actionBody) map[string]any {
	r.t.Helper()
	p := r.plan(body)
	status, out := r.execute(body, p.Fingerprint, p.Confirm)
	if status != 200 {
		r.t.Fatalf("execute %s: %d %s (%+v)", body.Kind, status, out, p.Blockers)
	}
	var done struct {
		Result map[string]any `json:"result"`
	}
	if err := json.Unmarshal(out, &done); err != nil {
		r.t.Fatal(err)
	}
	return done.Result
}

func aclViewOf(t *testing.T, p planIn) aclView {
	t.Helper()
	var v aclView
	if err := json.Unmarshal(p.After, &v); err != nil {
		t.Fatalf("%v: %s", err, p.After)
	}
	return v
}

// rowText words a row of rights: principal, resource, gains and losses as a set.
func rowText(r security.Row) string {
	ops := func(gs []security.Grant) string {
		names := make([]string, len(gs))
		for i, g := range gs {
			names[i] = string(g.Operation)
			if g.Host != "" {
				names[i] += "@" + g.Host
			}
		}
		slices.Sort(names)
		return strings.Join(names, ",")
	}
	out := fmt.Sprintf("%s %s:%s", r.Principal, r.ResourceType, r.Name)
	if len(r.Gains) > 0 {
		out += " gains " + ops(r.Gains)
	}
	if len(r.Losses) > 0 {
		out += " loses " + ops(r.Losses)
	}
	return out
}

// An account created by Koncierge signs in with the password the execution gave;
// a producer recipe lets it write to the topic, and the plan said so; deleting
// those ACLs refuses it again; the quota set is read back as it was set and goes
// when removed; the account removed, it no longer signs in.
func TestTheSecurityActionsAgainstAFakeBroker(t *testing.T) {
	r, fc := secureRig(t, "root")
	users := func() []string {
		var page struct {
			Items []security.SCRAMUser `json:"items"`
		}
		r.get("/api/v1/clusters/demo/security/users?q=p", &page)
		var names []string
		for _, u := range page.Items {
			names = append(names, u.Name)
		}
		return names
	}
	if got := users(); len(got) != 0 {
		t.Fatalf("accounts before: %v", got)
	}

	// (a) An account with a password made by Koncierge, given once.
	// kfake announces 4096 iterations whatever an account was given: only that count signs in.
	create := actionBody{Kind: actSCRAMUpsert, User: "p", Mechanism: "SCRAM-SHA-256", Iterations: 4096}
	plan := r.plan(create)
	if len(plan.Blockers) != 0 || plan.Destructive {
		t.Fatalf("plan: %+v", plan)
	}
	if strings.Contains(string(plan.After)+string(plan.Before), "password") {
		t.Errorf("the plan speaks of a password: %s %s", plan.Before, plan.After)
	}
	made := r.execDone(create)
	pass, _ := made["password"].(string)
	if len(pass) != passwordLength || made["user"] != "p" {
		t.Fatalf("result: %v", made)
	}
	if !canSignIn(t, fc, "p", pass, "SCRAM-SHA-256") {
		t.Error("the account does not sign in with the password it was given")
	}
	if canSignIn(t, fc, "p", pass+"x", "SCRAM-SHA-256") {
		t.Error("another password signs in")
	}
	// The default mechanism is SCRAM-SHA-512, with 8192 iterations.
	other := r.execDone(actionBody{Kind: actSCRAMUpsert, User: "p"})
	if other["mechanism"] != "SCRAM-SHA-512" || other["iterations"] != float64(8192) {
		t.Errorf("defaults: %v", other)
	}
	// The cache of the reading was dropped: the list shows it at once.
	if got := users(); !slices.Equal(got, []string{"p"}) {
		t.Errorf("accounts after: %v", got)
	}

	// (b) The recipe of a producer: the exact bindings, and who gains what.
	recipe := actionBody{Kind: actACLCreate, Recipe: &security.Recipe{Kind: security.Producer, Principal: "User:p", Topic: "t"}}
	if err := produceAs(t, fc, "p", pass, "SCRAM-SHA-256", "t"); err == nil {
		t.Fatal("p writes before it has any right")
	}
	plan = r.plan(recipe)
	view := aclViewOf(t, plan)
	if len(plan.Blockers) != 0 || len(view.Bindings) != 3 || plan.Target != "User:p" {
		t.Fatalf("plan: %+v %+v", plan, view)
	}
	var rows []string
	for _, row := range view.Rights.Rows {
		rows = append(rows, rowText(row))
	}
	if !slices.Equal(rows, []string{"User:p topic:t gains Create,Describe,Write"}) {
		t.Errorf("rows: %v", rows)
	}
	if !plan.warns("super_users_unknown") {
		t.Errorf("the plan does not recall that super.users is not visible: %+v", plan.Warnings)
	}
	r.execDone(recipe)
	if err := produceAs(t, fc, "p", pass, "SCRAM-SHA-256", "t"); err != nil {
		t.Errorf("p cannot write after the recipe: %v", err)
	}
	if p := r.plan(recipe); !p.blockedBy("no_change") {
		t.Errorf("the same recipe again: %+v", p)
	}
	audit := r.lastAudit()
	if audit.Action != "action.acl.create" || audit.Target != "demo/User:p" || !strings.Contains(string(audit.Details), `"Write"`) {
		t.Errorf("audit: %+v %s", audit, audit.Details)
	}

	// (c) Deleting the bindings refuses p again; one that is not there is told.
	drop := actionBody{Kind: actACLDelete, ACLs: view.Bindings}
	dp := r.plan(drop)
	var lost []string
	for _, row := range aclViewOf(t, dp).Rights.Rows {
		lost = append(lost, rowText(row))
	}
	if !slices.Equal(lost, []string{"User:p topic:t loses Create,Describe,Write"}) {
		t.Errorf("deletion rows: %v", lost)
	}
	r.execDone(drop)
	if err := produceAs(t, fc, "p", pass, "SCRAM-SHA-256", "t"); err == nil {
		t.Error("p still writes after the deletion")
	}
	if p := r.plan(drop); !p.blockedBy("no_change") || !p.warns("acl_missing") {
		t.Errorf("deleting what is gone: %+v", p)
	}

	// (e) A quota is read back as it was set, and goes when removed.
	set := actionBody{Kind: actQuotaSet, Entity: []security.QuotaEntity{{Type: "user", Name: "p"}}, Limits: map[string]float64{"producer_byte_rate": 1048576}}
	qp := r.plan(set)
	if len(qp.Blockers) != 0 || qp.Target != "user=p" {
		t.Fatalf("quota plan: %+v", qp)
	}
	r.execDone(set)
	quotas, err := r.c.src.Quotas(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(quotas, func(q security.Quota) bool { return slices.Equal(q.Entity, set.Entity) }); i < 0 || quotas[i].Values["producer_byte_rate"] != 1048576 {
		t.Errorf("quotas: %+v", quotas)
	}
	var page struct {
		Items []security.Quota `json:"items"`
	}
	r.get("/api/v1/clusters/demo/security/quotas?q=p", &page)
	if len(page.Items) != 1 {
		t.Errorf("the list does not show the quota at once: %+v", page.Items)
	}
	if p := r.plan(set); !p.blockedBy("no_change") {
		t.Errorf("the same quota again: %+v", p)
	}
	var before struct {
		Values map[string]float64 `json:"values"`
	}
	more := actionBody{Kind: actQuotaSet, Entity: set.Entity, Limits: map[string]float64{"producer_byte_rate": 2097152, "request_percentage": 25}}
	json.Unmarshal(r.plan(more).Before, &before)
	if before.Values["producer_byte_rate"] != 1048576 {
		t.Errorf("the preview does not show the value before: %+v", before)
	}
	r.execDone(actionBody{Kind: actQuotaDelete, Entity: set.Entity})
	if quotas, _ = r.c.src.Quotas(r.ctx); slices.ContainsFunc(quotas, func(q security.Quota) bool { return slices.Equal(q.Entity, set.Entity) }) {
		t.Errorf("the quota is still there: %+v", quotas)
	}

	// (f) The credential removed, the account no longer signs in; the name is typed again.
	del := actionBody{Kind: actSCRAMDelete, User: "p", Mechanism: "SCRAM-SHA-256"}
	delPlan := r.plan(del)
	if !delPlan.Destructive || delPlan.Confirm != "p" {
		t.Errorf("deleting an account: %+v", delPlan)
	}
	if status, _ := r.execute(del, delPlan.Fingerprint, "q"); status != 400 {
		t.Errorf("without the name: %d", status)
	}
	r.execDone(del)
	if canSignIn(t, fc, "p", pass, "SCRAM-SHA-256") {
		t.Error("the account still signs in after its deletion")
	}
	if p := r.plan(del); !p.blockedBy("scram_missing") {
		t.Errorf("deleting a credential that is gone: %+v", p)
	}
}

// A password typed goes in the body of the execution only, and is not given back.
func TestATypedPasswordIsUsedAndNotGivenBack(t *testing.T) {
	r, fc := secureRig(t, "root")
	body := actionBody{Kind: actSCRAMUpsert, User: "typed", Mechanism: "SCRAM-SHA-256", Iterations: 4096, Password: "a typed secret"}
	plan := r.plan(actionBody{Kind: actSCRAMUpsert, User: "typed", Mechanism: "SCRAM-SHA-256", Iterations: 4096})
	status, out := r.execute(body, plan.Fingerprint, "")
	if status != 200 {
		t.Fatalf("%d %s", status, out)
	}
	if strings.Contains(string(out), "typed secret") {
		t.Errorf("the answer repeats it: %s", out)
	}
	if !canSignIn(t, fc, "typed", "a typed secret", "SCRAM-SHA-256") {
		t.Error("the account does not sign in with the password typed")
	}
}

// Koncierge is not allowed to lock itself out: what takes one of its rights is
// blocked, and so is its own account.
func TestKonciergeCannotLockItselfOut(t *testing.T) {
	cluster := kmsg.ACLResourceTypeCluster
	r, _ := secureRig(t, "kon", kfake.User("SCRAM-SHA-256", "kon", "kon",
		kfake.ACL{Resource: cluster, Name: security.ClusterName, Pattern: kmsg.ACLResourcePatternTypeLiteral, Operation: kmsg.ACLOperationAll, Allow: true},
		kfake.ACL{Resource: kmsg.ACLResourceTypeTopic, Name: "*", Pattern: kmsg.ACLResourcePatternTypeLiteral, Operation: kmsg.ACLOperationAll, Allow: true},
		kfake.ACL{Resource: kmsg.ACLResourceTypeGroup, Name: "*", Pattern: kmsg.ACLResourcePatternTypeLiteral, Operation: kmsg.ACLOperationAll, Allow: true},
	))
	acls, err := r.c.src.ACLs(r.ctx)
	if err != nil || len(acls) != 3 {
		t.Fatalf("ACLs of kon: %v %v", acls, err)
	}
	topicAll := aclOf(security.Topic, security.Literal, "*", "User:kon", security.All, security.Allow)
	if !slices.Contains(acls, topicAll) {
		t.Fatalf("seed: %+v", acls)
	}

	// Its own ACL, deleted: it would lose everything on the topics.
	for name, body := range map[string]actionBody{
		"deleting its ACL on the topics":  {Kind: actACLDelete, ACLs: []security.ACL{topicAll}},
		"a denial of everyone on a topic": {Kind: actACLCreate, ACLs: []security.ACL{aclOf(security.Topic, security.Literal, "t", "User:*", security.Read, security.Deny)}},
		"a denial aimed at it":            {Kind: actACLCreate, ACLs: []security.ACL{aclOf(security.Group, security.Prefixed, "g", "User:kon", security.Read, security.Deny)}},
	} {
		p := r.plan(body)
		if !p.blockedBy("koncierge_loses_right") {
			t.Errorf("%s: %+v", name, p)
			continue
		}
		if status, out := r.execute(body, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_blocked") {
			t.Errorf("%s: executed %d %s", name, status, out)
		}
	}
	if left, _ := r.c.src.ACLs(r.ctx); len(left) != 3 {
		t.Errorf("an ACL went: %+v", left)
	}
	// Its account: neither a new password nor a deletion.
	for _, body := range []actionBody{
		{Kind: actSCRAMUpsert, User: "kon", Mechanism: "SCRAM-SHA-256"},
		{Kind: actSCRAMUpsert, User: "kon"},
		{Kind: actSCRAMDelete, User: "kon", Mechanism: "SCRAM-SHA-256"},
	} {
		if p := r.plan(body); !p.blockedBy("koncierge_account") {
			t.Errorf("%s %s: %+v", body.Kind, body.Mechanism, p)
		}
	}
	// What leaves its rights alone goes through, with the reminder that super.users is not seen.
	ok := actionBody{Kind: actACLCreate, Recipe: &security.Recipe{Kind: security.Consumer, Principal: "User:app", Topic: "t", Group: "app-group"}}
	if p := r.plan(ok); len(p.Blockers) != 0 || !p.warns("super_users_unknown") {
		t.Errorf("a harmless recipe: %+v", p)
	}
	r.apply(ok)
	if left, _ := r.c.src.ACLs(r.ctx); len(left) != 3+3 {
		t.Errorf("the recipe did not write: %+v", left)
	}
}

// A closed cluster, a reader, a cluster that is not shown: the same answers as
// the other actions, with a code that names the door.
func TestTheSecurityActionsNeedTheirOwnPermission(t *testing.T) {
	body := actionBody{Kind: actQuotaSet, Entity: []security.QuotaEntity{{Type: "user", Name: "p"}}, Limits: map[string]float64{"producer_byte_rate": 1}}
	// Open to actions, not to the security: the other actions still go.
	r := rigWith(t, openCluster)
	r.run(1)
	for _, path := range []string{"plan", "execute"} {
		status, out := r.post("/api/v1/clusters/demo/actions/"+path, body)
		if status != 403 || !strings.Contains(string(out), "security_actions_disabled") {
			t.Errorf("%s: %d %s", path, status, out)
		}
	}
	for _, k := range []string{actACLCreate, actACLDelete, actSCRAMUpsert, actSCRAMDelete, actQuotaSet, actQuotaDelete} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: k}); status != 403 || !strings.Contains(string(out), "security_actions_disabled") {
			t.Errorf("%s: %d %s", k, status, out)
		}
	}
	if p := r.plan(actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1}); len(p.Blockers) != 0 {
		t.Errorf("the other actions: %+v", p)
	}
	opened := func(r *rig) bool {
		var list struct {
			Items []Summary `json:"items"`
		}
		r.get("/api/v1/clusters", &list)
		return list.Items[0].ActionsSecurity
	}
	if opened(r) {
		t.Error("open by default")
	}
	// The security is open when the configuration says so, and not before actions are.
	s := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    actions: {enabled: true, security: true}\n")
	if !opened(s) {
		t.Error("the summary does not say that the security is open")
	}
	c := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    actions: {security: true}\n")
	if opened(c) {
		t.Error("the security opens by itself")
	}
	if status, out := c.post("/api/v1/clusters/demo/actions/plan", body); status != 403 || !strings.Contains(string(out), "actions_disabled") {
		t.Errorf("actions closed: %d %s", status, out)
	}

	// A reader refuses, a cluster without a role answers as one that does not exist.
	rr := serveRoles(t, `
auth:
  mode: local
clusters:
  - {id: a, sim: small, actions: {enabled: true, security: true}}
  - {id: b, sim: small, actions: {enabled: true, security: true}}
  - {id: c, sim: small, actions: {enabled: true, security: true}}
`)
	rr.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleReader, "c": auth.RoleNone})
	alice := rr.must("alice", localPassword)
	// On a, the operator's, the plan goes and the execution wants the fingerprint of a preview.
	for id, want := range map[string]map[string]int{
		"a": {"plan": 200, "execute": 409},
		"b": {"plan": 403, "execute": 403},
		"c": {"plan": 404, "execute": 404},
	} {
		for path, status := range want {
			if got, out := alice.do("POST", "/api/v1/clusters/"+id+"/actions/"+path, body); got != status {
				t.Errorf("%s on %s: %d %s", path, id, got, out)
			}
		}
	}
}

// The validation of a plan: blockers that read, not errors.
func TestTheSecurityPlansSayWhatIsWrong(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    actions: {enabled: true, security: true}\n")
	r.run(1)
	user := []security.QuotaEntity{{Type: "user", Name: "p"}}
	for name, tc := range map[string]struct {
		body actionBody
		want string
	}{
		"a producer key on an address": {actionBody{Kind: actQuotaSet, Entity: []security.QuotaEntity{{Type: "ip", Name: "10.0.0.1"}}, Limits: map[string]float64{"producer_byte_rate": 1}}, "quota_key"},
		"an address key on a user":     {actionBody{Kind: actQuotaSet, Entity: user, Limits: map[string]float64{"connection_creation_rate": 1}}, "quota_key"},
		"an unknown key":               {actionBody{Kind: actQuotaSet, Entity: user, Limits: map[string]float64{"speed": 1}}, "quota_key"},
		"a value of zero":              {actionBody{Kind: actQuotaSet, Entity: user, Limits: map[string]float64{"producer_byte_rate": 0}}, "quota_value"},
		"a fraction of a byte":         {actionBody{Kind: actQuotaSet, Entity: user, Limits: map[string]float64{"producer_byte_rate": 1.5}}, "quota_whole"},
		"no limit":                     {actionBody{Kind: actQuotaSet, Entity: user}, "quota_none"},
		"no entity":                    {actionBody{Kind: actQuotaSet, Limits: map[string]float64{"producer_byte_rate": 1}}, "quota_entity"},
		"an address and a user":        {actionBody{Kind: actQuotaSet, Entity: []security.QuotaEntity{{Type: "ip"}, {Type: "user"}}, Limits: map[string]float64{"producer_byte_rate": 1}}, "quota_entity"},
		"a type that does not exist":   {actionBody{Kind: actQuotaSet, Entity: []security.QuotaEntity{{Type: "topic", Name: "t"}}, Limits: map[string]float64{"producer_byte_rate": 1}}, "quota_entity"},
		"iterations below 4096":        {actionBody{Kind: actSCRAMUpsert, User: "p", Iterations: 4095}, "scram_iterations_low"},
		"iterations above 16384":       {actionBody{Kind: actSCRAMUpsert, User: "p", Iterations: 16385}, "scram_iterations_high"},
		"a mechanism that is not one":  {actionBody{Kind: actSCRAMUpsert, User: "p", Mechanism: "PLAIN"}, "scram_mechanism"},
		"an account without a name":    {actionBody{Kind: actSCRAMUpsert}, "scram_user"},
		"a deletion without mechanism": {actionBody{Kind: actSCRAMDelete, User: "p"}, "scram_mechanism"},
		"an ACL without a principal":   {actionBody{Kind: actACLCreate, ACLs: []security.ACL{aclOf(security.Topic, security.Literal, "t", "", security.Read, security.Allow)}}, "acl_principal"},
		"an ACL without a name":        {actionBody{Kind: actACLCreate, ACLs: []security.ACL{aclOf(security.Topic, security.Literal, "", "User:p", security.Read, security.Allow)}}, "acl_name"},
		"an operation the type lacks":  {actionBody{Kind: actACLCreate, ACLs: []security.ACL{aclOf(security.Group, security.Literal, "g", "User:p", security.Write, security.Allow)}}, "acl_operation"},
		"a recipe without a topic":     {actionBody{Kind: actACLCreate, Recipe: &security.Recipe{Kind: security.Producer, Principal: "User:p"}}, "acl_name"},
		"a consumer without a group":   {actionBody{Kind: actACLCreate, Recipe: &security.Recipe{Kind: security.Consumer, Principal: "User:p", Topic: "t"}}, "recipe_group"},
	} {
		if p := r.plan(tc.body); !p.blockedBy(tc.want) {
			t.Errorf("%s: wanted %s, got %+v", name, tc.want, p.Blockers)
		}
	}
	// What is not even a request is refused as one.
	for name, body := range map[string]actionBody{
		"neither ACLs nor recipe": {Kind: actACLCreate},
		"both":                    {Kind: actACLCreate, ACLs: []security.ACL{{}}, Recipe: &security.Recipe{}},
	} {
		if status, _ := r.post("/api/v1/clusters/demo/actions/plan", body); status != 400 {
			t.Errorf("%s: %d", name, status)
		}
	}
	// The cluster of the simulator is the cluster of the tests of the cases that follow.
	p := r.plan(actionBody{Kind: actACLCreate, ACLs: []security.ACL{aclOf(security.Topic, security.Literal, "*", "User:*", security.All, security.Deny)}})
	for _, w := range []string{"acl_deny", "acl_wildcard_resource", "acl_wildcard_principal", "acl_all_operations", "koncierge_unknown"} {
		if !p.warns(w) {
			t.Errorf("no warning %s: %+v", w, p.Warnings)
		}
	}
}

// The simulator takes the writes, and its state moves with them.
func TestTheSimulatorKeepsTheSecurityItIsGiven(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    sasl: {mechanism: SCRAM-SHA-512, username: koncierge, password: x}\n    actions: {enabled: true, security: true}\n")
	r.run(1)
	var overview struct {
		ACLs struct {
			Count int `json:"count"`
		} `json:"acls"`
		Users  struct{ Count int } `json:"users"`
		Quotas struct{ Count int } `json:"quotas"`
	}
	r.get("/api/v1/clusters/demo/security", &overview)
	acls, users, quotas := overview.ACLs.Count, overview.Users.Count, overview.Quotas.Count

	r.apply(actionBody{Kind: actACLCreate, Recipe: &security.Recipe{Kind: security.Producer, Principal: "User:newcomer", Topic: "orders"}})
	r.apply(actionBody{Kind: actSCRAMUpsert, User: "newcomer"})
	r.apply(actionBody{Kind: actQuotaSet, Entity: []security.QuotaEntity{{Type: "user", Name: "newcomer"}}, Limits: map[string]float64{"producer_byte_rate": 4096}})
	r.get("/api/v1/clusters/demo/security", &overview)
	if overview.ACLs.Count != acls+3 || overview.Users.Count != users+1 || overview.Quotas.Count != quotas+1 {
		t.Errorf("after the writes: %+v (before %d %d %d)", overview, acls, users, quotas)
	}
	// Koncierge is a super user of the simulated brokers: the plan sees it and does not block.
	var access struct {
		Principal struct {
			Patterns []struct {
				Name string `json:"name"`
			} `json:"patterns"`
		} `json:"principal"`
	}
	r.get("/api/v1/clusters/demo/security/access?principal=User:newcomer", &access)
	if len(access.Principal.Patterns) == 0 {
		t.Errorf("the rights of the new principal: %+v", access)
	}
	// Changing the password adds nothing; a second mechanism does.
	r.apply(actionBody{Kind: actSCRAMUpsert, User: "newcomer"})
	r.apply(actionBody{Kind: actSCRAMUpsert, User: "newcomer", Mechanism: "SCRAM-SHA-256", Iterations: 5000})
	var list struct {
		Items []security.SCRAMUser `json:"items"`
	}
	r.get("/api/v1/clusters/demo/security/users?q=newcomer", &list)
	if len(list.Items) != 1 || len(list.Items[0].Mechanisms) != 2 {
		t.Errorf("accounts: %+v", list.Items)
	}
	r.apply(actionBody{Kind: actSCRAMDelete, User: "newcomer", Mechanism: "SCRAM-SHA-256"})
	r.apply(actionBody{Kind: actSCRAMDelete, User: "newcomer", Mechanism: "SCRAM-SHA-512"})
	r.get("/api/v1/clusters/demo/security/users?q=newcomer", &list)
	if len(list.Items) != 0 {
		t.Errorf("the account stays with no credential: %+v", list.Items)
	}
	r.apply(actionBody{Kind: actQuotaDelete, Entity: []security.QuotaEntity{{Type: "user", Name: "newcomer"}}})
	r.get("/api/v1/clusters/demo/security", &overview)
	if overview.Quotas.Count != quotas || overview.Users.Count != users {
		t.Errorf("the writes are not undone: %+v", overview)
	}
}

// syncBuffer is a log that many goroutines write.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// The password of an account is nowhere but in the answer that gives it: not in
// the files of the data directory (the base and its log), not in the log of the
// process, not in the journal, not in what the export would send.
func TestAPasswordIsKeptNowhere(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(t0)
	cfg, err := config.Parse([]byte("clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    actions: {enabled: true, security: true}\n"))
	if err != nil {
		t.Fatal(err)
	}
	var logs syncBuffer
	log := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	dataDir, storeDir := t.TempDir(), t.TempDir()
	reg := New(cfg.Clusters)
	if err := reg.Open(ctx, dataDir, clk, log); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, storeDir, clk)
	if err != nil {
		t.Fatal(err)
	}
	closeAll := sync.OnceFunc(func() { reg.Close(); st.Close() })
	t.Cleanup(closeAll)
	s := api.New(api.Options{Log: log, Clock: clk, Store: st})
	Register(s, reg)
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	c, _ := reg.Get("demo")
	r := &rig{t: t, ctx: ctx, clk: clk, c: c, http: srv, server: s}
	r.run(1)

	// One made by Koncierge, one typed, one that failed.
	typed := "typed-secret-not-to-be-kept-0451"
	made := r.execDone(actionBody{Kind: actSCRAMUpsert, User: "generated", Mechanism: "SCRAM-SHA-512"})["password"].(string)
	if len(made) != passwordLength {
		t.Fatalf("no password made: %v", made)
	}
	typedBody := actionBody{Kind: actSCRAMUpsert, User: "typed", Password: typed}
	plan := r.plan(typedBody)
	if status, out := r.execute(typedBody, plan.Fingerprint, ""); status != 200 {
		t.Fatalf("%d %s", status, out)
	}
	// The same password sent at the preview is not kept either.
	r.plan(actionBody{Kind: actSCRAMUpsert, User: "previewed", Password: typed})
	// The fingerprint is the same with and without the password.
	if a, b := r.plan(actionBody{Kind: actSCRAMUpsert, User: "x", Password: typed}).Fingerprint, r.plan(actionBody{Kind: actSCRAMUpsert, User: "x"}).Fingerprint; a != b {
		t.Errorf("the fingerprint depends on the password: %s %s", a, b)
	}
	// A bad request that carries one: the error does not repeat it.
	if status, out := r.post("/api/v1/clusters/demo/actions/execute", map[string]any{"kind": actSCRAMUpsert, "user": "y", "password": typed, "nope": 1}); status != 400 || strings.Contains(string(out), typed) {
		t.Errorf("bad request: %d %s", status, out)
	}

	secrets := []string{made, typed}
	// Where it could have been left: the journal of the API, the trail in the base, the export.
	var trail bytes.Buffer
	if status, out := r.rawGet("/api/v1/audit?limit=200"); status != 200 {
		t.Fatalf("audit: %d %s", status, out)
	} else {
		trail.Write(out)
	}
	if !strings.Contains(trail.String(), "action.scram.upsert") {
		t.Fatalf("the action is not in the trail: %s", trail.String())
	}
	feed := reg.EventFeed(st)
	events, _ := readAll(t, feed, streamAudit, export.Cursor{}, 100)
	if byType(events, "action.scram.upsert") == nil {
		t.Fatalf("the action is not exported: %v", idsOf(events))
	}
	sent, _ := json.Marshal(events)
	for _, secret := range secrets {
		for where, text := range map[string]string{"the audit": trail.String(), "the export": string(sent), "the log": logs.String()} {
			if strings.Contains(text, secret) {
				t.Errorf("%q is in %s", secret, where)
			}
		}
	}
	// The files: the base, its log and its shared memory, wherever the process
	// wrote, while it runs and once it is closed.
	search := func(when string) {
		files := 0
		for _, dir := range []string{dataDir, storeDir} {
			err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
				if err != nil || info.IsDir() {
					return err
				}
				b, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				files++
				for _, secret := range secrets {
					if bytes.Contains(b, []byte(secret)) {
						t.Errorf("%q is in %s (%s)", secret, path, when)
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		if files == 0 {
			t.Errorf("no file was searched (%s)", when)
		}
	}
	search("running")
	closeAll()
	search("closed")
}

// rawGet reads a path as it comes.
func (r *rig) rawGet(path string) (int, []byte) {
	r.t.Helper()
	resp, err := r.http.Client().Get(r.http.URL + path)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}
