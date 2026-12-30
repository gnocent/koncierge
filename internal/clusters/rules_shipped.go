package clusters

import (
	"context"
	"slices"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/diag"
	"koncierge/internal/rules"
	"koncierge/internal/store"
)

// shippedDaysFrom is the start (ms) of the first of the shippedDays calendar days of the reader (tz, minutes east of UTC),
// the last one being today, from midnight.
func shippedDaysFrom(now time.Time, tz int) int64 {
	const day = 24 * 3600 * 1000
	off := int64(tz) * 60_000
	local := now.UnixMilli() + off
	return local - ((local%day)+day)%day - (shippedDays-1)*day - off
}

// shippedDays is how many days of openings the cards of the shipped problems show.
const shippedDays = 15

// episodesWindow is how far back the lines of the shipped problems show when their alerts were open.
const episodesWindow = 7 * 24 * time.Hour

// spanOut is a stretch during which an alert was open, ms; End is absent while it still is.
type spanOut struct {
	Start int64 `json:"start"`
	End   int64 `json:"end,omitempty"`
}

// shippedOut is a problem that Koncierge recognises, as the view of the rules says it for a cluster: what it is,
// where it is cut, whether it is followed here, what it says now and how often it opened over the last days.
type shippedOut struct {
	Kind     string `json:"kind"`
	Family   string `json:"family"`
	Cuttable bool   `json:"cuttable"`
	// DefaultOffIn is where the problem is cut when nothing says otherwise; OffIn where it is cut now.
	DefaultOffIn []string `json:"default_off_in"`
	OffIn        []string `json:"off_in"`
	// Active says that the problem opens alerts on this cluster: not cut in its environment, not left out of
	// every alert by alerts.exclude (Excluded, a setting that waits for a restart).
	Active   bool `json:"active"`
	Excluded bool `json:"excluded"`
	// State is "crossed" when an alert is open for the problem on this cluster, else "unknown" when no pass of the alerts
	// read the cluster or the problem is cut and not worked out (Why "cut"), else "past" when the pass found it and its
	// alert waits for the problem to last (RingsAt, ms), "crossed" when it found it and nothing waits, else "covered" when
	// another problem explains the same fact (CoveredBy), "idle" when it has nothing to happen to here, "unmeasured" when
	// there is and no value of it, else "calm", on Watched objects.
	// Objects is how many objects it names and Since (ms, absent when unknown) when its alert opened.
	State   string `json:"state"`
	Why     string `json:"why,omitempty"`
	Objects int    `json:"objects,omitempty"`
	Since   int64  `json:"since,omitempty"`
	RingsAt int64  `json:"rings_at,omitempty"`
	// CoveredBy is the kind of the problem that explains a "covered" one.
	CoveredBy string `json:"covered_by,omitempty"`
	Watched   int    `json:"watched,omitempty"`
	// Expected is how many objects should be judged, for the problems that count them: under it, "unmeasured".
	Expected int `json:"expected,omitempty"`
	// Limit is the threshold in force of a problem that has one; Worst the fullest disk, for the two disks that fill.
	Limit *ruleLimit     `json:"limit,omitempty"`
	Worst *ruleObjectOut `json:"worst,omitempty"`
	// Items are the objects a "crossed" or "past" problem names, worst first, and Severity the highest of its issues.
	Items    []shippedItem `json:"items,omitempty"`
	Severity string        `json:"severity,omitempty"`
	// Days are the alerts that opened each day of the last shippedDays days, the oldest first.
	Days []int `json:"days"`
	// Episodes are the alerts that were open during the last 7 days, the latest to open first. EpisodesTruncated says
	// that the reading of the cluster reached its bound: older ones may be missing, of any problem.
	Episodes          []spanOut `json:"episodes,omitempty"`
	EpisodesTruncated bool      `json:"episodes_truncated,omitempty"`
	// Tells are the channels that an alert of the problem would reach now; absent without alerts.
	Tells []string `json:"tells,omitzero"`
	// silenced says that a cause that covers nothing (cut, or left out of the alerts) keeps the problem out of the
	// diagnosis: it is "unknown" rather than calm.
	silenced bool
}

