package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/source"
)

// A gesture of message.produce runs once: the preview gives a token, the execution consumes it before it
// writes, and a second call with the same token never writes, whatever became of the first.

// executeWith sends the execution of a body the way a client does, with the fingerprint and the token that the preview gave (as a map: no token if it gave none).
func (r *rig) executeWith(body actionBody, p map[string]any) (int, []byte) {
	r.t.Helper()
	raw, _ := json.Marshal(executeBody{actionBody: body, Fingerprint: p["fingerprint"].(string)})
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	if tok, ok := p["execution_token"].(string); ok {
		m["execution_token"] = tok
	}
	return r.post("/api/v1/clusters/demo/actions/execute", m)
}

func (r *rig) planMap(body actionBody) map[string]any {
	r.t.Helper()
	status, out := r.post("/api/v1/clusters/demo/actions/plan", body)
	if status != 200 {
		r.t.Fatalf("plan: %d %s", status, out)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		r.t.Fatal(err)
	}
	return m
}

// cutAfter writes the first n records of a gesture and loses the connection: the others have no answer.
type cutAfter struct {
	source.Source
	n       int
	records *atomic.Int32
	calls   *atomic.Int32
}

func (s cutAfter) ProduceRecords(ctx context.Context, topic string, recs []source.Record) ([]source.Written, error) {
	s.calls.Add(1)
	out := make([]source.Written, len(recs))
	for i, rec := range recs {
		if i >= s.n {
			out[i] = source.Written{Err: errors.New("read tcp: connection reset by peer"), Unsure: true}
			continue
		}
		part, offset, err := s.Source.Produce(ctx, topic, rec)
		s.records.Add(1)
		out[i] = source.Written{Partition: part, Offset: offset, Err: err}
	}
	return out, nil
}

// Kafka acknowledged 60 messages of 100 and the connection went: the screen said "error", the person
// confirms again with the same fingerprint. The 100 messages must not leave a second time: the second
// call gives back what the first recorded.
func TestProduceOfAGestureRunsOnlyOnceAfterACutConnection(t *testing.T) {
	r := produceRig(t)
	var records, calls atomic.Int32
	r.c.src = cutAfter{r.c.src, 60, &records, &calls}
	body := batchOf(100)
	p := r.planMap(body)
	status1, first := r.executeWith(body, p)
	if status1 != 200 {
		t.Fatalf("first execution: %d %s", status1, first)
	}
	status2, second := r.executeWith(body, p)
	if records.Load() != 60 || calls.Load() != 1 {
		t.Fatalf("Kafka was written again: %d records in %d calls (60 in 1 were the first)", records.Load(), calls.Load())
	}
	// The same answer, but for replayed: it says that this one is the first call read again.
	if status2 != 200 || !sameAnswer(t, first, second) || answerOf(t, first)["replayed"] != false || answerOf(t, second)["replayed"] != true {
		t.Errorf("the second call gives %d %.300s, want the result of the first: %.300s", status2, second, first)
	}
	if got := len(r.produceEntries()); got != 1 {
		t.Errorf("%d entries of the journal for one gesture", got)
	}
}

// The same for the one message whose 502 says that it may have been written: a second call writes nothing and
// answers 409 produce_result_unknown with the entry of the journal to read.
func TestProduceOfOneMessageRunsOnlyOnceAfterAnUnknownResult(t *testing.T) {
	r := produceRig(t)
	var writes atomic.Int32
	r.c.src = spyAfter{r.c.src, errors.New("no answer from the broker in time, the record may be written all the same: context deadline exceeded"), &writes}
	body := actionBody{Kind: actProduce, Topic: "orders", Key: "k", Value: "v"}
	p := r.planMap(body)
	status, out := r.executeWith(body, p)
	var e1 struct {
		Code    string `json:"code"`
		AuditID int64  `json:"audit_id"`
	}
	_ = json.Unmarshal(out, &e1)
	if status != 502 || e1.Code != "produce_result_unknown" || e1.AuditID == 0 {
		t.Fatalf("first: %d %s", status, out)
	}
	status, out = r.executeWith(body, p)
	var e2 struct {
		Code    string `json:"code"`
		AuditID int64  `json:"audit_id"`
	}
	_ = json.Unmarshal(out, &e2)
	if writes.Load() != 1 {
		t.Fatalf("Kafka was written %d times", writes.Load())
	}
	if status != 409 || e2.Code != "produce_result_unknown" || e2.AuditID != e1.AuditID {
		t.Errorf("second: %d %s, want 409 with entry %d", status, out, e1.AuditID)
	}
}

