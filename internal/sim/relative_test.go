package sim

import (
	"math"
	"testing"
	"time"
)

// sumEnds is the total of the end offsets of a topic, false for a topic that the cluster does not have.
func sumEnds(t *testing.T, c *Cluster, topic string) (int64, bool) {
	t.Helper()
	ends, ok := sample(t, c).End[topic]
	var sum int64
	for _, e := range ends {
		sum += e
	}
	return sum, ok
}

// The episodes are planned on the steps of the rhythm, in date order, on topics of the rhythm, and
// a topic is in one episode at a time; a drop is one of more than half of the production.
func TestKafka4EpisodesAreWellFormed(t *testing.T) {
	topics := map[string]bool{}
	for _, kt := range Kafka4Topics {
		topics[kt.Name] = true
	}
	var last time.Duration
	for i, e := range Kafka4Episodes {
		if !topics[e.Topic] {
			t.Errorf("episode %d: unknown topic %s", i, e.Topic)
		}
		if e.From < last || e.To <= e.From || e.From%rhythmStep != 0 || e.To%rhythmStep != 0 {
			t.Errorf("episode %d: %v to %v", i, e.From, e.To)
		}
		last = e.From
		if (e.Kind == "drop") != (e.Factor < 0.5) || (e.Kind == "peak") != (e.Factor > 2) {
			t.Errorf("episode %d: a %s of factor %g", i, e.Kind, e.Factor)
		}
		for j, o := range Kafka4Episodes[:i] {
			if o.Topic == e.Topic && e.From < o.To {
				t.Errorf("episodes %d and %d overlap on %s", j, i, e.Topic)
			}
		}
	}
	if g := Kafka4Gap; !topics[g.Topic] || g.From%rhythmStep != 0 || g.To%rhythmStep != 0 || g.To <= g.From {
		t.Errorf("gap: %+v", g)
	}
}

// The rhythm is high in the afternoon and low at night, an hour never changes it by more than a
// third, and a topic that is not one of the rhythm has none.
func TestKafka4RateFollowsTheDay(t *testing.T) {
	day := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	noon, night := day.Add(14*time.Hour), day.Add(2*time.Hour)
	high, _ := Kafka4Rate("prod.commandes", noon, 0)
	low, _ := Kafka4Rate("prod.commandes", night, 0)
	if math.Abs(high-90) > 0.01 || math.Abs(low-30) > 0.01 {
		t.Errorf("90 msgs/s at 14:00 and a third at 02:00: %g, %g", high, low)
	}
	for at := day; at.Before(day.Add(24 * time.Hour)); at = at.Add(rhythmStep) {
		a, _ := Kafka4Rate("web.pages", at, 0)
		b, _ := Kafka4Rate("web.pages", at.Add(time.Hour), 0)
		if b/a > 1.3 || a/b > 1.3 {
			t.Fatalf("%v: %g then %g an hour later", at, a, b)
		}
	}
	if _, ok := Kafka4Rate("orders", noon, 0); ok {
		t.Error("orders has no rhythm")
	}
	// A drop is a fifth of the rhythm, and the rhythm is back after it.
	e := Kafka4Episodes[0]
	in, _ := Kafka4Rate(e.Topic, noon, e.From)
	out, _ := Kafka4Rate(e.Topic, noon, e.To)
	if math.Abs(in-out*e.Factor) > 0.001 {
		t.Errorf("in the drop %g, after it %g", in, out)
	}
}

// Played by its clock, the preset writes at the rate of the rhythm, the planned drop and peak
// included: the production of a slice of 5 minutes in a drop is a fifth of the same slice the day
// before, and the slice after the drop is back to the rhythm. The topic of the hole is away, then
// back from zero.
func TestKafka4PresetPlaysTheEpisodes(t *testing.T) {
	c, clk := preset(t, "kafka4")
	slice := map[string]map[time.Duration]int64{} // topic -> end of the slice (since the start) -> messages in it
	prev := map[string]int64{}
	for _, kt := range Kafka4Topics {
		slice[kt.Name] = map[time.Duration]int64{}
	}
	var away, back bool
	var beforeGap int64
	for after := time.Duration(0); after < 60*time.Hour; after += rhythmStep {
		clk.Advance(rhythmStep)
		for _, kt := range Kafka4Topics {
			sum, ok := sumEnds(t, c, kt.Name)
			if kt.Name == Kafka4Gap.Topic {
				at := after + rhythmStep
				if at > Kafka4Gap.From && at < Kafka4Gap.To {
					away = true
					if ok {
						t.Errorf("%s is there at %v", kt.Name, at)
					}
				}
				if at == Kafka4Gap.From {
					beforeGap = sum
				}
				if at == Kafka4Gap.To {
					back = true
					if !ok || sum > beforeGap/10 {
						t.Errorf("%s is not made again from zero: %d (there, %v) after %d", kt.Name, sum, ok, beforeGap)
					}
				}
			}
			if ok && sum >= prev[kt.Name] {
				slice[kt.Name][after+rhythmStep] = sum - prev[kt.Name]
			}
			prev[kt.Name] = sum
		}
	}
	if !away || !back {
		t.Errorf("the topic of the hole: away %v, back %v", away, back)
	}
	// The drop of prod.commandes from 30h to 30h30: each of its slices against the same one a day before, and the one after the drop.
	e := Kafka4Episodes[0]
	for q := e.From + rhythmStep; q <= e.To; q += rhythmStep {
		got, before, after := slice[e.Topic][q], slice[e.Topic][q-24*time.Hour], slice[e.Topic][q+e.To-e.From]
		if before == 0 || got == 0 {
			t.Fatalf("no slice at %v: %d, %d", q, got, before)
		}
		if r := float64(got) / float64(before); r < 0.17 || r > 0.23 {
			t.Errorf("slice %v of the drop: %.2f of the day before, want 0.2 (%d against %d)", q, r, got, before)
		}
		if after <= got*3 {
			t.Errorf("slice %v: %d, and %d after the drop", q, got, after)
		}
	}
	// The peak of web.pages from 40h: four times what it was an hour before.
	p := Kafka4Episodes[1]
	if r := float64(slice[p.Topic][p.From+rhythmStep]) / float64(slice[p.Topic][p.From-time.Hour+rhythmStep]); r < 3.4 || r > 4.6 {
		t.Errorf("peak: %.2f times the hour before", r)
	}
	// Away from the episodes the rhythm is the one of the day before, to the message.
	for q := 26 * time.Hour; q <= 29*time.Hour; q += rhythmStep {
		if a, b := slice["prod.paiements"][q], slice["prod.paiements"][q-24*time.Hour]; b == 0 || math.Abs(float64(a-b)) > float64(b)/100 {
			t.Errorf("prod.paiements at %v: %d, the day before %d", q, a, b)
		}
	}
}
