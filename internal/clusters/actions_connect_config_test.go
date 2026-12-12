package clusters

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"koncierge/internal/auth/ldaptest"
	connectfake "koncierge/internal/connect/fake"
	"koncierge/internal/store"
)

// readMasked reads the configuration of a connector as the Connect screen gives it: masked.
func (r *rig) readMasked(name string) map[string]string {
	r.t.Helper()
	cn, err := r.c.connectNamed("main").client.Connector(r.ctx, name)
	if err != nil {
		r.t.Fatal(err)
	}
	return cn.Config
}

// configBody sends back what was read, with changes (a key set to "-" is dropped).
func configBody(read map[string]string, name string, change map[string]string) actionBody {
	b := connectBody(actConnectorConfig, name)
	b.Settings = map[string]string{}
	for k, v := range read {
		b.Settings[k] = v
	}
	for k, v := range change {
		if v == "-" {
			delete(b.Settings, k)
		} else {
			b.Settings[k] = v
		}
	}
	return b
}

func TestAConfigurationIsChangedWithItsSecretKept(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, f)
	read := r.readMasked("orders-source")
	if read["connection.password"] != "********" {
		t.Fatalf("read: %v", read)
	}
	body := configBody(read, "orders-source", map[string]string{"mode": "timestamp", "batch.max.rows": "500", "topic.prefix": "-"})

	raw := r.rawPlan(body)
	noSecret(t, "the plan", raw, connectfake.Secret)
	var p planIn
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Blockers) != 0 || p.Destructive || p.Reversible || p.Target != "main/orders-source" || p.Fingerprint == "" {
		t.Fatalf("plan: %+v", p)
	}
	var after configView
	if err := json.Unmarshal(p.After, &after); err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, ch := range after.Changes {
		kinds[ch.Key] = ch.Kind
	}
	// The secret that was kept is no change; the others are, by key.
	if len(kinds) != 3 || kinds["mode"] != "changed" || kinds["batch.max.rows"] != "added" || kinds["topic.prefix"] != "removed" {
		t.Errorf("changes: %+v", after.Changes)
	}
	if after.Settings["connection.password"] != "********" || after.Settings["mode"] != "timestamp" {
		t.Errorf("after: %+v", after)
	}
	var before configView
	if err := json.Unmarshal(p.Before, &before); err != nil || before.Settings["mode"] != "incrementing" || len(before.Changes) != 0 {
		t.Errorf("before: %s %v", p.Before, err)
	}
	if got, _ := f.Config("orders-source"); got["mode"] != "incrementing" {
		t.Fatal("the plan wrote")
	}

	status, out := r.execute(body, p.Fingerprint, "")
	if status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	got, _ := f.Config("orders-source")
	if got["mode"] != "timestamp" || got["batch.max.rows"] != "500" || got["connection.password"] != connectfake.Secret {
		t.Errorf("Connect holds: %v", got)
	}
	if _, set := got["topic.prefix"]; set {
		t.Errorf("not removed: %v", got)
	}
	var done struct{ Result connectView }
	if err := json.Unmarshal(out, &done); err != nil || done.Result.Connector != "orders-source" || done.Result.State != "RUNNING" {
		t.Errorf("answer: %s", out)
	}
	for _, e := range r.audits() {
		noSecret(t, "the audit "+e.Action, string(e.Details), connectfake.Secret)
	}
	a := r.lastAudit()
	if a.Action != "action.connector.config" || a.Target != "demo/main/orders-source" || !strings.Contains(string(a.Details), `"mode":"timestamp"`) {
		t.Errorf("audit: %s %s %s", a.Action, a.Target, a.Details)
	}
	// Sent again as it is read now: nothing changes.
	if q := r.plan(configBody(r.readMasked("orders-source"), "orders-source", nil)); !q.blockedBy("no_change") {
		t.Errorf("no change: %+v", q.Blockers)
	}
}