// spyAfter writes the record, then answers with an error: the answer was lost.
type spyAfter struct {
	source.Source
	err    error
	writes *atomic.Int32
}

func (s spyAfter) Produce(ctx context.Context, topic string, rec source.Record) (int32, int64, error) {
	s.writes.Add(1)
	if _, _, err := s.Source.Produce(ctx, topic, rec); err != nil {
		return 0, 0, err
	}
	return 0, 0, s.err
}

// A first call that did not finish (Koncierge stopped in the middle): the token is consumed, the result is not
// known, the second call is 409 with the entry, and writes nothing.
func TestProduceOfAnUnfinishedFirstCallIsNotRunAgain(t *testing.T) {
	r := produceRig(t)
	var writes atomic.Int32
	r.c.src = spyAfter{r.c.src, nil, &writes}
	body := actionBody{Kind: actProduce, Topic: "orders", Value: "v"}
	p := r.planMap(body)
	tok, _ := p["execution_token"].(string)
	if tok == "" {
		t.Fatal("the preview gives no execution_token")
	}
	// The token is consumed with the entry of intent, and nothing completes it.
	id, err := r.server.Store().AuditBeginOnce(r.ctx, "anonymous", "action.started.message.produce", "demo/orders", map[string]any{"state": "started"}, tokenID(tok), "demo")
	if err != nil {
		t.Fatal(err)
	}
	status, out := r.executeWith(body, p)
	if writes.Load() != 0 || status != 409 || !strings.Contains(string(out), "produce_result_unknown") || !strings.Contains(string(out), fmt.Sprintf(`"audit_id":%d`, id)) {
		t.Errorf("%d %s (writes %d)", status, out, writes.Load())
	}
}

// A refusal that Kafka certainly made leaves nothing written: the second call gives the same refusal, and writes nothing.
func TestProduceOfARefusedGestureAnswersTheSameRefusalAgain(t *testing.T) {
	r := produceRig(t)
	var writes atomic.Int32
	r.c.src = spyWrites{r.c.src, func() error { return errors.New("broker refused") }, &writes}
	body := batchOf(2)
	p := r.planMap(body)
	status1, first := r.executeWith(body, p)
	status2, second := r.executeWith(body, p)
	if writes.Load() != 1 || status1 != 502 || status2 != 502 || !sameAnswer(t, first, second) {
		t.Errorf("%d %s then %d %s (calls %d)", status1, first, status2, second, writes.Load())
	}
}

// The token is bound to the fingerprint, the person and the cluster, is needed to run, and has a life.
func TestProduceTokenIsBoundNeededAndMortal(t *testing.T) {
	r := produceRig(t)
	body := actionBody{Kind: actProduce, Topic: "orders", Value: "v"}
	p := r.planMap(body)
	other := r.planMap(actionBody{Kind: actProduce, Topic: "orders", Value: "w"})
	code := func(status int, out []byte) string {
		var e struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(out, &e)
		return fmt.Sprint(status, " ", e.Code)
	}
	// Another gesture's fingerprint with this token, a token of nothing, no token.
	mixed := map[string]any{"fingerprint": other["fingerprint"], "execution_token": p["execution_token"]}
	if got := code(r.executeWith(body, mixed)); got != "400 execution_token_invalid" {
		t.Errorf("token of another preview: %s", got)
	}
	if got := code(r.executeWith(body, map[string]any{"fingerprint": p["fingerprint"], "execution_token": "a.1.b"})); got != "400 execution_token_invalid" {
		t.Errorf("token made up: %s", got)
	}
	if got := code(r.executeWith(body, map[string]any{"fingerprint": p["fingerprint"]})); got != "400 execution_token_required" {
		t.Errorf("no token: %s", got)
	}
	if got := r.lastAuditOrNone(); got != "" {
		t.Errorf("the refusals wrote an entry: %s", got)
	}
	// It expires, when it has not been used.
	r.clk.Advance(execTokenLife + time.Minute)
	if got := code(r.executeWith(body, p)); got != "409 execution_token_expired" {
		t.Errorf("expired: %s", got)
	}
	// A new preview gives a new one, which runs.
	fresh := r.planMap(body)
	if status, out := r.executeWith(body, fresh); status != 200 {
		t.Errorf("fresh: %d %s", status, out)
	}
	if fresh["execution_token"] == p["execution_token"] {
		t.Error("two previews gave the same token")
	}
}

