package offsetstream

import (
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// withState rewrites the CurrentStateTimestamp (ms; 0 keeps none) and the version of a group record.
func withState(r *kgo.Record, version int16, stateMs int64) *kgo.Record {
	var v kmsg.GroupMetadataValue
	if err := v.ReadFrom(r.Value); err != nil {
		panic(err)
	}
	v.Version = version
	v.CurrentStateTimestamp = stateMs
	r.Value = v.AppendTo(nil)
	return r
}

func lastRebalance(t *testing.T, st *state) Rebalance {
	t.Helper()
	rs := st.rebalancesSince(0)
	if len(rs) == 0 {
		t.Fatal("no rebalance")
	}
	return rs[len(rs)-1]
}

func TestTheLeaderAndTheHostOfAGenerationAreKept(t *testing.T) {
	st, clk := newTestState()
	at := clk.Now()
	st.feed(at, withState(groupRecord("g", 3, at, 3, testMember{id: "m1", topic: "t"}, testMember{id: "m2", topic: "t"}), 3, at.Add(-14*time.Second).UnixMilli()))
	rb := lastRebalance(t, st)
	if rb.Leader != "m1" || rb.LeaderClientID != "client-m1" || rb.LeaderHost != "10.0.0.1" {
		t.Errorf("leader: %+v", rb)
	}
	if !rb.AssignKnown || rb.AssignMs != 14000 {
		t.Errorf("assign: %v %d", rb.AssignKnown, rb.AssignMs)
	}
	gi, _ := st.group("g", clk.Now())
	if gi.Leader != "m1" || gi.Members[0].ClientHost != "10.0.0.1" || gi.Members[0].ClientID != "client-m1" || gi.Members[0].RebalanceTimeoutMs != 60000 {
		t.Errorf("membership: %+v", gi)
	}
}

func TestTheAssignDurationIsAbsentWhenItCannotBeBelieved(t *testing.T) {
	for _, c := range []struct {
		name    string
		version int16
		state   func(time.Time) int64
	}{
		{"v1 has no CurrentStateTimestamp", 1, func(at time.Time) int64 { return at.Add(-3 * time.Second).UnixMilli() }},
		{"no timestamp", 3, func(time.Time) int64 { return 0 }},
		{"negative gap", 3, func(at time.Time) int64 { return at.Add(time.Second).UnixMilli() }},
		{"over an hour", 3, func(at time.Time) int64 { return at.Add(-61 * time.Minute).UnixMilli() }},
	} {
		t.Run(c.name, func(t *testing.T) {
			st, clk := newTestState()
			at := clk.Now()
			st.feed(at, withState(groupRecord("g", 3, at, 3, testMember{id: "m1", topic: "t"}), c.version, c.state(at)))
			rb := lastRebalance(t, st)
			if rb.AssignKnown || rb.AssignMs != 0 {
				t.Errorf("assign: %v %d", rb.AssignKnown, rb.AssignMs)
			}
			if rb.Leader != "m1" {
				t.Errorf("leader: %q", rb.Leader)
			}
		})
	}
	st, clk := newTestState()
	at := clk.Now()
	st.feed(at, withState(groupRecord("g", 3, at, 3, testMember{id: "m1", topic: "t"}), 3, at.Add(-time.Hour).UnixMilli()))
	if rb := lastRebalance(t, st); !rb.AssignKnown || rb.AssignMs != 3600000 {
		t.Errorf("exactly an hour is kept: %+v", rb)
	}
}

func TestAGenerationWrittenAgainIsNoNewRebalance(t *testing.T) {
	st, clk := newTestState()
	at := clk.Now()
	rec := func() *kgo.Record {
		return withState(groupRecord("g", 3, at, 3, testMember{id: "m1", topic: "t"}), 3, at.Add(-2*time.Second).UnixMilli())
	}
	st.feed(at, rec())
	st.feed(at, rec())
	if n := len(st.rebalancesSince(0)); n != 1 {
		t.Errorf("rebalances: %d", n)
	}
}

func TestTheHostOfAnAddressWithoutASlashIsKept(t *testing.T) {
	st, clk := newTestState()
	at := clk.Now()
	r := groupRecord("g", 3, at, 3, testMember{id: "m1", topic: "t"})
	var v kmsg.GroupMetadataValue
	_ = v.ReadFrom(r.Value)
	v.Members[0].ClientHost = "10.0.0.9"
	r.Value = v.AppendTo(nil)
	st.feed(at, r)
	if rb := lastRebalance(t, st); rb.LeaderHost != "10.0.0.9" {
		t.Errorf("host: %q", rb.LeaderHost)
	}
}