func TestASecretIsChangedByEnteringItAgain(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, f)
	read := r.readMasked("orders-source")
	const entered = "e-4b27-entered-again-do-not-leak"
	kept := configBody(read, "orders-source", map[string]string{"mode": "timestamp"})
	again := configBody(read, "orders-source", map[string]string{"mode": "timestamp", "connection.password": entered})

	pk := r.plan(kept)
	raw := r.rawPlan(again)
	noSecret(t, "the plan", raw, entered, connectfake.Secret)
	var pa planIn
	if err := json.Unmarshal([]byte(raw), &pa); err != nil {
		t.Fatal(err)
	}
	var after configView
	_ = json.Unmarshal(pa.After, &after)
	var secret *struct{ Kind, Before, After string }
	for _, ch := range after.Changes {
		if ch.Key == "connection.password" {
			secret = &struct{ Kind, Before, After string }{ch.Kind, ch.Before, ch.After}
			if !ch.Secret {
				t.Error("not told as a secret")
			}
		}
	}
	// Entered again, it is a change and shows nothing; kept, it is not one.
	if secret == nil || secret.Kind != "changed" || secret.Before != "********" || secret.After != "********" || len(after.Changes) != 2 {
		t.Errorf("changes: %+v", after.Changes)
	}
	// The fingerprint tells a secret entered again from one that was kept, and does not say which value.
	if pk.Fingerprint == pa.Fingerprint {
		t.Error("kept and entered again have one fingerprint")
	}
	other := configBody(read, "orders-source", map[string]string{"mode": "timestamp", "connection.password": "another-typed-one"})
	if q := r.plan(other); q.Fingerprint != pa.Fingerprint {
		t.Error("the fingerprint follows the value of the secret")
	}
	if status, out := r.execute(again, pa.Fingerprint, ""); status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	if got, _ := f.Config("orders-source"); got["connection.password"] != entered {
		t.Errorf("Connect holds: %v", got)
	}
	for _, e := range r.audits() {
		noSecret(t, "the audit "+e.Action, string(e.Details), entered, connectfake.Secret)
	}
}

func TestAPieceOfAMaskedValueIsRefused(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, f)
	read := r.readMasked("orders-source")
	// An address with its password inside, as a JDBC one has.
	cfg, _ := f.Config("orders-source")
	cfg["connection.url"] = "jdbc:postgresql://db.shop.internal:5432/shop?user=app&password=" + urlSecret
	f.Add(connectfake.Spec{Name: "orders-source", Type: "source", Tasks: 2, Config: cfg})
	read = r.readMasked("orders-source")
	if !strings.Contains(read["connection.url"], "password=********") {
		t.Fatalf("read: %v", read)
	}

	// Kept as it was read: fine. The host changed with the mask left in: refused.
	if q := r.plan(configBody(read, "orders-source", map[string]string{"mode": "timestamp"})); len(q.Blockers) != 0 {
		t.Errorf("kept: %+v", q.Blockers)
	}
	bad := configBody(read, "orders-source", map[string]string{"connection.url": "jdbc:postgresql://other.internal:5432/shop?user=app&password=********"})
	status, out := r.post("/api/v1/clusters/demo/actions/plan", bad)
	if status != 400 || !strings.Contains(string(out), "masked_value") || !strings.Contains(string(out), "enter the whole secret again") || !strings.Contains(string(out), "connection.url") {
		t.Errorf("refused: %d %s", status, out)
	}
	noSecret(t, "the refusal", string(out), urlSecret, connectfake.Secret)
	// Entered whole: accepted, shown masked.
	whole := configBody(read, "orders-source", map[string]string{"connection.url": "jdbc:postgresql://other.internal:5432/shop?user=app&password=" + urlSecret})
	raw := r.rawPlan(whole)
	noSecret(t, "the plan", raw, urlSecret)
	if !strings.Contains(raw, "other.internal") {
		t.Errorf("the plan: %s", raw)
	}
}

