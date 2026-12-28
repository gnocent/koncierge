package operations

import (
	"encoding/json"
	"slices"

	"koncierge/internal/store"
)

// Stop is the stop of a unit as far as it went, in ms; 0: not happened.
type Stop struct {
	Unit    string
	Down    int64
	Back    int64
	Synced  int64
	Checked int64
	Deduced bool // never seen down: its times say nothing of how long a stop lasts
}

// CheckedAt is when a unit was judged, 0 when it was not.
func CheckedAt(u store.OperationUnit) int64 {
	var c Checks
	if u.State != store.UnitChecked && u.State != store.UnitWorse || json.Unmarshal(u.Checks, &c) != nil {
		return 0
	}
	return c.At
}

// Usual is how long a stop usually lasts, in ms.
type Usual struct {
	DownMs int64 // from the going down to the coming back
	SyncMs int64 // from the coming back to the replicas in the ISR
}

// LongestUsual gives what is usual for a unit of several brokers (a machine, a rack), which come back together: the longest of
// each duration among its brokers; nil when none is known.
func LongestUsual(brokers []Usual) *Usual {
	if len(brokers) == 0 {
		return nil
	}
	var u Usual
	for _, b := range brokers {
		u.DownMs, u.SyncMs = max(u.DownMs, b.DownMs), max(u.SyncMs, b.SyncMs)
	}
	return &u
}

// ForecastInput is what a forecast reads; it knows nothing of an operation.
type ForecastInput struct {
	Now      int64
	Start    int64    // the programmed start, 0 otherwise
	Done     []Stop   // the units whose stop is over
	Running  []Stop   // those stopped or catching up
	Left     []string // those still to stop, already in their order
	Parallel int
	Usual    *Usual // nil: not known
	// ByUnit is what is usual for each unit; it takes the place of Usual for those it holds.
	ByUnit  map[string]*Usual
	ISRBack int64 // when the ISR are estimated whole (Advice.ETA), 0: not estimable
	Frozen  bool
}

// Where the durations of a forecast come from.
const (
	FromObserved = "observed"
	FromUsual    = "usual"
)

// UnitForecast is what is still to come for a unit, in ms; a time absent already happened or cannot be told.
type UnitForecast struct {
	Unit    string `json:"unit"`
	Down    int64  `json:"down,omitempty"`
	Back    int64  `json:"back,omitempty"`
	Synced  int64  `json:"synced,omitempty"`
	Checked int64  `json:"checked,omitempty"`
}

// LateUnit is a unit stopped for more than twice what is usual.
type LateUnit struct {
	Unit    string `json:"unit"`
	Since   int64  `json:"since"`
	UsualMs int64  `json:"usual_ms"`
	// AlertAt is when the alert of its loss goes out; absent once that time passed, or when the alert is not expected.
	AlertAt int64 `json:"alert_at,omitempty"`
	// ReleasedAt is since when the alert that was expected no longer is, while nothing shows that it was sent.
	ReleasedAt int64 `json:"released_at,omitempty"`
	// AlertEpisode is the episode of the loss, NotifiedAt when its start was sent: absent, no sending is known.
	AlertEpisode int64 `json:"alert_episode,omitempty"`
	NotifiedAt   int64 `json:"notified_at,omitempty"`
}

// ForecastResult is the one estimate of what is to come; zero when nothing can be told.
type ForecastResult struct {
	Units    []UnitForecast `json:"units,omitempty"`
	EndMs    int64          `json:"end_ms,omitempty"`   // absent: the end is not known
	Earliest bool           `json:"earliest,omitempty"` // no check or no gap seen yet: the times are the soonest possible
	Late     *LateUnit      `json:"late,omitempty"`
	From     string         `json:"from,omitempty"`
}

// lateTimes is how many times the usual duration a stop lasts before its unit is late.
const lateTimes = 2

