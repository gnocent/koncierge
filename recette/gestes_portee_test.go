//go:build bench

package recette

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// The scope by machine of the lot B2b of the v30 (step 13 of its plan), on a real Kafka, by the API alone: the assignment that
// Koncierge serves (the dated one of the last capture with members, once the group is empty) gives the partitions of a member on
// two topics, and a jump on exactly those partitions moves them and no other. The preview and the result are the same.

// assignmentOut is the answer of .../groups/{name}/assignment.
type assignmentOut struct {
	Known   bool   `json:"known"`
	Reason  string `json:"reason"`
	Live    bool   `json:"live"`
	At      int64  `json:"at"`
	Members []struct {
		ID         string `json:"id"`
		InstanceID string `json:"instance_id"`
		ClientHost string `json:"client_host"`
		Parts      []struct {
			Topic      string  `json:"topic"`
			Partitions []int32 `json:"partitions"`
		} `json:"parts"`
	} `json:"members"`
	Hosts []struct {
		Host    string `json:"host"`
		Members int    `json:"members"`
	} `json:"hosts"`
}

func (r *gestesRun) assignment(group string) (assignmentOut, int) {
	r.t.Helper()
	var a assignmentOut
	status := r.c.get("/api/v1/clusters/banc/groups/"+group+"/assignment", &a)
	return a, status
}

// gestMember joins a classic group, static when instance is not empty, on topics; it never commits.
func (b *offsBench) gestMember(group, instance string, topics ...string) *kgo.Client {
	b.t.Helper()
	opts := []kgo.Opt{kgo.SeedBrokers(offsPlain...), kgo.ClientID("recette-b2b-" + instance), kgo.ConsumerGroup(group), kgo.ConsumeTopics(topics...),
		kgo.Balancers(kgo.RangeBalancer()), kgo.DisableAutoCommit(), kgo.SessionTimeout(45 * time.Second), kgo.HeartbeatInterval(time.Second)}
	if instance != "" {
		opts = append(opts, kgo.InstanceID(instance))
	}
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		b.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for ctx.Err() == nil {
			if cl.PollFetches(ctx).IsClientClosed() {
				return
			}
		}
	}()
	b.t.Cleanup(func() { cancel(); cl.Close() })
	return cl
}

// held is what Kafka holds for the group on each topic.
func (r *gestesRun) heldOn(group string, topics ...string) map[string]map[int32]int64 {
	r.t.Helper()
	out := map[string]map[int32]int64{}
	for _, t := range topics {
		out[t] = r.held(group, t)
	}
	return out
}

func TestGestePortee(t *testing.T) {
	r := gestesStart(t, "gst-por-a", "gst-por-b")
	const g = "gst-por-g"
	topics := []string{"gst-por-a", "gst-por-b"}
	for _, topic := range topics {
		r.b.commitAt(g, topic, map[int32]int64{0: 5, 1: 5, 2: 5})
	}
	r.ready(g)
	// Two members on the two topics: the group is dealt over them.
	a, b := r.b.gestMember(g, "", topics...), r.b.gestMember(g, "", topics...)
	_, _ = a, b
	waitFor(t, "Koncierge to see the two members and their assignment", 90*time.Second, func() bool {
		as, status := r.assignment(g)
		return status == 200 && as.Known && as.Live && len(as.Members) == 2
	})
	live, _ := r.assignment(g)
	if live.At == 0 {
		t.Errorf("a live assignment is dated: %+v", live)
	}
	// The group leaves: it has no assignment any more, and Koncierge serves the one of its last capture with members, dated.
	a.Close()
	b.Close()
	var past assignmentOut
	waitFor(t, "the assignment of the capture, the group being empty", 90*time.Second, func() bool {
		var status int
		past, status = r.assignment(g)
		return status == 200 && past.Known && !past.Live && len(past.Members) == 2
	})
	if past.At == 0 || past.At > time.Now().UnixMilli() {
		t.Errorf("the date of the capture: %d", past.At)
	}
	// The partitions of the first member, on both topics, are the scope; the others do not move.
	var scope []map[string]any
	moved := map[string]map[int32]bool{}
	for _, p := range past.Members[0].Parts {
		scope = append(scope, map[string]any{"topic": p.Topic, "partitions": p.Partitions})
		moved[p.Topic] = map[int32]bool{}
		for _, id := range p.Partitions {
			moved[p.Topic][id] = true
		}
	}
	if len(scope) == 0 {
		t.Fatalf("the first member holds no partition: %+v", past)
	}
	before := r.heldOn(g, topics...)
	skip := action{"kind": "offsets.skip", "group": g, "to": "shift:+2", "parts": scope}
	p := r.c.plan(skip)
	if len(p.Blockers) != 0 {
		t.Fatalf("blocked: %+v", p.Blockers)
	}
	n := 0
	for _, ids := range moved {
		n += len(ids)
	}
	if len(p.Changes) != n {
		t.Errorf("the preview moves %d partitions, the scope is %d", len(p.Changes), n)
	}
	if got := r.heldOn(g, topics...); fmt.Sprint(got) != fmt.Sprint(before) {
		t.Errorf("the preview wrote: %v then %v", before, got)
	}
	if status, body := r.c.execute(skip, p, p.Confirm); status != 200 {
		t.Fatalf("execute: %d %s", status, body)
	}
	want := map[string]map[int32]int64{}
	for _, topic := range topics {
		want[topic] = map[int32]int64{}
		for id, v := range before[topic] {
			want[topic][id] = v
			if moved[topic][id] {
				want[topic][id] = v + 2
			}
		}
	}
	for _, ch := range p.Changes {
		if want[ch.Topic][ch.Partition] != ch.New {
			t.Errorf("the preview said %s/%d -> %d, the scope says %d", ch.Topic, ch.Partition, ch.New, want[ch.Topic][ch.Partition])
		}
	}
	got := r.heldOn(g, topics...)
	for _, topic := range topics {
		keys := func(m map[int32]int64) []int32 {
			out := make([]int32, 0, len(m))
			for k := range m {
				out = append(out, k)
			}
			slices.Sort(out)
			return out
		}
		for _, id := range keys(want[topic]) {
			if got[topic][id] != want[topic][id] {
				t.Errorf("%s/%d: Kafka holds %d, the preview and the scope said %d", topic, id, got[topic][id], want[topic][id])
			}
		}
	}
	t.Logf("fact: the scope of a member (%d partitions on two topics) moved exactly those partitions; the assignment served was %v", n, map[bool]string{true: "live", false: "dated, from the last capture with members"}[past.Live])
}
