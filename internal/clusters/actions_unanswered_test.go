package clusters

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/security"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

// endsWith is a source whose write of a topic ends with the error that the test gives.
type endsWith struct {
	source.Source
	err error
}

func (w endsWith) TopicCreate(context.Context, string, int32, int16, map[string]*string) error {
	return w.err
}
func (w endsWith) TopicAlter(context.Context, string, map[string]*string) error { return w.err }
func (w endsWith) TopicPartitions(context.Context, string, int) error           { return w.err }
func (w endsWith) TopicDelete(context.Context, string) error                    { return w.err }
func (w endsWith) RecordsDelete(context.Context, string, map[int32]int64) error { return w.err }

func TestRefusedForGood(t *testing.T) {
	other := errors.New("bare text")
	cases := map[string]struct {
		err  error
		done []*kerr.Error
		want bool
	}{
		"a refusal":                 {fmt.Errorf("x: %w", kerr.PolicyViolation), nil, true},
		"a passing code":            {kerr.RequestTimedOut, nil, false},
		"a passing code, retriable": {kerr.NotController, nil, false},
		"throttled":                 {kerr.ThrottlingQuotaExceeded, nil, true},
		"a code given as done":      {kerr.TopicAlreadyExists, []*kerr.Error{kerr.TopicAlreadyExists}, false},
		"the same code, not done":   {kerr.TopicAlreadyExists, nil, true},
		"denied":                    {security.ErrDenied, nil, true},
		"no authorizer":             {fmt.Errorf("w: %w", security.ErrNoAuthorizer), nil, true},
		"unsupported":               {security.ErrUnsupported, nil, true},
		"a deadline":                {context.DeadlineExceeded, nil, false},
		"a bare text":               {other, nil, false},
		"a join of refusals":        {errors.Join(kerr.PolicyViolation, kerr.InvalidConfig), nil, true},
		"a join with a bare text":   {errors.Join(kerr.PolicyViolation, other), nil, false},
		"an empty join":             {errors.Join(), nil, false},
		"a wrapped join":            {fmt.Errorf("w: %w", errors.Join(kerr.PolicyViolation)), nil, true},
	}
	for name, c := range cases {
		if got := refusedForGood(c.err, c.done); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	if sent(nil) != nil {
		t.Error("sent(nil)")
	}
	if err := sent(other); !writeUnanswered(err) {
		t.Errorf("a bare text is not marked: %v", err)
	}
	if err := sent(kerr.PolicyViolation); writeUnanswered(err) {
		t.Errorf("a refusal is marked: %v", err)
	}
}

// A write that nobody answered says so, whatever the gesture; a refusal of Kafka says that nothing was written.
func TestTopicWritesWithoutAnAnswerAreUnknown(t *testing.T) {
	gestures := map[string]actionBody{
		"create":     {Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 3},
		"config":     {Kind: actTopicConfig, Topic: "orders", Config: map[string]*string{"retention.ms": new("60000")}},
		"partitions": {Kind: actTopicPartitions, Topic: "orders", Partitions: 8},
		"delete":     {Kind: actTopicDelete, Topic: "orders"},
		"purge":      {Kind: actTopicPurge, Topic: "orders", To: "keep:1"},
	}
	for name, body := range gestures {
		confirm := ""
		if body.Kind == actTopicDelete || body.Kind == actTopicPurge {
			confirm = "orders"
		}
		for _, c := range []struct {
			what string
			err  error
			code string
			// state is what the journal says.
			state string
		}{
			{"deadline", context.DeadlineExceeded, "action_result_unknown", `"state":"unknown"`},
			{"refused", fmt.Errorf("refused by the broker: %w", kerr.PolicyViolation), "action_failed", ""},
		} {
			t.Run(name+"/"+c.what, func(t *testing.T) {
				r := rigWith(t, openCluster)
				r.run(2)
				p := r.plan(body)
				r.c.src = endsWith{r.c.src, c.err}
				status, out := r.execute(body, p.Fingerprint, confirm)
				if status != http.StatusBadGateway || !strings.Contains(string(out), `"`+c.code+`"`) {
					t.Fatalf("answer: %d %s", status, out)
				}
				a := r.lastAudit()
				if c.state != "" && !strings.Contains(string(a.Details), c.state) {
					t.Errorf("audit: %s %s", a.Action, a.Details)
				}
				if c.state == "" && strings.Contains(string(a.Details), `"state":"unknown"`) {
					t.Errorf("audit: %s %s", a.Action, a.Details)
				}
			})
		}
	}
}

// Kafka may answer "already there" to a creation that it received twice: the first one did its work.
func TestACreationThatKafkaSaysIsAlreadyThereIsUnknown(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(1)
	body := actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 3}
	p := r.plan(body)
	r.c.src = endsWith{r.c.src, kerr.TopicAlreadyExists}
	status, out := r.execute(body, p.Fingerprint, "")
	if status != http.StatusBadGateway || !strings.Contains(string(out), `"action_result_unknown"`) {
		t.Fatalf("answer: %d %s", status, out)
	}
	// Partitions: the same for INVALID_PARTITIONS.
	r = rigWith(t, openCluster)
	r.run(1)
	body = actionBody{Kind: actTopicPartitions, Topic: "orders", Partitions: 8}
	p = r.plan(body)
	r.c.src = endsWith{r.c.src, kerr.InvalidPartitions}
	status, out = r.execute(body, p.Fingerprint, "")
	if status != http.StatusBadGateway || !strings.Contains(string(out), `"action_result_unknown"`) {
		t.Fatalf("partitions: %d %s", status, out)
	}
}

