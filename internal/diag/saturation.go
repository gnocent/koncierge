package diag

import (
	"cmp"
	"math"
	"slices"
)

// Projection of the use of a disk: the line of least squares through its readings of the
// last days, followed up to the day it is full.
const (
	// MinHistory is the span the readings must cover, in seconds, for a line to say
	// anything: a day, so that the rhythm of a day is in it.
	MinHistory = 24 * 3600
	// horizonDays is how far a date is announced: a disk that fills in more than a year
	// is as good as flat.
	horizonDays = 365
	// saturationSevere is the delay under which a disk about to be full is severe, in days.
	saturationSevere = 2
)

// States of a projection.
const (
	// StateFull: the disk fills, and Days says when it will be full.
	StateFull = "full_in"
	// StateTooShort: the readings do not cover MinHistory yet.
	StateTooShort = "insufficient_history"
	// StateFlat: the disk is steady or empties, or fills too slowly to be worth a date.
	StateFlat = "flat"
)

// Sample is a reading of a disk: T in seconds, V the share used from 0 to 1.
type Sample struct {
	T int64
	V float64
}

// Projection is what the trend of a disk says.
type Projection struct {
	State string
	// Days is the time from now to the day it is full, 0 when the line is already
	// over 1; FullAt that day, in ms; PerDay how much of the disk the line fills in a day.
	// Only with StateFull.
	Days   float64
	FullAt int64
	PerDay float64
	// Level is the share (0 to 1) that the line gives for now.
	Level float64
}

// Project follows the line of least squares through the samples (in time order) up to the
// day it reaches 1, counted from now (seconds). The line is the answer, not the last
// reading: a day of cleaning does not turn the trend.
func Project(samples []Sample, now int64) Projection {
	n := len(samples)
	if n < 2 || samples[n-1].T-samples[0].T < MinHistory {
		return Projection{State: StateTooShort}
	}
	slope, level := fit(samples, now)
	// A disk that levels off: a topic with a retention in time fills over its retention then stays
	// at its plateau, and the knee keeps the line of the whole window climbing for days after.
	// When the last half climbs at less than half the pace of the whole line, and so does each
	// of its two quarters, the last half is the answer: a plateau lasts, where a lull (a weekend
	// at rest) or a purge followed by the climb again has a quarter that climbs. Only with a day
	// at least in the half, so that the rhythm of a day is in it, and a gentler pace alone
	// (noise, a missed reading) does not move the line.
	if mid := samples[0].T + (samples[n-1].T-samples[0].T)/2; samples[n-1].T-samples[0].T >= 2*MinHistory {
		if i := sortIndex(samples, mid); n-i >= 2 {
			if s2, l2 := fit(samples[i:], now); s2 < slope/2 && quartersLevel(samples[i:], slope/2) {
				slope, level = s2, l2
			}
		}
	}
	if slope <= 0 {
		return Projection{State: StateFlat}
	}
	days := max((1-level)/slope/86400, 0)
	if days > horizonDays {
		return Projection{State: StateFlat}
	}
	return Projection{State: StateFull, Days: days, FullAt: now*1000 + int64(days*86400*1000), PerDay: slope * 86400, Level: level}
}

// quartersLevel says whether each of the two halves of the samples climbs at less than limit
// (per second). A half with fewer than two samples says nothing and does not stop it.
func quartersLevel(samples []Sample, limit float64) bool {
	mid := samples[0].T + (samples[len(samples)-1].T-samples[0].T)/2
	i := sortIndex(samples, mid)
	for _, q := range [][]Sample{samples[:i], samples[i:]} {
		if len(q) < 2 {
			continue
		}
		if s, _ := fit(q, 0); s >= limit {
			return false
		}
	}
	return true
}

// fit is the line of least squares through the samples: its slope per second, and its level
// at now. A slope of 0 when the samples have no span.
func fit(samples []Sample, now int64) (slope, level float64) {
	// Centered on the means, so that the sums stay small beside the dates in seconds.
	var mt, mv float64
	for _, s := range samples {
		mt += float64(s.T)
		mv += s.V
	}
	n := float64(len(samples))
	mt, mv = mt/n, mv/n
	var sxy, sxx float64
	for _, s := range samples {
		dt := float64(s.T) - mt
		sxy += dt * (s.V - mv)
		sxx += dt * dt
	}
	if sxx == 0 {
		return 0, mv
	}
	slope = sxy / sxx
	return slope, mv + slope*(float64(now)-mt)
}

