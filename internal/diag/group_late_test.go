package diag

import (
	"testing"

	"koncierge/internal/source"
)

const lateAge = int64(DelayBad * 1000)

func aged(ms int64) *Behind { return &Behind{Lo: ms, Hi: ms, Est: ms} }

// lateInput: a group "app" with a member, 1000 messages behind on "orders" at a speed of 10 msg/s, the oldest of age ms.
func lateInput(age int64, change func(*Input)) Input {
	in := verdictGroup(1, 1000, nil)
	in.Lags[0].Rate, in.Lags[0].Behind = 10, aged(age)
	if change != nil {
		change(&in)
	}
	return in
}

func undescribed(in *Input) {
	in.Topology.Groups[0] = source.Group{Name: "app", Undescribed: true}
}

type lateCase struct {
	name string
	in   Input
	late bool
}

func lateCases() []lateCase {
	stuckLate := stuckInput(3, 3, Activity{State: ActivityActive, LastAdvance: 900})
	stuckLate.Lags[0].Rate, stuckLate.Lags[0].Behind = 10, aged(lateAge)
	unread := shareInput(2, GroupLag{Lag: 1000, Unreadable: "denied", Behind: aged(lateAge)})
	return []lateCase{
		{"five minutes", lateInput(lateAge, nil), true},
		{"one second short", lateInput(lateAge-1000, nil), false},
		{"no speed", lateInput(lateAge, func(in *Input) { in.Lags[0].Rate, in.Lags[0].RateUnknown = 0, true }), true},
		{"speed of zero", lateInput(lateAge, func(in *Input) { in.Lags[0].Rate = 0 }), true},
		{"no age, six minutes of lag over speed", lateInput(0, func(in *Input) { in.Lags[0].Behind, in.Lags[0].Lag = nil, 3600 }), true},
		{"not described", lateInput(lateAge, undescribed), true},
		{"not described, one second short", lateInput(lateAge-1000, undescribed), false},
		{"lag that grows", lateInput(lateAge, func(in *Input) { in.Lags[0].Growing = true }), false},
		{"one position grows, another is old", lateInput(lateAge, func(in *Input) {
			in.Lags = append(in.Lags, GroupLag{Group: "app", Topic: "other", Lag: 5, Rate: 10, Growing: true})
		}), false},
		{"stuck", stuckLate, false},
		{"about to lose", lateInput(lateAge, func(in *Input) { in.Lags[0].Retention = lateAge + 60_000 }), false},
		{"stopped", lateInput(lateAge, func(in *Input) { in.Topology.Groups[0].Members = nil }), false},
		{"abandoned", lateInput(lateAge, func(in *Input) { in.Lags[0].Abandoned = true }), false},
		{"unreadable", unread, false},
	}
}

func TestAGroupLateThatDoesNotGrowRaisesAPoint(t *testing.T) {
	for _, c := range lateCases() {
		iss := byKind(Issues(c.in), KindGroupLate)
		if (iss != nil) != c.late {
			t.Errorf("%s: %+v", c.name, iss)
			continue
		}
		if iss != nil && (iss.Severity != Warn || iss.Since != 0 || !itemNames(iss)["app"] || iss.Counts.Lag != c.in.Lags[0].Lag) {
			t.Errorf("%s: %+v", c.name, iss)
		}
	}
	if ItemsOf(KindGroupLate) != ItemsGroups {
		t.Errorf("items of %q", ItemsOf(KindGroupLate))
	}
}

func TestNoGroupIsRedWithoutAPoint(t *testing.T) {
	for _, c := range lateCases() {
		if GroupStates(c.in)["app"] != StateBad {
			continue
		}
		named := false
		for _, iss := range Issues(c.in) {
			named = named || (iss.Severity == Warn || iss.Severity == Severe) && itemNames(&iss)["app"]
		}
		if !named {
			t.Errorf("%s: red without a point", c.name)
		}
	}
}
