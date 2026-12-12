package streams

import "testing"

const week = 7 * day

func TestLeftoversChangelogAbandonedNeedsAChangeAndSevenDays(t *testing.T) {
	now := 30 * day
	l := Life{Topic: "a-x-changelog", Appeared: 1 * day, LastWrite: 10*day + 5*minuteMs}
	changes := []int64{10 * day}
	if s := StatusOf(l, changes, now); s != StatusAbandoned {
		t.Fatalf("%s", s)
	}
	// quiet for 3 days only: counted, said so
	if s := StatusOf(l, changes, 10*day+3*day); s != StatusIdle {
		t.Fatalf("%s", s)
	}
	// without a change seen: never abandoned (a store written by batches, a week-end)
	if s := StatusOf(l, nil, now); s != StatusSilent {
		t.Fatalf("%s", s)
	}
	// written a long time after the change: it lives on
	l.LastWrite = now - 1*hourMs
	if s := StatusOf(l, changes, now); s != StatusLive {
		t.Fatalf("%s", s)
	}
	// appeared after the change: not left by it
	l = Life{Appeared: 12 * day, LastWrite: 12 * day}
	if s := StatusOf(l, changes, now); s == StatusAbandoned {
		t.Fatalf("%s", s)
	}
	if s := StatusOf(Life{Appeared: day}, changes, now); s != StatusUnknown {
		t.Fatalf("%s", s)
	}
}

func TestLeftoversRepartitionAbandonedNeedsAStableGroupAllRead(t *testing.T) {
	l := Life{Topic: "a-x-repartition", Repartition: true, Appeared: day, Assigned: 0, Frozen: true, GroupJudgable: true}
	if s := StatusOf(l, []int64{5 * day}, 9*day); s != StatusAbandoned {
		t.Fatalf("%s", s)
	}
	l.GroupJudgable = false
	if s := StatusOf(l, []int64{5 * day}, 9*day); s == StatusAbandoned {
		t.Fatalf("group not judgable: %s", s)
	}
	l.GroupJudgable, l.Assigned = true, 2
	if s := StatusOf(l, []int64{5 * day}, 9*day); s == StatusAbandoned {
		t.Fatalf("assigned: %s", s)
	}
}

func TestLeftoversOrphansAreSilentWhenTheReadingIsHoley(t *testing.T) {
	items := []LooseLife{
		{Loose: Loose{Topic: "b-KSTREAM-AGG-1-changelog", App: "b", Generated: true}, LastWrite: 1 * day},
		{Loose: Loose{Topic: "c-store-changelog", App: "c"}, LastWrite: 1 * day},
		{Loose: Loose{Topic: "d-KSTREAM-AGG-1-changelog", App: "d", Generated: true}, LastWrite: 1 * day, GroupIntervals7d: 3},
		{Loose: Loose{Topic: "e-store-changelog", App: "e"}, LastWrite: 1 * day, Abandoned: true},
	}
	j := Judge{Now: 20 * day, HistoryMs: 15 * day}
	got, ok := Orphans(items, j)
	if !ok || len(got) != 2 || got[0].Topic != "b-KSTREAM-AGG-1-changelog" || got[1].Topic != "e-store-changelog" || !got[1].Abandoned {
		t.Fatalf("%+v %v", got, ok)
	}
	for _, bad := range []Judge{{Now: 20 * day, HistoryMs: 15 * day, Unread: true}, {Now: 20 * day, HistoryMs: 15 * day, Incomplete: true},
		{Now: 20 * day, HistoryMs: 15 * day, NoDescribe: true}, {Now: 20 * day, HistoryMs: 6 * day}} {
		if got, ok := Orphans(items, bad); ok || len(got) != 0 {
			t.Fatalf("%+v judged: %+v", bad, got)
		}
	}
}

func TestLeftoversATopicFromBeforeTheHistoryIsJudgedAfterAChangeSeen(t *testing.T) {
	now := 30 * day
	l := Life{Topic: "a-x-changelog", BeforeHistory: true, LastWrite: 10*day + 5*minuteMs}
	if s := StatusOf(l, []int64{10 * day}, now); s != StatusAbandoned {
		t.Fatalf("before the history, change seen, quiet: %s", s)
	}
	if s := StatusOf(l, nil, now); s == StatusAbandoned {
		t.Fatalf("no change seen: %s", s)
	}
	r := Life{Topic: "a-x-repartition", Repartition: true, BeforeHistory: true, Frozen: true, GroupJudgable: true}
	if s := StatusOf(r, []int64{5 * day}, 9*day); s != StatusAbandoned {
		t.Fatalf("repartition: %s", s)
	}
	if s := StatusOf(r, nil, 9*day); s == StatusAbandoned {
		t.Fatalf("repartition, no change: %s", s)
	}
}

func TestLeftoversALastWriteLongBeforeTheChangeIsNotLeftByIt(t *testing.T) {
	// last write 3 days before the change, quiet for 17 days: nothing links it to the change
	l := Life{Topic: "a-x-changelog", Appeared: day, LastWrite: 7 * day}
	if s := StatusOf(l, []int64{10 * day}, 27*day); s == StatusAbandoned || s == StatusIdle {
		t.Fatalf("%s", s)
	}
	// 20 minutes before the change: it is its last write
	l.LastWrite = 10*day - 20*minuteMs
	if s := StatusOf(l, []int64{10 * day}, 27*day); s != StatusAbandoned {
		t.Fatalf("%s", s)
	}
}

func TestLeftoversEveryChangeAfterTheAppearanceIsTried(t *testing.T) {
	// two changes: the first long before the last write, the second at it: abandoned by the second
	l := Life{Topic: "a-x-changelog", Appeared: day, LastWrite: 20*day + 5*minuteMs}
	if s := StatusOf(l, []int64{5 * day, 20 * day}, 40*day); s != StatusAbandoned {
		t.Fatalf("%s", s)
	}
	// silent for 10 days, written after a change that is not near: silent, not live
	l = Life{Topic: "a-x-changelog", Appeared: day, LastWrite: 20 * day}
	if s := StatusOf(l, []int64{5 * day}, 30*day); s != StatusSilent {
		t.Fatalf("%s", s)
	}
	// a repartition not abandoned and written nowhere for 3 days is silent, a recent one live
	r := Life{Topic: "a-x-repartition", Repartition: true, Appeared: day, LastWrite: 27 * day, Assigned: 2}
	if s := StatusOf(r, []int64{5 * day}, 30*day); s != StatusSilent {
		t.Fatalf("%s", s)
	}
	if s := StatusOf(r, []int64{5 * day}, 27*day+hourMs); s != StatusLive {
		t.Fatalf("%s", s)
	}
}
