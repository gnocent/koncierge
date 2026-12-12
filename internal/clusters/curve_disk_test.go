package clusters

import (
	"fmt"
	"testing"

	"koncierge/internal/collector"
)

// The curve of the disk of a broker is a share from 0 to 1, in the unit the screen writes in
// percent, where the older curve is in bytes. In the cluster with agents, broker 5 sits on the
// file system of kafka-b that is at 92 %.
func TestTheDiskCurveOfABrokerIsAShare(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(40)
	type curveAnswer struct {
		Speed  bool         `json:"speed"`
		Points []CurvePoint `json:"points"`
	}
	path := "/api/v1/clusters/demo/curve?kind=%s&key=%d&from=%d&to=%d"
	from, to := t0.UnixMilli(), r.clk.Now().UnixMilli()
	get := func(kind string, broker int) curveAnswer {
		t.Helper()
		var out curveAnswer
		if status := r.get(fmt.Sprintf(path, kind, broker, from, to), &out); status != 200 || out.Speed || len(out.Points) < 3 {
			t.Fatalf("%s of broker %d: %d %+v", kind, broker, status, out)
		}
		return out
	}
	for _, p := range get(collector.KindBrokerDiskRatio, 5).Points {
		if p.V < 0.915 || p.V > 0.925 {
			t.Errorf("broker 5 is at 92 %%, the curve says %v", p.V)
		}
	}
	for _, p := range get(collector.KindBrokerDiskRatio, 6).Points {
		if p.V < 0 || p.V > 0.5 {
			t.Errorf("broker 6 is at ease, the curve says %v", p.V)
		}
	}
	// The bytes used are still there, in bytes.
	if last := get(collector.KindBrokerDisk, 5).Points; last[len(last)-1].V < 1000 {
		t.Errorf("bytes used by broker 5: %v", last[len(last)-1].V)
	}
}
