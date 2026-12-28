package clusters

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// The search of the list keeps a group that reads a topic of this name, and a brief list counts the topics it cuts.
func TestGroupListFindsByTopicAndCutsTheTopics(t *testing.T) {
	r := newRig(t)
	r.run(8)
	all, _ := r.groupList(t, "")
	var reader, topic string
	for _, o := range all.Items {
		for _, tp := range o.Topics {
			if !strings.Contains(strings.ToLower(o.Name), tp) {
				reader, topic = o.Name, tp
			}
		}
	}
	found, s := r.groupList(t, "&q="+strings.ToUpper(topic))
	if _, ok := byGroupName(found)[reader]; s != 200 || !ok {
		t.Fatalf("q=%s: status %d, %s is not kept", topic, s, reader)
	}
	for _, o := range found.Items {
		if !strings.Contains(o.Name, topic) && !slices.ContainsFunc(o.Topics, func(tp string) bool { return strings.Contains(tp, topic) }) {
			t.Errorf("q=%s keeps %s, topics %v", topic, o.Name, o.Topics)
		}
	}
	for _, o := range all.Items {
		if o.TopicsTotal != nil {
			t.Errorf("%s: topics_total without brief", o.Name)
		}
	}

	big := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: large\n    collect: {consumer_offsets: true}\n")
	big.run(4)
	full, _ := big.groupList(t, "&sort=topics&desc=true")
	cut, _ := big.groupList(t, "&sort=topics&desc=true&brief=true")
	want, got := full.Items[0], cut.Items[0]
	if len(want.Topics) <= laggingTopics {
		t.Fatalf("no group reads more than %d topics: %d", laggingTopics, len(want.Topics))
	}
	if got.Name != want.Name || !slices.Equal(got.Topics, want.Topics[:laggingTopics]) || got.TopicsTotal == nil || *got.TopicsTotal != len(want.Topics) {
		t.Errorf("brief: %s %v total %v, want %s with %d topics", got.Name, got.Topics, got.TopicsTotal, want.Name, len(want.Topics))
	}
}

// The list says what is produced for a group and what was lost, live; at a date it gives the age of the oldest unread
// message, and no loss.
func TestGroupListGivesTheAgeAtADate(t *testing.T) {
	r := newRig(t)
	r.run(48)
	live, _ := r.groupList(t, "")
	g := byGroupName(live)["clickstream-agg"]
	if g.Behind == nil || g.Produced == nil || *g.Produced <= 0 || g.RateUnknown || g.Lost == nil {
		t.Errorf("live: behind %v produced %v rate unknown %v lost %v", g.Behind, g.Produced, g.RateUnknown, g.Lost)
	}
	past, s := r.groupList(t, fmt.Sprintf("&sort=behind&desc=true&at=%d", r.clk.Now().Add(-2*time.Minute).UnixMilli()))
	g = byGroupName(past)["clickstream-agg"]
	if s != 200 || g.Behind == nil || g.Behind.Age() <= 0 {
		t.Errorf("at a date: status %d behind %+v", s, g.Behind)
	}
	if g.Lost != nil || g.RetentionLeft != nil {
		t.Errorf("at a date: lost %v retention %v", g.Lost, g.RetentionLeft)
	}
}
