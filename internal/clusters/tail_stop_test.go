package clusters

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

// A tail ends when the server is asked to stop, whatever time it has left, and
// says so as it says that its time is over.
func TestTailEndsWhenTheServerStops(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    messages: {readers: true}\n")
	r.run(2)
	stop, stopped := context.WithCancel(context.Background())
	defer stopped()
	r.server.StopWith(stop)
	ctx, cancel := context.WithCancel(r.ctx)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, r.http.URL+"/api/v1/clusters/demo/topics/clickstream/tail", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	time.AfterFunc(300*time.Millisecond, stopped)
	start := time.Now()
	ended := ""
	readTail(t, resp, func(e tailEvent) bool {
		if e.name == "end" {
			var s struct {
				Reason string `json:"reason"`
			}
			json.Unmarshal([]byte(e.data), &s)
			ended = s.Reason
			return true
		}
		return false
	})
	if ended != "time" || time.Since(start) > 5*time.Second {
		t.Errorf("end: %q after %s of a tail of %s", ended, time.Since(start).Round(time.Millisecond), tailFor)
	}
}
