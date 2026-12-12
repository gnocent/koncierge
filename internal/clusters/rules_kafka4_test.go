package clusters

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/series"
	"koncierge/internal/sim"
)

// The preset kafka4 played through the collection and the rules, as a replay does: a slice of 5
// minutes at a time, from the start of the cluster. It is the proof that the drops and the peak the
// simulator plans are what the relative rules of the test server find, and nothing else.
const kafka4Rules = "clusters:\n  - id: demo\n    name: Demo\n    sim: kafka4\nalerts:\n  rules:\n" +
	`    - {name: chute-production, metric: topic.produced, vs: 1d, op: "<", value: -50, floor: 10, for: 10m, match: '^prod\.'}` + "\n" +
	`    - {name: pic-trafic, metric: topic.produced, vs: 1h, op: ">", value: 100, for: 5m, match: '^web\.'}` + "\n"

// crossed gives the objects of the problem of a rule at this reading, by name.
func (r *rig) crossed(rule string) []string {
	r.t.Helper()
	issues, _, err := r.c.liveIssues(r.ctx)
	if err != nil {
		r.t.Fatal(err)
	}
	var out []string
	for _, is := range issues {
		if is.Kind == diag.KindRuleCrossed && is.Subject == rule {
			for _, it := range is.Items {
				out = append(out, it.Name)
			}
		}
	}
	slices.Sort(out)
	return out
}

// replay plays the cluster a slice at a time up to `until` after its start and gives, for each rule,
// the objects that cross it at each slice (the date being counted from the start).
func (r *rig) replay(until time.Duration, rules ...string) map[string]map[time.Duration][]string {
	r.t.Helper()
	got := map[string]map[time.Duration][]string{}
	for _, name := range rules {
		got[name] = map[time.Duration][]string{}
	}
	for after := time.Duration(0); after <= until; after += 5 * time.Minute {
		r.c.coll.CollectTopology(r.ctx)
		r.c.coll.CollectOffsets(r.ctx)
		r.c.coll.Flush(r.ctx)
		for _, name := range rules {
			if names := r.crossed(name); len(names) > 0 {
				got[name][after] = names
			}
		}
		r.clk.Advance(5 * time.Minute)
	}
	return got
}

// expectedCrossings gives, for each slice of the replay, the topic the episodes of a kind put in a
// rule. The value is that of the slice that is over (5 to 10 minutes late) and the rule has to
// hold for its duration before it is a problem, and to stop holding for as long before it is over:
// a problem is up from `lead` after the start of the episode (if it lasts that long) to `tail`
// after its end.
func expectedCrossings(kind string, until, lead, tail time.Duration, skip ...string) map[time.Duration]string {
	out := map[time.Duration]string{}
	for _, e := range sim.Kafka4Episodes {
		if e.Kind != kind || slices.Contains(skip, e.Topic) || e.To+tail > until {
			continue
		}
		for at := e.From + lead; at <= e.To+tail; at += 5 * time.Minute {
			out[at] = e.Topic
		}
	}
	return out
}

// compareCrossings says what differs between the objects a rule crossed at each slice and the
// plan: one object, the topic of the episode, at the slices of the episode and at no other.
func compareCrossings(t *testing.T, rule string, got map[time.Duration][]string, want map[time.Duration]string) {
	t.Helper()
	var bad []string
	for at, topic := range want {
		if g := got[at]; !slices.Equal(g, []string{topic}) {
			bad = append(bad, fmt.Sprintf("%v: %v, want %s", at, g, topic))
		}
	}
	for at, g := range got {
		if _, ok := want[at]; !ok {
			bad = append(bad, fmt.Sprintf("%v: %v, want nothing", at, g))
		}
	}
	if len(want) == 0 {
		t.Errorf("%s: no episode to find", rule)
	}
	slices.Sort(bad)
	if len(bad) > 0 {
		t.Errorf("%s: %d slices differ from the plan, from %s", rule, len(bad), strings.Join(bad[:min(len(bad), 6)], "; "))
	}
}

// The drops of the production that the preset plans against the day before raise chute-production
// while they last and let it go after; the drop of a topic under the floor, the day that has no
// reference, the hole of a series and the return to normal after a drop raise nothing; the peaks of
// web.pages raise the rule on the hour before, and only them. The value being that of the slice that
// is over, the problem comes 20 minutes after the start of a drop (10 minutes late, 10 minutes of
// duration) and goes 15 minutes after its end; the peak rule, of 5 minutes, 15 and 10.
func TestTheRelativeRulesFindTheEpisodesOfThePresetKafka4(t *testing.T) {
	r := rigRules(t, kafka4Rules)
	const until = 79 * time.Hour
	got := r.replay(until, "chute-production", "pic-trafic")
	// prod.audit falls too, under the floor: the rule ignores it. The long drop of prod.stocks is
	// still there when the replay of the test server ends, 72 hours in.
	compareCrossings(t, "chute-production", got["chute-production"], expectedCrossings("drop", until, 20*time.Minute, 15*time.Minute, "prod.audit"))
	if names := got["chute-production"][72*time.Hour]; !slices.Equal(names, []string{"prod.stocks"}) {
		t.Errorf("at 72h: %v, want prod.stocks", names)
	}
	// The hole is in the series: nothing of prod.referentiel while it is away, a measure before and after.
	start := t0.Unix()
	at := func(d time.Duration) int64 { return start + int64(d/time.Second) }
	slots := []int64{at(sim.Kafka4Gap.From - 5*time.Minute), at(sim.Kafka4Gap.From + 10*time.Minute), at(sim.Kafka4Gap.To - 5*time.Minute), at(sim.Kafka4Gap.To)}
	row, err := r.c.coll.SlotValues(r.ctx, collector.KindTopicEnd, []string{sim.Kafka4Gap.Topic}, slots)
	if err != nil {
		t.Fatal(err)
	}
	if v := row[sim.Kafka4Gap.Topic]; len(v) != 4 || v[0] == series.Missing || v[1] != series.Missing || v[2] != series.Missing || v[3] == series.Missing {
		t.Errorf("the series of %s around its hole: %v", sim.Kafka4Gap.Topic, v)
	}
	compareCrossings(t, "pic-trafic", got["pic-trafic"], expectedCrossings("peak", until, 15*time.Minute, 10*time.Minute))
}

// The route of the rules says that a rule is relative: its reference and its floor, which an
// absolute rule has not.
func TestTheRouteOfTheRulesGivesTheReferenceAndTheFloor(t *testing.T) {
	r := rigRules(t, kafka4Rules+`    - {name: absolute, metric: topic.bytes, op: ">", value: 1000}`+"\n")
	var out struct {
		Items []ruleOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/rules", &out); status != 200 || len(out.Items) != 3 {
		t.Fatalf("%d %+v", status, out.Items)
	}
	chute, pic, abs := out.Items[0], out.Items[1], out.Items[2]
	if chute.Vs != "1d" || chute.Floor != 10 || chute.Value != -50 || chute.Unit != "messages/s" {
		t.Errorf("%+v", chute)
	}
	if pic.Vs != "1h" || pic.Floor != 0 {
		t.Errorf("%+v", pic)
	}
	if abs.Vs != "" || abs.Floor != 0 {
		t.Errorf("%+v", abs)
	}
	status, body := r.rawGet("/api/v1/clusters/demo/rules")
	if status != 200 || strings.Count(string(body), `"vs"`) != 2 || strings.Count(string(body), `"floor"`) != 1 {
		t.Errorf("vs and floor are only for the relative rules: %s", body)
	}
}
