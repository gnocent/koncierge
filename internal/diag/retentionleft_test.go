package diag

import "testing"

func lagRow(topic string, retention, age int64) GroupLag {
	r := GroupLag{Group: "app", Topic: topic, Lag: 100, Retention: retention}
	if age >= 0 {
		r.Behind = &Behind{Lo: age, Hi: age}
	}
	return r
}

func leftMs(t *testing.T, o *RetentionLeftOut) int64 {
	t.Helper()
	if o == nil || o.Ms == nil {
		t.Fatalf("no figure: %+v", o)
	}
	return *o.Ms
}

// The column counts every position, the proof of the verdict only those that are at risk: the same calculation on a subset.
// A position not at risk can be nearer to the end than the one that is, the column then names it and the proof does not.
func TestRetentionLeftCountsEveryPositionAndTheProofTheOnesAtRisk(t *testing.T) {
	const hour = int64(3_600_000)
	atRisk := lagRow("orders", 30*hour, 24*hour) // 80 % of its retention: at risk, 6 h left
	closer := lagRow("sessions", 4*hour, 1*hour) // a quarter of it: not at risk, 3 h left
	rows := []GroupLag{atRisk, closer}
	left := RetentionLeft(rows)
	if leftMs(t, left) != 3*hour || left.Topic != "sessions" {
		t.Errorf("the column says the shortest of all the positions: %+v", left)
	}
	proofs := retentionProofs(rows, 200)
	var near *Proof
	for i := range proofs {
		if proofs[i].Code == "retention_close" {
			near = &proofs[i]
		}
	}
	if near == nil || near.num("remaining_ms") != 6*hour || near.Values["topic"] != "orders" {
		t.Errorf("the proof says 6 h on orders: %+v", proofs)
	}
	// When the shortest is at risk, both give the same figure.
	for _, rows := range [][]GroupLag{
		{lagRow("a", 10*hour, 9*hour), lagRow("b", 20*hour, 17*hour)},
		{lagRow("a", 10*hour, 8*hour), lagRow("b", 40*hour, 35*hour), lagRow("c", 3*hour, 0)},
	} {
		l := RetentionLeft(rows)
		var p *Proof
		for _, x := range retentionProofs(rows, 1) {
			if x.Code == "retention_close" {
				x := x
				p = &x
			}
		}
		if p == nil || p.num("remaining_ms") != leftMs(t, l) || p.Values["topic"] != l.Topic {
			t.Errorf("%v: column %+v, proof %+v", rows, l, p)
		}
	}
}

func TestRetentionLeftWithoutAFigure(t *testing.T) {
	const hour = int64(3_600_000)
	for _, tc := range []struct {
		name   string
		rows   []GroupLag
		reason string
		lost   bool
		open   bool
		bytes  bool
	}{
		{"compacted", []GroupLag{{Topic: "c", Lag: 5, Compacted: true}}, RetentionCompacted, false, false, false},
		{"age not known yet", []GroupLag{lagRow("a", hour, -1)}, RetentionAgeUnknown, false, false, false},
		{"no retention", []GroupLag{{Topic: "n", Lag: 5}}, RetentionNoRetention, false, false, false},
		{"compacted and infinite", []GroupLag{{Topic: "c", Lag: 5, Compacted: true}, {Topic: "n", Lag: 5}}, RetentionNoRetention, false, false, false},
		{"age not known beside a compacted topic", []GroupLag{{Topic: "c", Lag: 5, Compacted: true}, lagRow("a", hour, -1)}, RetentionAgeUnknown, false, false, false},
		{"lost", []GroupLag{lagRow("a", hour, 0), {Topic: "z", Lag: 5, Lost: true}, {Topic: "y", Lag: 5, Lost: true}}, "", true, false, false},
	} {
		got := RetentionLeft(tc.rows)
		if got == nil || got.Reason != tc.reason || got.Lost != tc.lost || got.Ms != nil {
			t.Errorf("%s: %+v", tc.name, got)
		}
	}
	if got := RetentionLeft([]GroupLag{{Topic: "z", Lag: 5, Lost: true}, {Topic: "y", Lag: 5, Lost: true}}); got.Topic != "y" {
		t.Errorf("lost names the first topic: %+v", got)
	}
	// An open bound: the age is a lower bound, so the time is a most. A retention in bytes too: said.
	open := lagRow("a", 10*hour, 4*hour)
	open.Behind.Open = true
	open.BytesToo = true
	if got := RetentionLeft([]GroupLag{open}); leftMs(t, got) != 6*hour || !got.Open || !got.BytesToo {
		t.Errorf("open: %+v", got)
	}
	// Nothing waits, nothing is read, nothing is followed: no answer.
	for _, rows := range [][]GroupLag{nil, {{Topic: "a", Lag: 0, Retention: hour}}, {{Topic: "a", Lag: 4, Unreadable: "refused"}}, {{Topic: "a", Lag: 4, Abandoned: true, Retention: hour}}} {
		if got := RetentionLeft(rows); got != nil {
			t.Errorf("%v: %+v", rows, got)
		}
	}
	// A time already gone is 0, not negative.
	if got := RetentionLeft([]GroupLag{lagRow("a", hour, 2*hour)}); leftMs(t, got) != 0 {
		t.Errorf("past: %+v", got)
	}
}

