package alerts

import (
	"slices"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

func TestFollowEstablishedThenTime(t *testing.T) {
	const opened = int64(10_000_000)
	from, to := LinkWindow(opened)
	root := store.Episode{ID: 7, Cluster: "c", Kind: diag.KindBrokerLost, Opened: opened, Closed: to + 1}
	over := root
	over.Closed = opened + 1
	other := store.Episode{ID: 5, Cluster: "c", Kind: diag.KindMachineLost, Opened: opened + 100_000}
	ep := func(at, linked int64) store.Episode {
		return store.Episode{ID: 100, Cluster: "c", Kind: diag.KindOutOfISR, Opened: at, Root: linked}
	}
	for name, c := range map[string]struct {
		ep    store.Episode
		roots []store.Episode
		root  int64
		how   string
	}{
		"written link":           {ep(to+1, 3), []store.Episode{root}, 3, HowEstablished},
		"start of the window":    {ep(from, 0), []store.Episode{root}, 7, HowTime},
		"end of the window":      {ep(to, 0), []store.Episode{root}, 7, HowTime},
		"root closed before":     {ep(opened+2, 0), []store.Episode{over}, 0, ""},
		"before the window":      {ep(from-1, 0), []store.Episode{root}, 0, ""},
		"after the window":       {ep(to+1, 0), []store.Episode{root}, 0, ""},
		"closest of two roots":   {ep(opened+90_000, 0), []store.Episode{root, other}, 5, HowTime},
		"as close: the smallest": {ep(opened+50_000, 0), []store.Episode{root, other}, 5, HowTime},
		"other cluster":          {ep(opened, 0), []store.Episode{{ID: 7, Cluster: "d", Kind: diag.KindBrokerLost, Opened: opened}}, 0, ""},
		"not a root":             {ep(opened, 0), []store.Episode{{ID: 7, Cluster: "c", Kind: diag.KindDiskFull, Opened: opened}}, 0, ""},
		"a root follows nothing": {other, []store.Episode{root}, 0, ""},
	} {
		if id, how := Follow(c.ep, c.roots); id != c.root || how != c.how {
			t.Errorf("%s: %d %q", name, id, how)
		}
	}
}

func TestCoveredByGivesTheLastEnd(t *testing.T) {
	items := []string{"a", "b"}
	hour := store.Silence{ID: 1, Until: 100, Author: "ann", Reason: "mute"}
	week := store.Silence{ID: 2, Object: "growing_lag", Until: 700, Author: "bob", Reason: "known"}
	a1 := store.Silence{ID: 3, Object: "a", Until: 200, Author: "cat"}
	a2 := store.Silence{ID: 4, Object: "a", Until: 900, Author: "dan"}
	b := store.Silence{ID: 5, Object: "b", Until: 800, Author: "eve", Reason: "b"}
	for name, c := range map[string]struct {
		silences []store.Silence
		total    int
		want     Cover
		ok       bool
	}{
		"the longest alone":     {[]store.Silence{hour, week}, 2, Cover{Until: 700, By: "bob", Reason: "known", IDs: []int64{1, 2}}, true},
		"one per object":        {[]store.Silence{a1, a2, b}, 2, Cover{Until: 800, By: "eve", Reason: "b", IDs: []int64{3, 4, 5}}, true},
		"objects past alone":    {[]store.Silence{week, a2, b}, 2, Cover{Until: 800, By: "eve", Reason: "b", IDs: []int64{2, 4, 5}}, true},
		"two give the end":      {[]store.Silence{week, {ID: 6, Until: 700, Author: "fay"}}, 2, Cover{Until: 700, IDs: []int64{2, 6}}, true},
		"an object is left out": {[]store.Silence{a2}, 2, Cover{}, false},
		"list cut short":        {[]store.Silence{a2, b}, 3, Cover{}, false},
		"cut short, alone":      {[]store.Silence{hour, a2}, 3, Cover{Until: 100, By: "ann", Reason: "mute", IDs: []int64{1}}, true},
	} {
		got, ok := CoveredBy(c.silences, "growing_lag", "", items, c.total)
		if ok != c.ok || got.Until != c.want.Until || got.By != c.want.By || got.Reason != c.want.Reason || !slices.Equal(got.IDs, c.want.IDs) {
			t.Errorf("%s: %v %+v", name, ok, got)
		}
	}
}
