package collector

import (
	"testing"

	"koncierge/internal/source"
)

// The limit in force counts, the setting of the broker included; not read, the one set on the topic; -1 is no limit.
func TestTheRetentionInBytesIsTheOneInForce(t *testing.T) {
	topo := &source.Topology{Topics: []source.Topic{
		{Name: "set", RetentionBytes: 1 << 30},
		{Name: "broker", RetentionBytes: 1 << 20, Config: map[string]string{}},
		{Name: "none", RetentionBytes: -1, Config: map[string]string{"retention.bytes": "100"}},
		{Name: "unread", Config: map[string]string{"retention.bytes": "100"}},
		{Name: "unreadnone", Config: map[string]string{"retention.bytes": "-1"}},
		{Name: "plain"},
	}}
	got := retExtras(topo)
	for name, want := range map[string]bool{"set": true, "broker": true, "none": false, "unread": true, "unreadnone": false, "plain": false} {
		if got[name].bytes != want {
			t.Errorf("%s: bytes %v, want %v", name, got[name].bytes, want)
		}
	}
}

// The room of a pair is the smallest distance between a position and the start of the log, over the partitions that are
// behind and not passed by the purge; it is turned into seconds by the speed of the topic.
func TestTheRoomBeforeThePurgeIsTheClosestPartition(t *testing.T) {
	r := newRig(t)
	r.run(1)
	at := r.clk.Now().UnixMilli()
	r.coll.feed(&source.OffsetsSample{At: at,
		End:   map[string]map[int32]int64{"t": {0: 150, 1: 150, 2: 150}},
		Start: map[string]map[int32]int64{"t": {0: 100, 1: 100, 2: 100}},
		Commits: map[string]map[string]map[int32]int64{
			"both":    {"t": {0: 40, 1: 120, 2: 130}},
			"caught":  {"t": {0: 150, 1: 150, 2: 150}},
			"nostart": {"t": {0: 120}},
		}}, false)
	c := r.coll
	if l := c.lags["both|t"].lost; !l.roomKnown || l.room != 20 {
		t.Errorf("room %d (known %v), want 20: the partition passed by the purge and the others do not count", l.room, l.roomKnown)
	}
	if l := c.lags["caught|t"].lost; l.roomKnown {
		t.Errorf("a group with no lag has a room of %d", l.room)
	}
	// Two partitions of 1 message/s of the topic in all: 20 messages of room times 2 partitions over 2 messages/s.
	c.bufMu.Lock()
	c.routes["t"] = &route{leader: make([]int32, 2)}
	c.topics["t"] = &topicTrack{ends: []counter{{at: 0, v: 0}, {at: 60_000, v: 120}}}
	c.bufMu.Unlock()
	g := r.pairLag("both", "t")
	if g.RoomS != 20 {
		t.Errorf("RoomS %v, want 20", g.RoomS)
	}
	c.bufMu.Lock()
	c.topics["t"] = &topicTrack{}
	c.bufMu.Unlock()
	if g := r.pairLag("both", "t"); g.RoomS != 0 {
		t.Errorf("RoomS %v without a speed, want 0 (unknown)", g.RoomS)
	}
}

// A log that starts at 0 was never purged: it gives no room.
func TestALogThatStartsAtZeroHasNoRoom(t *testing.T) {
	r := newRig(t)
	r.run(1)
	r.coll.feed(&source.OffsetsSample{At: r.clk.Now().UnixMilli(),
		End:     map[string]map[int32]int64{"t": {0: 150}},
		Start:   map[string]map[int32]int64{"t": {0: 0}},
		Commits: map[string]map[string]map[int32]int64{"g": {"t": {0: 40}}}}, false)
	if l := r.coll.lags["g|t"].lost; l.roomKnown {
		t.Errorf("room %d for a log that was never purged", l.room)
	}
}
