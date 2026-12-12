package clusters

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// The page says when the history of the internal topics starts: the first capture that read the cluster, no older than
// the 15 days shown; 0 where it is not known.
func TestStreamsHistoryStartIsTheFirstReadCapturedCappedAtFifteenDays(t *testing.T) {
	const now = 100 * tDay
	short := streamsHistoryFrom([]string{"a"}, nil, nil, now-3*tDay)
	if got := streamsHistoryStart(short, now); got != now-3*tDay {
		t.Errorf("three days of history: %d", got)
	}
	long := streamsHistoryFrom([]string{"a"}, nil, nil, now-40*tDay)
	if got := streamsHistoryStart(long, now); got != now-streamsHistoryMs {
		t.Errorf("forty days: capped at the 15 days shown, got %d", got)
	}
	if got := streamsHistoryStart(streamsHistory{}, now); got != 0 {
		t.Errorf("unread history: %d", got)
	}
}

func TestStreamsRouteServesTheStartOfTheHistoryLiveOnly(t *testing.T) {
	r := streamsRig(t)
	const path = "/api/v1/clusters/demo/streams/orders-enricher"
	r.c.streamsMemo.compute = func(*Cluster, context.Context, time.Time) *streamsReport {
		return &streamsReport{At: r.clk.Now().UnixMilli(), HistoryStart: 1234, Apps: map[string]*streamsAppReport{}}
	}
	r.c.streamsPass(r.ctx)
	var o struct {
		HistoryStart int64 `json:"history_start"`
	}
	if r.get(path, &o); o.HistoryStart != 1234 {
		t.Errorf("live: %d", o.HistoryStart)
	}
	o.HistoryStart = 0
	r.get(fmt.Sprintf("%s?at=%d", path, r.clk.Now().Add(-5*time.Minute).UnixMilli()), &o)
	if o.HistoryStart != 0 {
		t.Errorf("at a date: %d", o.HistoryStart)
	}
}
