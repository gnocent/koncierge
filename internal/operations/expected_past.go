package operations

import (
	"encoding/json"
	"slices"
	"strconv"

	"koncierge/internal/store"
)

// ExpectedAt says whether an operation, finished or not, expected an event of the journal, judged on the dates of its units:
// the rule of ExpectsEvent, plus the changes of the ISR when every broker they name is in a unit stopped at that date.
// partition_offline is never expected. defs are the units of the topology of today: a unit that is no longer there expects nothing.
func ExpectedAt(op store.Operation, units []store.OperationUnit, defs []UnitDef, ev store.Event) bool {
	if op.Started == 0 {
		return false
	}
	// The end of an operation closes what has no other end.
	inWindow := ev.TsHi >= op.Started-eventSlack && (op.Ended == 0 || ev.TsHi <= op.Ended+eventSlack)
	switch ev.Type {
	case store.EvBrokerReleaseChanged:
		return op.Kind == store.OperationVersionUpgrade && inWindow
	case store.EvLeaderChanged:
		return inWindow
	case store.EvBrokerLeft, store.EvBrokerJoined, store.EvBrokerRestarted:
		id, err := strconv.Atoi(ev.Subject)
		return err == nil && stoppedAt(op, units, defs, int32(id), ev.TsHi)
	case store.EvISRShrunk, store.EvISRExpanded:
		var d struct {
			Removed []int32 `json:"removed"`
			Added   []int32 `json:"added"`
		}
		if json.Unmarshal(ev.Details, &d) != nil {
			return false
		}
		brokers := d.Removed
		if ev.Type == store.EvISRExpanded {
			brokers = d.Added
		}
		for _, b := range brokers {
			if !stoppedAt(op, units, defs, b, ev.TsHi) {
				return false
			}
		}
		return len(brokers) > 0
	}
	return false
}

// stoppedAt says whether a broker was in a unit that the operation had stopped at that date and not yet synced again.
func stoppedAt(op store.Operation, units []store.OperationUnit, defs []UnitDef, broker int32, at int64) bool {
	for _, u := range units {
		from := u.Down
		if u.Restarts > 1 { // only the dates of the latest stop are kept: the earlier ones are in the operation
			from = op.Started
		}
		if u.Down == 0 || u.Overlap || at < from-eventSlack {
			continue
		}
		end := overAt(u)
		if end == 0 {
			end = op.Ended // 0: still down
		}
		if end != 0 && at > end+eventSlack {
			continue
		}
		if slices.ContainsFunc(defs, func(d UnitDef) bool { return d.ID == u.Unit && slices.Contains(d.Brokers, broker) }) {
			return true
		}
	}
	return false
}

// overAt is when the stop of a unit stopped explaining anything, 0 while it still does. A unit marked done is no longer followed:
// its window closes at the marking, or at its return when that date is unknown.
func overAt(u store.OperationUnit) int64 {
	switch {
	case u.Synced > 0 || u.State != store.UnitMarked:
		return u.Synced
	case u.MarkedAt > 0:
		return u.MarkedAt
	}
	return u.Back
}
