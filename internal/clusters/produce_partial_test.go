package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// partialSource writes only the records of a gesture that it is not told to fail, and says the others
// were refused by Kafka (fail) or got no answer (silent): a Kafka that takes a gesture in part.
type partialSource struct {
	source.Source
	fail, silent map[int]bool
}

func (s partialSource) ProduceRecords(ctx context.Context, topic string, recs []source.Record) ([]source.Written, error) {
	out := make([]source.Written, len(recs))
	for i, rec := range recs {
		switch {
		case s.fail[i]:
			out[i] = source.Written{Err: errors.New("MESSAGE_TOO_LARGE: the message is larger than the maximum")}
		case s.silent[i]:
			out[i] = source.Written{Err: errors.New("no answer from the broker in time"), Unsure: true}
		default:
			part, offset, err := s.Source.Produce(ctx, topic, rec)
			out[i] = source.Written{Partition: part, Offset: offset, Err: err}
		}
	}
	return out, nil
}

type executed struct {
	Result  producedOutcome `json:"result"`
	Warning *note           `json:"warning"`
}

// readAt reads back the message that Kafka said it wrote at a place.
func (r *rig) readAt(partition int32, offset int64) []messageOut {
	r.t.Helper()
	var page pageOut
	r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/orders/messages?partition=%d&offset=%d&limit=1", partition, offset), &page)
	return page.Items
}

// A gesture written whole answers, for each message, the partition and the offset Kafka gave, which are
// where it can be read; no warning.
func TestProduceBatchAnswersThePartitionAndOffsetOfEachMessage(t *testing.T) {
	r := produceRig(t)
	body := batchOf(5)
	p := r.plan(body)
	a := r.afterOf(p)
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	var done executed
	if err := json.Unmarshal(out, &done); err != nil {
		t.Fatal(err)
	}
	if done.Warning != nil || done.Result.Status != "written" || done.Result.Total != 5 || done.Result.Written != 5 || len(done.Result.Messages) != 5 {
		t.Fatalf("result: %s", out)
	}
	for i, m := range done.Result.Messages {
		if m.Index != i || m.State != "written" || m.Partition == nil || m.Offset == nil || int(*m.Partition) != a.Messages[i].Partition {
			t.Fatalf("message %d: %+v, the preview said partition %d", i, m, a.Messages[i].Partition)
		}
		read := r.readAt(*m.Partition, *m.Offset)
		if len(read) != 1 || read[0].Key.Text != body.Messages[i].Key || !strings.Contains(read[0].Value.Text, fmt.Sprintf(`"n": %d`, i)) {
			t.Errorf("message %d at %d/%d: %+v", i, *m.Partition, *m.Offset, read)
		}
	}
}

// A gesture that Kafka takes in part answers a warning, with the offsets of the ones written and what
// became of the others, 200 as the ones written are written; the journal entry says the same, and it is
// still one entry.
func TestPartialWriteIsAWarningWithTheOffsetsWrittenAndTheRest(t *testing.T) {
	r := produceRig(t)
	r.c.src = partialSource{Source: r.c.src, fail: map[int]bool{1: true}, silent: map[int]bool{3: true}}
	body := batchOf(5)
	p := r.plan(body)
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	var done executed
	if err := json.Unmarshal(out, &done); err != nil {
		t.Fatal(err)
	}
	if done.Warning == nil || done.Warning.Code != "partial_write" || !strings.Contains(done.Warning.Detail, "3 of 5 messages written; 1 refused, 1 with no answer") {
		t.Fatalf("warning: %s", out)
	}
	res := done.Result
	if res.Status != "partial" || res.Written != 3 || res.Refused != 1 || res.Unknown != 1 {
		t.Fatalf("result: %s", out)
	}
	for i, want := range []string{"written", "refused", "written", "unknown", "written"} {
		m := res.Messages[i]
		if m.State != want || (want == "written") != (m.Offset != nil) || (want != "written") != (m.Error != "") {
			t.Errorf("message %d: %+v, want %s", i, m, want)
		}
		if want == "written" {
			if read := r.readAt(*m.Partition, *m.Offset); len(read) != 1 || !strings.Contains(read[0].Value.Text, fmt.Sprintf(`"n": %d`, i)) {
				t.Errorf("message %d is not where it was said: %+v", i, read)
			}
		}
	}
	// The one entry of the journal says it was partial, with the offsets and the errors.
	entries := r.produceEntries()
	if len(entries) != 1 || entries[0].Action != "action.partial.message.produce" {
		t.Fatalf("entries: %+v", entries)
	}
	for _, want := range []string{`"state":"partial"`, `"partial_write"`, `"offset"`, "MESSAGE_TOO_LARGE", "no answer from the broker", `"refused":1`, `"unknown":1`} {
		if !strings.Contains(string(entries[0].Details), want) {
			t.Errorf("the entry lacks %s: %s", want, entries[0].Details)
		}
	}
}

