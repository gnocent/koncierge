package clusters

import (
	"slices"

	"koncierge/internal/diag"
	"koncierge/internal/streams"
)

// The findings on an application, in the order in which two of the same level are told.
const (
	findingStopped       = "stopped"
	findingBehind        = "behind"
	findingRising        = "rising"
	findingOneCopy       = "one_copy"
	findingInstancesLeft = "instances_left"
	findingForeignReader = "foreign_reader"
	findingRepartStuck   = "repart_stuck"
	findingNotCompacted  = "not_compacted"

	levelBad  = "bad"
	levelWarn = "warn"
)

// streamFinding is what is wrong with an application; a field that a code has no use for is absent. Since is a date
// (ms), Value an age (ms) for behind and a growth (bytes) for repart_stuck.
type streamFinding struct {
	Code   string `json:"code"`
	Level  string `json:"level"`
	Topic  string `json:"topic,omitempty"`
	Group  string `json:"group,omitempty"`
	Step   *int   `json:"step,omitempty"`
	Count  int    `json:"count,omitempty"`
	Before int    `json:"before,omitempty"`
	Since  int64  `json:"since,omitempty"`
	Value  int64  `json:"value,omitempty"`
}

// streamFindingsOf is the only judge of an application, for the list and for the sheet: bad before warn. rep is nil at a
// date and before the first pass, and checks nil where the internal topics are not judged: what they would say is then
// not judged, never found fine. Empty when nothing is found in what is judged.
func streamFindingsOf(rep *streamsReport, app *streams.Application, checks []streamCheckView) []streamFinding {
	out := []streamFinding{}
	var before streams.Before
	if rep != nil {
		if r := rep.Apps[app.Name]; r != nil {
			before = r.Members.Before
		}
	}
	if stopped := app.State == "Empty" || app.State == "Dead"; stopped {
		s := streamFinding{Code: findingStopped, Level: levelBad}
		// the report may be older than the stop: it dates it only when it saw the application absent
		if before.State == streams.PresenceAbsent {
			s.Before = before.Count
			if !before.SeenSince {
				s.Since = before.DropTo
			}
		}
		out = append(out, s)
	} else {
		behind, isBehind := streamBehindFinding(app)
		if isBehind {
			out = append(out, behind)
		}
		// a step already told late is not told again as rising
		if f, ok := streamRisingFinding(rep, app); ok && !(isBehind && *behind.Step == *f.Step) {
			out = append(out, f)
		}
	}
	var single []string
	for _, k := range checks {
		if k.Check == streams.CheckOneCopy {
			single = append(single, k.Topic)
		}
	}
	if len(single) > 0 {
		out = append(out, streamFinding{Code: findingOneCopy, Level: levelBad, Topic: single[0], Count: len(single)})
	}
	// an older departure is told in grey by the screen, from the count of before: it asks for nothing
	if app.State != "Empty" && app.State != "Dead" && before.State == streams.PresenceDropped && before.Red {
		left := streamFinding{Code: findingInstancesLeft, Level: levelWarn, Count: before.Count - before.Now, Before: before.Count}
		if !before.SeenSince {
			left.Since = before.DropTo
		}
		out = append(out, left)
	}
	for _, a := range app.Anomalies {
		out = append(out, streamFinding{Code: findingForeignReader, Level: levelWarn, Topic: a.Topic, Group: a.Group})
	}
	for _, k := range checks {
		if k.Check == streams.CheckRepartStuck {
			out = append(out, streamFinding{Code: findingRepartStuck, Level: levelWarn, Topic: k.Topic, Since: k.Since, Value: k.Value})
		}
	}
	for _, k := range checks {
		if k.Check == streams.CheckNotCompacted {
			out = append(out, streamFinding{Code: findingNotCompacted, Level: levelWarn, Topic: k.Topic})
		}
	}
	slices.SortStableFunc(out, func(a, b streamFinding) int {
		switch {
		case a.Level == b.Level:
			return 0
		case a.Level == levelBad:
			return -1
		}
		return 1
	})
	return out
}

// streamBehindFinding names the step the furthest behind, from the thresholds of the diagnosis. Where the repartitions
// are not dated, the sources alone are judged.
func streamBehindFinding(app *streams.Application) (streamFinding, bool) {
	step, age := 0, int64(-1)
	for _, s := range streamCardStepsOf(nil, app) {
		if s.BehindMs != nil && *s.BehindMs > age {
			step, age = s.Index, *s.BehindMs
		}
	}
	f := streamFinding{Code: findingBehind, Level: levelWarn, Step: &step, Value: age}
	if age >= diag.DelayBad*1000 {
		f.Level = levelBad
	}
	return f, age >= diag.DelayWarn*1000
}

// streamRisingFinding names the step whose lag rises, by the rule of streamsRising that lags[].rising and lag_rising
// carry: the one with the most unread when several do. None where the pass did not judge the step (no curve, a curve not
// read now).
func streamRisingFinding(rep *streamsReport, app *streams.Application) (streamFinding, bool) {
	if rep == nil || rep.Apps[app.Name] == nil {
		return streamFinding{}, false
	}
	var best *streamsSubLag
	for i, l := range rep.Apps[app.Name].Lags {
		if l.Known && l.NowKnown && l.Rising && (best == nil || l.Now > best.Now) {
			best = &rep.Apps[app.Name].Lags[i]
		}
	}
	if best == nil {
		return streamFinding{}, false
	}
	step := best.Index
	return streamFinding{Code: findingRising, Level: levelWarn, Step: &step, Value: best.Now}, true
}