// Forecast estimates when the units left and in progress go through their stop (pure). Durations are the medians of the units
// done, from the first one on, else the usual ones. The end is never in the past; it is unknown when a unit is late, has no
// date, or has caught up for longer than usual with no estimate.
func Forecast(in ForecastInput) ForecastResult {
	if in.Frozen || len(in.Running)+len(in.Left) == 0 {
		return ForecastResult{}
	}
	var downs, syncs, checks, gaps []int64
	var lastEnd int64
	all := append(slices.Clone(in.Done), in.Running...)
	for _, s := range in.Done {
		lastEnd = max(lastEnd, s.Synced, s.Checked)
		if s.Deduced {
			continue
		}
		if s.Down > 0 && s.Back > 0 {
			downs = append(downs, s.Back-s.Down)
		}
		if s.Back > 0 && s.Synced > 0 {
			syncs = append(syncs, s.Synced-s.Back)
		}
		if s.Synced > 0 && s.Checked > 0 {
			checks = append(checks, s.Checked-s.Synced)
		}
	}
	// The gap between two units: from the last check before a stop to that stop.
	for _, s := range all {
		if s.Deduced || s.Down == 0 {
			continue
		}
		var ref int64
		for _, p := range in.Done {
			if p.Checked <= s.Down {
				ref = max(ref, p.Checked)
			}
		}
		if ref > 0 {
			gaps = append(gaps, s.Down-ref)
		}
	}
	down, downOK := median(downs)
	sync, syncOK := median(syncs)
	from := FromObserved
	if !downOK && !syncOK {
		from = FromUsual
	}
	// of gives the durations of a unit: those observed on the units done, else what is usual for it. 0 is a duration never
	// measured, not a stop that lasts nothing.
	of := func(unit string) (d, s int64, ok bool) {
		u := in.Usual
		if x := in.ByUnit[unit]; x != nil {
			u = x
		}
		d, s = down, sync
		if !downOK && u != nil {
			d = u.DownMs
		}
		if !syncOK && u != nil {
			s = u.SyncMs
		}
		return d, s, (downOK || d > 0) && (syncOK || s > 0)
	}
	units := slices.Clone(in.Left)
	for _, s := range in.Running {
		units = append(units, s.Unit)
	}
	if slices.ContainsFunc(units, func(unit string) bool { _, _, ok := of(unit); return !ok }) {
		return ForecastResult{}
	}
	check, checkOK := median(checks)
	gap, gapOK := median(gaps)
	out := ForecastResult{From: from, Earliest: !checkOK || (len(in.Left) > 0 && !gapOK)}
	var free int64 // when the batch in progress is over
	unknown := false
	for _, s := range in.Running {
		u := UnitForecast{Unit: s.Unit}
		back, synced := s.Back, s.Synced
		down, sync, _ := of(s.Unit)
		if back == 0 {
			if s.Down == 0 { // nothing dates this stop: it is neither late nor forecast
				unknown = true
				continue
			}
			if in.Now-s.Down > lateTimes*down {
				if out.Late == nil || s.Down < out.Late.Since {
					out.Late = &LateUnit{Unit: s.Unit, Since: s.Down, UsualMs: down}
				}
				continue
			}
			back = max(s.Down+down, in.Now)
			u.Back = back
		}
		if synced == 0 {
			// A unit catching up takes the estimate of the advice: the same thing is not estimated twice.
			synced = back + sync
			if s.Back > 0 && in.ISRBack > 0 {
				synced = in.ISRBack
			} else if s.Back > 0 && synced < in.Now {
				unknown = true
				continue
			}
			synced = max(synced, in.Now)
			u.Synced = synced
		}
		end := max(synced, in.Now)
		if checkOK {
			end = max(synced+check, in.Now)
			u.Checked = end
		}
		free = max(free, end)
		out.Units = append(out.Units, u)
	}
	if out.Late != nil || unknown {
		return out
	}
	// The next batch leaves a gap after the one before it; the first one of all at the start.
	next := max(in.Start, in.Now)
	if free == 0 {
		free = lastEnd
	}
	if free > 0 {
		next = max(free+gap, next)
	}
	out.EndMs = free
	for batch := range slices.Chunk(in.Left, max(in.Parallel, 1)) {
		var end int64
		for _, id := range batch {
			down, sync, _ := of(id)
			u := UnitForecast{Unit: id, Down: next, Back: next + down, Synced: next + down + sync}
			last := u.Synced
			if checkOK {
				u.Checked = u.Synced + check
				last = u.Checked
			}
			end = max(end, last)
			out.Units = append(out.Units, u)
		}
		out.EndMs, next = end, end+gap
	}
	return out
}

// A unit down for overdueTimes its usual duration, and overdueFloor at least, is not coming back as planned.
const (
	overdueTimes = 3
	overdueFloor = 10 * 60_000
)

// AlertAfter is how long, in ms, a unit stays down before the alert of its loss goes out; usualDown 0: not known.
func AlertAfter(usualDown int64) int64 { return max(overdueTimes*usualDown, overdueFloor) }

// Overdue gives the units down, and not back, for more than AlertAfter (pure). The usual duration is that of Forecast: the
// median of the units done, else what usual holds for the unit.
func Overdue(units []store.OperationUnit, usual map[string]*Usual, now int64) []string {
	var downs []int64
	for _, u := range units {
		switch u.State {
		case store.UnitPending, store.UnitDown, store.UnitCatchingUp:
		default:
			if !u.Deduced && u.Down > 0 && u.Back > 0 {
				downs = append(downs, u.Back-u.Down)
			}
		}
	}
	observed, seen := median(downs)
	var out []string
	for _, u := range units {
		if u.State != store.UnitDown || u.Down == 0 || u.Back != 0 {
			continue
		}
		down := observed
		if x := usual[u.Unit]; !seen && x != nil {
			down = x.DownMs
		}
		if now-u.Down > AlertAfter(down) {
			out = append(out, u.Unit)
		}
	}
	return out
}

// median gives the middle of the values (the mean of the two middle ones), false when there is none.
func median(v []int64) (int64, bool) {
	if len(v) == 0 {
		return 0, false
	}
	slices.Sort(v)
	return (v[(len(v)-1)/2] + v[len(v)/2]) / 2, true
}