func TestAConfigurationTheValidationRefusesDoesNotGoThrough(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, f)
	read := r.readMasked("orders-source")
	p := r.plan(configBody(read, "orders-source", map[string]string{"tasks.max": "many"}))
	if len(p.Blockers) != 1 || p.Blockers[0].Code != "invalid_setting" || !strings.HasPrefix(p.Blockers[0].Detail, "tasks.max: ") {
		t.Errorf("blockers: %+v", p.Blockers)
	}
	if status, out := r.execute(configBody(read, "orders-source", map[string]string{"tasks.max": "many"}), p.Fingerprint, ""); status != 409 {
		t.Errorf("execute: %d %s", status, out)
	}
	if got, _ := f.Config("orders-source"); got["tasks.max"] != "2" {
		t.Errorf("written: %v", got)
	}
}

func TestAConfigurationThatCannotBeAskedIsRefused(t *testing.T) {
	r := connectActing(t, connectfake.Demo())
	read := r.readMasked("orders-source")
	empty := connectBody(actConnectorConfig, "orders-source")
	empty.Settings = map[string]string{}
	renamed := configBody(read, "orders-source", map[string]string{"name": "someone-else"})
	for name, c := range map[string]struct {
		body   actionBody
		status int
	}{
		"no settings": {connectBody(actConnectorConfig, "orders-source"), 400}, "empty settings": {empty, 400}, "a name that changes": {renamed, 400},
		"a connector that is not there": {configBody(read, "nobody", map[string]string{"name": "-"}), 404},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", c.body); status != c.status {
			t.Errorf("%s: %d %s, want %d", name, status, out, c.status)
		}
	}
}

// What was changed at Connect since the preview, a secret only, makes the plan stale.
func TestAConfigurationThatMovedSinceThePreviewIsStale(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, f)
	body := configBody(r.readMasked("orders-source"), "orders-source", map[string]string{"mode": "timestamp"})
	p := r.plan(body)
	cfg, _ := f.Config("orders-source")
	cfg["connection.password"] = "rotated-elsewhere-p4ss"
	f.Add(connectfake.Spec{Name: "orders-source", Type: "source", Tasks: 2, Config: cfg})
	if status, out := r.execute(body, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("execute: %d %s", status, out)
	}
	if got, _ := f.Config("orders-source"); got["mode"] != "incrementing" || got["connection.password"] != "rotated-elsewhere-p4ss" {
		t.Errorf("written: %v", got)
	}
}

// connectApprovalRig is a cluster that submits the ecosystem to approval, with a Connect that a test
// breaks and heals. alice and carol operate it.
func newConnectApprovalRig(t *testing.T, f *connectfake.Connect) *approvalRig {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	dir := ldaptest.Start(t)
	r := serveRoles(t, fmt.Sprintf(`
auth:
  mode: ldap
  ldap:
    url: %s
    ca_file: %s
    bind_dn: %s
    bind_password: %s
    user_base_dn: %s
    group_base_dn: %s
    reader_groups: ["%s"]
clusters:
  - id: k
    sim: small
    actions: {enabled: true, approval: [ecosystem]}
    access: {operator_groups: ["%s", "%s"], reader_groups: ["%s"]}
    connect: [{name: main, urls: ['%s']}]
`, dir.URL, filepath.ToSlash(dir.CAFile), ldaptest.ServiceDN, ldaptest.ServicePass, ldaptest.PeopleBase, ldaptest.GroupBase, ldaptest.ReaderGroupDN,
		ldaptest.OperatorGroupDN, ldaptest.UnusedGroupDN, ldaptest.ReaderGroupDN, srv.URL))
	return &approvalRig{rolesRig: r, alice: r.must("alice", ldaptest.AlicePassword), carol: r.must("carol", ldaptest.CarolPassword), bob: r.must("bob", ldaptest.BobPassword)}
}

