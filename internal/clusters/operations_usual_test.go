package clusters

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"koncierge/internal/store"
)

func TestOperationPreviewForecast(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	start := r.clk.Now().Add(2 * time.Hour).UnixMilli()
	preview := func() (out operationPreviewOut) {
		st, body := r.post("/api/v1/clusters/demo/operations/preview", opBody("machine", 2, start))
		if st != http.StatusOK {
			t.Fatalf("preview: %d %s", st, body)
		}
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	record := func(details map[string]any) {
		ev := []store.NewEvent{{Type: store.EvBrokerRestarted, Severity: store.SevInfo, Subject: "1", Details: details}}
		if ok, err := r.c.hist.RecordEvents(r.ctx, 0, ev); err != nil || !ok {
			t.Fatalf("%v %v", ok, err)
		}
		r.run(1)
	}
	if out := preview(); out.UsualMs != 0 || out.Forecast != nil {
		t.Fatalf("nothing known: %d %+v", out.UsualMs, out.Forecast)
	}
	// A stop whose catching up was never measured says nothing usual.
	record(map[string]any{"how": store.HowClean, "down_ms": 60_000})
	if out := preview(); out.UsualMs != 0 || out.Forecast != nil {
		t.Fatalf("stop alone: %d %+v", out.UsualMs, out.Forecast)
	}
	now := r.clk.Now().UnixMilli()
	record(map[string]any{"how": store.HowClean, "down_ms": 60_000, "synced_at": now + 10_000})
	out := preview()
	if out.UsualMs <= 60_000 || out.Forecast == nil || len(out.Forecast.Units) != 3 || out.Forecast.Units[0].Down != start || out.Forecast.EndMs < start+out.UsualMs {
		t.Fatalf("known: %d %+v", out.UsualMs, out.Forecast)
	}
}

// The journal is read once by capture, not at each reading of /live.
func TestUsualStopsAreKeptByCapture(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	usual := func() bool {
		of, err := r.c.usualStops(r.ctx)
		if err != nil {
			t.Fatal(err)
		}
		return of([]int32{1}) != nil
	}
	if usual() {
		t.Fatal("nothing known")
	}
	now := r.clk.Now().UnixMilli()
	ev := []store.NewEvent{{Type: store.EvBrokerRestarted, Severity: store.SevInfo, Subject: "1", Details: map[string]any{"how": store.HowClean, "down_ms": 60_000, "synced_at": now}}}
	if ok, err := r.c.hist.RecordEvents(r.ctx, 0, ev); err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	if usual() {
		t.Fatal("read again at the same capture")
	}
	r.run(1)
	if !usual() {
		t.Fatal("not read at the next capture")
	}
}
