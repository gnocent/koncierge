package clusters

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/source"
)

func unthrottleAfter(t *testing.T, p planIn) unthrottleView {
	t.Helper()
	var v unthrottleView
	if err := json.Unmarshal(p.After, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// defaultOnly says that a broker holds its rate only through the value that the cluster sets for every broker.
type defaultOnly struct{ source.Source }

func (d defaultOnly) BrokerConfig(ctx context.Context, id int32) ([]source.ConfigEntry, error) {
	e, err := d.Source.BrokerConfig(ctx, id)
	for i := range e {
		if slices.Contains(source.ThrottleKeys[:2], e[i].Key) {
			e[i].Source = source.ConfigDynamicDefault
		}
	}
	return e, err
}

func throttleSome(t *testing.T, r *rig) string {
	t.Helper()
	r.c.coll.CollectTopology(r.ctx)
	name := r.topology().Topics[0].Name
	if err := r.sim.ThrottleBrokers(r.ctx, []int32{1, 2}, 5_000_000); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.ThrottleTopics(r.ctx, map[string]source.TopicThrottle{name: {Leader: "*", Follower: "0:1"}}); err != nil {
		t.Fatal(err)
	}
	return name
}

// The preview reads the throttles live, lists what it removes, validates it without writing and takes a value that changed
// as a new plan.
func TestTheUnthrottlePreviewReadsTheClusterAndStaysBoundToWhatItRead(t *testing.T) {
	r := rigWith(t, openCluster)
	name := throttleSome(t, r)
	body := actionBody{Kind: actUnthrottle, Topics: []string{name, "gone.topic"}, Brokers: []int32{1, 2, 3}}
	p := r.plan(body)
	v := unthrottleAfter(t, p)
	if len(p.Blockers) != 0 || p.Destructive || len(v.Topics) != 1 || v.Topics[0].Leader != "*" || len(v.Brokers) != 2 || v.Clean != 1 || v.Gone != 1 || !p.warnedBy("unthrottle_changed") {
		t.Fatalf("%+v %+v", p, v)
	}
	if p.Validated == nil {
		t.Errorf("not validated: %+v", p.Warnings)
	}
	if err := r.sim.ThrottleBrokers(r.ctx, []int32{1}, 7_000_000); err != nil {
		t.Fatal(err)
	}
	if q := r.plan(body); q.Fingerprint == p.Fingerprint {
		t.Error("a value that changed left the plan as it was")
	}
}

// Nothing throttled, a broker with only the default of the cluster, a body that names nothing or too much.
func TestTheUnthrottleSaysWhatIsLeftAndWhatIsNothing(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	name := r.topology().Topics[0].Name
	if p := r.plan(actionBody{Kind: actUnthrottle, Topics: []string{name}, Brokers: []int32{1}}); !p.blockedBy("nothing_throttled") {
		t.Errorf("%+v", p.Blockers)
	}
	r.sim.ThrottleBrokers(r.ctx, []int32{1, 2}, 5_000_000)
	r.c.src = defaultOnly{r.c.src}
	p := r.plan(actionBody{Kind: actUnthrottle, Brokers: []int32{1, 2}})
	v := unthrottleAfter(t, p)
	if len(v.Brokers) != 0 || len(v.Default) != 2 || !p.blockedBy("nothing_throttled") || !p.warnedBy("unthrottle_default") {
		t.Errorf("%+v %+v %+v", v, p.Blockers, p.Warnings)
	}
	many := make([]string, maxUnthrottle+1)
	for i := range many {
		many[i] = "t" + strings.Repeat("x", i%5) + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	for name, b := range map[string]actionBody{
		"none":     {Kind: actUnthrottle},
		"too many": {Kind: actUnthrottle, Topics: many},
		"twice":    {Kind: actUnthrottle, Topics: []string{"a", "a"}},
		"job":      {Kind: actUnthrottle, Topics: []string{"a"}, Job: 3},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", b); status != 400 {
			t.Errorf("%s: %d %.200s", name, status, out)
		}
	}
}

// withDefaultBehind gives a broker its own rate and, behind it, the one that the cluster sets for every broker.
type withDefaultBehind struct{ source.Source }

func (d withDefaultBehind) BrokerConfig(ctx context.Context, id int32) ([]source.ConfigEntry, error) {
	e, err := d.Source.BrokerConfig(ctx, id)
	for i := range e {
		if slices.Contains(source.ThrottleKeys[:2], e[i].Key) && e[i].Value != "" {
			e[i].Synonyms = []source.ConfigSynonym{
				{Name: e[i].Key, Value: e[i].Value, Source: "DYNAMIC_BROKER_CONFIG"},
				{Name: e[i].Key, Value: "9000000", Source: source.ConfigDynamicDefault},
			}
		}
	}
	return e, err
}

// A rate of its own over the default of the cluster: the removal takes the own rate and says the default stays.
func TestTheUnthrottleSaysTheDefaultThatStaysBehindAnOwnRate(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	r.sim.ThrottleBrokers(r.ctx, []int32{1}, 5_000_000)
	r.c.src = withDefaultBehind{r.c.src}
	p := r.plan(actionBody{Kind: actUnthrottle, Brokers: []int32{1}})
	v := unthrottleAfter(t, p)
	if len(v.Brokers) != 1 || len(v.Default) != 1 || v.Default[0].Leader != "9000000" || !p.warnedBy("unthrottle_default") {
		t.Errorf("%+v %+v", v, p.Warnings)
	}
}

// Without the reassignments read, the preview does not stay silent about the copies that the removal would stop slowing.
func TestTheUnthrottleWarnsWhenTheReassignmentsWereNotRead(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	r.sim.ThrottleBrokers(r.ctx, []int32{1}, 5_000_000)
	r.c.src = topoStale{Source: r.c.src, unread: true}
	if p := r.plan(actionBody{Kind: actUnthrottle, Brokers: []int32{1}}); !p.warnedBy("unthrottle_moves_unread") {
		t.Errorf("%+v", p.Warnings)
	}
}
