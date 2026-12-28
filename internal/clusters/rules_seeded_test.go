package clusters

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"koncierge/internal/rules"
)

// An object taken over from an open alert, and not read yet, has no value: not the threshold.
func TestAnObjectTakenOverWithoutAReadingHasNoValue(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	rule, err := rules.CompileShipped(rules.ShippedThresholds()[0].Spec(nil, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	set := &ruleSet{rules: []*rules.Rule{rule}}
	set.track.Seed(rule, []string{"3"})
	set.track.Step(rule, r.c.clk.Now().Add(time.Second).UnixMilli(), nil)
	now := r.c.ruleNow(set, rule, replayOut{})
	b, _ := json.Marshal(now.Over)
	if string(b) != `[{"name":"3","unread":true}]` {
		t.Errorf("over: %s", b)
	}
	hits := set.track.Overs(rule)
	iss := (&ruleSources{c: r.c}).issue(rule, []rules.Hit{hits[0].Hit})
	if len(iss.Items) != 1 || iss.Items[0].Reading != nil || strings.Contains(string(b), "value") {
		t.Errorf("item: %+v", iss.Items)
	}
}
