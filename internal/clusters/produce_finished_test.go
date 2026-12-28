package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"

	"koncierge/internal/source"
)

// Once the token of a gesture is consumed, every answer says that the plan is finished (plan_finished) and whether it is the
// result of the first call read again (replayed): the screen takes "Confirm" away, since confirming again can only give the same
// answer, and says which of the two it reads.

// refusingKafka refuses every message one by one while closed (the ACL of the producer is missing), and writes when it is not.
type refusingKafka struct {
	source.Source
	closed *atomic.Bool
	calls  *atomic.Int32
}

func (s refusingKafka) ProduceRecords(ctx context.Context, topic string, recs []source.Record) ([]source.Written, error) {
	s.calls.Add(1)
	if !s.closed.Load() {
		return s.Source.ProduceRecords(ctx, topic, recs)
	}
	out := make([]source.Written, len(recs))
	for i := range out {
		out[i] = source.Written{Err: errors.New("TOPIC_AUTHORIZATION_FAILED: Not authorized to access topics: [orders]")}
	}
	return out, nil
}

func answerOf(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return m
}

// The scenario: Kafka refuses all the messages one by one (the Write ACL is missing), the token is consumed. The operator
// corrects the ACL and presses "Confirm" again: the screen got the recorded refusal back, and could believe that Kafka still
// refuses. The answers say that the plan is finished, and that the second is the first one read again; a new preview writes.
func TestAGestureThatKafkaRefusedMessageByMessageSaysItsPlanIsFinished(t *testing.T) {
	r := produceRig(t)
	var closed atomic.Bool
	var calls atomic.Int32
	closed.Store(true)
	r.c.src = refusingKafka{r.c.src, &closed, &calls}
	body := batchOf(3)
	p := r.planMap(body)
	status1, first := r.executeWith(body, p)
	a1 := answerOf(t, first)
	if status1 != 502 || a1["code"] != "action_failed" || a1["plan_finished"] != true || a1["replayed"] != false || a1["audit_id"] == nil {
		t.Fatalf("first call: %d %s", status1, first)
	}
	// The ACL is corrected; the same preview is confirmed again.
	closed.Store(false)
	status2, second := r.executeWith(body, p)
	a2 := answerOf(t, second)
	if calls.Load() != 1 {
		t.Fatalf("the token was used again: %d writes", calls.Load())
	}
	if status2 != 502 || a2["code"] != "action_failed" || a2["error"] != a1["error"] || a2["plan_finished"] != true || a2["replayed"] != true || a2["audit_id"] != a1["audit_id"] {
		t.Errorf("second call: %d %s", status2, second)
	}
	// A new preview is a new decision, and writes.
	status3, third := r.executeWith(body, r.planMap(body))
	a3 := answerOf(t, third)
	if status3 != 200 || calls.Load() != 2 || a3["plan_finished"] != true || a3["replayed"] != false {
		t.Errorf("after a new preview: %d %s (%d writes)", status3, third, calls.Load())
	}
}

// A gesture taken in part, and one whose result is unknown, finish their plan too, and the calls after them say they read the first.
func TestAGestureTakenInPartOrUnknownSaysItsPlanIsFinished(t *testing.T) {
	t.Run("partial", func(t *testing.T) {
		r := produceRig(t)
		var records, calls atomic.Int32
		r.c.src = cutAfter{r.c.src, 1, &records, &calls}
		body := batchOf(3)
		p := r.planMap(body)
		status1, first := r.executeWith(body, p)
		status2, second := r.executeWith(body, p)
		a1, a2 := answerOf(t, first), answerOf(t, second)
		if status1 != 200 || status2 != 200 || a1["plan_finished"] != true || a1["replayed"] != false || a2["plan_finished"] != true || a2["replayed"] != true || a1["warning"] == nil || a2["warning"] == nil ||
			a1["audit_id"] == nil || a2["audit_id"] != a1["audit_id"] {
			t.Errorf("%d %s then %d %s", status1, first, status2, second)
		}
		delete(a1, "replayed")
		delete(a2, "replayed")
		if x, y := mustJSON(t, a1), mustJSON(t, a2); x != y {
			t.Errorf("the second does not give the result of the first: %s / %s", x, y)
		}
	})
	t.Run("unknown", func(t *testing.T) {
		r := produceRig(t)
		var writes atomic.Int32
		r.c.src = spyAfter{r.c.src, errors.New("no answer from the broker in time, the record may be written all the same: context deadline exceeded"), &writes}
		body := actionBody{Kind: actProduce, Topic: "orders", Key: "k", Value: "v"}
		p := r.planMap(body)
		status1, first := r.executeWith(body, p)
		status2, second := r.executeWith(body, p)
		a1, a2 := answerOf(t, first), answerOf(t, second)
		if status1 != 502 || status2 != 409 || a1["code"] != "produce_result_unknown" || a2["code"] != "produce_result_unknown" ||
			a1["plan_finished"] != true || a1["replayed"] != false || a2["plan_finished"] != true || a2["replayed"] != true {
			t.Errorf("%d %s then %d %s", status1, first, status2, second)
		}
	})
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// sameAnswer says that two answers are the same but for replayed, which tells the first call from the ones that read it again.
func sameAnswer(t *testing.T, a, b []byte) bool {
	t.Helper()
	x, y := answerOf(t, a), answerOf(t, b)
	delete(x, "replayed")
	delete(y, "replayed")
	return mustJSON(t, x) == mustJSON(t, y)
}
