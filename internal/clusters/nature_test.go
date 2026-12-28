package clusters

import (
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

// The nature rests on the name and the flag alone, by the patterns Kafka documents: nothing is guessed past them.
func TestTheNatureOfATopicRestsOnDocumentedPatternsOnly(t *testing.T) {
	for _, c := range []struct {
		name     string
		internal bool
		want     string
	}{
		{"orders", false, NatureUser},
		{"__consumer_offsets", true, NatureKafka},
		{"__transaction_state", true, NatureKafka},
		{"__share_group_state", true, NatureKafka},
		{"orders-enricher-orders-store-changelog", false, NatureStreams},
		{"app-KSTREAM-AGGREGATE-STATE-STORE-0000000003-repartition", false, NatureStreams},
		{"orders-KTABLE-FK-JOIN-SUBSCRIPTION-REGISTRATION-0000000006-topic", false, NatureStreams},
		{"orders-KTABLE-FK-JOIN-SUBSCRIPTION-RESPONSE-0000000012-topic", false, NatureStreams},
		{"connect-offsets", false, NatureConnect},
		{"connect-configs", false, NatureConnect},
		{"connect-status", false, NatureConnect},
		{"mm2-offsets.dc1.internal", false, NatureConnect},
		{"mm2-status.dc1.internal", false, NatureConnect},
		{"dc1.checkpoints.internal", false, NatureConnect},
		{"_schemas", false, NatureOther},
		{"_confluent-metrics", false, NatureOther},
		// Not patterns: a suffix .internal alone, a Connect name that Kafka does not impose, a changelog in the middle.
		{"metrics.internal", false, NatureUser},
		{"connect-my-offsets", false, NatureUser},
		{"changelog-orders", false, NatureUser},
		{"mm2-offsets.dc1", false, NatureUser},
	} {
		if got := topicNatureOf(&source.Topic{Name: c.name, Internal: c.internal}); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// The list shows the topics of the users by default, counts the others by nature, finds them by a search, and lists all of them
// on nature=all or internal=true; a nature that is not one is a 400; the topics of another nature are listed alone on request.
func TestTheTopicsListHidesTheTechnicalTopicsAndSaysWhatItHides(t *testing.T) {
	r := newRig(t)
	for _, n := range []string{"orders-enricher-store-changelog", "_schemas", "metrics.internal", "connect-offsets"} {
		if err := r.sim.CreateTopic(sim.TopicSpec{Name: n, Partitions: 1, RF: 3}); err != nil {
			t.Fatal(err)
		}
	}
	r.run(8)
	type page struct {
		Hidden  map[string]int `json:"hidden"`
		Natures map[string]int `json:"natures"`
		Items   []struct {
			Name            string `json:"name"`
			Nature          string `json:"nature"`
			ShownForProblem bool   `json:"shown_for_problem"`
		} `json:"items"`
	}
	names := func(p page) map[string]string {
		m := map[string]string{}
		for _, it := range p.Items {
			m[it.Name] = it.Nature
		}
		return m
	}
	get := func(q string) (page, int) {
		var p page
		status := r.get("/api/v1/clusters/demo/topics?limit=10000"+q, &p)
		return p, status
	}
	def, status := get("")
	if status != 200 {
		t.Fatal(status)
	}
	got := names(def)
	if got["metrics.internal"] != NatureUser || got["orders"] != NatureUser {
		t.Errorf("the topics of the users are listed: %v", got)
	}
	for _, n := range []string{"orders-enricher-store-changelog", "_schemas", "connect-offsets", "__consumer_offsets"} {
		if _, ok := got[n]; ok {
			t.Errorf("%s is listed by default", n)
		}
	}
	if def.Hidden[NatureStreams] != 1 || def.Hidden[NatureOther] != 1 || def.Hidden[NatureConnect] != 1 {
		t.Errorf("hidden: %v", def.Hidden)
	}
	all, _ := get("&nature=all")
	if g := names(all); g["_schemas"] != NatureOther || g["orders-enricher-store-changelog"] != NatureStreams || len(all.Hidden) != 0 {
		t.Errorf("nature=all: %v, hidden %v", g, all.Hidden)
	}
	if old, _ := get("&internal=true"); len(old.Items) != len(all.Items) {
		t.Errorf("internal=true lists %d, nature=all %d", len(old.Items), len(all.Items))
	}
	if only, _ := get("&nature=streams"); len(only.Items) != 1 || only.Items[0].Name != "orders-enricher-store-changelog" || len(only.Hidden) != 0 {
		t.Errorf("nature=streams: %+v", only)
	}
	// A search finds the technical topics too, unless a nature is asked.
	if s, _ := get("&q=schemas"); len(s.Items) != 1 || s.Items[0].Name != "_schemas" {
		t.Errorf("q=schemas: %+v", s.Items)
	}
	if s, _ := get("&q=schemas&nature=user"); len(s.Items) != 0 {
		t.Errorf("q=schemas&nature=user: %+v", s.Items)
	}
	if _, status := get("&nature=weird"); status != 400 {
		t.Errorf("nature=weird: %d", status)
	}
	// The topics of each nature are counted whichever nature is listed, at the other filters (a search among them): the filter by nature
	// reads them from the list itself, and they add up to the topics of the cluster.
	sum := func(m map[string]int) (n int) {
		for _, v := range m {
			n += v
		}
		return
	}
	for _, q := range []string{"", "&nature=all", "&nature=streams", "&internal=true"} {
		if p, _ := get(q); p.Natures[NatureStreams] != 1 || p.Natures[NatureOther] != 1 || p.Natures[NatureConnect] != 1 || p.Natures[NatureUser] < 3 || sum(p.Natures) != len(all.Items) {
			t.Errorf("natures at %q: %v, the cluster lists %d", q, p.Natures, len(all.Items))
		}
	}
	if p, _ := get("&q=connect"); p.Natures[NatureConnect] != 1 || sum(p.Natures) != len(p.Items) {
		t.Errorf("natures of a search: %v, %d listed", p.Natures, len(p.Items))
	}
	// What is hidden is counted with the other filters: a minimum of partitions that none reaches hides nothing.
	if p, _ := get("&min_partitions=500"); len(p.Hidden) != 0 {
		t.Errorf("hidden counts topics that the filters leave out: %v", p.Hidden)
	} else if len(p.Natures) != 0 {
		t.Errorf("natures counts topics that the filters leave out: %v", p.Natures)
	}
}

// A technical topic in trouble stays listed, and says why.
func TestATechnicalTopicInTroubleIsStillListed(t *testing.T) {
	r := filtersRig(t, 24) // kafka-b is down
	var p struct {
		Items []struct {
			Name            string `json:"name"`
			Nature          string `json:"nature"`
			Internal        bool   `json:"internal"`
			UnderReplicated int    `json:"under_replicated"`
			Offline         int    `json:"offline"`
			ShownForProblem bool   `json:"shown_for_problem"`
		} `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics?limit=10000&internal=true", &p); status != 200 {
		t.Fatal(status)
	}
	var troubled string
	for _, it := range p.Items {
		if it.Nature != NatureUser && (it.UnderReplicated > 0 || it.Offline > 0) {
			troubled = it.Name
		}
	}
	if troubled == "" {
		t.Skip("no technical topic in trouble in this scenario")
	}
	if status := r.get("/api/v1/clusters/demo/topics?limit=10000", &p); status != 200 {
		t.Fatal(status)
	}
	for _, it := range p.Items {
		if it.Name == troubled {
			if !it.ShownForProblem {
				t.Errorf("%s: not marked", troubled)
			}
			return
		}
	}
	t.Errorf("%s is hidden though it is in trouble", troubled)
}

// A topic that a Connect cluster declares is of the nature connect and names that cluster; another topic names none.
func TestADeclaredTopicNamesItsConnect(t *testing.T) {
	d := declaredTopicsOf([]config.Connect{{Name: "pay", InternalTopics: config.ConnectInternalTopics{Config: "pay-cfg", Offsets: "pay-off", Status: "pay-st"}}})
	tp := &source.Topic{Name: "pay-off"}
	if got, by := d.natureOf(tp), d.declaredBy("pay-off"); got != NatureConnect || by != "pay" {
		t.Errorf("declared topic: nature %s, by %q", got, by)
	}
	if by := d.declaredBy("orders"); by != "" {
		t.Errorf("another topic: by %q, want none", by)
	}
}
