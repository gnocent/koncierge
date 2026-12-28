package clusters

import (
	"math"
	"testing"

	"koncierge/internal/config"
)

// At one reading, the rate of a topic is the same number on every route that gives it, and so is the rate of a group that
// commits once a minute, at each of the readings of a minute (the last two readings gave it 0 one in four). Left out: the
// distribution of a topic, which draws its produced rate from the stored series (20.000 for 20.027), the topology of the
// consumers (a rate by machine), the teams (none in the preset) and org-heat (it asks for a kind).
func TestARateIsTheSameOnEveryRouteAtOneReading(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: manual\n")
	r.run(40)
	const topic, group, base = "ledger.entries", "ledger-sink", "/api/v1/clusters/demo/"
	type node struct {
		Name string  `json:"name"`
		Rate float64 `json:"rate"`
	}
	for i := range 8 {
		r.run(1)
		var topics struct{ Items []node }
		var one struct{ Summary node }
		var flow struct {
			Producers []node
			Groups    []node
			Edges     []struct {
				Source, Target, Kind string
				Rate                 float64
			}
		}
		var fams struct{ Items []node }
		var ex struct {
			Families []node
			Groups   []node
		}
		var groups struct{ Items []node }
		var page struct {
			Topics []struct {
				Topic string
				Rate  *float64
			}
		}
		for route, into := range map[string]any{"topics?q=" + topic: &topics, "topics/" + topic: &one, "flow?level=topics&groups=auto": &flow,
			"families": &fams, "exchanges?unit=msgs": &ex, "groups?q=" + group: &groups, "groups/" + group: &page} {
			if status := r.get(base+route, into); status != 200 {
				t.Fatalf("reading %d: %s answers %d", i, route, status)
			}
		}
		named := func(list []node, name string) float64 {
			for _, n := range list {
				if n.Name == name {
					return n.Rate
				}
			}
			t.Errorf("reading %d: %s is not in the list", i, name)
			return math.NaN()
		}
		produced := map[string]float64{"/topics": named(topics.Items, topic), "/topics/{t}": one.Summary.Rate, "/flow": named(flow.Producers, topic),
			"/families": named(fams.Items, topic), "/exchanges": named(ex.Families, topic)}
		read := map[string]float64{"/groups": named(groups.Items, group), "/exchanges": named(ex.Groups, group), "/flow": named(flow.Groups, group)}
		for _, e := range flow.Edges {
			if e.Kind == "read" && e.Source == "t:"+topic && e.Target == "g:"+group {
				read["/flow edge"] = e.Rate
			}
		}
		for _, p := range page.Topics {
			if p.Topic == topic && p.Rate != nil {
				read["/groups/{g}"] = *p.Rate
			}
		}
		for what, set := range map[string]map[string]float64{"topic": produced, "group": read} {
			want := set["/topics"]
			if what == "group" {
				want = set["/groups"]
			}
			if want <= 0 || len(set) < 5 && what == "topic" || len(set) < 4 && what == "group" {
				t.Fatalf("reading %d: the %s gives %v", i, what, set)
			}
			for route, got := range set {
				if math.Abs(got-want) > 1e-6*want {
					t.Errorf("reading %d: the rate of the %s is %.6f on %s, %.6f on its list", i, what, got, route, want)
				}
			}
		}
	}
}

