package clusters

import (
	"cmp"
	"slices"

	"koncierge/internal/diag"
)

// clusterLevel is the level of a cluster: the worst of its points of attention when it was read (a deadline to come counts
// as what it is; info problems and operations color nothing), mute while its first reading is not done, bad when it cannot
// be reached or did not start, to watch when it was never joined.
func clusterLevel(state string, issues []FleetIssue) diag.Level {
	switch state {
	case StateOK:
		if p := pointsOf(issues); len(p) > 0 {
			switch p[0].Severity {
			case diag.Severe:
				return diag.Level{State: diag.LevelBad, Cause: p[0].Kind}
			case diag.Warn:
				return diag.Level{State: diag.LevelWarn, Cause: p[0].Kind}
			}
		}
		return diag.Level{State: diag.LevelOK}
	case StateReading:
		return diag.Level{State: diag.LevelMute, Cause: StateReading}
	case StateFailed:
		return diag.Level{State: diag.LevelBad, Cause: StateFailed}
	case StateNever:
		return diag.Level{State: diag.LevelWarn, Cause: StateNever}
	}
	return diag.Level{State: diag.LevelBad, Cause: StateUnreachable}
}

// pointsOf are the points of attention of a cluster, the problems and the risks to come, in order: by severity, then
// problem before risk, then as the diagnosis orders them.
func pointsOf(issues []FleetIssue) []FleetIssue {
	var out []FleetIssue
	for _, is := range issues {
		if is.Class == ClassProblem || is.Class == ClassRisk {
			out = append(out, is)
		}
	}
	rank := func(is FleetIssue) int {
		switch is.Severity {
		case diag.Severe:
			return 0
		case diag.Warn:
			return 1
		}
		return 2
	}
	risk := func(is FleetIssue) int {
		if is.Class == ClassRisk {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(out, func(a, b FleetIssue) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(risk(a), risk(b)))
	})
	return out
}
