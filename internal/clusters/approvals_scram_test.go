package clusters

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/security"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// newScramRig serves a fake broker that checks SCRAM sign-ins, as cluster k, which submits the
// changes of the security to approval. alice and carol operate it.
func newScramRig(t *testing.T) (*approvalRig, *kfake.Cluster) {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(3, "t"), kfake.EnableSASL(), kfake.EnableACLs(), kfake.Superuser("SCRAM-SHA-256", "root", "root"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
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
    bootstrap: [%s]
    sasl: {mechanism: SCRAM-SHA-256, username: root, password: root}
    actions: {enabled: true, security: true, approval: [security]}
    access: {operator_groups: ["%s", "%s"], reader_groups: ["%s"]}
`, dir.URL, filepath.ToSlash(dir.CAFile), ldaptest.ServiceDN, ldaptest.ServicePass, ldaptest.PeopleBase, ldaptest.GroupBase, ldaptest.ReaderGroupDN,
		fc.ListenAddrs()[0], ldaptest.OperatorGroupDN, ldaptest.UnusedGroupDN, ldaptest.ReaderGroupDN))
	return &approvalRig{rolesRig: r, alice: r.must("alice", ldaptest.AlicePassword), carol: r.must("carol", ldaptest.CarolPassword), bob: r.must("bob", ldaptest.BobPassword)}, fc
}

// raw reads the files of the meta database as they are on disk, the log of the writes included.
// No checkpoint is made first: what production leaves is what is read.
func (r *approvalRig) raw() []byte {
	r.t.Helper()
	var all []byte
	for _, name := range []string{"meta.db", "meta.db-wal"} {
		b, err := os.ReadFile(filepath.Join(r.dir, name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			r.t.Fatal(err)
		}
		all = append(all, b...)
	}
	return all
}

// submitAccount asks for an account, and gives the request and the password that was made, if any.
func (r *approvalRig) submitAccount(user, typed string) (approvalOut, string) {
	r.t.Helper()
	// The fake broker signs in with 4096 iterations only.
	status, out := r.submit(r.alice, "k", actionBody{Kind: actSCRAMUpsert, User: user, Password: typed, Iterations: 4096}, "")
	if status != 202 {
		r.t.Fatalf("submit: %d %s", status, out)
	}
	var got struct {
		Approval          approvalOut `json:"approval"`
		GeneratedPassword string      `json:"generated_password"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		r.t.Fatal(err)
	}
	return got.Approval, got.GeneratedPassword
}

// secretOf reads the salted password that a request holds, as the form that would show in a file.
func (r *approvalRig) secretOf(id int64) (held, b64 string) {
	r.t.Helper()
	held, err := r.st.ApprovalSecret(r.t.Context(), "k", id)
	if err != nil {
		r.t.Fatal(err)
	}
	var s security.SCRAMSecret
	if held != "" {
		if err := json.Unmarshal([]byte(held), &s); err != nil {
			r.t.Fatal(err)
		}
	}
	return held, base64.StdEncoding.EncodeToString(s.SaltedPassword)
}

