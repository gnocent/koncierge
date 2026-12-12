package collector

import (
	"testing"
	"time"

	"koncierge/internal/offsetstream"
)

// reprocessStream is a stream that tells the jumps of the validations.
type reprocessStream struct {
	*fakeStream
	jumps map[string][2]int64
}

func (s *reprocessStream) Reprocess(g string) (uint64, int64, bool) {
	j, ok := s.jumps[g]
	return uint64(j[0]), j[1], ok
}

// The window of reprocessing is the stream's, and each way of not knowing it has its own reason.
func TestTheReprocessWindowIsTheStreamsAndSaysWhyItIsMissing(t *testing.T) {
	r := newRig(t)
	if w, why := r.coll.ReprocessReader()("g"); w != nil || why != "" {
		t.Fatalf("no stream: %v %q", w, why)
	}
	fs := newFakeStream(offsetstream.Starting)
	rs := &reprocessStream{fakeStream: fs, jumps: map[string][2]int64{"g": {96000, 240000}, "fresh": {0, 0}}}
	r.coll.mu.Lock()
	r.coll.stream = rs
	r.coll.mu.Unlock()
	if _, why := r.coll.ReprocessReader()("g"); why != ReprocessStreamOff {
		t.Fatalf("a stream not live: %q", why)
	}
	fs.setState(offsetstream.Live)
	last := r.coll.clk.Now()
	fs.mu.Lock()
	fs.groups["g"] = offsetstream.GroupInfo{Name: "g", FromStream: true, LastCommit: last}
	fs.groups["fresh"] = offsetstream.GroupInfo{Name: "fresh", FromStream: true, LastCommit: last}
	fs.groups["big"] = offsetstream.GroupInfo{Name: "big", FromStream: true, CommitsUntracked: true}
	fs.groups["lost"] = offsetstream.GroupInfo{Name: "lost", FromStream: true}
	fs.mu.Unlock()
	read := r.coll.ReprocessReader()
	if w, why := read("g"); why != "" || w == nil || *w != (Reprocess{Messages: 96000, EveryMs: 240000, At: last.UnixMilli()}) {
		t.Errorf("g: %+v %q", w, why)
	}
	for name, want := range map[string]string{"fresh": ReprocessUnseen, "absent": ReprocessUnseen, "big": ReprocessUntracked, "lost": ReprocessUntracked} {
		if w, why := read(name); w != nil || why != want {
			t.Errorf("%s: %v %q, want %q", name, w, why, want)
		}
	}
	fs.mu.Lock()
	fs.groups["g"] = offsetstream.GroupInfo{Name: "g", FromStream: true, LastCommit: last.Add(-13 * time.Minute)} // 3 cadences of 4 min gone
	fs.mu.Unlock()
	if w, why := r.coll.ReprocessReader()("g"); w != nil || why != ReprocessIdle {
		t.Errorf("a validation older than several cadences: %v %q", w, why)
	}
	fs.mu.Lock()
	fs.dropped.Groups = 3
	fs.mu.Unlock()
	if _, why := r.coll.ReprocessReader()("absent"); why != ReprocessUntracked {
		t.Errorf("a stream with no room for every group: %q", why)
	}
	fs.mu.Lock()
	fs.capped = last
	fs.mu.Unlock()
	if _, why := r.coll.ReprocessReader()("g"); why != ReprocessCapped {
		t.Errorf("capped: %q", why)
	}
}
