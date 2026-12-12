package clusters

import (
	"testing"
	"time"
)

// The list and the page serve the date of the server, from the clock of the cluster: the age of the pass is
// now_ms - pass_at, whatever the clock of the browser says.
func TestStreamsRoutesServeTheClockOfTheServer(t *testing.T) {
	r := streamsRig(t)
	r.c.streamsPass(r.ctx)
	r.clk.Advance(3 * time.Hour)
	var list, app struct {
		NowMs  int64 `json:"now_ms"`
		PassAt int64 `json:"pass_at"`
	}
	r.get("/api/v1/clusters/demo/streams", &list)
	r.get("/api/v1/clusters/demo/streams/orders-enricher", &app)
	want := r.clk.Now().UnixMilli()
	if list.NowMs != want || app.NowMs != want || want-list.PassAt < (3*time.Hour).Milliseconds() || list.PassAt != app.PassAt {
		t.Errorf("list %+v app %+v now %d", list, app, want)
	}
}