// sortIndex is the index of the first sample at or after t.
func sortIndex(samples []Sample, t int64) int {
	i, _ := slices.BinarySearchFunc(samples, t, func(s Sample, t int64) int { return cmp.Compare(s.T, t) })
	return i
}

// DiskFill is the projection of the fullest log directory of a broker, with a date.
type DiskFill struct {
	Broker int32
	Days   float64
	FullAt int64
	PerDay float64
}

// HostFill is the projection of a file system of a host, with a date.
type HostFill struct {
	Host, Mount string
	Brokers     []int32
	Days        float64
	FullAt      int64
	PerDay      float64
}

// hours is the delay in hours, the figure of the items of the problems of saturation.
func hours(days float64) int64 { return int64(math.Round(days * 24)) }

func saturationSeverity(days float64) string {
	if days < saturationSevere {
		return Severe
	}
	return Warn
}

// saturationIssue lists the brokers whose disk is projected full within SaturationDays.
// The items are in hours, the soonest first.
func saturationIssue(in Input) (Issue, bool) {
	var soon []DiskFill
	sev := Warn
	for _, f := range in.DiskFills {
		if in.SaturationDays > 0 && f.Days < float64(in.SaturationDays) {
			soon = append(soon, f)
			if saturationSeverity(f.Days) == Severe {
				sev = Severe
			}
		}
	}
	if len(soon) == 0 {
		return Issue{}, false
	}
	slices.SortFunc(soon, func(a, b DiskFill) int { return cmp.Or(cmp.Compare(a.Days, b.Days), cmp.Compare(a.Broker, b.Broker)) })
	iss := Issue{ID: KindDiskSaturation, Kind: KindDiskSaturation, Severity: sev, Total: len(soon), Counts: Counts{Brokers: len(soon)}}
	for i, f := range soon {
		iss.Levels = append(iss.Levels, ObjLevel{ObjBroker, strconvID(f.Broker), StateOfSeverity(saturationSeverity(f.Days))})
		if i < maxItems {
			iss.Items = append(iss.Items, Item{Name: strconvID(f.Broker), Value: hours(f.Days), Timed: true})
		}
		iss.Focus.Brokers = append(iss.Focus.Brokers, f.Broker)
	}
	slices.Sort(iss.Focus.Brokers)
	return iss, true
}

// hostSaturationIssue lists the file systems of hosts projected full within SaturationDays.
func hostSaturationIssue(in AgentInput) (Issue, bool) {
	var soon []HostFill
	sev := Warn
	for _, f := range in.Fills {
		if in.SaturationDays > 0 && f.Days < float64(in.SaturationDays) {
			soon = append(soon, f)
			if saturationSeverity(f.Days) == Severe {
				sev = Severe
			}
		}
	}
	if len(soon) == 0 {
		return Issue{}, false
	}
	slices.SortFunc(soon, func(a, b HostFill) int {
		return cmp.Or(cmp.Compare(a.Days, b.Days), cmp.Compare(a.Host, b.Host), cmp.Compare(a.Mount, b.Mount))
	})
	iss := Issue{ID: KindHostDiskSaturation, Kind: KindHostDiskSaturation, Severity: sev, Total: len(soon)}
	var ids []int32
	hosts := map[string]bool{}
	for i, f := range soon {
		iss.Levels = append(iss.Levels, hostLevels(f.Host, f.Brokers, StateOfSeverity(saturationSeverity(f.Days)))...)
		if i < maxItems {
			iss.Items = append(iss.Items, Item{Name: f.Host + " " + f.Mount, Value: hours(f.Days), Timed: true})
		}
		ids = append(ids, f.Brokers...)
		hosts[f.Host] = true
	}
	slices.Sort(ids)
	iss.Focus.Brokers = slices.Compact(ids)
	if len(hosts) == 1 {
		iss.Focus.Machine = soon[0].Host
	}
	return iss, true
}
