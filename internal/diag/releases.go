package diag

import (
	"slices"
	"strconv"
	"time"
)

// KindBrokersVersionsMixed: the brokers do not all run the same version (two lines, or two patches, both known). It is information;
// it becomes a medium alert after MixedAfter (releases.go, versions_issue.go).
const KindBrokersVersionsMixed = "brokers_versions_mixed"

// MixedAfter is how long a mixture lasts before it is more than information: a montée that is not finished.
const MixedAfter = 24 * time.Hour

// BrokerRelease is the version of a broker as the collection last read it. Line and Patch are empty when not known; From is when
// the broker began to run it (UTC ms).
type BrokerRelease struct {
	Broker int32
	Line   string
	Patch  string
	From   int64
}

// MixedIssue is the problem of brokers that run different versions: at least two lines, or two patches, among the versions that are
// known (a broker whose version is not read counts for nothing). It dates from MixedSince, the moment the mixture began (the one rule, with the screen of the versions); it is a warning once it has lasted MixedAfter, else information. ok is false when the versions agree.
func MixedIssue(rels []BrokerRelease, now time.Time) (Issue, bool) {
	var lines, patches []string
	known := 0
	for _, r := range rels {
		if r.Line == "" {
			continue
		}
		known++
		if !slices.Contains(lines, r.Line) {
			lines = append(lines, r.Line)
		}
		if r.Patch != "" && !slices.Contains(patches, r.Patch) {
			patches = append(patches, r.Patch)
		}
	}
	if len(lines) < 2 && len(patches) < 2 {
		return Issue{}, false
	}
	var items []Item
	var kept []BrokerRelease
	tl := make([]BrokerTimeline, 0, len(rels))
	for _, r := range rels {
		if r.Line == "" {
			continue
		}
		kept = append(kept, r)
		tl = append(tl, BrokerTimeline{Spans: []SpanAt{{From: r.From, Line: r.Line, Patch: r.Patch}}})
		items = append(items, Item{Name: strconv.Itoa(int(r.Broker))})
	}
	since := MixedSince(tl, now.UnixMilli()).Since
	severity := Info
	if since > 0 && now.UnixMilli()-since >= MixedAfter.Milliseconds() {
		severity = Warn
	}
	return Issue{ID: KindBrokersVersionsMixed, Kind: KindBrokersVersionsMixed, Severity: severity, Items: items, Total: known,
		Counts: Counts{Brokers: known}, Since: since, Releases: kept}, true
}

// versionCmp orders "3.9" before "4.0" before "4.10": number by number.
func versionCmp(a, b string) int {
	pa, pb := numbers(a), numbers(b)
	return slices.Compare(pa, pb)
}

func numbers(v string) []int {
	var out []int
	n, in := 0, false
	for _, c := range v {
		if c >= '0' && c <= '9' {
			n, in = n*10+int(c-'0'), true
			continue
		}
		if in {
			out = append(out, n)
		}
		n, in = 0, false
	}
	if in {
		out = append(out, n)
	}
	return out
}

// SpanAt is a version that a broker ran from a date to the next one (To 0: it still holds).
type SpanAt struct {
	From, To    int64
	Line, Patch string
}

// Stretch is a time when a broker was away (To 0: not back).
type Stretch struct{ From, To int64 }

// BrokerTimeline is what is known of one broker over a period: its versions and its stops.
type BrokerTimeline struct {
	Spans []SpanAt
	Stops []Stretch
}

// MixStart says whether the brokers run a mixture of versions at now and since when. AtLeast: no moment without the mixture is known,
// Since is the first date read.
type MixStart struct {
	Mixed   bool
	Since   int64
	AtLeast bool
}

// MixedSince is the one rule of the mixture, used by the alert and by the route of the versions, so that they never disagree: at a
// date, the brokers that run (a stop, or a version not read, counts for nothing) show two lines, or two known fixes; the mixture
// began at the first date after the last one when they did not (every date a version changed or a broker left or came back).
func MixedSince(all []BrokerTimeline, now int64) MixStart {
	dates := map[int64]bool{}
	for _, b := range all {
		for _, s := range b.Spans {
			dates[s.From], dates[s.To] = true, true
		}
		for _, s := range b.Stops {
			dates[s.From], dates[s.To] = true, true
		}
	}
	var ds []int64
	for d := range dates {
		if d > 0 && d <= now {
			ds = append(ds, d)
		}
	}
	slices.Sort(ds)
	mixedAt := func(at int64) bool {
		lines, patches := map[string]bool{}, map[string]bool{}
		for _, b := range all {
			if slices.ContainsFunc(b.Stops, func(s Stretch) bool { return s.From <= at && (s.To == 0 || at < s.To) }) {
				continue
			}
			for _, s := range b.Spans {
				if s.From <= at && (s.To == 0 || at < s.To) && s.Line != "" {
					lines[s.Line] = true
					if s.Patch != "" {
						patches[s.Patch] = true
					}
				}
			}
		}
		return len(lines) > 1 || len(patches) > 1
	}
	if !mixedAt(now) {
		return MixStart{}
	}
	k := len(ds) - 1
	for k >= 0 && mixedAt(ds[k]) {
		k--
	}
	out := MixStart{Mixed: true, AtLeast: k < 0, Since: now}
	if k+1 < len(ds) {
		out.Since = ds[k+1]
	}
	return out
}

// CompareVersions orders two versions, by what both of them say: "4.0" and "4.0.1" are equal, the fix of one is not read.
func CompareVersions(a, b string) int {
	x, y := numbers(a), numbers(b)
	n := min(len(x), len(y))
	return slices.Compare(x[:n], y[:n])
}

// LineOfVersion is the line of a version: "4.0" for "4.0.1".
func LineOfVersion(v string) string {
	n := numbers(v)
	if len(n) < 2 {
		return v
	}
	return strconv.Itoa(n[0]) + "." + strconv.Itoa(n[1])
}
