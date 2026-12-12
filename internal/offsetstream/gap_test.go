package offsetstream

import (
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
)

// A refusal to read is likely to stay: each new fetch is a refusal that the authorizer of every
// broker logs. Once denied, the stream asks again every few minutes.
func TestADeniedStreamAsksAgainRarely(t *testing.T) {
	if deniedRetry < 5*time.Minute || deniedRetry > 10*time.Minute {
		t.Errorf("a denied stream asks again after %s, want between 5 and 10 minutes", deniedRetry)
	}
}

// The client reports a loss of data (a log that went back, an offset it cannot place) and goes on at
// the end of the log: what was written in between is not in the stream, so the memberships it
// holds may be old. They are no longer the reference; a seed takes their place, and no other error is a gap.
func TestALossOfDataIsAGapAndTheGroupsAreSeededAgain(t *testing.T) {
	st, clk := newTestState()
	m1, m2 := testMember{id: "m1", topic: "t"}, testMember{id: "m2", topic: "t"}
	st.feed(clk.Now(), groupRecord("a", 3, t0, 3, m1), groupRecord("b", 5, t0, 3, m1, m2))
	if a := groupOf(t, st, "a", clk.Now()); !a.FromStream || a.Seeded {
		t.Fatalf("a: %+v", a)
	}
	seed := func(g string, ids ...string) bool {
		m := Membership{Generation: -1, ProtocolType: "consumer", Protocol: "range"}
		for _, id := range ids {
			m.Members = append(m.Members, Member{ID: id})
		}
		return st.seed(g, m, clk.Now(), clk.Now())
	}
	if seed("a", "m9") {
		t.Fatal("a seed replaced what the stream read, before any gap")
	}

	st.fail([]kgo.FetchError{{Topic: Topic, Partition: 3, Err: kerr.TopicAuthorizationFailed}}, clk.Now())
	if s := st.status(clk.Now()); s.Gaps != 0 {
		t.Errorf("a refusal is no gap: %d", s.Gaps)
	}
	if a := groupOf(t, st, "a", clk.Now()); !a.FromStream {
		t.Fatalf("a refusal made the view old: %+v", a)
	}

	st.fail([]kgo.FetchError{{Topic: Topic, Partition: 3, Err: &kgo.ErrDataLoss{Topic: Topic, Partition: 3, ConsumedTo: 40, ResetTo: 90}}}, clk.Now())
	if s := st.status(clk.Now()); s.Gaps != 1 || s.Errors != 2 {
		t.Errorf("status: gaps %d, errors %d", s.Gaps, s.Errors)
	}
	for _, name := range []string{"a", "b"} {
		if g := groupOf(t, st, name, clk.Now()); g.FromStream || g.Seeded {
			t.Errorf("%s is still the reference after a gap: %+v", name, g)
		}
	}
	if !seed("a", "m1", "m7") {
		t.Fatal("a seed was refused after the gap")
	}
	// The record that comes after is compared with the new reference, not with the old view.
	st.feed(clk.Now(), groupRecord("a", 9, clk.Now().Add(time.Second), 3, m1))
	a := groupOf(t, st, "a", clk.Now())
	if n := len(a.Rebalances); n != 2 || ids(a.Rebalances[n-1].Left) != "[m7]" || a.Rebalances[n-1].Baseline || a.Rebalances[n-1].Generation != 9 {
		t.Errorf("a: %+v", a.Rebalances)
	}
}
