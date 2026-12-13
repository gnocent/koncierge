package clusters

import (
	"context"
	"sync"
	"time"

	"koncierge/internal/diag"
)

// The strip of the health of a cluster on the home screen: for each slot of the span, the worst level of the
// problems of healthKinds that were open (the intervals of the history), read again after a minute at most.
// Every problem is still recorded; the filter is applied when reading.

// healthKinds are the kinds that say the state of the service; the other problems are points of attention and
// do not colour the strip. unreachableKind is the Kind written for a cluster out of reach.
var healthKinds = []string{
	unreachableKind, KindClusterUnreachable, KindClusterFailed,
	diag.KindBrokerLost, diag.KindBrokerFenced, diag.KindBrokerMute, diag.KindMachineLost, diag.KindRackLost,
	diag.KindControllerLost, diag.KindOffline, diag.KindUnderMinISR, diag.KindOutOfISR,
	diag.KindDiskFull, diag.KindHostDiskFull, diag.KindStorageFailed, diag.KindCollectionFailed,
}

// Spans of the strip: the length, the slots and the memo index.
var levelSpans = map[string]struct {
	window time.Duration
	slots  int
	idx    int
}{
	"24h": {24 * time.Hour, 48, 0},     // slots of 30 minutes
	"7d":  {7 * 24 * time.Hour, 56, 1}, // slots of 3 hours
}

// levelsMemo keeps the strip of a cluster, one per span, for bandKeep.
type levelsMemo struct {
	mu  sync.Mutex
	at  [2]int64
	val [2]*FleetLevels
}

// FleetLevelSlot is one slot: the worst level open among the health kinds ("" when none), NoHistory when the history had nothing to say.
type FleetLevelSlot struct {
	Level     string `json:"level"`
	NoHistory bool   `json:"no_history,omitempty"`
}

// FleetLevels is the strip of a cluster over [FromMs, ToMs).
type FleetLevels struct {
	Span   string           `json:"span"`
	FromMs int64            `json:"from_ms"`
	ToMs   int64            `json:"to_ms"`
	Slots  []FleetLevelSlot `json:"slots"`
}

// levels gives the strip of the span (24h or 7d, checked by the caller); nil without a history.
func (c *Cluster) levels(ctx context.Context, span string) *FleetLevels {
	sp := levelSpans[span]
	if c.hist == nil || sp.slots == 0 {
		return nil
	}
	now := c.clk.Now().UnixMilli()
	m := &c.levelMemo
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.at[sp.idx] != 0 && now >= m.at[sp.idx] && now-m.at[sp.idx] < bandKeep.Milliseconds() {
		return m.val[sp.idx]
	}
	from := now - sp.window.Milliseconds()
	got, err := c.hist.IssueLevels(ctx, from, now, sp.slots, healthKinds...)
	if err != nil {
		return m.val[sp.idx] // the last one stands
	}
	out := &FleetLevels{Span: span, FromMs: from, ToMs: now, Slots: make([]FleetLevelSlot, len(got))}
	for i, s := range got {
		out.Slots[i] = FleetLevelSlot{Level: s.Level, NoHistory: s.NoHistory}
	}
	m.at[sp.idx], m.val[sp.idx] = now, out
	return out
}
