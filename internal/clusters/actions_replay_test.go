package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/auth"
	"koncierge/internal/replay"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// replayRig is a cluster on a fake broker, open to actions, with the topic t of
// three partitions.
func replayRig(t *testing.T, extra string, opts ...kfake.Opt) (*rig, *kfake.Cluster) {
	t.Helper()
	fc, err := kfake.NewCluster(append([]kfake.Opt{kfake.NumBrokers(1), kfake.SeedTopics(3, "t")}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    name: Demo\n    bootstrap: [%s]\n    actions: {enabled: true%s}\n", fc.ListenAddrs()[0], extra))
	return r, fc
}

// fill writes messages to the partitions of a topic of a fake broker: n on each,
// the key and the value telling where they are, two headers on each, and the one
// that tells the replay apart in none.
func fill(t *testing.T, fc *kfake.Cluster, topic string, partitions, n int) {
	t.Helper()
	prod, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Close()
	for p := range partitions {
		var recs []*kgo.Record
		for i := range n {
			recs = append(recs, &kgo.Record{
				Topic: topic, Partition: int32(p), Key: fmt.Appendf(nil, "k%d-%d", p, i%5), Value: fmt.Appendf(nil, `{"p":%d,"i":%d,"kind":"%s"}`, p, i, []string{"keep", "drop"}[i%2]),
				Headers: []kgo.RecordHeader{{Key: "trace", Value: fmt.Appendf(nil, "t-%d-%d", p, i)}, {Key: "raw", Value: []byte{0xff, 0x00, byte(i)}}},
			})
		}
		if err := prod.ProduceSync(context.Background(), recs...).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
}

// log reads every message of a partition, with its offset.
func (r *rig) log(topic string, partition int32) []source.Record {
	r.t.Helper()
	var out []source.Record
	if err := r.c.src.Scan(r.ctx, topic, partition, 0, func(rec source.Record) bool { out = append(out, rec); return true }); err != nil {
		r.t.Fatal(err)
	}
	return out
}

// header gives the value of a header of a message, and whether it has it.
func header(rec source.Record, key string) (string, bool) {
	for i := len(rec.Headers) - 1; i >= 0; i-- {
		if rec.Headers[i].Key == key {
			return string(rec.Headers[i].Value), true
		}
	}
	return "", false
}

// replayOf reads the job a replay left.
func (r *rig) replayOf(out []byte) int64 {
	r.t.Helper()
	var res struct {
		Result struct {
			Replay int64 `json:"replay"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &res); err != nil || res.Result.Replay == 0 {
		r.t.Fatalf("no replay in %s: %v", out, err)
	}
	return res.Result.Replay
}

// startReplay previews a replay and runs it, the name of the target typed again.
func (r *rig) startReplay(body actionBody) int64 {
	r.t.Helper()
	p := r.plan(body)
	status, out := r.execute(body, p.Fingerprint, p.Confirm)
	if status != 200 {
		r.t.Fatalf("execute: %d %s (%+v)", status, out, p.Blockers)
	}
	return r.replayOf(out)
}

// runner builds the runner of the cluster over a source, as a start of Koncierge does.
func (r *rig) runner(src source.Source) *replay.Runner {
	return replay.New("demo", src, r.server.Store(), r.c.matches, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func (r *rig) replayJob(id int64) store.ReplayJob {
	r.t.Helper()
	j, err := r.server.Store().ReplayJobByID(r.ctx, "demo", id)
	if err != nil {
		r.t.Fatal(err)
	}
	return j
}

// drain steps the replay as its loop would, until it has nothing more to do.
func (r *rig) drain(id int64) store.ReplayJob {
	r.t.Helper()
	for range 500 {
		worked, err := r.c.replays.Step(r.ctx)
		if err != nil {
			r.t.Fatal(err)
		}
		if !worked {
			return r.replayJob(id)
		}
	}
	r.t.Fatal("the replay does not end")
	return store.ReplayJob{}
}

func (p planIn) replayView(t *testing.T) replayView {
	t.Helper()
	var v replayView
	if err := json.Unmarshal(p.After, &v); err != nil {
		t.Fatalf("%v: %s", err, p.After)
	}
	return v
}

// The filtered messages arrive on the target as they were: key, value and
// headers to the byte, then the header of the replay, in the order of their
// partition, and on the same partition.
func TestAReplayProducesTheFilteredMessagesAgain(t *testing.T) {
	r, fc := replayRig(t, "")
	fill(t, fc, "t", 3, 40)
	if err := r.c.src.TopicCreate(r.ctx, "t-again", 3, 1, nil); err != nil {
		t.Fatal(err)
	}
	r.run(1)

	// Every other message holds "keep"; the range of each partition leaves out its
	// first five and its last five.
	body := actionBody{Kind: actTopicReplay, Topic: "t", Target: "t-again", Value: `"kind":"keep"`, Start: "5", End: "35"}
	p := r.plan(body)
	v := p.replayView(t)
	if !p.Destructive || p.Confirm != "t-again" || p.Target != "t" || p.Reversible || len(p.Blockers) != 0 {
		t.Fatalf("plan: %+v", p)
	}
	// Offsets 5 to 34 hold 15 messages "keep" (the even ones).
	if v.Messages != 3*15 || len(v.Partitions) != 3 || !v.Keep || v.Limit != 100000 || v.Bytes == 0 {
		t.Fatalf("view: %+v", v)
	}
	for _, row := range v.Partitions {
		if row.From != 5 || row.Until != 35 || row.End != 40 || row.Messages != 15 || row.Bytes == 0 {
			t.Errorf("row: %+v", row)
		}
	}
	if p.warns("replay_partitions_differ") || p.warns("replay_same_topic") || p.warns("replay_target_compacted") {
		t.Errorf("warnings: %+v", p.Warnings)
	}
	// Nothing was written by the preview.
	if got := r.log("t-again", 0); len(got) != 0 {
		t.Fatalf("the preview wrote: %d", len(got))
	}

	// The name of the target typed again, or nothing starts.
	for _, typed := range []string{"", "t", "T-again"} {
		if status, out := r.execute(body, p.Fingerprint, typed); status != 400 || !strings.Contains(string(out), "confirm_mismatch") {
			t.Errorf("typed %q: %d %s", typed, status, out)
		}
	}
	if active, _ := r.c.replays.Active(r.ctx); active != nil {
		t.Fatal("a job started without the name")
	}

	id := r.startReplay(body)
	if a := r.lastAudit(); a.Action != "action.topic.replay" || a.Target != "demo/t" || strings.Contains(string(a.Details), `"i":6`) {
		t.Errorf("audit: %+v %s", a, a.Details)
	}
	job := r.drain(id)
	if job.State != store.ReplayDone || job.Messages != 45 || job.DoneMessages != 45 || job.DoneBytes != job.Bytes || job.Partitions != 3 || job.PartitionsDone != 3 || job.Actor == "" {
		t.Fatalf("job: %+v", job)
	}
	for p := range int32(3) {
		from := r.log("t", p)
		var want []source.Record
		for _, rec := range from {
			if rec.Offset >= 5 && rec.Offset < 35 && strings.Contains(string(rec.Value), `"kind":"keep"`) {
				want = append(want, rec)
			}
		}
		got := r.log("t-again", p)
		if len(got) != 15 || len(want) != 15 {
			t.Fatalf("partition %d: %d messages, want %d", p, len(got), len(want))
		}
		for i, rec := range got {
			src := want[i]
			if string(rec.Key) != string(src.Key) || string(rec.Value) != string(src.Value) {
				t.Fatalf("partition %d, message %d: %q %q, was %q %q", p, i, rec.Key, rec.Value, src.Key, src.Value)
			}
			// The headers as they were, byte for byte, then the replay's.
			if len(rec.Headers) != len(src.Headers)+1 {
				t.Fatalf("headers: %+v, was %+v", rec.Headers, src.Headers)
			}
			for j, h := range src.Headers {
				if rec.Headers[j].Key != h.Key || string(rec.Headers[j].Value) != string(h.Value) {
					t.Fatalf("header %d: %+v, was %+v", j, rec.Headers[j], h)
				}
			}
			origin, ok := header(rec, replay.HeaderName)
			if !ok || origin != fmt.Sprintf(`{"topic":"t","partition":%d,"offset":%d,"timestamp":%d}`, p, src.Offset, src.Timestamp) {
				t.Fatalf("header of the replay: %q", origin)
			}
			// Written now, not when the original was.
			if rec.Timestamp < src.Timestamp {
				t.Errorf("timestamp %d before the original's %d", rec.Timestamp, src.Timestamp)
			}
		}
	}
	// The source keeps all its messages.
	if got := r.log("t", 1); len(got) != 40 {
		t.Errorf("source: %d", len(got))
	}
	if a := r.lastAudit(); a.Action != "replay.done" || a.Target != "demo/"+strconv.FormatInt(id, 10) || !strings.Contains(string(a.Details), `"messages":45`) {
		t.Errorf("end audit: %+v %s", a, a.Details)
	}
	// Nothing more to do, and a second replay may start.
	if worked, err := r.c.replays.Step(r.ctx); worked || err != nil {
		t.Errorf("after the end: %v %v", worked, err)
	}
}

// With a different number of partitions, the key decides, and every message of
// a key lands on one partition.
func TestAReplayIntoOtherPartitionsFollowsTheKeys(t *testing.T) {
	r, fc := replayRig(t, "")
	fill(t, fc, "t", 3, 30)
	if err := r.c.src.TopicCreate(r.ctx, "wide", 5, 1, nil); err != nil {
		t.Fatal(err)
	}
	r.run(1)
	body := actionBody{Kind: actTopicReplay, Topic: "t", Target: "wide"}
	p := r.plan(body)
	if v := p.replayView(t); v.Keep || v.SourcePartitions != 3 || v.TargetPartitions != 5 || v.Messages != 90 {
		t.Fatalf("view: %+v", v)
	}
	if got := p.warning("replay_partitions_differ"); got != "3 → 5" {
		t.Errorf("warning: %q %+v", got, p.Warnings)
	}
	id := r.startReplay(body)
	job := r.drain(id)
	if job.State != store.ReplayDone || job.DoneMessages != 90 || job.Spec.Keep {
		t.Fatalf("job: %+v", job)
	}
	where := map[string]int32{}
	total := 0
	partitioner := kgo.StickyKeyPartitioner(nil).ForTopic("wide")
	for part := range int32(5) {
		for _, rec := range r.log("wide", part) {
			total++
			if before, ok := where[string(rec.Key)]; ok && before != part {
				t.Fatalf("key %s on partitions %d and %d", rec.Key, before, part)
			}
			where[string(rec.Key)] = part
			// The partitioner of the Java producer, which the default one is.
			if want := int32(partitioner.Partition(&kgo.Record{Key: rec.Key}, 5)); want != part {
				t.Errorf("key %s on partition %d, the default partitioner says %d", rec.Key, part, want)
			}
		}
	}
	if total != 90 {
		t.Errorf("%d messages on the target", total)
	}
	// The order of a key is the order it had in its partition.
	for part := range int32(5) {
		last := map[string]int{}
		for _, rec := range r.log("wide", part) {
			var body struct{ I int }
			if err := json.Unmarshal(rec.Value, &body); err != nil {
				t.Fatal(err)
			}
			if prev, ok := last[string(rec.Key)]; ok && body.I < prev {
				t.Fatalf("key %s: %d after %d", rec.Key, body.I, prev)
			}
			last[string(rec.Key)] = body.I
		}
	}
}

// A topic read again into itself: the range stops where the log stood, so the
// replay does not read what it writes.
func TestAReplayIntoTheSameTopicStopsAtItsEnd(t *testing.T) {
	r, fc := replayRig(t, "")
	fill(t, fc, "t", 3, 10)
	r.run(1)
	body := actionBody{Kind: actTopicReplay, Topic: "t", Target: "t", Only: []int32{1}}
	p := r.plan(body)
	if !p.warns("replay_same_topic") || len(p.Blockers) != 0 || p.replayView(t).Messages != 10 {
		t.Fatalf("plan: %+v", p)
	}
	id := r.startReplay(body)
	// Messages pile up on the source meanwhile.
	fill(t, fc, "t", 3, 4)
	job := r.drain(id)
	if job.State != store.ReplayDone || job.DoneMessages != 10 {
		t.Fatalf("job: %+v", job)
	}
	// 10, then 4 more, then the 10 of the replay on the partition 1 alone.
	for part, want := range []int{14, 24, 14} {
		if got := len(r.log("t", int32(part))); got != want {
			t.Errorf("partition %d holds %d messages, want %d", part, got, want)
		}
	}
	// The messages written by the replay come after those written meanwhile.
	log := r.log("t", 1)
	if _, ok := header(log[13], replay.HeaderName); ok {
		t.Error("a message written before the replay carries its header")
	}
	if _, ok := header(log[14], replay.HeaderName); !ok {
		t.Error("the first message of the replay has no header")
	}
}

// Past the bound of the guardrail the replay is refused, and so is a range that
// holds nothing, a topic unknown, a partition unknown, a name mistyped.
func TestAReplayIsRefusedWhereItCannotBeSound(t *testing.T) {
	r, fc := replayRig(t, ", guardrails: {max_replay_messages: 50}")
	// The bound is told to the interface, the default when the cluster gives none.
	var list struct {
		Items []Summary `json:"items"`
	}
	if r.get("/api/v1/clusters", &list); list.Items[0].Guardrails == nil || list.Items[0].Guardrails.MaxReplayMessages != 50 {
		t.Errorf("guardrails: %+v", list.Items[0].Guardrails)
	}
	defaults := rigWith(t, openCluster)
	defaults.get("/api/v1/clusters", &list)
	if list.Items[0].Guardrails.MaxReplayMessages != 100000 {
		t.Errorf("the default bound: %+v", list.Items[0].Guardrails)
	}
	fill(t, fc, "t", 3, 30)
	if err := r.c.src.TopicCreate(r.ctx, "u", 3, 1, nil); err != nil {
		t.Fatal(err)
	}
	r.run(1)

	big := actionBody{Kind: actTopicReplay, Topic: "t", Target: "u"}
	p := r.plan(big)
	if !p.blockedBy("replay_too_large") || p.Blockers[0].Detail != "50" {
		t.Fatalf("90 messages: %+v", p)
	}
	if status, out := r.execute(big, p.Fingerprint, "u"); status != 409 || !strings.Contains(string(out), "replay_too_large") {
		t.Errorf("execute: %d %s", status, out)
	}
	// The filters bring it under the bound: exactly 50 passes, 51 does not.
	if p := r.plan(actionBody{Kind: actTopicReplay, Topic: "t", Target: "u", Only: []int32{0, 1}, End: "25"}); len(p.Blockers) != 0 {
		t.Errorf("50 messages: %+v", p.Blockers)
	}
	if p := r.plan(actionBody{Kind: actTopicReplay, Topic: "t", Target: "u", End: "17"}); !p.blockedBy("replay_too_large") {
		t.Errorf("51 messages: %+v", p.Blockers)
	}

	for name, c := range map[string]struct {
		body actionBody
		code string
	}{
		"nothing in the range": {actionBody{Kind: actTopicReplay, Topic: "t", Target: "u", Start: "30"}, "replay_empty"},
		"nothing passes":       {actionBody{Kind: actTopicReplay, Topic: "t", Target: "u", Value: "nowhere to be found", Only: []int32{0}}, "replay_empty"},
		"empty by its bounds":  {actionBody{Kind: actTopicReplay, Topic: "t", Target: "u", Start: "20", End: "10", Only: []int32{0}}, "replay_empty"},
		"unknown target":       {actionBody{Kind: actTopicReplay, Topic: "t", Target: "nowhere"}, "target_unknown"},
		"unknown partition":    {actionBody{Kind: actTopicReplay, Topic: "t", Target: "u", Only: []int32{7}}, "unknown_partition"},
		"internal target":      {actionBody{Kind: actTopicReplay, Topic: "t", Target: "__consumer_offsets"}, "target_unknown"},
	} {
		if p := r.plan(c.body); !p.blockedBy(c.code) {
			t.Errorf("%s: %+v", name, p.Blockers)
		}
	}
	for name, body := range map[string]actionBody{
		"no target":      {Kind: actTopicReplay, Topic: "t"},
		"a bad start":    {Kind: actTopicReplay, Topic: "t", Target: "u", Start: "soon"},
		"a bad end":      {Kind: actTopicReplay, Topic: "t", Target: "u", End: "date:x"},
		"a negative end": {Kind: actTopicReplay, Topic: "t", Target: "u", End: "-3"},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actTopicReplay, Topic: "nope", Target: "u"}); status != 404 {
		t.Errorf("unknown source: %d", status)
	}
	// A plan stale after the topic was made again, a plan for another request.
	other := actionBody{Kind: actTopicReplay, Topic: "t", Target: "u", Only: []int32{0}}
	good := r.plan(other)
	if status, out := r.execute(actionBody{Kind: actTopicReplay, Topic: "t", Target: "u", Only: []int32{1}}, good.Fingerprint, "u"); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("another request under this plan: %d %s", status, out)
	}
	// The bounds that follow the log do not make a plan stale: a message written
	// meanwhile leaves it valid, and is out of the range the job takes.
	fill(t, fc, "t", 1, 1)
	if status, out := r.execute(other, good.Fingerprint, "u"); status != 200 {
		t.Errorf("after a message written: %d %s", status, out)
	}
}

// A job at a time, whatever the plans.
func TestOneReplayAtATime(t *testing.T) {
	r, fc := replayRig(t, "")
	fill(t, fc, "t", 3, 10)
	if err := r.c.src.TopicCreate(r.ctx, "u", 3, 1, nil); err != nil {
		t.Fatal(err)
	}
	r.run(1)
	body := actionBody{Kind: actTopicReplay, Topic: "t", Target: "u"}
	id := r.startReplay(body)
	if p := r.plan(body); !p.blockedBy("replay_running") || p.Blockers[0].Detail != strconv.FormatInt(id, 10) {
		t.Errorf("second plan: %+v", p.Blockers)
	}
	r.drain(id)
	if p := r.plan(body); p.blockedBy("replay_running") {
		t.Errorf("after the end: %+v", p.Blockers)
	}
}

// Cancelling stops the production: what was written stays, nothing more is.
func TestCancellingAReplayStopsTheProduction(t *testing.T) {
	r, fc := replayRig(t, "")
	fill(t, fc, "t", 3, 40)
	if err := r.c.src.TopicCreate(r.ctx, "u", 3, 1, nil); err != nil {
		t.Fatal(err)
	}
	r.run(1)
	id := r.startReplay(actionBody{Kind: actTopicReplay, Topic: "t", Target: "u"})
	// One lot: the first partition, whole.
	if worked, err := r.c.replays.Step(r.ctx); !worked || err != nil {
		t.Fatalf("step: %v %v", worked, err)
	}
	if job := r.replayJob(id); job.DoneMessages != 40 || job.PartitionsDone != 1 {
		t.Fatalf("after a lot: %+v", job)
	}
	if status, _ := r.post(fmt.Sprintf("/api/v1/clusters/demo/replays/%d/cancel", id), nil); status != 204 {
		t.Fatalf("cancel: %d", status)
	}
	job := r.replayJob(id)
	if job.State != store.ReplayCancelled || job.Ended == 0 || job.DoneMessages != 40 {
		t.Fatalf("job: %+v", job)
	}
	if a := r.lastAudit(); a.Action != "replay.cancelled" || a.Actor != job.Actor || !strings.Contains(string(a.Details), `"messages":40`) {
		t.Errorf("audit: %+v %s", a, a.Details)
	}
	for range 3 {
		if worked, err := r.c.replays.Step(r.ctx); worked || err != nil {
			t.Fatalf("after the cancel: %v %v", worked, err)
		}
	}
	if len(r.log("u", 0)) != 40 || len(r.log("u", 1)) != 0 || len(r.log("u", 2)) != 0 {
		t.Errorf("target: %d %d %d", len(r.log("u", 0)), len(r.log("u", 1)), len(r.log("u", 2)))
	}
	// A job over takes no command, and another may start.
	if status, out := r.post(fmt.Sprintf("/api/v1/clusters/demo/replays/%d/cancel", id), nil); status != 409 || !strings.Contains(string(out), "replay_state") {
		t.Errorf("cancel again: %d %s", status, out)
	}
	if status, _ := r.post("/api/v1/clusters/demo/replays/999/cancel", nil); status != 404 {
		t.Errorf("unknown job: %d", status)
	}
	r.startReplay(actionBody{Kind: actTopicReplay, Topic: "t", Target: "u", Only: []int32{2}})
}

// A pause holds the next lots, a resume goes on where Kafka acknowledged, and
// the screens follow.
func TestPausingAndResumingAReplay(t *testing.T) {
	r, fc := replayRig(t, "")
	fill(t, fc, "t", 3, 20)
	if err := r.c.src.TopicCreate(r.ctx, "u", 3, 1, nil); err != nil {
		t.Fatal(err)
	}
	r.run(1)
	id := r.startReplay(actionBody{Kind: actTopicReplay, Topic: "t", Target: "u"})
	r.c.replays.Step(r.ctx)
	path := fmt.Sprintf("/api/v1/clusters/demo/replays/%d", id)
	if status, _ := r.post(path+"/resume", nil); status != 409 {
		t.Errorf("resume a job that runs: %d", status)
	}
	if status, _ := r.post(path+"/pause", nil); status != 204 {
		t.Fatalf("pause: %d", status)
	}
	if status, _ := r.post(path+"/pause", nil); status != 409 {
		t.Errorf("pause twice: %d", status)
	}
	for range 3 {
		if worked, _ := r.c.replays.Step(r.ctx); worked {
			t.Fatal("a paused job works")
		}
	}
	var detail struct {
		Job   store.ReplayJob    `json:"job"`
		Items []store.ReplayItem `json:"items"`
	}
	if status := r.get(path, &detail); status != 200 {
		t.Fatalf("job: %d", status)
	}
	if detail.Job.State != store.ReplayPaused || detail.Job.Reason != replay.ReasonOperator || detail.Job.DoneMessages != 20 || detail.Job.Messages != 60 || len(detail.Items) != 3 || detail.Items[0].Next != 20 || detail.Items[1].Next != 0 {
		t.Fatalf("job: %+v %+v", detail.Job, detail.Items)
	}
	if status, _ := r.post(path+"/resume", nil); status != 204 {
		t.Fatalf("resume: %d", status)
	}
	job := r.drain(id)
	if job.State != store.ReplayDone || job.DoneMessages != 60 {
		t.Fatalf("job: %+v", job)
	}
	for part := range int32(3) {
		if got := r.log("u", part); len(got) != 20 {
			t.Errorf("partition %d: %d", part, len(got))
		}
	}
	var list struct {
		Items []store.ReplayJob `json:"items"`
	}
	if r.get("/api/v1/clusters/demo/replays", &list); len(list.Items) != 1 || list.Items[0].ID != id || list.Items[0].State != store.ReplayDone {
		t.Errorf("list: %+v", list)
	}
	var actions []string
	entries, _ := r.server.Store().AuditsOf(r.ctx, "demo/", 20, 0)
	for _, e := range entries {
		actions = append(actions, e.Action)
	}
	for _, want := range []string{"action.topic.replay", "replay.pause", "replay.resume", "replay.done"} {
		if !slices.Contains(actions, want) {
			t.Errorf("no %s in %v", want, actions)
		}
	}
}

// A restart in the middle: the job found running is put in pause, and goes on
// from the last acknowledged offset without losing a message or doubling one.
func TestAReplayResumesAfterARestart(t *testing.T) {
	r, fc := replayRig(t, "")
	fill(t, fc, "t", 3, 25)
	if err := r.c.src.TopicCreate(r.ctx, "u", 3, 1, nil); err != nil {
		t.Fatal(err)
	}
	r.run(1)
	id := r.startReplay(actionBody{Kind: actTopicReplay, Topic: "t", Target: "u"})
	r.c.replays.Step(r.ctx)
	r.c.replays.Step(r.ctx) // partitions 0 and 1 are done

	// Koncierge starts again: a new runner on the same base.
	again := r.runner(r.c.src)
	if err := again.Reopen(r.ctx); err != nil {
		t.Fatal(err)
	}
	job := r.replayJob(id)
	if job.State != store.ReplayPaused || job.Reason != replay.ReasonRestart || job.DoneMessages != 50 {
		t.Fatalf("after the restart: %+v", job)
	}
	if a := r.lastAudit(); a.Action != "replay.paused" || a.Actor != replay.Actor || !strings.Contains(string(a.Details), "restart") {
		t.Errorf("audit: %+v %s", a, a.Details)
	}
	if worked, _ := again.Step(r.ctx); worked {
		t.Fatal("a job in pause works")
	}
	if err := again.Resume(r.ctx, "admin", id); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if worked, err := again.Step(r.ctx); err != nil {
			t.Fatal(err)
		} else if !worked {
			break
		}
	}
	job = r.replayJob(id)
	if job.State != store.ReplayDone || job.DoneMessages != 75 {
		t.Fatalf("job: %+v", job)
	}
	for part := range int32(3) {
		got := r.log("u", part)
		if len(got) != 25 {
			t.Fatalf("partition %d: %d messages", part, len(got))
		}
		// Each once, in order.
		for i, rec := range got {
			if origin, _ := header(rec, replay.HeaderName); !strings.Contains(origin, fmt.Sprintf(`"offset":%d,`, i)) {
				t.Fatalf("partition %d, message %d: %s", part, i, origin)
			}
		}
	}
}

// A lot the target refuses is not acknowledged: the position stays, the error is
// told, and the job waits for an operator after a few failures.
func TestAReplayThatFailsWaitsForAnOperator(t *testing.T) {
	r, fc := replayRig(t, "")
	fill(t, fc, "t", 3, 12)
	if err := r.c.src.TopicCreate(r.ctx, "u", 3, 1, nil); err != nil {
		t.Fatal(err)
	}
	r.run(1)
	id := r.startReplay(actionBody{Kind: actTopicReplay, Topic: "t", Target: "u"})
	good := r.c.src
	r.c.replays = r.runner(failingProduce{good})
	for i := range 3 {
		worked, err := r.c.replays.Step(r.ctx)
		if worked || err == nil || !strings.Contains(err.Error(), "the broker said no") {
			t.Fatalf("step %d: %v %v", i, worked, err)
		}
		if job := r.replayJob(id); i < 2 && (job.State != store.ReplayRunning || job.Reason == "") {
			t.Fatalf("step %d: %+v", i, job)
		}
	}
	job := r.replayJob(id)
	if job.State != store.ReplayPaused || !strings.HasPrefix(job.Reason, replay.ReasonError) || !strings.Contains(job.Reason, "the broker said no") || job.DoneMessages != 0 {
		t.Fatalf("job: %+v", job)
	}
	if items, _ := r.server.Store().ReplayItems(r.ctx, id, 10, 0); items[0].Next != 0 {
		t.Errorf("the position moved: %+v", items)
	}
	// The broker is back: the job goes on from the same place.
	r.c.replays = r.runner(good)
	if err := r.c.replays.Resume(r.ctx, "admin", id); err != nil {
		t.Fatal(err)
	}
	if job := r.drain(id); job.State != store.ReplayDone || job.DoneMessages != 36 || job.Reason != "" {
		t.Fatalf("job: %+v", job)
	}
}

// failingProduce refuses every write of messages.
type failingProduce struct{ source.Source }

func (failingProduce) ProduceBatch(context.Context, string, []source.Record) error {
	return errors.New("the broker said no")
}

// The groups that will read the replayed messages are told, a target kept by
// compaction too.
func TestAReplayNamesTheGroupsThatWillReadAgain(t *testing.T) {
	r, fc := replayRig(t, "")
	fill(t, fc, "t", 3, 10)
	if err := r.c.src.TopicCreate(r.ctx, "kept", 3, 1, map[string]*string{"cleanup.policy": ptr("compact")}); err != nil {
		t.Fatal(err)
	}
	if err := r.c.src.OffsetsCommit(r.ctx, "billing", map[string]map[int32]int64{"kept": {0: 2}}); err != nil {
		t.Fatal(err)
	}
	if err := r.c.src.OffsetsCommit(r.ctx, "audit", map[string]map[int32]int64{"t": {0: 2}}); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	p := r.plan(actionBody{Kind: actTopicReplay, Topic: "t", Target: "kept"})
	if got := p.warning("replay_groups_read"); got != "billing" {
		t.Errorf("groups: %q %+v", got, p.Warnings)
	}
	if got := p.warning("replay_target_compacted"); got != "compact" {
		t.Errorf("compaction: %q", got)
	}
	if v := p.replayView(t); len(v.Groups) != 1 || v.Groups[0] != "billing" {
		t.Errorf("view: %+v", v.Groups)
	}
}

// The bounds in dates.
func TestAReplayBoundedByDates(t *testing.T) {
	r, fc := replayRig(t, "")
	base := int64(1_700_000_000_000)
	prod, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Close()
	for p := range int32(3) {
		for i := range 10 {
			rec := &kgo.Record{Topic: "t", Partition: p, Value: []byte("m"), Timestamp: time.UnixMilli(base + int64(i)*1000)}
			if err := prod.ProduceSync(r.ctx, rec).FirstErr(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := r.c.src.TopicCreate(r.ctx, "u", 3, 1, nil); err != nil {
		t.Fatal(err)
	}
	r.run(1)
	// From the 3rd second (offset 3) up to the 8th (before offset 8): five each.
	p := r.plan(actionBody{Kind: actTopicReplay, Topic: "t", Target: "u", Start: fmt.Sprintf("date:%d", base+3000), End: fmt.Sprintf("date:%d", base+8000)})
	v := p.replayView(t)
	if v.Messages != 15 {
		t.Fatalf("by dates: %+v %+v", v, p.Blockers)
	}
	for _, row := range v.Partitions {
		if row.From != 3 || row.Until != 8 {
			t.Errorf("row: %+v", row)
		}
	}
	// A date before the log starts at its start; past it, nothing.
	if p := r.plan(actionBody{Kind: actTopicReplay, Topic: "t", Target: "u", Start: fmt.Sprintf("date:%d", base-5000), End: fmt.Sprintf("date:%d", base+2000)}); p.replayView(t).Messages != 6 {
		t.Errorf("a date before the log: %+v", p.replayView(t))
	}
	if p := r.plan(actionBody{Kind: actTopicReplay, Topic: "t", Target: "u", Start: fmt.Sprintf("date:%d", base+99_000)}); !p.blockedBy("replay_empty") {
		t.Errorf("a date past the log: %+v", p.Blockers)
	}
}

// The rights: a reader, a cluster closed to actions, a cluster that does not let
// the contents be read.
func TestAReplayNeedsTheOperatorTheActionsAndTheMessages(t *testing.T) {
	rr := serveRoles(t, `
auth:
  mode: local
clusters:
  - {id: a, sim: small, actions: {enabled: true}}
  - {id: b, sim: small, actions: {enabled: true}}
  - {id: c, sim: small, actions: {enabled: true}}
  - {id: closed, sim: small}
  - {id: dark, sim: small, actions: {enabled: true}, messages: {enabled: false}}
`)
	rr.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleReader, "c": auth.RoleNone, "closed": auth.RoleOperator, "dark": auth.RoleOperator})
	alice := rr.must("alice", localPassword)
	body := actionBody{Kind: actTopicReplay, Topic: "orders", Target: "orders-again", Only: []int32{0}, End: "20"}
	for id, want := range map[string]struct {
		status int
		code   string
	}{
		"a":      {200, ""},
		"b":      {403, ""},
		"c":      {404, ""},
		"closed": {403, "actions_disabled"},
		"dark":   {403, "messages_disabled"},
	} {
		for _, path := range []string{"plan", "execute"} {
			status, out := alice.do("POST", "/api/v1/clusters/"+id+"/actions/"+path, body)
			wantStatus := want.status
			if id == "a" && path == "execute" {
				wantStatus = 409 // the target does not exist: the plan is blocked
			}
			if status != wantStatus || !strings.Contains(out, want.code) {
				t.Errorf("%s on %s: %d %s", path, id, status, out)
			}
		}
	}
	// A reader who may read the contents still may not replay them, nor see the filters of a job.
	for _, path := range []string{"pause", "resume", "cancel"} {
		if status, out := alice.do("POST", "/api/v1/clusters/b/replays/1/"+path, nil); status != 403 {
			t.Errorf("reader %s: %d %s", path, status, out)
		}
	}
	if status, out := alice.do("GET", "/api/v1/clusters/b/replays", nil); status != 200 {
		t.Errorf("reader lists: %d %s", status, out)
	}
	if status, _ := alice.do("GET", "/api/v1/clusters/c/replays", nil); status != 404 {
		t.Errorf("no role lists: %d", status)
	}
}

// On the simulator: the same, with the messages it computes.
func TestAReplayOnTheSimulator(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	r.apply(actionBody{Kind: actTopicCopy, Source: "orders", Topic: "orders-again"})
	r.run(1)
	body := actionBody{Kind: actTopicReplay, Topic: "orders", Target: "orders-again", Only: []int32{2, 3}, Start: "100", End: "130", Key: "C00"}
	p := r.plan(body)
	v := p.replayView(t)
	if len(p.Blockers) != 0 || !v.Keep || len(v.Partitions) != 2 || v.Messages == 0 || v.Messages >= 60 {
		t.Fatalf("plan: %+v %+v", p.Blockers, v)
	}
	id := r.startReplay(body)
	job := r.drain(id)
	if job.State != store.ReplayDone || job.DoneMessages != v.Messages {
		t.Fatalf("job: %+v", job)
	}
	got := 0
	for _, part := range []int32{2, 3} {
		for _, rec := range r.log("orders-again", part) {
			got++
			if !strings.HasPrefix(string(rec.Key), "C00") {
				t.Errorf("key %q passed the filter", rec.Key)
			}
			if _, ok := header(rec, replay.HeaderName); !ok {
				t.Error("no header of the replay")
			}
		}
	}
	if int64(got) != v.Messages || len(r.log("orders-again", 0)) != 0 {
		t.Errorf("target: %d messages, preview %d", got, v.Messages)
	}
	// A topic of the cluster read again into itself, on the simulator too.
	p = r.plan(actionBody{Kind: actTopicReplay, Topic: "audit-log", Target: "audit-log", Only: []int32{0}, End: "10"})
	if len(p.Blockers) != 0 || !p.warns("replay_same_topic") || p.replayView(t).Messages != 10 {
		t.Errorf("same topic: %+v %+v", p.Blockers, p.Warnings)
	}
}

// The filters of a job are the text of messages: a caller who does not read the
// messages does not see them.
func TestTheFiltersOfAReplayAreHiddenFromWhoCannotRead(t *testing.T) {
	rr := serveRoles(t, "auth:\n  mode: local\nclusters:\n  - {id: a, sim: small, actions: {enabled: true}}\n")
	rr.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	rr.addLocal("bob", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader})
	alice, bob := rr.must("alice", localPassword), rr.must("bob", localPassword)
	apply := func(body actionBody) string {
		t.Helper()
		status, out := alice.do("POST", "/api/v1/clusters/a/actions/plan", body)
		var p planIn
		if status != 200 || json.Unmarshal([]byte(out), &p) != nil {
			t.Fatalf("plan: %d %s", status, out)
		}
		status, out = alice.do("POST", "/api/v1/clusters/a/actions/execute", executeBody{actionBody: body, Fingerprint: p.Fingerprint, Confirm: p.Confirm})
		if status != 200 {
			t.Fatalf("execute %s: %d %s (%+v)", body.Kind, status, out, p.Blockers)
		}
		return out
	}
	apply(actionBody{Kind: actTopicCopy, Source: "orders", Topic: "orders-again"})
	apply(actionBody{Kind: actTopicReplay, Topic: "orders", Target: "orders-again", Only: []int32{0}, End: "10", Value: "EUR"})
	for who, want := range map[*person]string{alice: "eur", bob: ""} {
		status, out := who.do("GET", "/api/v1/clusters/a/replays/1", nil)
		var detail struct {
			Job store.ReplayJob `json:"job"`
		}
		if status != 200 || json.Unmarshal([]byte(out), &detail) != nil || detail.Job.Spec.Value != want || detail.Job.Source != "orders" || detail.Job.Target != "orders-again" {
			t.Errorf("job: %d %s", status, out)
		}
		status, out = who.do("GET", "/api/v1/clusters/a/replays", nil)
		if status != 200 || strings.Contains(out, `"value":"eur"`) != (want != "") {
			t.Errorf("list: %d %s", status, out)
		}
	}
}

// The rate of a replay (messages per second, 0 for none) is an integer from 0 to 100,000: another is refused
// in the preview. It is what the preview says, what the plan is judged on (a plan with another rate is a
// different plan) and what the job keeps, for the runner to brake on.
func TestAReplayTakesARate(t *testing.T) {
	r, fc := replayRig(t, "")
	fill(t, fc, "t", 3, 10)
	if err := r.c.src.TopicCreate(r.ctx, "t-again", 3, 1, nil); err != nil {
		t.Fatal(err)
	}
	r.run(1)
	body := actionBody{Kind: actTopicReplay, Topic: "t", Target: "t-again"}

	if v := r.plan(body).replayView(t); v.Rate != 0 {
		t.Errorf("without a rate: %d", v.Rate)
	}
	for _, bad := range []int64{-1, 100001} {
		body.Rate = bad
		status, out := r.post("/api/v1/clusters/demo/actions/plan", body)
		if status != 400 || !strings.Contains(string(out), "rate") {
			t.Errorf("rate %d: %d %s", bad, status, out)
		}
	}
	body.Rate = 100
	p := r.plan(body)
	if v := p.replayView(t); v.Rate != 100 {
		t.Fatalf("view: %+v", v)
	}
	// The preview is of the rate it was made for: another rate does not execute it.
	other := body
	other.Rate = 1000
	if status, out := r.execute(other, p.Fingerprint, p.Confirm); status != 409 {
		t.Errorf("another rate than the preview's: %d %s", status, out)
	}
	id := r.startReplay(body)
	if job := r.replayJob(id); job.Spec.Rate != 100 {
		t.Errorf("job: %+v", job.Spec)
	}
}