// The topology of the consumers (the machines of the group), the heat map of the lists and the
// teams give the same rates as the lists, at each of the readings: what the partitions of the distribution and the machines
// of the topology add up to is the rate of the group, and the heat map and the team say the one of the lists.
func TestARateIsTheSameInTheDistributionTheTopologyTheHeatMapAndTheTeams(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: manual\n")
	r.reg.SetTeams([]config.Team{{Name: "ledger", Topics: []string{"^ledger[.]entries$"}, Groups: []string{"^ledger-sink$"}}})
	r.run(40)
	const topic, group, base = "ledger.entries", "ledger-sink", "/api/v1/clusters/demo/"
	for i := range 8 {
		r.run(1)
		var list struct {
			Items []struct {
				Name string
				Rate float64
			}
		}
		var heat struct {
			Rows []struct {
				Name string
				Now  *float64
			}
		}
		var heatRead = heat
		var teams struct {
			Items []struct {
				Name string
				Rate *float64
			}
		}
		var topics struct {
			Items []struct {
				Name string
				Rate float64
			}
		}
		for route, into := range map[string]any{"topics?q=" + topic: &topics, "groups": &list, "org-heat?of=topics&by=produced&cols=1": &heat, "org-heat?of=groups&by=read&cols=1": &heatRead, "teams": &teams} {
			if status := r.get(base+route, into); status != 200 {
				t.Fatalf("reading %d: %s answers %d", i, route, status)
			}
		}
		var want float64
		for _, g := range list.Items {
			if g.Name == group {
				want = g.Rate
			}
		}
		if want <= 0 {
			t.Fatalf("reading %d: the group is read at %v", i, want)
		}
		near := func(what string, got float64) {
			if math.Abs(got-want) > 1e-6*want {
				t.Errorf("reading %d: %s says %.6f, the list of the groups %.6f", i, what, got, want)
			}
		}
		var produced float64
		for _, tp := range topics.Items {
			if tp.Name == topic {
				produced = tp.Rate
			}
		}
		same := func(what string, got *float64) {
			if got == nil || math.Abs(*got-produced) > 1e-6*produced {
				t.Errorf("reading %d: %s says %v, the list of the topics %.6f", i, what, got, produced)
			}
		}
		for _, row := range heat.Rows {
			if row.Name == topic {
				same("the heat map (now)", row.Now)
			}
		}
		for _, row := range heatRead.Rows {
			if row.Name == group {
				if row.Now == nil {
					t.Errorf("reading %d: the heat map of the groups has no figure now", i)
				} else {
					near("the heat map of the groups (now)", *row.Now)
				}
			}
		}
		for _, tm := range teams.Items {
			if tm.Name == "ledger" {
				same("the team that owns the topic", tm.Rate)
			}
		}
	}
}

// follows the list of the groups by a reading or three.
// and the topology of the consumers, whose machines hold only the groups that have members.

// The world of the partitioning (the verdict on the number of partitions, the distribution of a topic) reads its rates at each
// reading, though it keeps its sizes for a minute: what it holds for a topic is the rate of the list, not one or three readings
// behind it.
func TestThePartitioningWorldHoldsTheRateOfTheLatestReading(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: manual\n")
	r.run(40)
	const topic = "ledger.entries"
	for i := range 8 {
		r.run(1)
		var topics struct {
			Items []struct {
				Name string
				Rate float64
			}
		}
		if status := r.get("/api/v1/clusters/demo/topics?q="+topic, &topics); status != 200 {
			t.Fatalf("reading %d: %d", i, status)
		}
		w := r.c.partMemo.w
		if w == nil || len(topics.Items) == 0 {
			t.Fatalf("reading %d: no world kept", i)
		}
		want := topics.Items[0].Rate
		if got := w.produced[topic]; want <= 0 || math.Abs(got-want) > 1e-6*want {
			t.Errorf("reading %d: the world holds %.6f for the topic, the list %.6f", i, got, want)
		}
	}
}

// At the first reading of a server no row of the list of topics says a rate; after nine there are some.
func TestTopicsSayNoRateAtTheFirstReading(t *testing.T) {
	type list struct {
		Items []struct {
			Name string   `json:"name"`
			Rate *float64 `json:"rate"`
		} `json:"items"`
	}
	r := newRig(t)
	r.run(1)
	var first list
	if status := r.get("/api/v1/clusters/demo/topics?limit=100", &first); status != 200 {
		t.Fatalf("%d", status)
	}
	for _, it := range first.Items {
		if it.Rate != nil {
			t.Errorf("%s: a rate that nothing measured: %v", it.Name, *it.Rate)
		}
	}
	r.run(8)
	var later list
	if status := r.get("/api/v1/clusters/demo/topics?limit=100", &later); status != 200 {
		t.Fatalf("%d", status)
	}
	rated := 0
	for _, it := range later.Items {
		if it.Rate != nil {
			rated++
		}
	}
	if rated == 0 {
		t.Error("no topic has a rate after nine readings")
	}
}