// shippedOf lists the shipped problems for a cluster. It reads the memo of the last pass of the alerts and the
// episodes of the store: nothing of the cluster itself.
func (h *handlers) shippedOf(ctx context.Context, c *Cluster, silences []store.Silence, tz int) []shippedOut {
	catalog := rules.ShippedCatalog()
	kinds := make([]string, len(catalog))
	for i, s := range catalog {
		kinds[i] = s.Name
	}
	now := c.clk.Now()
	eng := h.reg.alerts
	found := map[string]FleetIssue{} // whatever their class: a risk or a move under way is not calm
	all := map[string][]FleetIssue{} // a kind may have one issue by subject
	m := c.fleetNow()
	read := c.passHolds(m)
	if read {
		for _, is := range m.Issues {
			found[is.Kind] = is
			all[is.Kind] = append(all[is.Kind], is)
		}
	}
	// Only a problem that opens alerts here covers another one: else nobody is told of the fact.
	covering := map[string]FleetIssue{}
	for kind, is := range found {
		if eng == nil || !eng.CutIn(c.Cfg.ID, kind) && !eng.Excluded(kind) {
			covering[kind] = is
		}
	}
	since := map[string]int64{}
	total := map[string]int{}
	days := map[string][]int{}
	spans := map[string][]spanOut{}
	truncated := false
	if st := h.s.Store(); st != nil {
		if open, err := st.OpenEpisodes(ctx, []string{c.Cfg.ID}); err == nil {
			for _, e := range open {
				if cur, ok := since[e.Kind]; !ok || e.Opened < cur {
					since[e.Kind] = e.Opened
				}
				total[e.Kind] += e.Total
			}
		}
		from := shippedDaysFrom(now, tz)
		if d, err := st.EpisodeDays(ctx, c.Cfg.ID, kinds, from, shippedDays); err == nil {
			days = d
		}
		if eps, err := st.EpisodesBetween(ctx, []string{c.Cfg.ID}, now.Add(-episodesWindow).UnixMilli(), now.UnixMilli()+1); err == nil {
			truncated = len(eps) == store.EpisodesBetweenMost
			for _, e := range eps {
				spans[e.Kind] = append(spans[e.Kind], spanOut{Start: e.Opened, End: e.Closed})
			}
		}
	}
	// The alerts that wait for their problem to last have a row and no episode yet.
	waiting := map[string]int64{}
	if st := h.s.Store(); st != nil && eng != nil {
		if rows, err := st.Alerts(ctx, c.Cfg.ID); err == nil {
			for _, a := range rows {
				// what a silence or an operation holds back will not ring
				if cur, ok := waiting[a.Kind]; a.Since != 0 && !eng.Held(a, silences) && (!ok || a.Since < cur) {
					waiting[a.Kind] = a.Since
				}
			}
		}
	}
	out := make([]shippedOut, len(catalog))
	for i, s := range catalog {
		o := shippedOut{Kind: s.Name, Family: s.Family, Cuttable: s.Cuttable, DefaultOffIn: orEmpty(s.OffIn), OffIn: orEmpty(s.OffIn), State: ruleCalm, Days: days[s.Name], Episodes: spans[s.Name], EpisodesTruncated: truncated}
		if o.Days == nil {
			o.Days = make([]int, shippedDays)
		}
		o.Active = true
		if eng != nil {
			o.OffIn = orEmpty(eng.OffIn(s.Name))
			o.Excluded = eng.Excluded(s.Name)
			o.Active = !eng.CutIn(c.Cfg.ID, s.Name) && !o.Excluded
		}
		_, inMemo := found[s.Name]
		named := 0 // a kind may have one issue by subject
		for _, i := range all[s.Name] {
			named += i.Total
		}
		at, open := since[s.Name]
		switch {
		case open:
			o.State, o.Objects, o.Since = ruleCrossed, total[s.Name], at
			if inMemo {
				o.Objects = named
			}
		case !read:
			o.State = ruleUnknown
		case !inMemo && !c.computed(s.Name):
			o.State, o.Why = ruleUnknown, "cut"
		case inMemo && !o.Active: // nothing waits: no alert will open
			o.State, o.Objects = ruleCrossed, named
		case inMemo:
			o.State, o.Objects = rulePast, named
			if first, ok := waiting[s.Name]; ok && eng != nil {
				if rings := first + eng.MinDuration().Milliseconds(); rings > m.At {
					o.RingsAt = rings
				}
			}
		case coveredBy(s.Name, covering) != "":
			o.State, o.CoveredBy = ruleCovered, coveredBy(s.Name, covering)
		default:
			var j judgement
			if o.State, j = judgedState(m, s.Name); o.State == ruleCalm || j.Expected > 0 {
				o.Watched, o.Expected = j.Watched, j.Expected
			}
			if o.State == ruleCalm && coveredBy(s.Name, found) != "" {
				o.State, o.silenced, o.Watched, o.Expected = ruleUnknown, true, 0, 0
			}
		}
		if o.State == ruleCrossed || o.State == rulePast {
			o.Items, o.Severity = shippedItems(all[s.Name])
		}
		if eng != nil {
			o.Tells = []string{}
			if o.Active {
				var objects, teams []string
				for _, i := range all[s.Name] {
					for _, it := range i.Items {
						objects = append(objects, it.Name)
					}
					teams = append(teams, i.Teams...)
				}
				o.Tells = eng.Tells(s.Name, o.Severity, objects, teams)
			}
		}
		o.Limit = c.shippedLimit(s.Name)
		if read {
			o.Worst = worstNear(m.Worst[s.Name], o.Limit)
		}
		out[i] = o
	}
	return out
}

