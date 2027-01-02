package assistant

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"koncierge/internal/buildinfo"
	"koncierge/internal/selfwatch"
)

// platformTools are the tools on Koncierge itself: whether it manages to watch the clusters, never whether a cluster is well.
func platformTools() []*Tool {
	return []*Tool{
		{
			Name: "koncierge_health",
			Description: "Whether Koncierge itself manages to watch: its version and the date of its build (version, version_date), its verdict (ok, warn, bad) and the sentence that says why, the sources that are outside their limits (cluster, source among metadata, " +
				"offsets, metalog, agents, connect and registry, state, age and rhythm in seconds, cause, the right that is missing, the brokers that do not answer), the kinds of errors of " +
				"the collection (URLs reduced to their host), and its resources (memory, the volume of its data with its own colour volume_level, what it writes a day and keeps for each cluster, what the history settles at, and whether the volume would be full: " +
				"projection is days (volume_full_at and days_left_at_current_pace then, at the latest when volume_full_at_is_a_latest_date is set), empty, early (under a day of history: nothing is claimed) or never; the purge is counted, and only what Koncierge writes. " +
				"Amber from 85 % used or under 30 days left, red from 95 % or under 3 days. scope says whether the sums cover all the clusters or yours). Three causes are told apart: " +
				"broker_mute (a broker does not answer Koncierge: its figures are the last read), source_denied (the account lacks a right, named) and a server that does not answer (seen from the browser only). " +
				"Every source is listed with its age, healthy or not (\"sources\"); with cluster and source, the curve of the age of that source over the last hour comes too (\"curve_last_hour\", with the two limits). " +
				"It says NOTHING of the state of the clusters: for that, cluster_status. Only the clusters the person has a role on. Everything is \"since the start\" of the server: the errors and the history of the ages are in memory.",
			Params: object(nil, map[string]any{"cluster": argCluster,
				"source": enum("With cluster: also give the curve of the age of this source over the last hour.", "metadata", "offsets", "metalog", "agents", "connect", "registry")}),
			run: konciergeHealth,
		},
		{
			Name: "koncierge_rights",
			Description: "What the account of Koncierge may do on each cluster the person has a role on, function by function (reading the topology, the consumer groups, the offsets, the log of the metadata, " +
				"messages, then the gestures: reset of offsets, reassignments, topics, accounts, ACLs, quotas), as the brokers say it (the operations authorized, asked once an hour and when a super administrator " +
				"rechecks; the collection's own refusals count too). Each function is complete, degraded (a right is missing or held for some objects only), closed (every right missing), unknown, " +
				"or shut (a gesture that the configuration of the cluster closed on purpose: counted apart, never a degradation, its rights are not listed as missing and no line is given for it). " +
				"UNKNOWN IS NOT MISSING: a right that Koncierge cannot establish (a simulated cluster, a broker that reports nothing, a consumer group outside the sample of 200, a topic that is not described) is unknown. " +
				"It gives each right that is not granted with the functions that ask it, and the kafka-acls lines to copy (the account of Koncierge is a placeholder: it is never given to a tool). Say it with a line on every topic or every group ('*'): " +
				"where the brokers let everyone use what has no ACL (allow.everyone.if.no.acl.found), it closes them to the other accounts. " +
				"It tests no gesture and reads no ACL. It says nothing of the state of the clusters (cluster_status), and no secret and no connection identifier come with it.",
			Params: object(nil, map[string]any{"cluster": argCluster}),
			run:    konciergeRights,
		},
	}
}

// rightsFunction is a function of Koncierge that is not complete, with the rights that are why.
type rightsFunction struct {
	ID      string   `json:"function"`
	State   string   `json:"state"`
	Missing []string `json:"missing,omitempty"`
	Partial []string `json:"partial,omitempty"`
	Unknown []string `json:"unknown,omitempty"`
	// Why says it in a sentence, as the page does: "Function X degraded: Y is missing."
	Why string `json:"why"`
}

