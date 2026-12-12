package diag

import "testing"

// Each condition of a static member that is gone, and the two edges of its window: the validation plus the cadence plus the
// session, past which it is there and blocked.
func TestStaticGoneHasEachOfItsConditions(t *testing.T) {
	const min = 60_000
	now := int64(100 * min)
	mk := func(edit func(*StaticMember)) []StaticMember {
		gone := StaticMember{ID: "a", Instance: "pod-1", SessionMs: 30 * min, Partitions: []string{"t/0"}, Lagging: 1, LastCommit: map[string]int64{"t/0": now - 15*min}}
		live := StaticMember{ID: "b", Instance: "pod-2", SessionMs: 30 * min, Partitions: []string{"t/1"}, LastCommit: map[string]int64{"t/1": now - 1000}}
		if edit != nil {
			edit(&gone)
		}
		return []StaticMember{gone, live}
	}
	got, why := StaticGoneOf(mk(nil), 4*min, now)
	if len(got) != 1 || why != "" || got[0].NotBefore != now-15*min+30*min || got[0].NotAfter != now-15*min+4*min+30*min || got[0].LastCommit != now-15*min {
		t.Fatalf("gone: %+v %q", got, why)
	}
	for name, c := range map[string]struct {
		edit  func(*StaticMember)
		every int64
	}{
		"no instance":            {func(m *StaticMember) { m.Instance = "" }, 4 * min},
		"no lag":                 {func(m *StaticMember) { m.Lagging = 0 }, 4 * min},
		"short session":          {func(m *StaticMember) { m.SessionMs = 45_000 }, 4 * min},
		"cadence unknown":        {nil, 0},
		"committed lately":       {func(m *StaticMember) { m.LastCommit["t/0"] = now - 30_000 }, 4 * min},
		"within 3 cadences":      {nil, 6 * min},
		"a partition never read": {func(m *StaticMember) { m.Partitions = append(m.Partitions, "t/9") }, 4 * min},
	} {
		if got, _ := StaticGoneOf(mk(c.edit), c.every, now); len(got) != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// Just before and just after the upper edge: past it the member beats, so it is there.
	edge := now - 15*min + 4*min + 30*min
	if got, _ := StaticGoneOf(mk(func(m *StaticMember) { m.LastCommit["t/0"] = now - 40*min }), 4*min, now); len(got) != 0 {
		t.Errorf("past the upper edge: %+v", got)
	}
	if got, _ := StaticGoneOf(mk(nil), 4*min, edge); len(got) != 1 {
		t.Errorf("on the edge: %+v", got)
	}
	if got, _ := StaticGoneOf(mk(nil), 4*min, edge+1); len(got) != 0 {
		t.Errorf("just after the edge: %+v", got)
	}
	// The whole group stopped: nobody validated since.
	only := mk(nil)[:1]
	if got, _ := StaticGoneOf(only, 4*min, now); len(got) != 0 {
		t.Errorf("alone: %+v", got)
	}
	// A session that is not known says why nothing is said.
	if got, why := StaticGoneOf(mk(func(m *StaticMember) { m.SessionMs = 0 }), 4*min, now); len(got) != 0 || why != StaticSessionUnknown {
		t.Errorf("unknown session: %+v %q", got, why)
	}
}
