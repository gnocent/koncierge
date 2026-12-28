package clusters

import (
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/operations"
	"koncierge/internal/source"
)

// A row given up or without a state before stays shown while its broker is away or has copies out of the ISR.
func TestLiveOfKeepsWhatIsStillTroubled(t *testing.T) {
	const min = int64(60_000)
	now := 2000 * min
	in := diag.Input{Topology: &source.Topology{At: now, Brokers: []source.Broker{{ID: 1, Host: "m1"}, {ID: 3, Host: "m3"}},
		Topics: []source.Topic{{Name: "a", Partitions: []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1}}}}}},
		Known: map[int32]source.Broker{2: {ID: 2, Host: "m2"}}}
	group := func(b int32, down, back int64, state string) seenGroupOut {
		return seenGroupOut{From: down, Restarts: []seenRestartOut{{Broker: b, Down: down, Back: back, State: state}}}
	}
	seen := []seenGroupOut{
		group(1, 10*min, 12*min, operations.SeenNoBefore), // back, whole
		group(2, 20*min, 0, operations.SeenUnsettled),     // still away
		group(3, 30*min, 31*min, operations.SeenNoBefore), // back, catching up
		group(3, 5*min, 6*min, operations.SeenUnsettled),  // an earlier stop of the same broker
	}
	out, _ := liveOf(liveInput{Now: now, EveryMs: 30_000, In: in, Seen: seen})
	if len(out.SeenOpen) != 2 || out.SeenOpen[0].From != 20*min || out.SeenOpen[1].From != 30*min {
		t.Fatalf("still troubled: %+v", out.SeenOpen)
	}
}
