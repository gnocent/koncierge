package clusters

import (
	"testing"
	"time"

	"koncierge/internal/connect"
	"koncierge/internal/diag"
)

// dlqSeed puts the total of a queue at each slot of 5 minutes: slots[i] is the total at the slot i steps after from.
func dlqSeed(r *rig, topic string, from time.Time, slots []int64) {
	r.seedRaw("topic_end", topic, from, from.Add(time.Duration(len(slots)-1)*5*time.Minute), func(t time.Time) (int64, bool) {
		i := int(t.Sub(from) / (5 * time.Minute))
		return slots[i], slots[i] >= 0
	})
}

func TestConnectDLQCounts(t *testing.T) {
	r := connectSimRig(t)
	now := r.clk.Now().Truncate(5 * time.Minute).Add(2 * time.Minute)
	from := now.Add(-26 * time.Hour).Truncate(5 * time.Minute)
	n := int(now.Sub(from)/(5*time.Minute)) + 1
	slots := make([]int64, n)
	for i := range slots {
		slots[i] = 1000
	}
	// 5 entries 50 minutes ago, 3 in the slot that ended 10 minutes ago, a fall (topic made again) then 2 more.
	bump := func(ago time.Duration, by int64) {
		i := int(now.Add(-ago).Sub(from) / (5 * time.Minute))
		for j := i; j < n; j++ {
			slots[j] += by
		}
	}
	bump(50*time.Minute, 5)
	bump(15*time.Minute, 3)
	st, err := r.c.dlqCount(r.ctx, "dlq.none", now)
	if err != nil || st.In24h != 0 || st.LastBy != 0 || st.Since != now.UnixMilli() {
		t.Fatalf("no series: %+v %v", st, err)
	}
	dlqSeed(r, "dlq.shop", from, slots)
	st, err = r.c.dlqCount(r.ctx, "dlq.shop", now)
	if err != nil || st.In24h != 8 || st.In1h != 8 || st.Since != 0 || st.Hourly[23] != 8 || len(st.Hourly) != 24 {
		t.Fatalf("counts: %+v %v", st, err)
	}
	// The slot of 15 min ago starts at T and ends 10 min ago, to the second of the clock's step.
	end := now.Add(-15 * time.Minute).Truncate(5 * time.Minute).Add(5 * time.Minute)
	if st.LastBy != end.UnixMilli() {
		t.Errorf("last by %d, want %d", st.LastBy, end.UnixMilli())
	}
	// A fall counts for nothing; the rise after it does (2, with the 5 of 50 minutes ago).
	for j := n - 6; j < n; j++ {
		slots[j] = 0
	}
	slots[n-2], slots[n-1] = 2, 2
	dlqSeed(r, "dlq.shop", from, slots)
	if st, _ = r.c.dlqCount(r.ctx, "dlq.shop", now); st.In1h != 7 {
		t.Errorf("after a fall: %+v", st)
	}
	// A hole carries the rise over to the next point.
	hole := make([]int64, n)
	for i := range hole {
		hole[i] = 10
	}
	hole[n-3], hole[n-2], hole[n-1] = -1, -1, 14
	dlqSeed(r, "dlq.hole", from, hole)
	if st, _ = r.c.dlqCount(r.ctx, "dlq.hole", now); st.In1h != 4 {
		t.Errorf("hole: %+v", st)
	}
	// A series that starts 3 hours ago does not cover the day: the counts are said to be from then.
	late := now.Add(-3 * time.Hour).Truncate(5 * time.Minute)
	dlqSeed(r, "dlq.late", late, []int64{1, 1, 4})
	if st, _ = r.c.dlqCount(r.ctx, "dlq.late", now); st.Since != late.UnixMilli() {
		t.Errorf("late: %+v", st)
	}
}

func TestConnectDLQIssues(t *testing.T) {
	sink := connect.Connector{Name: "s1", Type: connect.Sink, Config: map[string]string{dlqTopicKey: "dlq.a"}}
	source := connect.Connector{Name: "src", Type: connect.Source}
	rd := connectReading{list: []connect.Connector{sink, source, {Name: "s2", Type: connect.Sink}}}
	at := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		ago  time.Duration
		open bool
	}{{10 * time.Minute, true}, {15 * time.Minute, true}, {20 * time.Minute, false}} {
		rd.dlq = map[string]dlqStat{"dlq.a": {At: at.UnixMilli(), LastBy: at.Add(-c.ago).UnixMilli(), In1h: 4}}
		got := dlqIssues("main", rd)
		if (len(got) == 1) != c.open {
			t.Errorf("last entry ended %v ago: %d issues", c.ago, len(got))
		}
		if c.open && (got[0].ID != "connector_dlq:main/s1" || got[0].Kind != diag.KindConnectorDLQ || got[0].Counts.DeadLetters != 4) {
			t.Errorf("issue: %+v", got[0])
		}
	}
}

func TestConnectDLQOfASinkAndASource(t *testing.T) {
	r := connectSimRig(t)
	cc := r.c.connects[0]
	cfg := map[string]string{dlqTopicKey: "dlq.shop"}
	cc.mu.Lock()
	cc.last.list = []connect.Connector{
		{Name: "a", Type: connect.Sink, Config: cfg},
		{Name: "b", Type: connect.Sink, Config: cfg},
		{Name: "c", Type: connect.Sink},
		{Name: "src", Type: connect.Source, Config: cfg},
	}
	cc.last.dlq = map[string]dlqStat{"dlq.shop": {Exists: true, In24h: 9, Hourly: make([]int64, 24)}}
	cc.mu.Unlock()
	a := r.c.dlqOutOf("main", cc.snapshot().list[0])
	if a == nil || a.Topic != "dlq.shop" || !a.Read || a.In24h != 9 || len(a.SharedWith) != 1 || a.SharedWith[0] != "main/b" {
		t.Errorf("shared queue: %+v", a)
	}
	if c := r.c.dlqOutOf("main", cc.snapshot().list[2]); c == nil || c.Topic != "" || c.Read {
		t.Errorf("a sink without a queue: %+v", c)
	}
	if s := r.c.dlqOutOf("main", cc.snapshot().list[3]); s != nil {
		t.Errorf("a source has no queue: %+v", s)
	}
}

func TestConnectDLQExistsIsKnownOnlyWithTheTopology(t *testing.T) {
	r := connectSimRig(t)
	cc := r.c.connects[0]
	cc.mu.Lock()
	cc.last.list = []connect.Connector{{Name: "a", Type: connect.Sink, Config: map[string]string{dlqTopicKey: "dlq.shop"}}}
	cc.last.dlq = map[string]dlqStat{"dlq.shop": {Hourly: make([]int64, 24)}}
	cc.mu.Unlock()
	if o := r.c.dlqOutOf("main", cc.snapshot().list[0]); o == nil || !o.Read || o.Exists != nil {
		t.Errorf("topology not read: exists must be unknown: %+v", o)
	}
	for _, exists := range []bool{false, true} {
		cc.mu.Lock()
		cc.last.dlq = map[string]dlqStat{"dlq.shop": {TopologyRead: true, Exists: exists, Hourly: make([]int64, 24)}}
		cc.mu.Unlock()
		if o := r.c.dlqOutOf("main", cc.snapshot().list[0]); o == nil || o.Exists == nil || *o.Exists != exists {
			t.Errorf("topology read, exists=%v: %+v", exists, o)
		}
	}
}