// A position whose age is not known yet is never left out: beside one that has 3 h left, the bound is unknown and names it.
func TestRetentionLeftWithOneAgeUnknownHasNoBound(t *testing.T) {
	const hour = int64(3_600_000)
	got := RetentionLeft([]GroupLag{lagRow("a", 4*hour, 1*hour), lagRow("b", 10*hour, -1), lagRow("c", 10*hour, -1)})
	if got == nil || got.Ms != nil || got.Reason != RetentionAgeUnknown || got.Topic != "b" {
		t.Errorf("the age of b is not known: no bound, b named: %+v", got)
	}
	// Messages already lost still come first; a topic with no retention is not a position with an unknown age.
	if got := RetentionLeft([]GroupLag{lagRow("b", hour, -1), {Topic: "z", Lag: 5, Lost: true}}); !got.Lost {
		t.Errorf("lost first: %+v", got)
	}
	if got := RetentionLeft([]GroupLag{lagRow("a", 4*hour, 1*hour), {Topic: "n", Lag: 5}}); leftMs(t, got) != 3*hour {
		t.Errorf("a topic that keeps its messages has no age to wait for: %+v", got)
	}
}

// The same group read at the same instant has one deadline of loss: with a retention in bytes, the nearer of the time left
// and the projected purge by size, saying which decides. Without a retention in bytes, or for a deadline that is not by
// size, the projection is not read.
func TestRetentionLeftWithProjectionTakesTheNearerAndNamesIt(t *testing.T) {
	const hour = int64(3_600_000)
	now := int64(1_000_000_000)
	row := func(due Deadline) GroupLag {
		r := lagRow("orders", 30*hour, 6*hour) // 24 h left by time
		r.BytesToo, r.Next, r.NextFrom = true, &due, now
		return r
	}
	if left := RetentionLeft([]GroupLag{lagRow("orders", 30*hour, 6*hour)}); left.Basis != BasisTime || leftMs(t, left) != 24*hour {
		t.Fatalf("by time: %+v", left)
	}
	left := RetentionLeft([]GroupLag{row(Deadline{Topic: "orders", Partition: 2, At: now + 21*hour + 53*60_000, BySize: true})})
	if left.Basis != BasisSize || leftMs(t, left) != 21*hour+53*60_000 {
		t.Errorf("the projection is nearer, it decides: %+v", left)
	}
	far := RetentionLeft([]GroupLag{row(Deadline{Topic: "orders", At: now + 40*hour, BySize: true})})
	if far.Basis != BasisTime || leftMs(t, far) != 24*hour {
		t.Errorf("a projection further than the time does not decide: %+v", far)
	}
	byAge := RetentionLeft([]GroupLag{row(Deadline{Topic: "orders", At: now + hour})})
	if byAge.Basis != BasisTime || leftMs(t, byAge) != 24*hour {
		t.Errorf("a deadline that is not by size does not decide: %+v", byAge)
	}
	r := row(Deadline{Topic: "orders", At: now + hour, BySize: true})
	r.BytesToo = false
	if plain := RetentionLeft([]GroupLag{r}); plain.Basis != BasisTime || leftMs(t, plain) != 24*hour {
		t.Errorf("without retention.bytes the figure by time is exact: %+v", plain)
	}
}
