package clusters

import (
	"context"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/diag"
	"koncierge/internal/rules"
)

// shippedDays is how many days of openings the cards of the shipped problems show.
const shippedDays = 15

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
	// State is "crossed" when the last pass of the alerts found the problem on this cluster, else "calm"; Objects
	// how many objects it names and Since (ms, absent when unknown) when its alert opened.
	State   string `json:"state"`
	Objects int    `json:"objects,omitempty"`
	Since   int64  `json:"since,omitempty"`
	// Days are the alerts that opened each day of the last shippedDays days, the oldest first.
	Days []int `json:"days"`
}

// shippedOf lists the shipped problems for a cluster. It reads the memo of the last pass of the alerts and the
// episodes of the store: nothing of the cluster itself.
func (h *handlers) shippedOf(ctx context.Context, c *Cluster) []shippedOut {
	catalog := rules.ShippedCatalog()
	kinds := make([]string, len(catalog))
	for i, s := range catalog {
		kinds[i] = s.Name
	}
	now := c.clk.Now()
	crossed := map[string]FleetIssue{}
	if m := c.fleetNow(); m != nil {
		for _, is := range m.Issues {
			if is.Class == ClassProblem {
				crossed[is.Kind] = is
			}
		}
	}
	since := map[string]int64{}
	total := map[string]int{}
	days := map[string][]int{}
	if st := h.s.Store(); st != nil {
		if open, err := st.OpenEpisodes(ctx, []string{c.Cfg.ID}); err == nil {
			for _, e := range open {
				if cur, ok := since[e.Kind]; !ok || e.Opened < cur {
					since[e.Kind] = e.Opened
				}
				total[e.Kind] += e.Total
			}
		}
		from := now.Add(-shippedDays * 24 * time.Hour).UnixMilli()
		if d, err := st.EpisodeDays(ctx, c.Cfg.ID, kinds, from, shippedDays); err == nil {
			days = d
		}
	}
	eng := h.reg.alerts
	out := make([]shippedOut, len(catalog))
	for i, s := range catalog {
		o := shippedOut{Kind: s.Name, Family: s.Family, Cuttable: s.Cuttable, DefaultOffIn: orEmpty(s.OffIn), OffIn: orEmpty(s.OffIn), State: "calm", Days: days[s.Name]}
		if o.Days == nil {
			o.Days = make([]int, shippedDays)
		}
		o.Active = true
		if eng != nil {
			o.OffIn = orEmpty(eng.OffIn(s.Name))
			o.Excluded = eng.Excluded(s.Name)
			o.Active = !eng.CutIn(c.Cfg.ID, s.Name) && !o.Excluded
		}
		// It rings when the problem is one (class problem) or when the engine has an alert open for it: a
		// risk with a date to come (retention_risk, cert_expiring, disk_saturation) that lasted opened one.
		if is, ok := crossed[s.Name]; ok {
			o.State, o.Objects, o.Since = "crossed", is.Total, since[s.Name]
		} else if at, ok := since[s.Name]; ok {
			o.State, o.Objects, o.Since = "crossed", total[s.Name], at
		}
		out[i] = o
	}
	return out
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
}

type coverShipped struct {
	Kind   string `json:"kind"`
	Active bool   `json:"active"`
	// Crossed says that the problem names the group now.
	Crossed bool `json:"crossed"`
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
		out.Rules = append(out.Rules, o)
	}
	rings := map[string]bool{}
	for _, s := range shipped {
		rings[s.Kind] = s.State == "crossed"
	}
	named := map[string]bool{}
	if m := c.fleetNow(); m != nil {
		for _, is := range m.Issues {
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
			out.Shipped = append(out.Shipped, coverShipped{Kind: s.Kind, Active: s.Active, Crossed: named[s.Kind+"|"+group]})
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
	Active  bool   `json:"active"`
	State   string `json:"state"`
	Objects int    `json:"objects,omitempty"`
	Since   int64  `json:"since,omitempty"`
	// Measured is the number of brokers of the cluster that give the threshold what it needs, out of Brokers.
	Measured int `json:"measured"`
	Brokers  int `json:"brokers"`
	// Replay is that of the rule in force; ReplayDefault that of the definition, absent when they are the same.
	Replay        *replayOut `json:"replay,omitempty"`
	ReplayDefault *replayOut `json:"replay_default,omitempty"`
}

// thresholdInputs are the raw metrics a shipped threshold is worked out from.
var thresholdInputs = map[string][]brokermetrics.Metric{
	rules.ProduceFailures: {brokermetrics.ProduceRequests, brokermetrics.ProduceFailed},
	rules.FetchFailures:   {brokermetrics.FetchRequests, brokermetrics.FetchFailed},
	rules.FileDescriptors: {brokermetrics.OpenFDs, brokermetrics.MaxFDs},
}

func anyOf[T any](in []T) []any {
	out := make([]any, len(in))
	for i, v := range in {
		out[i] = v
	}
	return out
}

// shippedThresholdsOf lists the shipped thresholds for a cluster, with their replays (made in the background, "pending" until then).
func (h *handlers) shippedThresholdsOf(c *Cluster, set *ruleSet) []shippedThresholdOut {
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
			DefaultOffIn: []string{}, OffIn: orEmpty(rule.OffInListed()), State: "calm", Brokers: brokers}
		o.Active = rule.Applies(c.Cfg.ID) && rule.AppliesEnv(c.Cfg.Environment)
		if set != nil && o.Active {
			if n, since := set.track.Standing(rule); n > 0 {
				o.State, o.Objects, o.Since = "crossed", n, since
			}
		}
		if rule.Def.Name == rules.BrokerRestarts24h {
			// read in the log, not in an agent: every broker of the reading when the log is read, none otherwise
			o.Measured = len((&ruleSources{c: c, v: &view{Topology: c.coll.Latest().Topology}, now: now}).restartValues())
			agents.Brokers = nil
		}
		for _, b := range agents.Brokers {
			if b.ValuesAt <= 0 || now-b.ValuesAt > staleAfter.Milliseconds() {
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
		if _, differs := defaults[rule.Name]; differs {
			d := defaults[rule.Name]
			d.Top = nil
			o.ReplayDefault = &d
		}
		out = append(out, o)
	}
	return out
}
