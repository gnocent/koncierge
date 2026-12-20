package sim

import (
	"strings"
	"testing"
)

// The preset drift is small whose brokers differ: a retention on broker 7, a thread count on broker 2, a listener more on broker 11.
func TestPresetDrift(t *testing.T) {
	c, _ := preset(t, "drift")
	topo := read(t, c)
	if n := len(topo.Brokers); n != 12 {
		t.Fatalf("%d brokers", n)
	}
	for _, b := range topo.Brokers {
		wantRet := "168"
		if b.ID == 7 {
			wantRet = "72"
		}
		if got := b.Config["log.retention.hours"]; got != wantRet {
			t.Errorf("broker %d: log.retention.hours=%q, want %s", b.ID, got, wantRet)
		}
		threads, has := b.Config["num.io.threads"]
		if has != (b.ID == 2) || (has && threads != "16") {
			t.Errorf("broker %d: num.io.threads=%q (set %v)", b.ID, threads, has)
		}
		external := strings.Contains(b.Config["advertised.listeners"], "EXTERNAL://")
		if external != (b.ID == 11) {
			t.Errorf("broker %d: advertised.listeners %q", b.ID, b.Config["advertised.listeners"])
		}
	}
}