// A purge that the check of the group refuses keeps its own code: nothing was sent.
func TestAPurgeStoppedBeforeTheWriteKeepsItsCode(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(6)
	pos := r.positionsOf("analytics", "orders")
	body := actionBody{Kind: actTopicPurge, Topic: "orders", To: purgeToPositions, Group: "analytics", Positions: pos}
	p := r.plan(body)
	r.c.src = groupReread{Source: r.c.src, group: "analytics", alter: func(s *source.OffsetsSample) error {
		delete(s.Commits, "analytics")
		return nil
	}}
	status, out := r.execute(body, p.Fingerprint, p.Confirm)
	if status != http.StatusBadGateway || !strings.Contains(string(out), "purge_group_unread") || !strings.Contains(string(out), `"action_failed"`) {
		t.Fatalf("answer: %d %s", status, out)
	}
}

// cutSecurity is a source whose writes of the members, the ACLs, the accounts and the quotas end with err, when it is set.
// A password is in the text of the error of an account, as a broker may write it.
type cutSecurity struct {
	source.Source
	err *error
}

func (c cutSecurity) MemberRemove(context.Context, string, string, string) error { return *c.err }
func (c cutSecurity) ACLsCreate(context.Context, []security.ACL) error           { return *c.err }
func (c cutSecurity) ACLsDelete(context.Context, []security.ACL) (int, error)    { return 0, *c.err }
func (c cutSecurity) SCRAMDelete(context.Context, string, string) error          { return *c.err }
func (c cutSecurity) SCRAMUpsert(_ context.Context, _, _ string, _ int32, password string) error {
	if *c.err == nil {
		return nil
	}
	return fmt.Errorf("%w (password %s)", *c.err, password)
}
func (c cutSecurity) QuotaSet(context.Context, []security.QuotaEntity, map[string]float64) error {
	return *c.err
}
func (c cutSecurity) QuotaRemove(context.Context, []security.QuotaEntity, []string) error {
	return *c.err
}

