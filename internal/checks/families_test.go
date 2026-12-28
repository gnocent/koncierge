package checks

import (
	"maps"
	"slices"
	"testing"
)

func famOf(t *testing.T, r Report, name string) Family {
	t.Helper()
	for _, f := range r.Families {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("no family %s in %+v", name, r.Families)
	return Family{}
}

// Every family judged is kept, with what was not read in it: never "same" on an unread topic, and a setting that does not
// apply (a reassignment, the retention of a compacted topic) is not unread.
func TestFamiliesKept(t *testing.T) {
	var topics []Topic
	topics = append(topics, fam("same", 6, func(i int) Topic {
		tp := ret(days)
		if i == 0 {
			tp.Replication, tp.Reassigning = 0, true
		}
		return tp
	})...)
	topics = append(topics, fam("compacted", 5, func(int) Topic {
		tp := ret(days)
		tp.Settings = map[string]string{KeyCleanupPolicy: "compact", KeyMinISR: "2"}
		return tp
	})...)
	topics = append(topics, fam("apart", 6, func(i int) Topic {
		if i == 0 {
			return ret(day)
		}
		return ret(days)
	})...)
	topics = append(topics, fam("split", 6, func(i int) Topic {
		if i < 3 {
			return ret(day)
		}
		return ret(days)
	})...)
	topics = append(topics, fam("half", 8, func(i int) Topic {
		switch i {
		case 0:
			return Topic{ConfigUnread: true, Replication: 3}
		case 1:
			tp := ret(days)
			tp.Replication = 0
			return tp
		case 2:
			tp := ret(days)
			delete(tp.Settings, KeyRetentionMs)
			return tp
		}
		return ret(days)
	})...)
	topics = append(topics, fam("few", 3, func(int) Topic { return ret(days) })...)
	topics = append(topics, Topic{Name: "same.dlq", Family: "same", Replication: 3})

	r := Run(Input{Topics: topics})
	for name, want := range map[string]struct {
		state          string
		topics, unread int
	}{"same": {FamilySame, 6, 0}, "apart": {FamilyApart, 6, 0}, "split": {FamilyNoMajority, 6, 0},
		"half": {FamilyPartial, 8, 3}, "few": {FamilySmall, 3, 0},
		"compacted": {FamilySame, 5, 0}} {
		f := famOf(t, r, name)
		if f.State != want.state || f.Topics != want.topics || f.Unread != want.unread || !f.Declared {
			t.Errorf("%s: %+v, want %+v", name, f, want)
		}
	}
	if f := famOf(t, r, "same"); !slices.Equal(f.Excluded, []string{"same.dlq"}) || f.ExcludedTotal != 1 {
		t.Errorf("excluded: %+v", f)
	}
	if f := famOf(t, r, "few"); len(f.Compared) != 0 || f.Compared == nil || f.Excluded == nil {
		t.Errorf("nothing judged in a small family: %+v", f)
	}
	got := map[string]Compared{}
	for _, c := range famOf(t, r, "split").Compared {
		got[c.Key] = c
	}
	if c := got[KeyRetentionMs]; c.Value != "" || c.Count != 3 || c.Of != 6 {
		t.Errorf("no majority: %+v", c)
	}
	if c := got[KeyMinISR]; c.Value != "2" || c.Count != 6 || c.Of != 6 {
		t.Errorf("uniform: %+v", c)
	}

	// The factor not read at all: it is not compared, and no topic is said read.
	r = Run(Input{Topics: fam("a", 5, func(int) Topic { return ret(days) }), ReplicationUnread: true})
	if f := famOf(t, r, "a"); f.State != FamilyPartial || f.Unread != 5 ||
		slices.ContainsFunc(f.Compared, func(c Compared) bool { return c.Key == KeyReplication }) {
		t.Errorf("replication unread: %+v", f)
	}
}

// Under five topics a family is never compared, read or not: small.
func TestFamilyTooFewIsSmall(t *testing.T) {
	few := fam("few", 4, func(int) Topic { return Topic{ConfigUnread: true} })
	for _, replicationUnread := range []bool{false, true} {
		r := Run(Input{Topics: few, ReplicationUnread: replicationUnread})
		if f := famOf(t, r, "few"); f.State != FamilySmall {
			t.Errorf("%+v", f)
		}
	}
}

// Each topic of a family finding carries its own size; one not read has no entry, never 0.
func TestFamilyObjectBytes(t *testing.T) {
	r := Run(Input{Topics: fam("a", 12, func(i int) Topic {
		tp := ret(days)
		if i < 2 {
			tp = ret(day)
		}
		if i == 0 {
			n := int64(0)
			tp.Bytes = &n
		}
		return tp
	})})
	fs := familyFindings(r)
	if len(fs) != 1 || !maps.Equal(fs[0].ObjectBytes, map[string]int64{"a.00": 0}) {
		t.Fatalf("findings %+v", fs)
	}
}
