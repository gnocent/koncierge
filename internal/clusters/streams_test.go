package clusters

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/diag"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/streams"
)

// lagsOf gives the lags of the groups on the topics they have positions on, as the pages of the
// groups hold them.
func lagsOf(sample *source.OffsetsSample) []diag.GroupLag {
	lags := []diag.GroupLag{}
	for group, topics := range sample.Commits {
		for topic, parts := range topics {
			var lag int64
			for p, commit := range parts {
				lag += max(0, sample.End[topic][p]-commit)
			}
			lags = append(lags, diag.GroupLag{Group: group, Topic: topic, Lag: lag})
		}
	}
	return lags
}

func simView(t *testing.T, preset string) (*source.Topology, *source.OffsetsSample) {
	t.Helper()
	c, err := sim.New(preset, clock.NewManual(time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	topo, err := c.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	sample, err := c.Offsets(context.Background(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return topo, sample
}

// The preset streams gives the applications of the screen: a certain one of two sub-topologies
// and three stores, a certain one without repartition, an emptied one known by its name, and a
// second reader of the repartition.
func TestStreamsInputOfThePreset(t *testing.T) {
	topo, sample := simView(t, "streams")
	apps := streams.Deduce(streamsInput(topo, sample, lagsOf(sample)))
	byName := map[string]streams.Application{}
	for _, a := range apps {
		byName[a.Name] = a
	}
	if len(apps) != 3 {
		t.Fatalf("applications = %d: %+v", len(apps), apps)
	}
	o := byName["orders-enricher"]
	if o.Confidence != streams.Certain || len(o.Subtopologies) != 2 || len(o.Stores) != 3 || len(o.Sources) != 3 || !o.LagKnown || o.Lag <= 0 {
		t.Errorf("orders-enricher = %+v", o)
	}
	if len(o.Anomalies) != 1 || o.Anomalies[0].Group != "orders-enricher-canary" {
		t.Errorf("anomalies = %+v", o.Anomalies)
	}
	if f := byName["fraud-scoring-stream"]; f.Confidence != streams.Certain || len(f.Subtopologies) != 1 || len(f.Stores) != 1 {
		t.Errorf("fraud = %+v", f)
	}
	l := byName["legacy-billing-sync"]
	if l.Confidence != streams.Probable || l.State != "Empty" || len(l.Stores) != 1 || l.Lag <= 0 {
		t.Errorf("legacy = %+v", l)
	}
	for name, a := range byName {
		if a.WrittenSeen {
			t.Errorf("%s: no producer is attributed, nothing can be seen written", name)
		}
	}
	// The other presets have none.
	for _, preset := range []string{"small", "demo"} {
		topo, sample := simView(t, preset)
		if apps := streams.Deduce(streamsInput(topo, sample, lagsOf(sample))); len(apps) != 0 {
			t.Errorf("%s: %d applications", preset, len(apps))
		}
	}
}

// streamsBudget is what the deduction may take on a cluster of 100,000 partitions.
const streamsBudget = time.Second

// The cost of the deduction follows the size of the cluster, not the product of its groups and
// its topics: on the preset large (25,000 topics, 2,000 groups), with and without a few
// thousand applications added to it.
func TestStreamsCostOnLarge(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the preset large")
	}
	topo, sample := simView(t, "large")
	lags := lagsOf(sample)
	start := time.Now()
	in := streamsInput(topo, sample, lags)
	apps := streams.Deduce(in)
	took := time.Since(start)
	t.Logf("large: %d topics, %d groups, %d lags: %d applications in %v", len(in.Topics), len(in.Groups), len(in.Lags), len(apps), took)
	if took > streamsBudget {
		t.Errorf("deduction on large took %v (budget %v)", took, streamsBudget)
	}

	// Two thousand applications of three repartitions and three changelogs, each reading a topic.
	const added = 2000
	for i := 0; i < added; i++ {
		app := fmt.Sprintf("app-%04d", i)
		g := streams.Group{Name: app, State: "Stable", ProtocolType: "consumer", Protocol: "stream", Members: 2, Reads: []string{in.Topics[i].Name}}
		for k := 0; k < 3; k++ {
			rep, clog := fmt.Sprintf("%s-agg%d-repartition", app, k), fmt.Sprintf("%s-agg%d-changelog", app, k)
			in.Topics = append(in.Topics, streams.Topic{Name: rep, Partitions: 6}, streams.Topic{Name: clog, Partitions: 6})
			g.Reads = append(g.Reads, rep)
			in.Lags = append(in.Lags, streams.Lag{Group: app, Topic: rep, Lag: int64(k)})
		}
		in.Groups = append(in.Groups, g)
	}
	start = time.Now()
	apps = streams.Deduce(in)
	took = time.Since(start)
	t.Logf("with %d more applications: %d applications in %v", added, len(apps), took)
	if len(apps) < added {
		t.Errorf("applications = %d, at least %d expected", len(apps), added)
	}
	if took > streamsBudget {
		t.Errorf("deduction with %d applications took %v (budget %v)", added, took, streamsBudget)
	}
	if !slices.IsSortedFunc(apps, func(a, b streams.Application) int { return cmp.Compare(a.Name, b.Name) }) {
		t.Error("applications are not sorted")
	}
}

func paceInput() (streams.Input, diag.Input) {
	const cur, old = "app-KSTREAM-AGGREGATE-0000000009-repartition", "app-KSTREAM-AGGREGATE-0000000004-repartition"
	si := streams.Input{
		Topics:    []streams.Topic{{Name: "a", Partitions: 1}, {Name: "b", Partitions: 1}, {Name: cur, Partitions: 1}, {Name: old, Partitions: 1}},
		Groups:    []streams.Group{{Name: "app", ProtocolType: "consumer", Protocol: "stream", Reads: []string{"a", "b", cur, old}}},
		LagsKnown: true,
	}
	behind := func(ms int64) *diag.Behind { return &diag.Behind{Lo: ms, Hi: ms, Est: ms} }
	in := diag.Input{
		Lags: []diag.GroupLag{
			{Group: "app", Topic: "a", Rate: 10, Behind: behind(1000)},
			{Group: "app", Topic: "b", Rate: 5},
			{Group: "app", Topic: cur, Rate: 100, Behind: behind(3000)},
			{Group: "app", Topic: old, Rate: 100, Behind: behind(9_000_000)},
		},
		Rates: map[string]float64{"a": 20, "b": 0, cur: 50},
	}
	return si, in
}

// The age of an application is that of its worst topic, the abandoned ones left out; its speeds are those of its sources,
// and a source that is not measured leaves the sum unknown.
func TestStreamsPaceLeavesOutTheAbandonedAndTheRepartitions(t *testing.T) {
	si, in := paceInput()
	si.Abandoned = map[string]bool{"app-KSTREAM-AGGREGATE-0000000004-repartition": true}
	apps := streams.Deduce(si)
	streamsPace(apps, in, true)
	a := apps[0]
	if a.BehindMs == nil || *a.BehindMs != 3000 || a.Read == nil || *a.Read != 15 || a.Produced == nil || *a.Produced != 20 {
		t.Fatalf("pace: %v %v %v", a.BehindMs, a.Read, a.Produced)
	}
	if a.Sources[1].BehindMs != nil {
		t.Errorf("an age not dated: %v", *a.Sources[1].BehindMs)
	}
	in.RateUnknown = map[string]bool{"b": true}
	apps = streams.Deduce(si)
	streamsPace(apps, in, true)
	if a := apps[0]; a.Produced != nil || a.Sources[1].Produced != nil || a.Read == nil {
		t.Fatalf("a source not measured: %+v", a)
	}
}

// Where the abandoned are not judged, only the sources are dated: a repartition may be one left behind.
func TestStreamsPaceAtADateDatesTheSourcesOnly(t *testing.T) {
	si, in := paceInput()
	apps := streams.Deduce(si)
	streamsPace(apps, in, false)
	a := apps[0]
	if a.BehindMs == nil || *a.BehindMs != 1000 {
		t.Fatalf("age: %v", a.BehindMs)
	}
	for _, r := range a.Repartitions {
		if r.BehindMs != nil {
			t.Errorf("repartition dated: %+v", r)
		}
	}
}

// lateView is a live view of one application reading a and b, with the repartition of its topology and an old one
// that no member holds; the lags are those given.
func lateView(state string, lags ...diag.GroupLag) streams.Application {
	const cur, old = "app-KSTREAM-AGGREGATE-0000000009-repartition", "app-KSTREAM-AGGREGATE-0000000004-repartition"
	topo := &source.Topology{
		Topics: []source.Topic{{Name: "a"}, {Name: "b"}, {Name: cur}, {Name: old}},
		Groups: []source.Group{{Name: "app", State: state, ProtocolType: "consumer", Protocol: "stream",
			Members: []source.Member{{ID: "m", Assigned: map[string][]int32{"a": {0}, "b": {0}, cur: {0}}}}}},
	}
	for i := range lags {
		lags[i].Group = "app"
		lags[i].Topic = map[string]string{"cur": cur, "old": old, "a": "a", "b": "b"}[lags[i].Topic]
	}
	return streamsFrom(&view{Live: true, Topology: topo}, diag.Input{Lags: lags}, map[string]bool{}, nil)[0]
}

func aged(topic string, lag, ms int64) diag.GroupLag {
	l := diag.GroupLag{Topic: topic, Lag: lag}
	if ms >= 0 {
		l.Behind = &diag.Behind{Lo: ms, Hi: ms, Est: ms}
	}
	return l
}

// A late topic without an age leaves the delay not judged: the age of the others is not that of the application, unless
// it is already late enough to be said.
func TestStreamsALateTopicWithoutAnAgeIsNotJudgedHealthy(t *testing.T) {
	a := lateView("Stable", aged("a", 2_000_000, -1), aged("b", 0, 0))
	if a.BehindMs != nil || a.BehindJudged {
		t.Fatalf("not judged: %v %v", a.BehindMs, a.BehindJudged)
	}
	a = lateView("Stable", aged("a", 2_000_000, -1), aged("b", 9, 90_000))
	if a.BehindMs == nil || *a.BehindMs != 90_000 || !a.BehindJudged {
		t.Fatalf("late anyway: %v %v", a.BehindMs, a.BehindJudged)
	}
	a = lateView("Stable", aged("a", 0, -1), aged("b", 9, 1000))
	if a.BehindMs == nil || *a.BehindMs != 1000 || !a.BehindJudged {
		t.Fatalf("nothing waits on the undated one: %v %v", a.BehindMs, a.BehindJudged)
	}
}

// A repartition that no member holds, or of a group that cannot be judged, may be one left behind: it is not dated.
func TestStreamsARepartitionThatMayBeLeftBehindIsNotDated(t *testing.T) {
	ages := func(a streams.Application) (cur, old *int64) {
		for _, r := range a.Repartitions {
			if strings.HasSuffix(r.Topic, "09-repartition") {
				cur = r.BehindMs
			} else {
				old = r.BehindMs
			}
		}
		return cur, old
	}
	lags := func() []diag.GroupLag {
		return []diag.GroupLag{aged("a", 0, 0), aged("cur", 9, 90_000), aged("old", 9, 9_000_000)}
	}
	a := lateView("Stable", lags()...)
	if cur, old := ages(a); cur == nil || *cur != 90_000 || old != nil || *a.BehindMs != 90_000 {
		t.Fatalf("held by no member: %v %v %v", cur, old, a.BehindMs)
	}
	a = lateView("PreparingRebalance", lags()...)
	if cur, old := ages(a); cur != nil || old != nil || a.BehindMs != nil || a.BehindJudged {
		t.Fatalf("rebalancing: %v %v %v", cur, old, a.BehindMs)
	}
}

// Without an application nothing of the lags of the cluster is indexed.
func TestStreamsPaceIndexesNothingWithoutAnApplication(t *testing.T) {
	in := diag.Input{Lags: make([]diag.GroupLag, 1000)}
	for i := range in.Lags {
		in.Lags[i] = diag.GroupLag{Group: fmt.Sprint(i), Topic: "t"}
	}
	if n := testing.AllocsPerRun(5, func() { streamsPace(nil, in, true) }); n != 0 {
		t.Fatalf("%v allocations", n)
	}
}
