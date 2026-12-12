package clusters

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/offsets"
	"koncierge/internal/source"
)

// unreadBounds loses the start and end of one partition, as when its leader
// is being elected during the reading.
type unreadBounds struct {
	source.Source
	topic     string
	partition int32
}

func (s unreadBounds) Offsets(ctx context.Context, topics []string, groups []string) (*source.OffsetsSample, error) {
	out, err := s.Source.Offsets(ctx, topics, groups)
	if err == nil {
		delete(out.End[s.topic], s.partition)
		delete(out.Start[s.topic], s.partition)
		out.Errors = append(out.Errors, "NOT_LEADER_OR_FOLLOWER")
	}
	return out, err
}

func (s unreadBounds) OffsetAfter(ctx context.Context, topic string, partition int32, ms int64) (int64, error) {
	return s.Source.OffsetAfter(ctx, topic, partition, ms)
}

// A partition whose bounds did not come is never reset to 0: the plan waits.
func TestUnreadBoundsBlockAReset(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	r.c.src = unreadBounds{r.c.src, "orders", 2}
	for _, to := range []string{"earliest", "latest"} {
		p := r.plan(actionBody{Kind: actOffsetsReset, Group: "analytics", To: to, Topics: []string{"orders"}, Force: true})
		if !p.blockedBy("offsets_unread") {
			t.Errorf("%s: %+v", to, p.Blockers)
		}
		for _, ch := range p.Changes {
			if ch.Partition == 2 && ch.New == 0 {
				t.Errorf("%s: partition 2 set to 0", to)
			}
		}
	}
	// The other partitions alone may go.
	p := r.plan(actionBody{Kind: actOffsetsReset, Group: "analytics", To: "latest", Topics: []string{"orders"}, Only: []int32{0, 1}, Force: true})
	if p.blockedBy("offsets_unread") {
		t.Errorf("partitions read: %+v", p.Blockers)
	}
	// An alignment on a group reads no bound.
	if p := r.plan(actionBody{Kind: actOffsetsAlign, Group: "analytics", Source: "billing", Topics: []string{"orders"}, Force: true}); p.blockedBy("offsets_unread") {
		t.Errorf("align on a group: %+v", p.Blockers)
	}
}

// A group named like an offset is the source of an alignment, not an offset.
func TestAlignOnAGroupNamedLikeAnOffset(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	commits := r.commitsOf("billing")["orders"]
	if err := r.c.src.OffsetsCommit(r.ctx, "100", map[string]map[int32]int64{"orders": commits}); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	p := r.plan(actionBody{Kind: actOffsetsAlign, Group: "analytics", Source: "100", Topics: []string{"orders"}, Force: true})
	if len(p.Changes) == 0 {
		t.Fatalf("no change: %+v", p)
	}
	for _, ch := range p.Changes {
		if want, ok := commits[ch.Partition]; !ok || ch.New != want {
			t.Errorf("partition %d: %d, want the commit of group 100 (%d)", ch.Partition, ch.New, want)
		}
	}
}

// A preview holds for its request: another body under its fingerprint is stale.
func TestFingerprintFollowsTheRequest(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	reset := actionBody{Kind: actOffsetsReset, Group: "analytics", To: "latest", Topics: []string{"orders"}}
	p := r.plan(reset)
	other := reset
	other.To, other.Force = "earliest", true
	if status, out := r.execute(other, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("another request ran: %d %s", status, out)
	}
	create := actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 3, Replication: 3}
	p = r.plan(create)
	create.Partitions = 300
	if status, _ := r.execute(create, p.Fingerprint, ""); status != 409 {
		t.Errorf("300 partitions under the preview of 3: %d", status)
	}
}

// recordingProduce keeps the last record produced.
type recordingProduce struct {
	source.Source
	last *source.Record
}

func (s recordingProduce) Produce(ctx context.Context, topic string, rec source.Record) (int32, int64, error) {
	*s.last = rec
	return s.Source.Produce(ctx, topic, rec)
}

// The headers of a message keep one order, by name.
func TestProducedHeadersInOrder(t *testing.T) {
	r := rigWith(t, produceCluster)
	r.run(2)
	var keys []string
	headers := map[string]string{}
	for i := range 12 {
		k := fmt.Sprintf("h%02d", i)
		keys = append(keys, k)
		headers[k] = k
	}
	var got source.Record
	r.c.src = recordingProduce{r.c.src, &got}
	r.apply(actionBody{Kind: actProduce, Topic: "orders", Value: "x", Headers: headers})
	// The ones typed in the order of their names, then the one that Koncierge adds (koncierge-produced).
	if len(got.Headers) != len(keys)+1 || got.Headers[len(keys)].Key != producedHeader {
		t.Fatalf("headers: %+v", got.Headers)
	}
	for i, h := range got.Headers[:len(keys)] {
		if h.Key != keys[i] {
			t.Fatalf("header %d: %s, want %s", i, h.Key, keys[i])
		}
	}
}

// halfListed answers a listing at a date where kadm could not complete its
// second round for one partition: -1, with no error.
type halfListed struct {
	source.Source
}

func (halfListed) OffsetsAfter(ctx context.Context, topics []string, ms int64) (map[string]map[int32]int64, error) {
	return map[string]map[int32]int64{"orders": {0: 5, 1: -1}}, nil
}

// An offset of -1 is no position: taken as one, it would delete a commit.
func TestAnIncompleteListingAtADateIsUnread(t *testing.T) {
	parts := []offsets.Partition{{Topic: "orders", Partition: 0}, {Topic: "orders", Partition: 1}}
	got, err := offsetsAfter(context.Background(), halfListed{}, parts, 0)
	if err != nil {
		t.Fatal(err)
	}
	if o, ok := got["orders"][0]; !ok || o != 5 {
		t.Errorf("partition 0: %d %v", o, ok)
	}
	if o, ok := got["orders"][1]; ok {
		t.Errorf("partition 1 kept at %d", o)
	}
}