// The token of a person is of no use to another person.
func TestProduceTokenIsOfThePersonWhoPreviewed(t *testing.T) {
	r := newApprovalRig(t)
	body := actionBody{Kind: actProduce, Topic: "orders", Value: "v"}
	status, out := r.alice.do("POST", "/api/v1/clusters/b/actions/plan", body)
	if status != 200 {
		t.Fatalf("plan: %d %s", status, out)
	}
	var p planIn
	_ = json.Unmarshal([]byte(out), &p)
	send := func(who *person) (int, string) {
		return who.do("POST", "/api/v1/clusters/b/actions/execute", executeBody{actionBody: body, Fingerprint: p.Fingerprint, ExecutionToken: p.ExecutionToken})
	}
	// On a cluster that submits the gesture, the execution becomes a request for whoever asks: the token is for the writing.
	// Here it is the signature that is looked at first.
	if status, out := send(r.carol); status != 400 || !strings.Contains(out, "execution_token_invalid") {
		t.Errorf("carol with the token of alice: %d %s", status, out)
	}
}

// Two calls at once with the same token write once: the second waits for the lock and gets the result of the first.
func TestProduceTwoCallsAtOnceWriteOnce(t *testing.T) {
	r := produceRig(t)
	var records, calls atomic.Int32
	r.c.src = cutAfter{r.c.src, 5, &records, &calls}
	body := batchOf(8)
	p := r.planMap(body)
	type answer struct {
		status int
		out    string
	}
	got := make(chan answer, 2)
	for range 2 {
		go func() {
			s, o := r.executeWith(body, p)
			got <- answer{s, string(o)}
		}()
	}
	a, b := <-got, <-got
	if records.Load() != 5 || calls.Load() != 1 || a.status != 200 || b.status != 200 || !sameAnswer(t, []byte(a.out), []byte(b.out)) {
		t.Errorf("%d records in %d calls: %d %s / %d %s", records.Load(), calls.Load(), a.status, a.out, b.status, b.out)
	}
}

// What the approval of a request does: a request that was approved runs once. The approval that wrote 60 of
// 100 messages and lost the connection leaves the request failed, and approving it again writes nothing.
func TestApprovedGestureRunsOnlyOnce(t *testing.T) {
	r := newApprovalRig(t)
	var records, calls atomic.Int32
	b := r.mustCluster("b")
	b.src = cutAfter{b.src, 60, &records, &calls}
	req := r.accepted(r.alice, "b", batchOf(100), "")
	d := r.detail(r.carol, "b", req.ID)
	status, out := r.approveWith(r.carol, "b", req.ID, d.PreviewNow.Fingerprint, "")
	if status != 200 || records.Load() != 60 {
		t.Fatalf("first approval: %d %s (%d records)", status, out, records.Load())
	}
	for _, who := range []*person{r.carol, r.carol} {
		if status, out := r.approveWith(who, "b", req.ID, d.PreviewNow.Fingerprint, ""); status != 409 || !strings.Contains(out, "approval_decided") {
			t.Errorf("approving again: %d %s", status, out)
		}
	}
	if records.Load() != 60 || calls.Load() != 1 {
		t.Errorf("Kafka was written again: %d records in %d calls", records.Load(), calls.Load())
	}
	// Two approvals at once: the reservation is one atomic write, one of them wins.
	req2 := r.accepted(r.alice, "b", batchOf(3), "")
	d2 := r.detail(r.carol, "b", req2.ID)
	records.Store(0)
	calls.Store(0)
	codes := make(chan int, 2)
	for range 2 {
		go func() {
			s, _ := r.approveWith(r.carol, "b", req2.ID, d2.PreviewNow.Fingerprint, "")
			codes <- s
		}()
	}
	c1, c2 := <-codes, <-codes
	if calls.Load() != 1 || (c1 != 200) == (c2 != 200) {
		t.Errorf("two approvals at once: %d and %d, %d calls", c1, c2, calls.Load())
	}
}

// A plan that went stale consumes nothing: the refusal is before the token is used, and a new preview runs.
func TestProduceStalePlanKeepsItsTokenUnused(t *testing.T) {
	r := produceRig(t)
	body := actionBody{Kind: actProduce, Topic: "orders", Value: "v"}
	p := r.planMap(body)
	r.apply(actionBody{Kind: actTopicPartitions, Topic: "orders", Partitions: 13})
	before := len(r.produceEntries())
	status, out := r.executeWith(body, p)
	if status != 409 || !strings.Contains(string(out), "plan_stale") || len(r.produceEntries()) != before {
		t.Fatalf("stale: %d %s", status, out)
	}
	if status, out := r.executeWith(body, r.planMap(body)); status != 200 {
		t.Errorf("after a new preview: %d %s", status, out)
	}
}