// rightsRight is a right that is not held for certain, with the functions that ask it.
type rightsRight struct {
	Right     string   `json:"right"`
	State     string   `json:"state"`
	Functions []string `json:"functions"`
}

type rightsCluster struct {
	Cluster  string                 `json:"cluster"`
	Name     string                 `json:"name,omitempty"`
	ReadAt   string                 `json:"read_at,omitempty"`
	NextAt   string                 `json:"next_read_at,omitempty"`
	Readable bool                   `json:"brokers_can_be_asked"`
	Error    string                 `json:"error,omitempty"`
	Sample   string                 `json:"groups_sample,omitempty"`
	Counts   selfwatch.RightsCounts `json:"functions_by_state"`
	Gestures string                 `json:"gestures,omitempty"`
	Rights   []rightsRight          `json:"rights_not_granted,omitempty"`
	NotDone  []rightsFunction       `json:"functions_not_complete"`
	ACLs     []string               `json:"kafka_acls_to_copy,omitempty"`
}

func konciergeRights(x *exec, a args) (any, error) {
	var rs selfwatch.Rights
	if err := x.get("/koncierge/rights", nil, &rs); err != nil {
		return nil, err
	}
	only := a.str("cluster")
	var out []rightsCluster
	for _, c := range rs.Clusters {
		if only != "" && c.ID != only {
			continue
		}
		rc := rightsCluster{Cluster: c.ID, Name: c.Name, ReadAt: x.date(c.ReadAt), NextAt: x.date(c.NextAt), Readable: c.Readable, Error: c.Err,
			Counts: c.Counts, NotDone: []rightsFunction{}, ACLs: c.Copy}
		if c.GroupsTotal > 0 {
			rc.Sample = fmt.Sprintf("%d of %d groups", c.GroupsAsked, c.GroupsTotal)
		}
		if !c.Actions {
			rc.Gestures = "closed on purpose by the configuration of the cluster (actions.enabled is off): not a degradation; the rights of the gestures are for information and are not listed as missing"
		}
		for _, r := range c.Rights {
			// A right that gestures shut on purpose alone ask is not a lack: it has no line to copy.
			if r.State == selfwatch.NeedGranted || r.State == selfwatch.NeedMissing && len(r.Copy) == 0 {
				continue
			}
			rc.Rights = append(rc.Rights, rightsRight{Right: r.Need.String(), State: string(r.State), Functions: r.Functions})
		}
		for _, f := range c.Functions {
			if f.State == selfwatch.FnComplete || f.State == selfwatch.FnOff {
				continue
			}
			rf := rightsFunction{ID: f.ID, State: string(f.State)}
			for _, n := range f.Needs {
				switch n.State {
				case selfwatch.NeedMissing:
					rf.Missing = append(rf.Missing, n.Need.String())
				case selfwatch.NeedPartial:
					rf.Partial = append(rf.Partial, fmt.Sprintf("%s (%d of %d objects seen)", n.Need.String(), n.Have, n.Of))
				case selfwatch.NeedUnknown:
					rf.Unknown = append(rf.Unknown, n.Need.String())
				}
			}
			rf.Why = rightsWhy(f, rf)
			rc.NotDone = append(rc.NotDone, rf)
		}
		out = append(out, rc)
	}
	if only != "" && len(out) == 0 {
		return nil, fmt.Errorf("unknown cluster %q, or the person has no role on it", only)
	}
	ans := map[string]any{
		"note": "What the account of Koncierge may do, as the brokers say it; \"unknown\" is not \"missing\". Read from memory, no call to the cluster; asked of the brokers once an hour.",
	}
	if len(out) == 0 {
		ans["clusters"] = []rightsCluster{}
		return ans, nil
	}
	return fit(ans, "clusters", out), nil
}

