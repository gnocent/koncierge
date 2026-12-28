package clusters

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

func TestBrokerChanges(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: jbod\n")
	r.run(8)
	write := func(typ, subject string, details map[string]any) {
		t.Helper()
		ok, err := r.c.hist.RecordEvents(context.Background(), 0, []store.NewEvent{{Type: typ, Severity: store.SevInfo, Subject: subject, Details: details}})
		if err != nil || !ok {
			t.Fatalf("%v %v", ok, err)
		}
		r.run(2)
	}
	read := func(query string) (got brokerChangesOut) {
		t.Helper()
		r.run(4) // past the minute of the last reading kept
		if st := r.get("/api/v1/clusters/demo/brokers/1/changes"+query, &got); st != 200 {
			t.Fatalf("status %d", st)
		}
		return got
	}
	if st := r.get("/api/v1/clusters/demo/brokers/99/changes", nil); st != 404 {
		t.Errorf("unknown broker: %d", st)
	}
	write(store.EvBrokerLeft, "1", map[string]any{"how": "clean"})
	write(store.EvLeaderChanged, "t/0", map[string]any{"from": 1, "to": 2})
	write(store.EvBrokerRestarted, "1", map[string]any{"down_ms": 60_000})
	write(store.EvBrokerConfigChanged, "1", map[string]any{"changes": []map[string]string{{"key": "log.retention.hours", "from": "168", "to": "72"}}})
	write(store.EvReplicasChanged, "t/1", map[string]any{"from": []int32{2, 3}, "to": []int32{2, 1}})

	got := read("")
	if got.Partial || got.Reach != 0 || got.Total != len(got.Changes) || got.Window.ISRMax == nil {
		t.Errorf("%+v", got)
	}
	if got.Counts[diag.ChangeStop] != 1 || got.Counts[diag.ChangeConfig] != 1 || got.Counts[diag.ChangeMoved] != 1 {
		t.Fatalf("%v", got.Counts)
	}
	for _, c := range got.Changes {
		switch c.Kind {
		case diag.ChangeStop:
			if c.Led == nil || c.Led.Count != 1 || c.To == 0 || c.ID == "" {
				t.Errorf("stop: %+v", c)
			}
		case diag.ChangeConfig:
			if len(c.Lines) != 1 || *c.Lines[0].New != "72" {
				t.Errorf("config: %+v", c)
			}
		case diag.ChangeMoved:
			if c.Received != 1 {
				t.Errorf("moved: %+v", c)
			}
		}
	}

	// The bound of the reading is reached: 20 pages of one event, the newest.
	defer func(n int) { eventsPage = n }(eventsPage)
	eventsPage = 1
	var dates []int64
	for i := range recentPages + 5 {
		write(store.EvISRShrunk, "t/"+strconv.Itoa(i+10), map[string]any{"removed": []int32{2}})
		last, _, err := r.c.hist.Events(context.Background(), 0, r.clk.Now().UnixMilli(), []string{store.EvISRShrunk}, 1, nil)
		if err != nil {
			t.Fatal(err)
		}
		dates = append(dates, last[0].TsHi)
	}
	got = read("?from=" + strconv.FormatInt(t0.UnixMilli(), 10))
	if !got.Partial || got.Reach != dates[len(dates)-recentPages] {
		t.Errorf("partial %v, reach %d, want %d", got.Partial, got.Reach, dates[len(dates)-recentPages])
	}
	if got.Counts[diag.ChangeStop] != 1 || got.Counts[diag.ChangeConfig] != 1 || got.Counts[diag.ChangeMoved] != 0 {
		t.Errorf("what stays: %v", got.Counts)
	}
}