// A cut, for each of the seven gestures of the members, the ACLs, the accounts and the quotas, is an unknown result; the
// refusal of Kafka is a failure.
func TestSecurityWritesWithoutAnAnswerAreUnknown(t *testing.T) {
	user := []security.QuotaEntity{{Type: "user", Name: "p"}}
	acl := actionBody{Kind: actACLCreate, ACLs: []security.ACL{aclOf(security.Topic, security.Literal, "t", "User:p", security.Read, security.Allow)}}
	gestures := map[string]actionBody{
		"acl.create":   acl,
		"scram.upsert": {Kind: actSCRAMUpsert, User: "p", Mechanism: "SCRAM-SHA-256", Iterations: 4096},
		"quota.set":    {Kind: actQuotaSet, Entity: user, Limits: map[string]float64{"producer_byte_rate": 1048576}},
		"acl.delete":   {Kind: actACLDelete, ACLs: acl.ACLs},
		"scram.delete": {Kind: actSCRAMDelete, User: "p", Mechanism: "SCRAM-SHA-256"},
		"quota.delete": {Kind: actQuotaDelete, Entity: user},
	}
	// What the deletions delete is made first, with the real source.
	setup := map[string][]actionBody{
		"acl.delete":   {acl},
		"scram.delete": {{Kind: actSCRAMUpsert, User: "p", Mechanism: "SCRAM-SHA-256", Iterations: 4096}},
		"quota.delete": {gestures["quota.set"]},
	}
	for name, body := range gestures {
		for _, c := range []struct {
			what string
			err  error
			code string
		}{
			{"cut", context.DeadlineExceeded, "action_result_unknown"},
			{"refused", fmt.Errorf("refused: %w", kerr.PolicyViolation), "action_failed"},
		} {
			t.Run(name+"/"+c.what, func(t *testing.T) {
				r, _ := secureRig(t, "root")
				for _, b := range setup[name] {
					r.apply(b)
				}
				p := r.plan(body)
				cut := c.err
				r.c.src = cutSecurity{r.c.src, &cut}
				status, out := r.execute(body, p.Fingerprint, p.Confirm)
				if status != http.StatusBadGateway || !strings.Contains(string(out), `"`+c.code+`"`) {
					t.Fatalf("answer: %d %s", status, out)
				}
				unknown := strings.Contains(string(r.lastAudit().Details), `"state":"unknown"`)
				if unknown != (c.code == "action_result_unknown") {
					t.Errorf("audit: %s", r.lastAudit().Details)
				}
			})
		}
	}
}

// The removal of a static member: a cut is unknown, UNKNOWN_MEMBER_ID too (a first request may have done it), and
// FENCED_INSTANCE_ID is a refusal.
func TestAMemberRemovalWithoutAnAnswerIsUnknown(t *testing.T) {
	for _, c := range []struct {
		what string
		err  error
		code string
	}{
		{"cut", context.DeadlineExceeded, "action_result_unknown"},
		{"unknown member", kerr.UnknownMemberID, "action_result_unknown"},
		{"fenced", kerr.FencedInstanceID, "action_failed"},
	} {
		t.Run(c.what, func(t *testing.T) {
			r := rigWith(t, gestesCluster)
			r.run(6)
			m := r.staticOf("invoices-static")
			body := actionBody{Kind: actGroupRemoveMember, Group: "invoices-static", Member: m.ID, Instance: m.InstanceID}
			p := r.plan(body)
			cut := c.err
			r.c.src = cutSecurity{r.c.src, &cut}
			status, out := r.execute(body, p.Fingerprint, p.Confirm)
			if status != http.StatusBadGateway || !strings.Contains(string(out), `"`+c.code+`"`) {
				t.Fatalf("answer: %d %s", status, out)
			}
		})
	}
}

// An ACL that Kafka took in part is not a refusal: something was written. The same for a purge, and the text keeps
// what Kafka said.
func TestARequestTakenInPartIsUnknown(t *testing.T) {
	part := &kafkaclient.PartlyDone{Done: 1, Total: 2, Err: kerr.PolicyViolation}
	if refusedForGood(part, nil) || refusedForGood(fmt.Errorf("x: %w", part), nil) {
		t.Error("a request taken in part is a refusal")
	}
	if got := part.Error(); !strings.HasPrefix(got, "1 of 2 done: ") {
		t.Errorf("text: %s", got)
	}
}

