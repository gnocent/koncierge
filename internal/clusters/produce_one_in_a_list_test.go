package clusters

import (
	"encoding/json"
	"testing"
)

// A gesture of ONE message sent as a list (what the batch form always sends) is answered with the outcome of a
// gesture, never with the partition and the offset of the single form: the screen of the batch has no other
// answer to read, and the interception of such an answer that a spec once made built a state that cannot come.
func TestAGestureOfOneMessageInAListAnswersAnOutcome(t *testing.T) {
	r := produceRig(t)
	body := batchOf(1)
	p := r.plan(body)
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	var raw struct {
		Result map[string]json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"status", "total", "written", "messages"} {
		if _, ok := raw.Result[k]; !ok {
			t.Errorf("no %q in the result: %s", k, out)
		}
	}
	for _, k := range []string{"partition", "offset"} {
		if _, ok := raw.Result[k]; ok {
			t.Errorf("the result of a list has the %q of a single message: %s", k, out)
		}
	}
	var done executed
	if err := json.Unmarshal(out, &done); err != nil || done.Result.Status != "written" || done.Result.Total != 1 || len(done.Result.Messages) != 1 || done.Result.Messages[0].Offset == nil {
		t.Errorf("result: %v %s", err, out)
	}
}
