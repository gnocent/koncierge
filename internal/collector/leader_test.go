package collector

import (
	"testing"
	"time"

	"koncierge/internal/offsetstream"
)

// The leader of a group is the stream's, with the reason when it has none; the delays go with the members; the commit
// rates are the stream's, by second.
func TestTheLeaderComesFromTheStreamAndSaysWhyItIsMissing(t *testing.T) {
	r := newRig(t)
	if _, why := r.coll.Leader("g"); why != LeaderNoStream {
		t.Fatalf("no stream: %q", why)
	}
	fs := newFakeStream(offsetstream.Starting)
	r.withStream(fs)
	if _, why := r.coll.Leader("g"); why != LeaderNoStream {
		t.Fatalf("a stream not live: %q", why)
	}
	fs.setState(offsetstream.Live)
	fs.mu.Lock()
	fs.groups["g"] = offsetstream.GroupInfo{Name: "g", FromStream: true, Membership: offsetstream.Membership{Generation: 4, Leader: "m2",
		Members: []offsetstream.Member{{ID: "m1", ClientID: "a", ClientHost: "10.0.0.1"}, {ID: "m2", ClientID: "b", ClientHost: "10.0.0.2", SessionTimeoutMs: 45000, RebalanceTimeoutMs: 300000}}},
		Rebalances: []offsetstream.Rebalance{{Generation: 3, AssignMs: 1, AssignKnown: true}, {Generation: 4, At: start, AssignMs: 14000, AssignKnown: true}}}
	fs.groups["empty"] = offsetstream.GroupInfo{Name: "empty", FromStream: true}
	fs.groups["seeded"] = offsetstream.GroupInfo{Name: "seeded", Seeded: true, Membership: offsetstream.Membership{Leader: "x"}}
	fs.mu.Unlock()
	li, why := r.coll.Leader("g")
	if why != "" || li.Member != "m2" || li.ClientID != "b" || li.Host != "10.0.0.2" || !li.AssignKnown || li.AssignMs != 14000 || li.At != start.UnixMilli() {
		t.Errorf("leader: %+v %q", li, why)
	}
	for name, want := range map[string]string{"empty": LeaderNoMember, "seeded": LeaderNotHeld, "absent": LeaderNotHeld} {
		if _, why := r.coll.Leader(name); why != want {
			t.Errorf("%s: %q, want %q", name, why, want)
		}
	}
	to := r.coll.Timeouts("g")
	if len(to) != 1 || to["m2"] != (MemberTimeouts{Session: 45000, Rebalance: 300000}) {
		t.Errorf("timeouts: %v", to)
	}
}

func TestTheCommitRatesAreTheWholeMinutesPerSecond(t *testing.T) {
	r := newRig(t)
	if r.coll.CommitRates() != nil {
		t.Fatal("no stream, no rate")
	}
	fs := newFakeStream(offsetstream.Live)
	fs.started = start.Add(-time.Hour)
	r.withStream(fs)
	per := make([]uint32, 15)
	for i := range per {
		per[i] = 600 // the last minute is the one under way and does not count
	}
	fs.mu.Lock()
	fs.groups["busy"] = offsetstream.GroupInfo{Name: "busy", PerMinute: per}
	fs.groups["idle"] = offsetstream.GroupInfo{Name: "idle", PerMinute: make([]uint32, 15)}
	fs.mu.Unlock()
	got := r.coll.CommitRates()
	if len(got) != 1 || got["busy"] != 10 {
		t.Errorf("rates: %v", got)
	}
	fs.setState(offsetstream.Failing)
	if r.coll.CommitRates() != nil {
		t.Error("a stream that is not live gives no rate")
	}
}