// The password that Koncierge made comes back with an answer that says the account may have changed; a typed one, or one
// that Kafka refused, does not. It is in neither the journal, nor the text of the error, nor the log of the server.
func TestAGeneratedPasswordIsGivenWithAnUnknownResult(t *testing.T) {
	typed := "a typed secret"
	for _, c := range []struct {
		what     string
		err      error
		password string
		given    bool
	}{
		{"generated, cut", context.DeadlineExceeded, "", true},
		{"typed, cut", context.DeadlineExceeded, typed, false},
		{"generated, refused", fmt.Errorf("refused: %w", kerr.PolicyViolation), "", false},
	} {
		t.Run(c.what, func(t *testing.T) {
			var logged bytes.Buffer
			rigLog = &logged
			t.Cleanup(func() { rigLog = io.Discard })
			r, _ := secureRig(t, "root")
			body := actionBody{Kind: actSCRAMUpsert, User: "p", Mechanism: "SCRAM-SHA-256", Iterations: 4096, Password: c.password}
			p := r.plan(actionBody{Kind: actSCRAMUpsert, User: "p", Mechanism: "SCRAM-SHA-256", Iterations: 4096})
			cut := c.err
			r.c.src = cutSecurity{r.c.src, &cut}
			status, out := r.execute(body, p.Fingerprint, "")
			var got struct {
				Error, Code string
				Password    string `json:"generated_password"`
			}
			if status != http.StatusBadGateway || json.Unmarshal(out, &got) != nil {
				t.Fatalf("answer: %d %s", status, out)
			}
			if c.given != (got.Password != "") {
				t.Fatalf("generated_password: %q (%s)", got.Password, out)
			}
			for _, secret := range []string{got.Password, typed} {
				if secret == "" {
					continue
				}
				if strings.Contains(got.Error, secret) {
					t.Errorf("the error carries it: %s", got.Error)
				}
				if strings.Contains(logged.String(), secret) {
					t.Errorf("the log of the server carries it: %s", logged.String())
				}
				for _, e := range r.audits() {
					if strings.Contains(string(e.Details), secret) || strings.Contains(e.Target, secret) {
						t.Errorf("the journal carries it: %s %s", e.Action, e.Details)
					}
				}
			}
			if typed != "" && strings.Contains(string(out), typed) {
				t.Errorf("the answer repeats the typed password: %s", out)
			}
		})
	}
}

// note sorts a failed write of a group: a refusal of Kafka is a refusal, an answer that proves nothing leaves the group unknown.
func TestNoteSortsTheWritesWithoutProof(t *testing.T) {
	cut := errors.New("connection cut")
	cases := map[string]struct {
		err   error
		maybe []*kerr.Error
		want  bool
	}{
		"a cut":                     {cut, nil, true},
		"a timeout of the log":      {fmt.Errorf("w: %w", kerr.RequestTimedOut), nil, true},
		"group not found, deleted":  {kerr.GroupIDNotFound, []*kerr.Error{kerr.GroupIDNotFound}, true},
		"group not found, written":  {kerr.GroupIDNotFound, nil, false},
		"a group that is not empty": {kerr.NonEmptyGroup, []*kerr.Error{kerr.GroupIDNotFound}, false},
		"coordinator unavailable":   {kerr.CoordinatorNotAvailable, []*kerr.Error{kerr.GroupIDNotFound}, false},
	}
	for name, c := range cases {
		w := &writeRecorder{}
		if got := w.note("g", c.err, c.maybe...); got != c.err {
			t.Errorf("%s: the error is changed: %v", name, got)
		}
		if unknown := slices.Contains(w.unknown, "g"); unknown != c.want {
			t.Errorf("%s: unknown %v, want %v", name, unknown, c.want)
		}
		if !slices.Contains(w.failed, "g") {
			t.Errorf("%s: not failed", name)
		}
	}
}

// A deletion of a group that holds no position, ended by a timeout, has no answer: the code and the entry say so.
func TestAGroupDeletionWithoutPositionsAndWithoutAnAnswerIsUnknown(t *testing.T) {
	r := rigWith(t, gestesCluster)
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "bare", Topics: []string{"orders.retry"}, Behaviour: sim.NoPosition, Manual: true}); err != nil {
		t.Fatal(err)
	}
	r.run(3)
	body := actionBody{Kind: actGroupDelete, Group: "bare"}
	p := r.plan(body)
	if len(p.Changes) != 0 {
		t.Skipf("the group holds positions: %+v", p.Changes)
	}
	r.c.src = refusingDeleteWith{r.c.src, kerr.RequestTimedOut}
	status, out := r.execute(body, p.Fingerprint, p.Confirm)
	if status != http.StatusBadGateway || !strings.Contains(string(out), `"action_result_unknown"`) {
		t.Fatalf("answer: %d %s", status, out)
	}
	failed := r.entriesNamed("action.failed.group.delete")
	if len(failed) != 1 || !strings.Contains(string(failed[0].Details), `"state":"unknown"`) {
		t.Fatalf("the entry: %+v", failed)
	}
}

type refusingDeleteWith struct {
	source.Source
	err error
}

func (s refusingDeleteWith) GroupDelete(context.Context, string) error { return s.err }