// rightsWhy says a function that is not complete in a sentence, as the page of the rights does.
func rightsWhy(f selfwatch.FunctionRights, rf rightsFunction) string {
	switch f.State {
	case selfwatch.FnShut:
		return fmt.Sprintf("Function %s is shut: the gestures are closed in the configuration of the cluster, on purpose. Not a degradation.", f.ID)
	case selfwatch.FnUnknown:
		return fmt.Sprintf("Function %s is unknown: %s cannot be established. This is not a missing right.", f.ID, strings.Join(rf.Unknown, ", "))
	}
	lacking := append(slices.Clone(rf.Missing), rf.Partial...)
	return fmt.Sprintf("Function %s is %s: %s missing.", f.ID, f.State, strings.Join(lacking, ", "))
}

// healthSource is a source with its age, whatever its state: the figure that the screen shows in every cell.
type healthSource struct {
	Cluster string `json:"cluster"`
	Source  string `json:"source"`
	State   string `json:"state"`
	AgeSec  *int64 `json:"age_s,omitempty"`
}

// healthCurve is the age of a source over the last hour, as the screen draws it.
type healthCurve struct {
	WarnAfterSec int64      `json:"orange_after_s,omitempty"`
	BadAfterSec  int64      `json:"red_after_s,omitempty"`
	Points       [][2]int64 `json:"points_at_s_age_s"`
	Note         string     `json:"note"`
}

// curvePoints keeps at most n points of a curve, evenly, the last one always: [seconds before now, age in seconds], oldest first.
func curvePoints(pts []selfwatch.Point, now int64, n int) [][2]int64 {
	step := 1
	if len(pts) > n {
		step = (len(pts) + n - 1) / n
	}
	var out [][2]int64
	for i := len(pts) - 1; i >= 0; i -= step {
		age := pts[i].AgeMs
		if age >= 0 {
			age /= 1000
		}
		out = append([][2]int64{{(now - pts[i].At) / 1000, age}}, out...)
	}
	return out
}

type healthCell struct {
	Cluster  string  `json:"cluster"`
	Name     string  `json:"name,omitempty"`
	Source   string  `json:"source"`
	State    string  `json:"state"`
	Level    string  `json:"level"`
	AgeSec   *int64  `json:"age_s,omitempty"`
	EverySec int64   `json:"every_s,omitempty"`
	PacedSec int64   `json:"paced_s,omitempty"`
	Cause    string  `json:"cause,omitempty"`
	Missing  string  `json:"missing_right,omitempty"`
	Muted    []int32 `json:"muted_brokers,omitempty"`
	Silent   string  `json:"silent_agents,omitempty"`
	Error    string  `json:"error,omitempty"`
}

// healthStored is what Koncierge writes and keeps for one cluster.
type healthStored struct {
	Cluster string `json:"cluster"`
	PerDay  int64  `json:"written_per_day_bytes"`
	Kept    int64  `json:"kept_bytes"`
}

