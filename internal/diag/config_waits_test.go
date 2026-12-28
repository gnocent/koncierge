package diag

import (
	"testing"

	"koncierge/internal/source"
)

// A broker waits for a restart when the history shows that the others held its value when it started, and took another one
// since. Neither a start that is not known nor a history that kept a few keys only proves it.
func TestASettingWaitsForItsRestartProof(t *testing.T) {
	std := "168"
	var brokers []source.Broker
	for id := range int32(3) {
		brokers = append(brokers, source.Broker{ID: id + 1, Defaults: map[string]source.BrokerDefault{"k": {Value: &std}}})
	}
	row := func(id int32, from int64, v string) ConfigRow {
		c := map[string]string{"node.id": "x"}
		if v != "" {
			c["k"] = v
		}
		return ConfigRow{Broker: id, From: from, Config: c}
	}
	rows := []ConfigRow{row(1, 10, ""), row(1, 50, "72"), row(2, 10, ""), row(2, 60, "72"), row(3, 10, "")}
	marks := func(rows []ConfigRow, start int64) int64 {
		cold := false
		p := ConfigPeers{Compared: []int32{1, 2, 3}, Gaps: []ConfigGap{{Key: "k", Hot: &cold, Majority: "72", Differ: []PeerValue{{Broker: 3, Value: "168"}}}}}
		MarkWaits(&p, brokers, rows, map[int32]int64{3: start})
		return p.Gaps[0].Differ[0].WaitsSince
	}
	if got := marks(rows, 30); got != 50 {
		t.Errorf("waits since %d, want 50", got)
	}
	if got := marks(rows, 0); got != 0 {
		t.Errorf("a start not known: %d", got)
	}
	if got := marks(rows, 70); got != 0 {
		t.Errorf("started after the change: %d", got)
	}
	few := []ConfigRow{{Broker: 1, From: 10, Config: map[string]string{}}, row(1, 50, "72"), {Broker: 2, From: 10, Config: map[string]string{}}, row(2, 60, "72")}
	if got := marks(few, 30); got != 0 {
		t.Errorf("rows that kept a few keys: %d", got)
	}
	if got := SetAt(rows, brokers[0], "k", "72"); got != 50 {
		t.Errorf("set at %d", got)
	}
	if got := SetAt(rows, brokers[2], "k", "168"); got != 0 {
		t.Errorf("held since the start: %d", got)
	}
}