// The settings of a request for a connector, secrets in the clear, are in the base while it waits and
// nowhere once it left "pending", the log of the writes included; no answer, no preview and no journal has them.
func TestApprovalOfAConnectorKeepsItsSecretsOnlyWhileItWaits(t *testing.T) {
	const entered = "a-7d20-approved-secret-do-not-leak"
	for _, kind := range []string{actConnectorConfig, actConnectorCreate} {
		for _, way := range []string{"approve", "withdraw", "refuse"} {
			t.Run(kind+" "+way, func(t *testing.T) {
				f := connectfake.Demo()
				f.AddPlugin(vaultPlugin())
				r := newConnectApprovalRig(t, f)
				c := r.mustCluster("k")
				c.readConnects(t.Context(), true)
				cn, err := c.connectNamed("main").client.Connector(t.Context(), "orders-source")
				if err != nil {
					t.Fatal(err)
				}
				var body actionBody
				target := "orders-source"
				if kind == actConnectorConfig {
					body = configBody(cn.Config, "orders-source", map[string]string{"mode": "timestamp", "connection.password": entered})
				} else {
					target = "vault-sink"
					body = jdbcSinkBody(target)
					body.Settings["connection.password"] = entered
				}
				req := r.accepted(r.alice, "k", body, "")
				if req.State != store.ApprovalPending || req.Kind != kind {
					t.Fatalf("request: %+v", req)
				}
				if !strings.Contains(string(r.raw()), entered) {
					t.Fatal("the secret is not in the base while the request waits: the test sees nothing")
				}
				if _, ok := f.Config(target); kind == actConnectorCreate && ok {
					t.Fatal("created before the approval")
				}
				// No answer carries it: the list, the detail with its preview of now.
				for _, who := range []*person{r.alice, r.carol} {
					_, list := who.do("GET", "/api/v1/clusters/k/approvals?state=all", nil)
					_, detail := who.do("GET", fmt.Sprintf("/api/v1/clusters/k/approvals/%d", req.ID), nil)
					noSecret(t, "an answer", list+detail, entered, typedKey, urlSecret, connectfake.Secret)
				}
				if d := r.detail(r.carol, "k", req.ID); !d.CanApprove || d.PreviewNow == nil || d.PreviewNow.Error != nil || len(d.PreviewNow.Blockers) != 0 {
					t.Fatalf("detail: %+v", d)
				}
				row, _ := r.st.Approval(t.Context(), "k", req.ID)
				noSecret(t, "the preview kept", string(row.Preview), entered, typedKey, urlSecret, connectfake.Secret)

				switch way {
				case "approve":
					status, out := r.approve(r.carol, "k", req.ID, "")
					if status != 200 {
						t.Fatalf("approve: %d %s", status, out)
					}
					noSecret(t, "the answer", out, entered, typedKey, urlSecret, connectfake.Secret)
					got, ok := f.Config(target)
					if !ok || got["connection.password"] != entered {
						t.Errorf("Connect holds: %v %v", got, ok)
					}
					if kind == actConnectorConfig && (got["mode"] != "timestamp") {
						t.Errorf("Connect holds: %v", got)
					}
					ran := r.auditsOf("action." + kind)
					if len(ran) != 1 || ran[0].Actor != "carol" || !strings.Contains(string(ran[0].Details), `"requested_by":"alice"`) {
						t.Fatalf("audit: %+v", ran)
					}
				case "withdraw":
					if status, out := r.alice.do("POST", approvalPath("k", req.ID, "withdraw"), struct{}{}); status != 200 {
						t.Fatalf("withdraw: %d %s", status, out)
					}
				case "refuse":
					if status, out := r.carol.do("POST", approvalPath("k", req.ID, "refuse"), map[string]string{"reason": "no"}); status != 200 {
						t.Fatalf("refuse: %d %s", status, out)
					}
				}
				// The files as they are on the disk, the log of the writes included.
				if strings.Contains(string(r.raw()), entered) {
					t.Error("the base still has the secret")
				}
				for _, e := range r.audits() {
					noSecret(t, "the audit "+e.Action, string(e.Details), entered, typedKey, urlSecret, connectfake.Secret)
				}
				row, _ = r.st.Approval(t.Context(), "k", req.ID)
				noSecret(t, "the request after", string(row.Request)+row.Result, entered, typedKey, urlSecret, connectfake.Secret)
			})
		}
	}
}
