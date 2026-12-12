package clusters

import (
	"cmp"
	"context"
	"fmt"
	"slices"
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
