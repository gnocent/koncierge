package clusters

import (
	"testing"

	"koncierge/internal/rules"
)

func ruleOfSet(t *testing.T, r *rig, name string) (*ruleSet, *rules.Rule) {
	t.Helper()
	set := r.c.rules.Load()
	for _, rule := range set.rules {
		if rule.Name == name {
			return set, rule
		}
	}
	t.Fatalf("no rule %s", name)
	return nil, nil
}

func TestARuleNeverReadIsNotCalm(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	got := r.rulesNow()["cpu-hot"].StateNow
	if got == nil || got.State != ruleUnmeasured || got.Why != "not_read" || got.At != 0 {
		t.Fatalf("before any pass: %+v", got)
	}
	set, rule := ruleOfSet(t, r, "cpu-hot")
	set.track.Step(rule, 1000, nil)
	if got := r.c.ruleNow(set, rule, replayOut{}); got.State != ruleUnmeasured || got.Why != "no_value" || got.At != 1000 || got.MeasuredAt != 0 {
		t.Errorf("a pass without value: %+v", got)
	}
	if got := r.c.ruleNow(set, rule, replayOut{To: 500}); got.MeasuredAt != 500 {
		t.Errorf("measured by the replay: %+v", got)
	}
}

func TestARuleOverButNotHeldIsPast(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	set, rule := ruleOfSet(t, r, "cpu-hot")
	set.track.Step(rule, 1000, []rules.Reading{{Object: "1", Value: 0.5}, {Object: "2", Value: 0.1}, {Object: "3", Value: 0.35}})
	got := r.c.ruleNow(set, rule, replayOut{})
	if got.State != rulePast || got.Objects != 0 || got.Waiting != 1 || got.RingsAt != 1000+rule.For.Milliseconds() || got.Since != 0 || got.Measured != 3 {
		t.Fatalf("%+v", got)
	}
	if len(got.Over) != 1 || got.Over[0].Name != "1" || *got.Over[0].Near != 1 {
		t.Errorf("over: %+v", got.Over)
	}
	if len(got.Calm) != 2 || got.Calm[0].Name != "3" || len(got.Spread) != ruleSpreadSlots || got.Spread[5] != 1 || got.Spread[17] != 1 {
		t.Errorf("calm: %+v %v", got.Calm, got.Spread)
	}
}

func TestAnObjectStillRingingUnderTheThresholdIsOver(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	set, rule := ruleOfSet(t, r, "cpu-hot")
	wait := rule.For.Milliseconds()
	set.track.Step(rule, 1000, []rules.Reading{{Object: "1", Value: 0.5}})
	set.track.Step(rule, 1000+wait, []rules.Reading{{Object: "1", Value: 0.5}})
	set.track.Step(rule, 2000+wait, []rules.Reading{{Object: "1", Value: 0.2}})
	got := r.c.ruleNow(set, rule, replayOut{})
	if got.State != ruleCrossed || got.Objects != 1 || len(got.Over) != 1 || got.Over[0].Value != 0.2 || len(got.Calm) != 0 || got.Spread != nil {
		t.Errorf("%+v", got)
	}
}

func TestAShippedThresholdNeverReadIsNotCalm(t *testing.T) {
	r, _ := rigShipped(t, thresholdsYAML)
	var out struct {
		Shipped []shippedThresholdOut `json:"shipped"`
	}
	if status := r.get("/api/v1/clusters/demo/rules", &out); status != 200 {
		t.Fatalf("rules: %d", status)
	}
	n := 0
	for _, s := range out.Shipped {
		if s.Kind != "threshold" {
			continue
		}
		n++
		if s.Active && (s.State != ruleUnmeasured || s.StateNow == nil || s.StateNow.Why != "not_read") {
			t.Errorf("%s: %s %+v", s.Name, s.State, s.StateNow)
		}
	}
	if n == 0 {
		t.Fatal("no shipped threshold")
	}
}

func TestBeganOnlyWhileCrossed(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	set, rule := ruleOfSet(t, r, "cpu-hot")
	wait := rule.For.Milliseconds()
	open := replayOut{To: 5000, Episodes: []episodeOut{{Start: 100}}}
	hot, cool := []rules.Reading{{Object: "1", Value: 0.5}}, []rules.Reading{{Object: "1", Value: 0.1}}

	set.track.Step(rule, 1000, hot)
	if got := r.c.ruleNow(set, rule, open); got.State != rulePast || got.Began != 100 {
		t.Errorf("past, with an open episode: %+v", got)
	}
	if got := r.c.ruleNow(set, rule, replayOut{}); got.Began != 1000 {
		t.Errorf("past, without a replay: %+v", got)
	}
	set.track.Step(rule, 1000+wait, hot)
	if got := r.c.ruleNow(set, rule, open); got.State != ruleCrossed || got.Began != 100 {
		t.Errorf("crossed: %+v", got)
	}
	// Seen holding nothing after the replay ended: its open episode is over.
	set.track.Step(rule, 2000+wait, cool)
	set.track.Step(rule, 2000+2*wait, cool)
	if got := r.c.ruleNow(set, rule, open); got.State != ruleCalm || got.Began != 0 {
		t.Errorf("calm: %+v", got)
	}
	set.track.Step(rule, 3000+2*wait, hot)
	if got := r.c.ruleNow(set, rule, open); got.Began != 3000+2*wait {
		t.Errorf("crossing again: %+v", got)
	}
}

// An object that is held and no longer read says so, with the date of its last value, as the alerts that ring do.
func TestAnObjectHeldAndNoLongerReadIsUnmeasured(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	set, rule := ruleOfSet(t, r, "cpu-hot")
	wait := rule.For.Milliseconds()
	set.track.StepExisting(rule, 1000, []rules.Reading{{Object: "1", Value: 0.5}}, nil)
	set.track.StepExisting(rule, 1000+wait, []rules.Reading{{Object: "1", Value: 0.5}}, nil)
	set.track.StepExisting(rule, 2000+wait, nil, func(string) bool { return false })
	got := r.c.ruleNow(set, rule, replayOut{})
	if len(got.Over) != 1 || !got.Over[0].Unmeasured || got.Over[0].MeasuredAt != 1000+wait || got.Over[0].Value != 0.5 {
		t.Errorf("%+v", got.Over)
	}
}

// An object held that a reading cannot judge (an added condition lacks) shows what it was when it last crossed, not the
// value and the conditions of that reading.
func TestAnObjectHeldAndNotJudgedShowsItsLastCrossing(t *testing.T) {
	r := rigRules(t, agentsYAML+`alerts:
  rules:
    - {name: cpu-idle, metric: broker.process_cpu, op: ">", value: 0.4, for: 5m, and: [{metric: broker.network_idle, op: "<", value: 0.5}]}
`)
	set, rule := ruleOfSet(t, r, "cpu-idle")
	wait := rule.For.Milliseconds()
	added := 0.2
	hot := []rules.Reading{{Object: "1", Value: 0.5, Added: []*float64{&added}}}
	set.track.StepExisting(rule, 1000, hot, nil)
	set.track.StepExisting(rule, 1000+wait, hot, nil)
	set.track.StepExisting(rule, 2000+wait, []rules.Reading{{Object: "1", Value: 0.9, Added: []*float64{nil}}}, func(string) bool { return false })
	got := r.c.ruleNow(set, rule, replayOut{})
	if len(got.Over) != 1 || !got.Over[0].Unmeasured || got.Over[0].Value != 0.5 {
		t.Errorf("%+v", got.Over)
	}
}