// A broker that left an ISR before the window and is still out of it was touched all along.
func TestBrokerChangesOfAnISRLeftBeforeTheWindow(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: jbod\n")
	r.run(8)
	if err := r.sim.ShrinkISR(1, 4, 48*time.Hour); err != nil {
		t.Fatal(err)
	}
	r.run(200)
	from := r.clk.Now().Add(-20 * time.Minute).UnixMilli()
	var got brokerChangesOut
	if st := r.get("/api/v1/clusters/demo/brokers/1/changes?from="+strconv.FormatInt(from, 10), &got); st != 200 {
		t.Fatalf("status %d", st)
	}
	i := slices.IndexFunc(got.Changes, func(c diag.BrokerChange) bool { return c.Kind == diag.ChangeISR })
	if i < 0 || !got.Changes[i].Before || got.Changes[i].To != 0 || got.Changes[i].PartitionsMax != 4 {
		t.Errorf("%+v", got.Changes)
	}
}

// The newest events of the whole cluster no longer hold the stop of a broker restarted first: its period is read again. Who
// made a change is told only to who may read the journal.
func TestBrokerChangesOfTheFirstRestarted(t *testing.T) {
	r := newRig(t)
	r.run(8)
	write := func(typ, subject string, details map[string]any) {
		t.Helper()
		ok, err := r.c.hist.RecordEvents(context.Background(), 0, []store.NewEvent{{Type: typ, Severity: store.SevInfo, Subject: subject, Details: details}})
		if err != nil || !ok {
			t.Fatalf("%v %v", ok, err)
		}
		r.run(2)
	}
	write(store.EvBrokerLeft, "1", map[string]any{"how": "clean"})
	write(store.EvLeaderChanged, "t/0", map[string]any{"from": 1, "to": 2})
	write(store.EvISRShrunk, "t/0", map[string]any{"removed": []int32{1}})
	write(store.EvISRExpanded, "t/0", map[string]any{"added": []int32{1}})
	now := r.clk.Now().UnixMilli()
	write(store.EvBrokerRestarted, "1", map[string]any{"down_ms": 60_000, "synced_at": now, "led_at": now})
	write(store.EvBrokerLeft, "2", map[string]any{"how": "clean"})
	r.run(100)
	defer func(n int) { eventsPage = n }(eventsPage)
	eventsPage = 1
	for i := range recentPages + 5 {
		write(store.EvISRShrunk, "u/"+strconv.Itoa(i), map[string]any{"removed": []int32{3}})
	}
	var got brokerChangesOut
	if st := r.get("/api/v1/clusters/demo/brokers/1/changes", &got); st != 200 {
		t.Fatalf("status %d", st)
	}
	var stop, isr *diag.BrokerChange
	for i, c := range got.Changes {
		switch c.Kind {
		case diag.ChangeStop:
			stop = &got.Changes[i]
		case diag.ChangeISR:
			isr = &got.Changes[i]
		}
	}
	if !got.Partial || stop == nil || stop.Led == nil || stop.SyncedAt != now || stop.LedAt != now || isr == nil || isr.To == 0 {
		t.Fatalf("partial %v, stop %+v, isr %+v", got.Partial, stop, isr)
	}
	// It left the ISR between two figures of the series, which says 0: the window counts it all the same.
	if isr.PartitionsMax == 0 || got.Window.ISRMax == nil || *got.Window.ISRMax != int64(isr.PartitionsMax) {
		t.Errorf("isr_max %v, want %d", got.Window.ISRMax, isr.PartitionsMax)
	}
	if !slices.ContainsFunc(got.Neighbours, func(n changeNeighbour) bool { return n.Broker == 2 && len(n.Changes) == 2 }) {
		t.Errorf("neighbours: %+v", got.Neighbours)
	}

	h := &handlers{s: r.server, reg: r.reg}
	in := []diag.BrokerChange{{Kind: diag.ChangeMoved, JobActor: "ada"}}
	signed, err := h.signChanges(context.Background(), r.c, "1", 0, now, in)
	if err != nil || signed[0].By != "ada" || in[0].By != "" {
		t.Errorf("%v %+v %+v", err, signed, in)
	}
	signed = append(signed, diag.BrokerChange{Kind: diag.ChangeStop})
	hideAuthors(signed)
	if signed[0].By != "" || !signed[0].ByHidden || signed[1].ByHidden {
		t.Errorf("hidden: %+v", signed)
	}
}
