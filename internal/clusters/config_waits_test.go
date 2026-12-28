package clusters

import (
	"fmt"
	"testing"
	"time"

	"koncierge/internal/diag"
)

// In the preset restarts, broker 3 restarted before the file changed: it waits for another restart. Broker 6 differs too
// before its own, but its last start is not known then: it never waits.
func TestASettingWaitsForItsRestart(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: restarts\n")
	start := r.clk.Now()
	r.run(2)
	r.c.coll.CollectReleases(r.ctx) // the defaults are those of a release known, at a past date too
	r.run(54)
	const key = "log.retention.hours"
	read := func(broker int, query string) brokerSetting {
		t.Helper()
		var a brokerSettingsAnswer
		if st := r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/%d/settings%s", broker, query), &a); st != 200 {
			t.Fatalf("status %d", st)
		}
		for _, s := range a.Settings {
			if s.Key == key {
				return s
			}
		}
		t.Fatalf("broker %d: no %s", broker, key)
		return brokerSetting{}
	}
	gap := func(query string) map[int32]int64 {
		t.Helper()
		var a configGapsAnswer
		if st := r.get("/api/v1/clusters/demo/brokers/config-gaps"+query, &a); st != 200 {
			t.Fatalf("status %d", st)
		}
		out := map[int32]int64{}
		for _, g := range a.Gaps {
			if g.Key == key {
				for _, v := range g.Differ {
					out[v.Broker] = v.WaitsSince
				}
			}
		}
		return out
	}
	restarted := start.Add(90 * time.Second).UnixMilli()
	b3 := read(3, "")
	if b3.State != diag.ConfigWaiting || b3.WaitsSince <= restarted || b3.SetAt != 0 || len(b3.Held) != 2 {
		t.Errorf("broker 3: %+v", b3)
	}
	if b1 := read(1, ""); b1.State != diag.ConfigSame || b1.SetAt < b3.WaitsSince || b1.WaitsSince != 0 {
		t.Errorf("broker 1: %+v, others since %d", b1, b3.WaitsSince)
	}
	if got := gap(""); len(got) != 1 || got[3] != b3.WaitsSince {
		t.Errorf("gaps: %v", got)
	}
	at := fmt.Sprintf("?at=%d", start.Add(10*time.Minute+30*time.Second).UnixMilli())
	if got := gap(at); len(got) != 2 || got[3] != b3.WaitsSince || got[6] != 0 {
		t.Errorf("gaps at a past date: %v", got)
	}
	if s := read(3, at); s.State != diag.ConfigWaiting {
		t.Errorf("broker 3 then: %+v", s)
	}
	if s := read(6, at); s.State != diag.ConfigApart || s.WaitsSince != 0 {
		t.Errorf("broker 6, start not known: %+v", s)
	}
}