// A password typed, or one that Koncierge makes: the request keeps the salted form only, the
// approved account signs in with the password, and nothing outside the wait has either.
func TestApprovalOfAnAccountKeepsNoPassword(t *testing.T) {
	for _, how := range []string{"typed", "generated"} {
		t.Run(how, func(t *testing.T) {
			r, fc := newScramRig(t)
			typed := ""
			if how == "typed" {
				typed = "a-typed-p4ssw0rd"
			}
			req, generated := r.submitAccount("svc-new", typed)
			password := typed + generated
			if (how == "typed") != (generated == "") || password == "" {
				t.Fatalf("typed %q generated %q", typed, generated)
			}
			if req.State != store.ApprovalPending || req.Kind != actSCRAMUpsert || req.Target != "svc-new" {
				t.Errorf("request: %+v", req)
			}
			if canSignIn(t, fc, "svc-new", password, "SCRAM-SHA-512") {
				t.Fatal("the account exists before the approval")
			}

			// While it waits: the salted form is in the base, the password is nowhere.
			held, b64 := r.secretOf(req.ID)
			if held == "" || len(b64) < 40 {
				t.Fatalf("nothing held: %q", held)
			}
			if raw := r.raw(); !strings.Contains(string(raw), b64) || strings.Contains(string(raw), password) {
				t.Errorf("the base: salted form there %v, password there %v", strings.Contains(string(raw), b64), strings.Contains(string(raw), password))
			}
			row, _ := r.st.Approval(t.Context(), "k", req.ID)
			if strings.Contains(string(row.Request)+string(row.Preview), password) || strings.Contains(string(row.Request)+string(row.Preview), b64) {
				t.Errorf("the request or its preview carries it: %s %s", row.Request, row.Preview)
			}
			for _, who := range []*person{r.alice, r.carol} {
				_, list := who.do("GET", "/api/v1/clusters/k/approvals?state=all", nil)
				_, detail := who.do("GET", fmt.Sprintf("/api/v1/clusters/k/approvals/%d", req.ID), nil)
				for _, body := range []string{list, detail} {
					if strings.Contains(body, password) || strings.Contains(body, b64) || strings.Contains(body, "salt") {
						t.Errorf("an answer carries it: %s", body)
					}
				}
			}
			if d := r.detail(r.carol, "k", req.ID); !d.CanApprove || d.PreviewNow == nil || d.PreviewNow.Error != nil {
				t.Fatalf("detail: %+v", d)
			}

			// Approved: the account signs in with that password, which nothing made again.
			status, out := r.approve(r.carol, "k", req.ID, "")
			if status != 200 || strings.Contains(out, password) || strings.Contains(out, b64) {
				t.Fatalf("approve: %d %s", status, out)
			}
			if !canSignIn(t, fc, "svc-new", password, "SCRAM-SHA-512") {
				t.Error("the account does not sign in with the password")
			}
			if canSignIn(t, fc, "svc-new", password+"x", "SCRAM-SHA-512") {
				t.Error("the account signs in with another password")
			}
			// Gone with the wait.
			if held, _ := r.secretOf(req.ID); held != "" {
				t.Errorf("still held: %q", held)
			}
			// The files as they are on the disk, the log of the writes included: nothing here truncates
			// it, production does it at the erasure.
			if raw := r.raw(); strings.Contains(string(raw), b64) || strings.Contains(string(raw), password) {
				t.Error("the base still has the salted form or the password")
			}
			ran := r.auditsOf("action.scram.upsert")
			if len(ran) != 1 || ran[0].Actor != "carol" || !strings.Contains(string(ran[0].Details), `"requested_by":"alice"`) {
				t.Fatalf("audit: %+v", ran)
			}
			for _, e := range r.audits() {
				if d := string(e.Details); strings.Contains(d, password) || strings.Contains(d, b64) {
					t.Errorf("the journal carries it: %s %s", e.Action, d)
				}
			}
			row, _ = r.st.Approval(t.Context(), "k", req.ID)
			if row.State != store.ApprovalExecuted || strings.Contains(row.Result, password) || strings.Contains(row.Result, b64) {
				t.Errorf("stored: %+v", row)
			}
		})
	}
}

type refusingAccounts struct{ source.Source }

func (refusingAccounts) SCRAMUpsertDerived(context.Context, string, security.SCRAMSecret) error {
	return fmt.Errorf("refused by the broker: %w", kerr.PolicyViolation)
}

// Every way out of the wait empties the salted form: a withdrawal, a refusal, an expiry, a failure.
func TestApprovalOfAnAccountErasesTheSaltedFormOnEveryDecision(t *testing.T) {
	r, fc := newScramRig(t)
	ctx := context.Background()
	submit := func(user string) approvalOut {
		req, _ := r.submitAccount(user, "")
		if held, _ := r.secretOf(req.ID); held == "" {
			t.Fatalf("%s: nothing held", user)
		}
		return req
	}
	gone := func(what string, req approvalOut) {
		t.Helper()
		if held, _ := r.secretOf(req.ID); held != "" {
			t.Errorf("%s: still held", what)
		}
	}

	withdrawn := submit("withdrawn")
	if status, out := r.alice.do("POST", approvalPath("k", withdrawn.ID, "withdraw"), struct{}{}); status != 200 {
		t.Fatalf("withdraw: %d %s", status, out)
	}
	gone("withdrawn", withdrawn)

	refused := submit("refused")
	if status, out := r.carol.do("POST", approvalPath("k", refused.ID, "refuse"), map[string]string{"reason": "no"}); status != 200 {
		t.Fatalf("refuse: %d %s", status, out)
	}
	gone("refused", refused)

	failed := submit("failed")
	c := r.mustCluster("k")
	was := c.src
	c.src = refusingAccounts{was}
	if status, out := r.approve(r.carol, "k", failed.ID, ""); status != 502 || !strings.Contains(out, "refused by the broker") {
		t.Fatalf("approve: %d %s", status, out)
	}
	c.src = was
	gone("failed", failed)
	if row, _ := r.st.Approval(ctx, "k", failed.ID); row.State != store.ApprovalFailed {
		t.Errorf("state %s", row.State)
	}
	if canSignIn(t, fc, "failed", "x", "SCRAM-SHA-512") {
		t.Error("an account was made by a failed approval")
	}

	expired := submit("expired")
	r.clk.Advance(store.ApprovalTTL + time.Second)
	r.reg.expireApprovals(ctx)
	gone("expired", expired)
	if row, _ := r.st.Approval(ctx, "k", expired.ID); row.State != store.ApprovalExpired {
		t.Errorf("state %s", row.State)
	}
}