// passHolds says whether the memo still says what is now: the cluster was read, the pass has not failed since, and
// it is as recent as what the created rules judge on.
func (c *Cluster) passHolds(m *fleetMemo) bool {
	return m != nil && m.State == StateOK && c.failingSince.Load() == 0 && recent(c.clk.Now().UnixMilli(), m.At)
}

// judgedState is what the last pass says of a problem that it neither found nor covers.
func judgedState(m *fleetMemo, kind string) (string, judgement) {
	j, ok := m.Judged[kind]
	switch {
	case !ok:
		return ruleCalm, j
	case j.Unmeasured:
		return ruleUnmeasured, j
	case j.Watched == 0:
		return ruleIdle, j
	}
	return ruleCalm, j
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// coverageOut is what watches a group on a cluster: the rules that were created and would follow it, the shipped
// problems that are about groups (with whether the group is in them now), and the silences that hold its alerts back.
type coverageOut struct {
	Group    string         `json:"group"`
	Rules    []coverRuleOut `json:"rules"`
	Shipped  []coverShipped `json:"shipped"`
	Silences []coverSilence `json:"silences"`
}

type coverRuleOut struct {
	Name     string  `json:"name"`
	Metric   string  `json:"metric"`
	Op       string  `json:"op"`
	Value    float64 `json:"value"`
	Unit     string  `json:"unit"`
	For      int64   `json:"for"`
	Severity string  `json:"severity"`
	// Crossed says that the rule holds the group now.
	Crossed bool `json:"crossed"`
	// Since (ms) and Episode are those of the open alert of the rule that names the group; absent when there is none yet.
	Since   int64 `json:"since,omitempty"`
	Episode int64 `json:"episode,omitempty"`
}

type coverShipped struct {
	Kind   string `json:"kind"`
	Active bool   `json:"active"`
	// Excluded says that alerts.exclude leaves the problem out of every alert.
	Excluded bool `json:"excluded"`
	// Crossed says that the problem names the group now. State says the same as "crossed" or "past", else what the
	// view of the rules says of the problem when it was not judged calm on a measure: "covered" (by CoveredBy), "idle",
	// "unmeasured" or "unknown".
	Crossed   bool   `json:"crossed"`
	State     string `json:"state"`
	CoveredBy string `json:"covered_by,omitempty"`
	// Since (ms) and Episode are those of the open alert that names the group, while the problem names it too;
	// absent when nothing rings or no alert is open for the group yet.
	Since   int64 `json:"since,omitempty"`
	Episode int64 `json:"episode,omitempty"`
}

type coverSilence struct {
	ID    int64 `json:"id"`
	Until int64 `json:"until"`
	// Scope is cluster (the silence holds back all of it), kind (a kind of problem about groups) or group.
	Scope  string `json:"scope"`
	Object string `json:"object,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// coverageOf says what watches a group: nothing of the cluster is read, the rules and the memo of the last pass are.
func (h *handlers) coverageOf(ctx context.Context, c *Cluster, group string, thresholds []*rules.Rule, shipped []shippedOut) *coverageOut {
	out := &coverageOut{Group: group, Rules: []coverRuleOut{}, Shipped: []coverShipped{}, Silences: []coverSilence{}}
	var open []store.Episode
	if st := h.s.Store(); st != nil {
		if eps, err := st.OpenEpisodes(ctx, []string{c.Cfg.ID}); err == nil {
			open = eps
		}
	}
	set := c.rules.Load()
	for _, rule := range thresholds {
		if rule.Def.Scope != rules.ScopeGroup || !rule.Wants(group) {
			continue
		}
		o := coverRuleOut{Name: rule.Name, Metric: rule.Def.Name, Op: rule.Op, Value: rule.Value, Unit: rule.Def.Unit, For: rule.For.Milliseconds(), Severity: rule.Severity}
		if set != nil {
			for _, hit := range set.track.Hits(rule) {
				o.Crossed = o.Crossed || hit == group
			}
		}
		if o.Crossed {
			alert := diag.KindRuleCrossed + ":" + rule.Name // its subject is the rule, the groups are its items
			if i := slices.IndexFunc(open, func(e store.Episode) bool { return e.Alert == alert && slices.Contains(e.Items, group) }); i >= 0 {
				o.Since, o.Episode = open[i].Opened, open[i].ID
			}
		}
		out.Rules = append(out.Rules, o)
	}
	rings, state, active := map[string]bool{}, map[string]string{}, map[string]bool{}
	silenced := map[string]bool{}
	for _, s := range shipped {
		rings[s.Kind], state[s.Kind], active[s.Kind] = s.State == ruleCrossed, s.State, s.Active
		silenced[s.Kind] = s.silenced
	}
	named, holds := map[string]bool{}, map[string]bool{} // holds: named by the last pass, whatever the class
	m := c.fleetNow()
	read := c.passHolds(m)
	if m != nil {
		for _, is := range m.Issues {
			for _, it := range is.Items {
				holds[is.Kind+"|"+it.Name] = true
			}
			// A problem names the group; a risk does too once the engine has an alert open for its kind.
			if diag.ItemsOf(is.Kind) != diag.ItemsGroups || !(is.Class == ClassProblem || is.Class == ClassRisk && rings[is.Kind]) {
				continue
			}
			for _, it := range is.Items {
				named[is.Kind+"|"+it.Name] = true
			}
		}
	}
	groupKinds := map[string]bool{}
	for _, s := range shipped {
		if diag.ItemsOf(s.Kind) == diag.ItemsGroups {
			groupKinds[s.Kind] = true
			o := coverShipped{Kind: s.Kind, Active: s.Active, Excluded: s.Excluded, Crossed: named[s.Kind+"|"+group], State: ruleCalm}
			switch {
			case !read || state[s.Kind] == ruleUnknown && !silenced[s.Kind]:
				o.State = ruleUnknown
			default:
				// The state of the cluster may be about other groups: this one has what the pass judged, unless a cause
				// that names it covers it.
				o.State, _ = judgedState(m, s.Kind)
				if state[s.Kind] == ruleCovered || silenced[s.Kind] {
					for _, by := range coveredByKinds[s.Kind] {
						if !holds[by+"|"+group] {
							continue
						}
						if active[by] {
							o.State, o.CoveredBy = ruleCovered, by
							break
						}
						if o.State == ruleCalm {
							o.State = ruleUnknown
						}
					}
				}
			}
			if o.Crossed {
				o.State, o.CoveredBy = ruleCrossed, ""
				if state[s.Kind] == rulePast {
					o.State = rulePast
				}
				for _, e := range open {
					if e.Kind == s.Kind && (e.Subject == group || slices.Contains(e.Items, group)) {
						o.Since, o.Episode = e.Opened, e.ID
						break
					}
				}
			}
			out.Shipped = append(out.Shipped, o)
		}
	}
	if st := h.s.Store(); st != nil {
		if silences, err := st.Silences(ctx, c.Cfg.ID, c.clk.Now().UnixMilli()); err == nil {
			for _, s := range silences {
				switch {
				case s.Object == "":
					out.Silences = append(out.Silences, coverSilence{ID: s.ID, Until: s.Until, Scope: "cluster", Reason: s.Reason})
				case s.Object == group:
					out.Silences = append(out.Silences, coverSilence{ID: s.ID, Until: s.Until, Scope: "group", Object: s.Object, Reason: s.Reason})
				case groupKinds[s.Object]:
					out.Silences = append(out.Silences, coverSilence{ID: s.ID, Until: s.Until, Scope: "kind", Object: s.Object, Reason: s.Reason})
				}
			}
		}
	}
	return out
}

// shippedThresholdOut is a shipped threshold (U-54) as the view of the rules says it for a cluster: the rule as the settings have it
// and as it is without them, whether the cluster follows it, what it says now, the replay of both, and on how many brokers it is
// measured (the brokers whose agent gives what it is worked out from).
type shippedThresholdOut struct {
	Kind     string `json:"kind"` // "threshold"
	Name     string `json:"name"`
	Family   string `json:"family"`
	Cuttable bool   `json:"cuttable"`
	Metric   string `json:"metric"`
	Op       string `json:"op"`
	Unit     string `json:"unit"`
	Severity string `json:"severity"`
	// Value and For (ms) are those in force, Default* those of the definition.
	Value        float64 `json:"value"`
	For          int64   `json:"for"`
	DefaultValue float64 `json:"default_value"`
	DefaultFor   int64   `json:"default_for"`
	// DefaultOffIn is where the threshold is cut when nothing says otherwise (nowhere); OffIn where it is cut now.
	DefaultOffIn []string `json:"default_off_in"`
	OffIn        []string `json:"off_in"`
	// Active says that this cluster follows the threshold (not cut in its environment).
	Active bool `json:"active"`
	// State, Objects and Since repeat those of StateNow; a threshold cut here is "unknown" and has no StateNow.
	State    string        `json:"state"`
	Objects  int           `json:"objects,omitempty"`
	Since    int64         `json:"since,omitempty"`
	StateNow *ruleStateOut `json:"state_now,omitempty"`
	// Worst is the object the closest to the threshold, over it or not.
	Worst *ruleObjectOut `json:"worst,omitempty"`
	// Measured is the number of brokers of the cluster that give the threshold what it needs, out of Brokers.
	Measured int `json:"measured"`
	Brokers  int `json:"brokers"`
	// Replay is that of the rule in force; ReplayDefault that of the definition, absent when they are the same.
	Replay        *replayOut `json:"replay,omitempty"`
	ReplayDefault *replayOut `json:"replay_default,omitempty"`
	// Tells is that of shippedOut.
	Tells []string `json:"tells,omitzero"`
}

// thresholdInputs are the raw metrics a shipped threshold is worked out from.
var thresholdInputs = map[string][]brokermetrics.Metric{
	rules.ProduceFailures: {brokermetrics.ProduceRequests, brokermetrics.ProduceFailed},
	rules.FetchFailures:   {brokermetrics.FetchRequests, brokermetrics.FetchFailed},
	rules.FileDescriptors: {brokermetrics.OpenFDs, brokermetrics.MaxFDs},
	rules.WritesThrottled: {brokermetrics.ProduceThrottleMean},
	rules.SlowWrites:      {brokermetrics.ProduceMean},
}

func anyOf[T any](in []T) []any {
	out := make([]any, len(in))
	for i, v := range in {
		out[i] = v
	}
	return out
}

// shippedThresholdsOf lists the shipped thresholds for a cluster, with their replays (made in the background, "pending" until then).
func (h *handlers) shippedThresholdsOf(c *Cluster, set *ruleSet, silences []store.Silence) []shippedThresholdOut {
	all := h.reg.shippedRules.Load()
	if all == nil {
		return nil
	}
	agents := c.coll.Agents()
	brokers := 0
	if t := c.coll.Latest().Topology; t != nil {
		brokers = len(t.Brokers)
	}
	now := c.clk.Now().UnixMilli()
	var inForce, atDefault []*rules.Rule
	for _, rule := range *all {
		inForce = append(inForce, rule)
		def, _ := rules.LookupShippedThreshold(rule.Name)
		if d, err := rules.CompileShipped(def.Spec(nil, nil, nil)); err == nil && d.Key() != rule.Key() {
			atDefault = append(atDefault, d)
		}
	}
	replays := c.ruleReplays(inForce, nil)
	defaults := c.ruleReplays(atDefault, nil)
	out := make([]shippedThresholdOut, 0, len(*all))
	for _, rule := range *all {
		def, _ := rules.LookupShippedThreshold(rule.Name)
		o := shippedThresholdOut{Kind: "threshold", Name: rule.Name, Family: def.Family, Cuttable: true, Metric: rule.Def.Name, Op: rule.Op, Unit: rule.Def.Unit, Severity: rule.Severity,
			Value: rule.Value, For: rule.For.Milliseconds(), DefaultValue: def.Value, DefaultFor: def.For.Milliseconds(),
			DefaultOffIn: []string{}, OffIn: orEmpty(rule.OffInListed()), State: ruleUnknown, Brokers: brokers}
		o.Active = rule.Applies(c.Cfg.ID) && rule.AppliesEnv(c.Cfg.Environment)
		// a copy of the list: emptying the shared one would leave the rules after this one with nothing to count
		fromAgents := agents.Brokers
		if rule.Def.Name == rules.BrokerRestarts24h {
			// read in the log, not in an agent: every broker of the reading when the log is read, none otherwise
			o.Measured = len((&ruleSources{c: c, v: &view{Topology: c.coll.Latest().Topology}, now: now}).restartValues())
			fromAgents = nil
		}
		for _, b := range fromAgents {
			if !presentValue(true, b.ValuesAt, now) {
				continue
			}
			have := true
			for _, m := range thresholdInputs[rule.Name] {
				if _, ok := b.Values[m]; !ok {
					have = false
				}
			}
			if have {
				o.Measured++
			}
		}
		rep := replays[rule.Name]
		rep.Top = nil // see the list of the rules
		o.Replay = &rep
		if o.Active {
			now := c.ruleNow(set, rule, rep)
			o.State, o.Objects, o.Since, o.StateNow = now.State, now.Objects, now.Since, now
			o.Tells = h.reach(c, set, rule, now, silences)
			if list := slices.Concat(now.Over, now.Calm); len(list) > 0 {
				o.Worst = &list[0]
			}
		}
		if !o.Active && h.reg.alerts != nil {
			o.Tells = []string{}
		}
		if _, differs := defaults[rule.Name]; differs {
			d := defaults[rule.Name]
			d.Top = nil
			o.ReplayDefault = &d
		}
		out = append(out, o)
	}
	return out
}