// When Kafka refuses every message, nothing was written: that is an error, and the entry is failed
// with the reason of each.
func TestProduceRefusedWholeIsAnErrorWithTheReasonOfEach(t *testing.T) {
	r := produceRig(t)
	r.c.src = partialSource{Source: r.c.src, fail: map[int]bool{0: true, 1: true}}
	body := batchOf(2)
	p := r.plan(body)
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 502 || !strings.Contains(string(out), "no message was written") {
		t.Fatalf("execute: %d %s", status, out)
	}
	entries := r.produceEntries()
	if len(entries) != 1 || entries[0].Action != "action.failed.message.produce" || strings.Count(string(entries[0].Details), `"state":"refused"`) != 2 {
		t.Errorf("entries: %+v", entries)
	}
}

// Every message left with no answer and none written is not an error: nothing says it was not written.
func TestProduceWithNoAnswerAtAllIsAWarningNotAnError(t *testing.T) {
	r := produceRig(t)
	r.c.src = partialSource{Source: r.c.src, silent: map[int]bool{0: true, 1: true}}
	body := batchOf(2)
	p := r.plan(body)
	status, out := r.execute(body, p.Fingerprint, "")
	var done executed
	if err := json.Unmarshal(out, &done); status != 200 || err != nil || done.Warning == nil || done.Result.Unknown != 2 || done.Result.Written != 0 {
		t.Fatalf("execute: %d %s", status, out)
	}
}

// What an approver gets when the gesture is taken in part: the warning, and a request that reads
// failed, with the numbers and no content.
func TestApprovedBatchTakenInPartIsAWarningAndTheRequestIsFailed(t *testing.T) {
	r := newApprovalRig(t)
	r.mustCluster("b").src = partialSource{Source: r.mustCluster("b").src, fail: map[int]bool{2: true}}
	body := batchOf(3)
	body.Messages[0].Value = `{"secret":"s3cr3t-value"}`
	req := r.accepted(r.alice, "b", body, "")
	status, out := r.approve(r.carol, "b", req.ID, "")
	var done struct {
		Result  producedOutcome `json:"result"`
		Warning *note           `json:"warning"`
	}
	if err := json.Unmarshal([]byte(out), &done); status != 200 || err != nil || done.Warning == nil || done.Result.Written != 2 {
		t.Fatalf("approve: %d %s", status, out)
	}
	row := r.state("b", req.ID)
	if row.State != store.ApprovalFailed || !strings.Contains(row.Result, "2 of 3 messages written") || string(row.Request) != "{}" {
		t.Errorf("stored: %+v", row)
	}
	if got := r.auditsOf("action.partial.message.produce"); len(got) != 1 {
		t.Errorf("audit: %+v", r.audits())
	}
	for _, e := range r.audits() {
		if strings.Contains(string(e.Details), "s3cr3t-value") {
			t.Errorf("the content is in the journal: %s", e.Details)
		}
	}
}
