package clusters

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/collector"
)

// The calendar of a block of the dashboard, read from the series of the collection. The date of the rig (t0) is
// 2026-10-26 12:00 UTC, 14:00 in the zone of the test (UTC+2).

type calendarAnswer struct {
	Calendar *struct {
		From  int64        `json:"from"`
		Days  []string     `json:"days"`
		Hours [][]*float64 `json:"hours"`
		Unit  string       `json:"unit"`
	} `json:"calendar"`
}

func (r *rig) calendarAnswer(id string, b map[string]any) calendarAnswer {
	r.t.Helper()
	var a calendarAnswer
	if err := json.Unmarshal([]byte(r.rawDataNull(id, b)), &a); err != nil {
		r.t.Fatal(err)
	}
	return a
}

func calendarBlock(measure, window string) map[string]any {
	return map[string]any{"form": "calendar", "clusters": []string{"demo"}, "object": "topic",
		"selection": map[string]any{"mode": "names", "names": []string{"orders"}}, "measure": measure, "window": window}
}

func TestDashCalendarReadsTheRateOfACounterByLocalHour(t *testing.T) {
	r := newRig(t)
	r.run(4)
	r.c.usualZone = usualTestZone
	// 10 messages per second for 10 days, 100 from 08:00 to 09:00 UTC (10:00 local) on the day of the rig.
	r.seedRate(collector.KindTopicEnd, "orders", t0.Add(-10*24*time.Hour), t0, func(at time.Time) float64 {
		if !at.Before(t0.Add(-4*time.Hour)) && at.Before(t0.Add(-3*time.Hour)) {
			return 100
		}
		return 10
	})
	a := r.calendarAnswer("c1", calendarBlock("topic_rate", "7d"))
	if a.Calendar == nil || len(a.Calendar.Days) != 7 || len(a.Calendar.Hours) != 7 {
		t.Fatalf("answer %+v", a.Calendar)
	}
	if a.Calendar.Days[6] != "2026-10-26" || a.Calendar.Days[0] != "2026-10-20" {
		t.Errorf("days %v", a.Calendar.Days)
	}
	today := a.Calendar.Hours[6]
	if len(today) != 15 {
		t.Fatalf("today has %d cells, want 15 (hours 0 to 14)", len(today))
	}
	if today[10] == nil || *today[10] < 99 || *today[10] > 101 {
		t.Errorf("10:00 local: %v, want about 100", today[10])
	}
	if today[9] == nil || *today[9] < 9.9 || *today[9] > 10.1 {
		t.Errorf("09:00 local: %v, want about 10", today[9])
	}
	// seeded for 10 days: the first days of the window have a measure, the one before the seed none
	if row := a.Calendar.Hours[0]; len(row) != 24 || row[12] == nil || *row[12] < 9.9 || *row[12] > 10.1 {
		t.Errorf("first day: %v", row)
	}
	if a.Calendar.Unit != "messages per second" {
		t.Errorf("unit %q", a.Calendar.Unit)
	}
}

func TestDashCalendarReadsASizeAndLeavesTheHoursWithoutMeasureNull(t *testing.T) {
	r := newRig(t)
	r.run(4)
	r.c.usualZone = usualTestZone
	// 5000 bytes (the store keeps thousandths) for the last 3 days only.
	r.seedSeries(collector.KindTopicBytes, "orders", t0.Add(-3*24*time.Hour), t0, func(time.Time) float64 { return 5 })
	a := r.calendarAnswer("c2", calendarBlock("topic_size", "7d"))
	if a.Calendar == nil || len(a.Calendar.Hours) != 7 {
		t.Fatalf("answer %+v", a.Calendar)
	}
	for i := 0; i < 3; i++ {
		for h, c := range a.Calendar.Hours[i] {
			if c != nil {
				t.Fatalf("day %d hour %d: %v, no measure there", i, h, *c)
			}
		}
	}
	if len(a.Calendar.Hours[6]) != 15 || a.Calendar.Hours[6][14] == nil {
		t.Errorf("today: %d cells, the current hour %v", len(a.Calendar.Hours[6]), a.Calendar.Hours[6][len(a.Calendar.Hours[6])-1])
	}
	for _, c := range []struct {
		name      string
		day, hour int
	}{{"a full day", 5, 12}, {"the hour before the current one", 6, 13}} {
		if got := a.Calendar.Hours[c.day][c.hour]; got == nil || *got != 5000 {
			t.Errorf("%s: %s, want 5000", c.name, calCell(got))
		}
	}
}

// A measure of the cluster (the sum of its brokers): the selection is all, the block names the cluster.
func TestDashCalendarReadsAMeasureOfTheCluster(t *testing.T) {
	r := newRig(t)
	r.run(4)
	r.c.usualZone = usualTestZone
	for _, b := range r.c.coll.Latest().Topology.Brokers {
		r.seedSeries(collector.KindBrokerDisk, strconv.Itoa(int(b.ID)), t0.Add(-3*24*time.Hour), t0, func(time.Time) float64 { return 5 })
	}
	blk := calendarBlock("cluster_size", "7d")
	blk["object"], blk["selection"] = "cluster", map[string]any{"mode": "all"}
	a := r.calendarAnswer("c3", blk)
	if a.Calendar == nil || len(a.Calendar.Hours) != 7 || a.Calendar.Hours[5][12] == nil || *a.Calendar.Hours[5][12] <= 0 {
		t.Fatalf("answer %+v", a.Calendar)
	}
}