func konciergeHealth(x *exec, a args) (any, error) {
	var h selfwatch.Health
	if err := x.get("/koncierge/health", nil, &h); err != nil {
		return nil, err
	}
	only := a.str("cluster")
	ans := map[string]any{
		"verdict":        h.Verdict.Level.String(),
		"verdict_code":   h.Verdict.Code,
		"verdict_phrase": h.Verdict.Phrase,
		"since_start":    x.date(h.StartedAt),
		"version":        buildinfo.Version,
		"sampled_at":     x.date(h.At),
		"note":           "This says whether Koncierge manages to watch, never whether a cluster is well: use cluster_status for a cluster.",
	}
	if ms := buildinfo.BuiltMs(); ms > 0 {
		ans["version_date"] = x.date(ms)
	}
	var cells []healthCell
	var sources []healthSource
	counted := 0
	for _, cl := range h.Clusters {
		if only != "" && cl.ID != only {
			continue
		}
		counted++
		for _, c := range cl.Cells {
			if c.State != selfwatch.StateOff {
				hs := healthSource{Cluster: cl.ID, Source: string(c.Source), State: string(c.State)}
				if c.AgeMs >= 0 {
					age := c.AgeMs / 1000
					hs.AgeSec = &age
				}
				sources = append(sources, hs)
			}
			if c.Level != selfwatch.LevelWarn && c.Level != selfwatch.LevelBad {
				continue
			}
			hc := healthCell{Cluster: cl.ID, Name: cl.Name, Source: string(c.Source), State: string(c.State), Level: c.Level.String(),
				EverySec: c.EveryMs / 1000, PacedSec: c.PacedMs / 1000, Cause: string(c.Cause), Muted: c.Muted, Error: c.Err}
			if c.AgeMs >= 0 {
				age := c.AgeMs / 1000
				hc.AgeSec = &age
			}
			if len(c.Rights) > 0 {
				var rs []string
				for _, r := range c.Rights {
					rs = append(rs, r.String())
				}
				hc.Missing = strings.Join(rs, ", ")
			}
			if c.Silent > 0 {
				hc.Silent = fmt.Sprintf("%d of %d", c.Silent, c.Total)
			}
			cells = append(cells, hc)
		}
	}
	if only != "" && counted == 0 {
		return nil, fmt.Errorf("unknown cluster %q, or the person has no role on it", only)
	}
	ans["clusters_read"] = counted
	var errs []selfwatch.ErrorGroup
	for _, g := range h.Errors {
		if only == "" || g.Cluster == only {
			errs = append(errs, g)
		}
	}
	res := h.Resources
	resources := map[string]any{"level": res.Level.String(), "goroutines": res.Goroutines, "heap_bytes": res.HeapBytes}
	if res.VolumeKnown {
		resources["volume_used_percent"] = int(res.UsedRatio*100 + 0.5)
		resources["volume_free_bytes"] = res.VolumeFree
		if res.ProjectionDays >= 0 {
			resources["days_left_at_current_pace"] = int(res.ProjectionDays)
		}
	}
	resources["volume_level"] = res.VolumeLevel.String()
	resources["scope"], resources["own_bytes"] = res.Scope, res.OwnBytes
	if res.Projection != "" {
		resources["projection"] = res.Projection
	}
	if res.Projection == selfwatch.ProjectionDaysLeft {
		resources["volume_full_at"] = x.date(res.At + int64(res.ProjectionDays*float64(24*time.Hour/time.Millisecond)))
		if res.ProjectionAtMost {
			resources["volume_full_at_is_a_latest_date"] = true
		}
	}
	if res.SettlesBytes > 0 {
		resources["settles_bytes"] = res.SettlesBytes
	}
	var kept []healthStored
	for _, c := range res.Clusters {
		if only == "" || c.ID == only {
			kept = append(kept, healthStored{Cluster: c.ID, PerDay: c.PerDayBytes, Kept: c.WeekBytes + c.MarksBytes})
		}
	}
	slices.SortStableFunc(kept, func(a, b healthStored) int { return cmp.Compare(b.Kept, a.Kept) })
	if len(kept) > 0 {
		resources["clusters"] = top(kept, 30)
	}
	if len(res.Reasons) > 0 {
		resources["reasons"] = res.Reasons
	}
	ans["resources"] = resources
	ans["errors"] = top(errs, 15)
	if src := a.str("source"); src != "" {
		if only == "" {
			return nil, fmt.Errorf("source needs a cluster: the curve is the one of a source of a cluster")
		}
		var cv selfwatch.Curve
		if err := x.get("/koncierge/health/curve", url.Values{"cluster": {only}, "source": {src}}, &cv); err != nil {
			return nil, err
		}
		ans["curve_last_hour"] = healthCurve{WarnAfterSec: cv.WarnAfterMs / 1000, BadAfterSec: cv.BadAfterMs / 1000, Points: curvePoints(cv.Points, h.At, 60),
			Note: "Pairs [seconds before the last sampling, age of the source in seconds], oldest first, at most 60. Held in memory since " + x.date(cv.StartedAt) + ": nothing is known before."}
	}
	if len(sources) > 0 {
		ans["sources"] = top(sources, 200)
	}
	if len(cells) == 0 {
		ans["limits"] = []healthCell{}
		return ans, nil
	}
	return fit(ans, "limits", cells), nil
}
