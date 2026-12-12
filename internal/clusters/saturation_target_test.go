package clusters

import (
	"math"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/config"
)

// The projection says when the line reaches the objective: 0 for a disk already over it, nothing for a disk that is steady, and
// the objective of the cluster is read at each call, not at the last reading of the disks.
func TestTheProjectionSaysWhenTheObjectiveIsReached(t *testing.T) {
	r := newRig(t)
	r.run(2)
	d := 24 * time.Hour
	r.fills(collector.KindBrokerDiskRatio, "1", 3*d, 0.75, 0.10) // 75 % now, 10 % a day
	r.fills(collector.KindBrokerDiskRatio, "2", 3*d, 0.90, 0.15) // over 85 %
	r.fills(collector.KindBrokerDiskRatio, "4", 3*d, 0.40, 0)    // steady
	var a struct {
		At    int64 `json:"at"`
		Items []struct {
			Name       string   `json:"name"`
			TargetDays *float64 `json:"target_days"`
			TargetAt   int64    `json:"target_at"`
		} `json:"items"`
	}
	pick := func(name string) (days *float64, at int64, found bool) {
		for _, it := range a.Items {
			if it.Name == name {
				return it.TargetDays, it.TargetAt, true
			}
		}
		return nil, 0, false
	}
	r.get("/api/v1/clusters/demo/saturation", &a)
	if days, at, ok := pick("1"); !ok || days == nil || math.Abs(*days-1) > 0.15 || at <= a.At {
		t.Errorf("broker 1 reaches 85 %% in a day: %v %d", days, at)
	}
	if days, at, ok := pick("2"); !ok || days == nil || *days != 0 || at != 0 && at != a.At {
		t.Errorf("broker 2 is already over: %v %d", days, at)
	}
	if _, _, ok := pick("4"); ok {
		t.Error("a steady disk has no date")
	}
	r.reg.SetDiskTarget(config.Alerts{DiskTargets: config.DiskTarget{Default: 80}})
	r.get("/api/v1/clusters/demo/saturation", &a)
	if days, _, _ := pick("1"); days == nil || math.Abs(*days-0.5) > 0.1 {
		t.Errorf("broker 1 reaches 80 %% in half a day: %v", days)
	}
}
