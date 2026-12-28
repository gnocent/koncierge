package collector

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/source"
)

// catchUpSource sets, when told, the positions of a group to the ends.
type catchUpSource struct {
	source.Source
	group string
	on    bool
}

func (s *catchUpSource) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	out, err := s.Source.Offsets(ctx, topics, groups)
	if err != nil || !s.on {
		return out, err
	}
	for topic, parts := range out.Commits[s.group] {
		for p := range parts {
			parts[p] = out.End[topic][p]
		}
	}
	return out, nil
}

// The series of a delay keeps the highest of its slice of 5 minutes, for a group that catches up inside it and for a share
// group; a date of the past, where the lag of the slice is 0, says up to date.
func TestPairBehindKeepsTheHighestOfASlice(t *testing.T) {
	r := newRig(t)
	src := &catchUpSource{Source: r.sim, group: "clickstream-agg"}
	r.coll = New(r.cfg, src, r.hist, Options{Clock: r.clk})
	r.run(16)
	var key string
	var late int64
	for _, l := range r.coll.Live().Lags {
		if l.Group == "clickstream-agg" && l.Behind != nil && l.Behind.Age() > 0 {
			k := l.Group + "|" + l.Topic
			if _, v, ok := r.coll.aggGroupPairBehind.Last(k); ok && v > late {
				key, late = k, v
			}
		}
	}
	if key == "" {
		t.Fatal("clickstream-agg is not late")
	}
	_, lateGroup, _ := r.coll.aggGroupBehind.Last("clickstream-agg")
	src.on = true
	r.coll.CollectOffsets(r.ctx)
	if _, v, _ := r.coll.aggGroupPairBehind.Last(key); v < late {
		t.Errorf("pair delay %d after the catch-up, the slice had %d", v, late)
	}
	if _, v, _ := r.coll.aggGroupBehind.Last("clickstream-agg"); v < lateGroup {
		t.Errorf("group delay %d after the catch-up, the slice had %d", v, lateGroup)
	}
	// only finished slices are read: the date is in the slice after the one of the catch-up
	a, err := r.coll.AggregatesAt(r.ctx, r.clk.Now().Add(time.Duration(StepAgg)*time.Second).UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, l := range a.Lags {
		if l.Group+"|"+l.Topic == key {
			found = true
			if l.Lag != 0 || l.Behind == nil || l.Behind.Age() != 0 {
				t.Errorf("the date: lag %d, delay %+v", l.Lag, l.Behind)
			}
		}
	}
	if !found {
		t.Errorf("no lag of %s at the date", key)
	}

	m := newShareRig(t)
	m.step(500, 9)
	m.step(500, 9)
	_, pair, _ := m.coll.aggGroupPairBehind.Last("share-g|orders")
	_, group, _ := m.coll.aggGroupBehind.Last("share-g")
	m.step(0, 0)
	for _, x := range []struct {
		name, key string
		was       int64
		last      func(string) (int64, int64, bool)
	}{{"group_pair_behind", "share-g|orders", pair, m.coll.aggGroupPairBehind.Last}, {"group_behind", "share-g", group, m.coll.aggGroupBehind.Last}} {
		if _, v, ok := x.last(x.key); !ok || x.was <= 0 || v != x.was {
			t.Errorf("share group, %s: %d, was %d", x.name, v, x.was)
		}
	}
}
