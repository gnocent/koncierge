package fake

import (
	"testing"
	"time"
)

// The sink of the video fails at J-1 3:00 Paris, J0 being the day of the end of the replay, and no sooner; its other task and the
// other connectors keep running.
func TestVideoAnalyticsFailsItsTaskAtThreeOfTheDayBeforeTheEnd(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skip("no zone data")
	}
	end := time.Date(2026, 11, 10, 23, 59, 30, 0, time.UTC) // 0:59 on 11/11 in Paris: J0 is the 11th, J-1 the 10th
	now := time.Date(2026, 11, 10, 2, 59, 0, 0, paris)
	c := VideoAnalytics(func() time.Time { return now }, end)
	if _, tasks, ok := c.State("s3-sink-clickstream"); !ok || tasks[1] != "RUNNING" {
		t.Fatalf("before 3:00: %v %v", tasks, ok)
	}
	now = time.Date(2026, 11, 10, 3, 0, 0, 0, paris)
	_, tasks, _ := c.State("s3-sink-clickstream")
	if tasks[1] != "FAILED" || tasks[0] != "RUNNING" {
		t.Errorf("J-1 3:00: tasks %v", tasks)
	}
	if st, _, _ := c.State("jdbc-source-crm-accounts"); st != "RUNNING" {
		t.Errorf("the source: %s", st)
	}
}

// FailTaskAt leaves a running task alone until its date, then fails it with the trace.
func TestFailTaskAtWaitsForItsDate(t *testing.T) {
	now := time.Date(2026, 11, 10, 3, 0, 0, 0, time.UTC)
	c := Demo()
	c.SetClock(func() time.Time { return now })
	name := "orders-source"
	if _, tasks, ok := c.State(name); !ok || tasks[0] != "RUNNING" {
		t.Fatalf("the connector of the demo: %v %v", tasks, ok)
	}
	c.FailTaskAt(name, 0, VideoTrace, now.Add(time.Hour))
	if _, tasks, _ := c.State(name); tasks[0] != "RUNNING" {
		t.Fatalf("before its date: %v", tasks)
	}
	now = now.Add(time.Hour)
	if _, tasks, _ := c.State(name); tasks[0] != "FAILED" {
		t.Errorf("at its date: %v", tasks)
	}
}
