package clusters

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/alerts"
	"koncierge/internal/api"
	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/hostmetrics"
	"koncierge/internal/model"
	"koncierge/internal/rules"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The thresholds of the operators (alerts.rules): each cycle reads the last values the cluster
// has, in memory and in one pass, hands them to the tracker of the rules, which says since
// when each rule holds, and turns the objects that are in into one problem per rule.

// ruleSet is the rules that a cluster follows, and what its tracker remembers of them.
type ruleSet struct {
	rules []*rules.Rule
	// cut are the rules that are off in the environment of the cluster: listed, so that they can be put back on, and
	// never stepped.
	cut   []*rules.Rule
	track rules.Tracker
	rel   relCache // what the relative rules read in the series, for the slice of 5 minutes it is in
}

// SetRules gives every cluster the rules of the file that are about it: those that name it (or
// no cluster) and that are not off in its environment. It must be called before Run, with rules
// the configuration already checked: an error is a rule that was not.
func (r *Registry) SetRules(specs []rules.Spec) error {
	swap, err := r.PrepareRules(specs)
	if err != nil {
		return err
	}
	swap()
	return nil
}

// PrepareRules compiles the rules and builds the set of each cluster, reading the store for the
// alerts to seed from; it fails before anything is replaced. The function it returns swaps the
// sets under their readers and cannot fail: a rule that is in both the old set and the new one
// with the same name and the same key keeps what the tracker knew of it (since when it holds, the
// objects that are in), a new one starts from the alerts told.
func (r *Registry) PrepareRules(specs []rules.Spec) (func(), error) {
	compiled, err := rules.CompileSet(specs)
	if err != nil {
		return nil, err
	}
	var shippedRules []*rules.Rule
	for _, rule := range compiled {
		if rule.IsShippedThreshold() {
			shippedRules = append(shippedRules, rule)
		}
	}
	sets := make(map[*Cluster]*ruleSet, len(r.list))
	for _, c := range r.list {
		var mine, cut []*rules.Rule
		for _, rule := range compiled {
			switch {
			case !rule.Applies(c.Cfg.ID):
			case rule.AppliesEnv(c.Cfg.Environment):
				mine = append(mine, rule)
			case !rule.IsShippedThreshold(): // the shipped ones are listed from shippedRules
				cut = append(cut, rule)
			}
		}
		if len(mine)+len(cut) == 0 {
			sets[c] = nil
			continue
		}
		set := &ruleSet{rules: mine, cut: cut}
		r.seedRules(c.Cfg.ID, set, c.rules.Load())
		sets[c] = set
	}
	return func() {
		changed := map[string]map[string]bool{}
		for c, set := range sets {
			if old := c.rules.Load(); old != nil && set != nil {
				set.track.Carry(&old.track, func(name string) bool { return sameRule(old.rules, set.rules, name) })
				for _, rule := range set.rules {
					if thresholdSetAgain(old, set, rule) && !old.track.CrossesStill(rule.Name, rule) {
						if changed[c.Cfg.ID] == nil {
							changed[c.Cfg.ID] = map[string]bool{}
						}
						changed[c.Cfg.ID][rule.Name] = true
					}
				}
			}
			c.rules.Store(set)
			c.forgetReplays(set)
		}
		r.shippedRules.Store(&shippedRules)
		r.changedMu.Lock()
		r.changedThresholds = changed
		r.changedMu.Unlock()
	}, nil
}

// forgetReplays drops the replays of the rules that the cluster does not follow any more (the
// thresholds that are not in its set, by what they do), and keeps those of the rules on events.
func (c *Cluster) forgetReplays(set *ruleSet) {
	keep := map[string]bool{}
	if set != nil {
		for _, r := range set.rules {
			keep["t|"+r.Key()] = true
		}
	}
	c.replay.forget(func(key string) bool { return !strings.HasPrefix(key, "t|") || keep[key] })
}

// ruleFollowed says whether a cluster follows a rule of the operators: it is in the set of the cluster, which
// leaves out the rules that do not name it and those that are off in its environment. A cluster that is not
// known follows none.
func (r *Registry) ruleFollowed(cluster, name string) bool {
	c, ok := r.byID[cluster]
	if !ok {
		return false
	}
	set := c.rules.Load()
	if set == nil {
		return false
	}
	r.changedMu.Lock()
	changed := r.changedThresholds[cluster][name]
	r.changedMu.Unlock()
	if changed {
		return false
	}
	return slices.ContainsFunc(set.rules, func(rule *rules.Rule) bool { return rule.Name == name })
}

// RetireCutAlerts retires the alerts that the clusters no longer follow, after the rules or the shipped
// problems changed: their episodes close as cut and nothing is sent. A failure is logged; the next pass of
// the alerts retires what is left.
func (r *Registry) RetireCutAlerts(ctx context.Context) {
	if r.alerts == nil {
		return
	}
	for _, c := range r.list {
		if _, err := r.alerts.Retire(ctx, c.Cfg.ID); err != nil {
			r.log.Error("alerts: the alerts that are cut could not be retired", "cluster", c.Cfg.ID, "err", err)
		}
	}
	// A shipped threshold that was set again starts again: what it held is retired, what it holds now opens again.
	r.changedMu.Lock()
	r.changedThresholds = nil
	r.changedMu.Unlock()
}

// sameRule says whether both lists have a rule of that name, and that it crosses at the same
// moments in both (the same key).
func sameRule(a, b []*rules.Rule, name string) bool {
	find := func(list []*rules.Rule) *rules.Rule {
		for _, r := range list {
			if r.Name == name {
				return r
			}
		}
		return nil
	}
	x, y := find(a), find(b)
	return x != nil && y != nil && x.Key() == y.Key()
}

// seedRules gives the tracker of a cluster the objects that the alerts of its rules, already told
// and not over, name. The tracker is in memory and starts empty, the alerts are read back from the
// store: an alert whose objects the tracker does not know would end at the first reading, though
// no descent was seen. A store that cannot be read leaves the tracker empty, and says so.
func (r *Registry) seedRules(cluster string, set *ruleSet, old *ruleSet) {
	if r.alerts == nil {
		return
	}
	on, err := r.alerts.Notified(context.Background(), cluster, diag.KindRuleCrossed)
	if err != nil {
		r.log.Error("rules: the alerts on could not be read", "cluster", cluster, "err", err)
		return
	}
	for _, rule := range set.rules {
		if old != nil && thresholdSetAgain(old, set, rule) && !old.track.CrossesStill(rule.Name, rule) {
			continue // it crosses no more: its alert is retired, it starts again from nothing
		}
		for _, a := range on {
			if a.ID == diag.KindRuleCrossed+":"+rule.Name {
				set.track.Seed(rule, a.Items)
			}
		}
	}
}

// thresholdSetAgain says that a rule is a shipped threshold that the old set had under another key: its setting changed.
func thresholdSetAgain(old, set *ruleSet, rule *rules.Rule) bool {
	return rule.IsShippedThreshold() && !sameRule(old.rules, set.rules, rule.Name) && slices.ContainsFunc(old.rules, func(o *rules.Rule) bool { return o.Name == rule.Name })
}

// ruleIssues is the problems of the rules that are crossed, as of now. Only the live view has
// them: what a rule holds for is not kept as such. A cluster without rules has none, and
// reads nothing.
func (c *Cluster) ruleIssues(v *view, in diag.Input) []diag.Issue {
	set := c.rules.Load()
	if set == nil {
		return nil
	}
	now := c.clk.Now().UnixMilli()
	src := &ruleSources{c: c, v: v, in: in, now: now}
	var out []diag.Issue
	for _, rule := range set.rules {
		readings := src.readings(rule)
		src.stamp(rule, readings)
		hits := set.track.StepExisting(rule, now, readings, src.gone(rule))
		if len(hits) > 0 {
			iss := src.issue(rule, hits)
			// The date the rule began to hold, when the tracker saw it begin: the one /rules gives.
			if _, since := set.track.Standing(rule); since > 0 && !set.track.StandingBefore(rule) {
				iss.Since = since
			}
			out = append(out, iss)
		}
	}
	return out
}

// ruleSources reads the values the rules compare, each family at most once a cycle and only if
// a rule is about it.
type ruleSources struct {
	c   *Cluster
	v   *view
	in  diag.Input
	now int64

	agents   *collector.Agents
	groups   map[string]groupReading
	groupsOK bool
	bytes    map[string]int64
	bytesOK  bool
	// writes are the verdicts of the writes of the pass, by limit (writes_rule.go).
	writes map[float64]writesVerdict
}

// groupReading is what a group has, summed over its topics.
type groupReading struct {
	messages  int64
	seconds   float64
	hasSecond bool
	// unreadable: the lag of a topic of the group was not read (a share group), so that the sum
	// is no lag; the group has no reading, which is not a reading of 0.
	unreadable bool
}

// fresh says whether a measure of that date (ms) is recent enough to be one of now.
func (s *ruleSources) fresh(at int64) bool {
	return recent(s.now, at)
}

// present says whether an agent that was read at that date (ms) speaks of now: what a rule says of the load of a broker or
// of a machine rests on nothing older (presentFor).
func (s *ruleSources) present(at int64) bool { return presentValue(true, at, s.now) }

// recent says whether what was read at that date (ms) still holds at now (ms).
func recent(now, at int64) bool { return at > 0 && now-at <= staleAfter.Milliseconds() }

func (s *ruleSources) agentsNow() *collector.Agents {
	if s.agents == nil {
		a := s.c.coll.Agents()
		s.agents = &a
	}
	return s.agents
}

// offsetsFresh says whether the last reading of the offsets is recent: the groups and the
// topics have no date of their own.
func (s *ruleSources) offsetsFresh() bool {
	o := s.v.Snapshot.Offsets
	return o != nil && s.fresh(o.At)
}

// mainReadings gives the value of each object a rule is about that has one that is recent, for its main condition. An
// object without one is not in the answer: it is not a crossing.
func (s *ruleSources) mainReadings(r *rules.Rule) []rules.Reading {
	if r.Vs == rules.VsPeers {
		return s.peersReadings(r)
	}
	if r.Relative() {
		return s.relativeReadings(r)
	}
	switch r.Def.Scope {
	case rules.ScopeBroker:
		return s.brokerReadings(r)
	case rules.ScopeHost:
		return s.hostReadings(r)
	case rules.ScopeGroup:
		return s.groupReadings(r)
	default:
		return s.topicReadings(r)
	}
}

func (s *ruleSources) brokerReadings(r *rules.Rule) []rules.Reading {
	var out []rules.Reading
	var values map[int32]float64
	if r.Def.Name == rules.BrokerSlowWriteMs {
		values = s.slowWriteValues(r.Value) // the limit of the verdict is the value of the rule
	} else {
		values = s.brokerValues(r.Def.Name)
	}
	for _, id := range slices.Sorted(maps.Keys(values)) {
		if r.WantsBroker(id) {
			out = append(out, rules.Reading{Object: strconv.Itoa(int(id)), Value: values[id]})
		}
	}
	return out
}

// brokerValues gives the latest value of a metric of the brokers ("broker.<metric>"), for the brokers whose reading is
// recent and has it.
func (s *ruleSources) brokerValues(name string) map[int32]float64 {
	if name == rules.BrokerRestarts24h {
		return s.restartValues()
	}
	metric := brokermetrics.Metric(strings.TrimPrefix(name, "broker."))
	out := map[int32]float64{}
	for _, b := range s.agentsNow().Brokers {
		id, err := strconv.Atoi(b.Name)
		if err != nil || !s.present(b.ValuesAt) {
			continue
		}
		if v, ok := b.Values[metric]; ok {
			out[int32(id)] = v
		}
	}
	return out
}

func (s *ruleSources) hostReadings(r *rules.Rule) []rules.Reading {
	var out []rules.Reading
	add := func(object string, v float64) {
		if r.Wants(object) {
			out = append(out, rules.Reading{Object: object, Value: v})
		}
	}
	for _, h := range s.agentsNow().Hosts {
		if !r.WantsAny(h.Brokers) || !s.present(h.ValuesAt) {
			continue
		}
		switch r.Def.Name {
		case rules.HostCPUBusy:
			if v, ok := h.Values[hostmetrics.Key{Metric: hostmetrics.CPUBusy}]; ok {
				add(h.Name, v)
			}
		case rules.HostMemoryUsed:
			if v, ok := h.Values[hostmetrics.Key{Metric: collector.HostMemoryUsed}]; ok {
				add(h.Name, v)
			}
		case rules.HostFSUsed:
			s.perItem(h, collector.HostFSUsed, func(item string, v float64) { add(h.Name+":"+item, v) })
		case rules.HostDiskRead:
			s.perItem(h, hostmetrics.DiskRead, func(item string, v float64) { add(h.Name+":"+item, v) })
		case rules.HostDiskWritten:
			s.perItem(h, hostmetrics.DiskWritten, func(item string, v float64) { add(h.Name+":"+item, v) })
		case rules.HostNetReceive:
			if v, ok := netSum(h, hostmetrics.NetReceived); ok {
				add(h.Name, v)
			}
		case rules.HostNetTransmit:
			if v, ok := netSum(h, hostmetrics.NetTransmitted); ok {
				add(h.Name, v)
			}
		}
	}
	return out
}

// perItem gives the value of a metric of a host for each mount point, device or interface.
func (s *ruleSources) perItem(h collector.HostAgent, m hostmetrics.Metric, yield func(item string, v float64)) {
	for k, v := range h.Values {
		if k.Metric == m && k.Item != "" {
			yield(k.Item, v)
		}
	}
}

// netSum adds the interfaces of a host but the loopback.
func netSum(h collector.HostAgent, m hostmetrics.Metric) (float64, bool) {
	sum, found := 0.0, false
	for k, v := range h.Values {
		if k.Metric == m && k.Item != "lo" {
			sum, found = sum+v, true
		}
	}
	return sum, found
}

// groupSums is what each group that has a lag line has, summed over its topics.
func (s *ruleSources) groupSums() map[string]groupReading {
	if !s.groupsOK {
		s.groupsOK = true
		s.groups = map[string]groupReading{}
		for _, l := range s.in.Lags {
			g := s.groups[l.Group]
			if l.Unreadable != "" {
				g.unreadable = true
				s.groups[l.Group] = g
				continue
			}
			g.messages += l.Lag
			if l.Behind != nil {
				g.seconds, g.hasSecond = max(g.seconds, float64(l.Behind.Age())/1000), true
			}
			s.groups[l.Group] = g
		}
	}
	return s.groups
}

func (s *ruleSources) groupReadings(r *rules.Rule) []rules.Reading {
	if !s.offsetsFresh() {
		return nil
	}
	var out []rules.Reading
	for name, g := range s.groupSums() {
		if !r.Wants(name) || g.unreadable {
			continue
		}
		switch {
		case r.Def.Name == rules.GroupLagMessages:
			out = append(out, rules.Reading{Object: name, Value: float64(g.messages)})
		case g.hasSecond:
			out = append(out, rules.Reading{Object: name, Value: g.seconds})
		}
	}
	return out
}

func (s *ruleSources) topicReadings(r *rules.Rule) []rules.Reading {
	var out []rules.Reading
	if r.Def.Name == rules.TopicProduced {
		if !s.offsetsFresh() {
			return nil
		}
		for topic, rate := range s.in.Rates {
			// A rate that is not measured yet reads 0: that is no reading of a topic that is not written to.
			if r.Wants(topic) && !s.in.RateUnknown[topic] {
				out = append(out, rules.Reading{Object: topic, Value: rate})
			}
		}
		return out
	}
	if !s.fresh(s.v.Topology.At) {
		return nil
	}
	if r.Def.Name == rules.TopicFillRatio {
		return s.fillReadings(r)
	}
	if !s.bytesOK {
		s.bytesOK = true
		s.bytes = topicBytes(s.v.Topology)
	}
	for topic, n := range s.bytes {
		if r.Wants(topic) {
			out = append(out, rules.Reading{Object: topic, Value: float64(n)})
		}
	}
	return out
}

// fillReadings is how full each topic is against its size limit (topic.fill_ratio), as the effective retention says
// it (FillMax); nothing for a topic that has no such value.
func (s *ruleSources) fillReadings(r *rules.Rule) []rules.Reading {
	topo := s.v.Topology
	by := replicaSizesByTopic(topo)
	var out []rules.Reading
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		if !r.Wants(tp.Name) {
			continue
		}
		if f, ok := topicFillMax(tp, by[tp.Name]); ok {
			out = append(out, rules.Reading{Object: tp.Name, Value: f})
		}
	}
	return out
}

// topicBytes is the size of each topic, all its replicas added, as the series of the sizes keep
// it: nothing when a log directory could not be read, since a size short of a broker is not
// the size of the topic; and nothing for a topic that has a replica in a failed directory of which
// no size is known (Topology.SizeGaps).
func topicBytes(t *source.Topology) map[string]int64 {
	for i := range t.LogDirs {
		if t.LogDirs[i].Err != "" {
			return nil
		}
	}
	out := make(map[string]int64, len(t.Topics))
	for n, z := range diag.TopicSizes(t) {
		if z.State != diag.SizeMissing {
			out[n] = z.Bytes
		}
	}
	return out
}

// issue turns the objects that cross a rule into its problem: the focus on the map and the
// teams that own an object (all of them, not the fifty that are shown).
func (s *ruleSources) issue(r *rules.Rule, hits []rules.Hit) diag.Issue {
	cross := make([]diag.Crossing, len(hits))
	for i, h := range hits {
		cross[i] = diag.Crossing{Object: h.Object, Value: h.Value, Added: h.Added, Unread: h.Unread, Unmeasured: h.Unmeasured, MeasuredAt: h.MeasuredAt}
		if r.Relative() && h.Ref != nil {
			cross[i].Ref = h.Ref
			if c, ok := r.Change(h.Value, h.Ref); ok {
				cross[i].Change = &c
			}
		}
	}
	info := diag.RuleInfo{Metric: r.Def.Name, Op: r.Op, Value: r.Value, Unit: r.Def.Unit, For: r.For.Milliseconds(), Vs: r.Vs, Floor: r.Floor, And: andInfo(r)}
	iss := diag.RuleIssue(r.Name, r.Severity, info, cross)
	if r.Def.Name == rules.BrokerSlowWriteMs {
		iss.Writes = s.writesInfo(r.Value, hits)
	}
	if s.in.KeepObjects {
		for _, h := range hits {
			iss.Objects = append(iss.Objects, h.Object)
		}
		slices.Sort(iss.Objects)
	}
	shown := make([]string, len(iss.Items))
	for i, it := range iss.Items {
		shown[i] = it.Name
	}
	// Every object crossed, before the cut, has the gravity of the rule.
	state := diag.StateOfSeverity(r.Severity)
	allHits := make([]string, len(hits))
	for i, h := range hits {
		allHits[i] = h.Object
	}
	switch r.Def.Scope {
	case rules.ScopeBroker:
		iss.Levels = diag.ObjLevels(diag.ObjBroker, state, allHits)
		for _, name := range shown {
			if id, err := strconv.Atoi(name); err == nil {
				iss.Focus.Brokers = append(iss.Focus.Brokers, int32(id))
			}
		}
		slices.Sort(iss.Focus.Brokers)
		iss.Counts.Brokers = len(hits)
	case rules.ScopeHost:
		onHost := map[string][]int32{}
		for _, h := range s.agentsNow().Hosts {
			onHost[h.Name] = h.Brokers
		}
		for _, o := range allHits {
			host, _, _ := strings.Cut(o, ":")
			iss.Levels = append(iss.Levels, diag.ObjLevels(diag.ObjMachine, state, []string{host})...)
			for _, id := range onHost[host] {
				iss.Levels = append(iss.Levels, diag.ObjLevel{Kind: diag.ObjBroker, Name: strconv.Itoa(int(id)), State: state})
			}
		}
		hosts := map[string]bool{}
		for _, name := range shown {
			host, _, _ := strings.Cut(name, ":")
			hosts[host] = true
			iss.Focus.Brokers = append(iss.Focus.Brokers, onHost[host]...)
		}
		slices.Sort(iss.Focus.Brokers)
		iss.Focus.Brokers = slices.Compact(iss.Focus.Brokers)
		if len(hosts) == 1 {
			iss.Focus.Machine = slices.Collect(maps.Keys(hosts))[0]
		}
	case rules.ScopeGroup:
		iss.Levels = diag.ObjLevels(diag.ObjGroup, state, allHits)
		iss.Focus.Groups = shown
		iss.Teams = ownerTeams(s.in.Teams, hits, func(t *model.Teams, name string) string { return t.Group(name) })
	case rules.ScopeTopic:
		iss.Levels = diag.ObjLevels(diag.ObjTopic, state, allHits)
		iss.Focus.Topics = shown
		iss.Teams = ownerTeams(s.in.Teams, hits, func(t *model.Teams, name string) string { return t.Topic(name) })
	}
	return iss
}

// teamsOf names the teams that own one of the objects; none without teams.
func ownerTeams(teams *model.Teams, hits []rules.Hit, owner func(*model.Teams, string) string) []string {
	if teams == nil {
		return nil
	}
	seen := map[string]bool{}
	for _, h := range hits {
		if team := owner(teams, h.Object); team != "" {
			seen[team] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// registerRules adds the route that tells the screens which thresholds apply to a cluster.
func registerRules(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/rules", api.Reader, h.rules)
	registerRuleCatalog(s, h)
	registerRuleDraft(s, h)
}

// ruleOut is a threshold as the curves draw it: a line at Value, in the unit of the metric, on
// the curves of the objects that Brokers and Match leave in (the screens apply both, as the
// cluster does when it follows the rule).
type ruleOut struct {
	Name     string  `json:"name"`
	Kind     string  `json:"kind"` // "threshold"; the rules on events are eventRuleOut
	Metric   string  `json:"metric"`
	Op       string  `json:"op"`
	Value    float64 `json:"value"`
	Unit     string  `json:"unit"`
	For      int64   `json:"for"` // ms
	Severity string  `json:"severity"`
	Brokers  []int32 `json:"brokers,omitempty"`
	Match    string  `json:"match,omitempty"`
	// Vs and Floor, for a relative rule: Value is then a variation in %, from the same measure an
	// hour ("1h") or a day ("1d") earlier, or from the median of the other brokers of the rack
	// ("peers"), and Floor the reference under which the rule says nothing.
	Vs    string  `json:"vs,omitempty"`
	Floor float64 `json:"floor,omitempty"`
	// And are the conditions added to the main one: all must hold at once on the same object.
	And []diag.RuleAnd `json:"and,omitempty"`
	// Except sets aside the objects whose name this expression finds; OffIn lists the environments where the rule
	// is not followed.
	Except string   `json:"except,omitempty"`
	OffIn  []string `json:"off_in,omitempty"`
	// Clusters are the clusters the rule is limited to, those that the reader sees; absent for the rules of all clusters.
	Clusters []string `json:"clusters,omitempty"`
	// Active says that the cluster follows the rule; false for one that is off in its environment, which has no state
	// and no replay.
	Active bool `json:"active"`
	// StateNow is whether the rule is crossed as the last reading of the cluster has it, and Replay
	// what it would have done over the history kept (rules_replay.go).
	StateNow *ruleStateOut `json:"state_now,omitempty"`
	Replay   *replayOut    `json:"replay,omitempty"`
	// Tells are the channels that an alert of the rule would reach now; absent without alerts.
	Tells []string `json:"tells,omitzero"`
}

// eventRuleOut is a rule of alerts.events as the route of the rules lists it: no threshold, the types
// of event it watches, the objects it matches and what it would have notified over the journal kept.
type eventRuleOut struct {
	Name  string   `json:"name"`
	Kind  string   `json:"kind"` // "event"
	Types []string `json:"types"`
	Match string   `json:"match,omitempty"`
	// Except sets aside the objects whose name this expression finds; OffIn lists the environments where the rule is not followed.
	Except   string   `json:"except,omitempty"`
	OffIn    []string `json:"off_in,omitempty"`
	Severity string   `json:"severity"`
	// Active is that of ruleOut.
	Active bool `json:"active"`
	// Clusters are the clusters the rule is limited to, those that the reader sees; absent for the rules of all clusters.
	Clusters []string   `json:"clusters,omitempty"`
	Replay   *replayOut `json:"replay,omitempty"`
	// Tells is that of ruleOut.
	Tells []string `json:"tells,omitzero"`
}

// scopeClusters is what the reader may be told of the clusters a rule is limited to: those of the list that
// they see, none for a rule of all clusters. The cluster asked comes with them, whatever the list said.
func (h *handlers) scopeClusters(r *http.Request, listed []string, self string) []string {
	if len(listed) == 0 {
		return nil
	}
	out := []string{self}
	for _, id := range listed {
		if id != self && h.visible(r, id) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// eventRulesOf gives the rules of alerts.events that a cluster follows, in the order of the file: those that name it (or no
// cluster) and that are not off in its environment. The route of the rules and the follower of its journal read this list.
func (r *Registry) eventRulesOf(cluster string) []config.EventRule {
	if r.events == nil {
		return nil
	}
	env := ""
	if c, ok := r.byID[cluster]; ok {
		env = c.Cfg.Environment
	}
	var out []config.EventRule
	for _, rule := range *r.events.rules.Load() {
		if (len(rule.Clusters) == 0 || slices.Contains(rule.Clusters, cluster)) && rule.AppliesEnv(env) {
			out = append(out, rule)
		}
	}
	return out
}

// cutEventRulesOf gives the rules of alerts.events that name a cluster (or no cluster) and are off in its environment: the
// route of the rules lists them, nothing follows them.
func (r *Registry) cutEventRulesOf(cluster string) []config.EventRule {
	c, ok := r.byID[cluster]
	if r.events == nil || !ok {
		return nil
	}
	var out []config.EventRule
	for _, rule := range *r.events.rules.Load() {
		if (len(rule.Clusters) == 0 || slices.Contains(rule.Clusters, cluster)) && !rule.AppliesEnv(c.Cfg.Environment) {
			out = append(out, rule)
		}
	}
	return out
}

// silentSince is the date of the last reading of the topology that went through, when the last attempt did not:
// the cluster no longer answers. 0 when it answers, or has never been tried.
func (c *Cluster) silentSince() int64 {
	hl := c.coll.Health()
	if c.health != nil {
		hl = c.health()
	}
	if hl.LastTopologyOK || hl.LastTopologyAt == 0 {
		return 0
	}
	if t := c.coll.Latest().Topology; t != nil {
		return t.At
	}
	return hl.LastTopologyAt
}

// ruleChannel is a channel of the alerts as the view of the rules says it.
type ruleChannel struct {
	Channel     string `json:"channel"`
	MinSeverity string `json:"min_severity"`
	Failing     bool   `json:"failing"`
}

// ruleChannels lists the channels, nil without alerts; a failure is one of the alerts of this cluster.
func (h *handlers) ruleChannels(ctx context.Context, cluster string) []ruleChannel {
	eng, st := h.reg.alerts, h.s.Store()
	if eng == nil || st == nil {
		return nil
	}
	states, err := st.ChannelStates(ctx, []string{cluster})
	if err != nil {
		return nil
	}
	out := []ruleChannel{}
	for _, ch := range eng.Channels() {
		min, _ := eng.ChannelSetting(ch)
		_, failing := states[ch]
		out = append(out, ruleChannel{Channel: ch, MinSeverity: min, Failing: failing})
	}
	return out
}

// reach gives the channels that the alert of a threshold that is written would reach now, nil without alerts, and
// takes off now the date it would ring when a silence or an operation holds it back.
func (h *handlers) reach(c *Cluster, set *ruleSet, rule *rules.Rule, now *ruleStateOut, silences []store.Silence) []string {
	eng := h.reg.alerts
	if eng == nil {
		return nil
	}
	a := store.Alert{Cluster: c.Cfg.ID, ID: diag.KindRuleCrossed + ":" + rule.Name, Kind: diag.KindRuleCrossed, Subject: rule.Name}
	var hits []rules.Hit
	if set != nil {
		for _, o := range set.track.Overs(rule) {
			hits = append(hits, o.Hit)
			a.Items = append(a.Items, o.Object)
		}
	}
	a.Total = len(a.Items)
	if now != nil && now.RingsAt != 0 && eng.Held(a, silences) {
		now.RingsAt = 0
	}
	var teams []string
	switch rule.Def.Scope {
	case rules.ScopeGroup:
		teams = ownerTeams(c.teamsNow(), hits, func(t *model.Teams, name string) string { return t.Group(name) })
	case rules.ScopeTopic:
		teams = ownerTeams(c.teamsNow(), hits, func(t *model.Teams, name string) string { return t.Topic(name) })
	}
	return eng.Tells(diag.KindRuleCrossed, rule.Severity, a.Items, teams)
}

// silences gives the silences in force on a cluster, none when the store cannot be read.
func (h *handlers) silences(ctx context.Context, c *Cluster) []store.Silence {
	st := h.s.Store()
	if st == nil {
		return nil
	}
	out, _ := st.Silences(ctx, c.Cfg.ID, c.clk.Now().UnixMilli())
	return out
}

// rules gives the thresholds of alerts.rules that are about the cluster, then the rules of
// alerts.events: none when the file has none, or none for this cluster. Each carries what it would
// have done over the history kept, "pending" until the cluster has made the replay.
func (h *handlers) rules(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	var thresholds []*rules.Rule
	set := c.rules.Load()
	if set != nil {
		for _, rule := range set.rules {
			if !rule.IsShippedThreshold() { // the shipped ones are in shipped, not among the rules that were created
				thresholds = append(thresholds, rule)
			}
		}
	}
	events := h.reg.eventRulesOf(c.Cfg.ID)
	replays := c.ruleReplays(thresholds, events)
	items := make([]any, 0, len(thresholds)+len(events))
	thresholdOut := func(rule *rules.Rule) ruleOut {
		return ruleOut{Name: rule.Name, Kind: "threshold", Metric: rule.Def.Name, Op: rule.Op, Value: rule.Value, Unit: rule.Def.Unit,
			For: rule.For.Milliseconds(), Severity: rule.Severity, Brokers: rule.BrokersListed(), Match: rule.MatchListed(), Except: rule.ExceptListed(), OffIn: rule.OffInListed(),
			Vs: rule.Vs, Floor: rule.Floor, And: andInfo(rule), Clusters: h.scopeClusters(r, rule.ClustersListed(), c.Cfg.ID)}
	}
	eventOut := func(rule config.EventRule) eventRuleOut {
		return eventRuleOut{Name: rule.Name, Kind: "event", Types: rule.Types, Match: rule.Match, Except: rule.Except, OffIn: rule.OffIn, Severity: rule.Level(), Clusters: h.scopeClusters(r, rule.Clusters, c.Cfg.ID)}
	}
	silences := h.silences(r.Context(), c)
	// A rule that is cut here, or of events, holds nothing: its channels are those of its severity.
	eventTells := func(rule config.EventRule) []string {
		if eng := h.reg.alerts; eng != nil {
			return eng.Tells(alerts.KindEvent, rule.Level(), nil, nil)
		}
		return nil
	}
	for _, rule := range thresholds {
		rep := replays[rule.Name]
		rep.Top = nil // the curve is for the replay of a draft (rules/replay): the list stays small
		o := thresholdOut(rule)
		o.Active, o.StateNow, o.Replay = true, c.ruleNow(set, rule, rep), &rep
		o.Tells = h.reach(c, set, rule, o.StateNow, silences)
		items = append(items, o)
	}
	if set != nil {
		for _, rule := range set.cut {
			o := thresholdOut(rule)
			if h.reg.alerts != nil {
				o.Tells = []string{} // nothing is told here
			}
			items = append(items, o)
		}
	}
	for _, rule := range events {
		rep := replays[rule.Name]
		o := eventOut(rule)
		o.Active, o.Replay, o.Tells = true, &rep, eventTells(rule)
		items = append(items, o)
	}
	for _, rule := range h.reg.cutEventRulesOf(c.Cfg.ID) {
		o := eventOut(rule)
		if h.reg.alerts != nil {
			o.Tells = []string{}
		}
		items = append(items, o)
	}
	tz, _ := strconv.Atoi(r.URL.Query().Get("tz")) // minutes east of UTC, as the audit says it; 0 (UTC) when not given
	shipped := h.shippedOf(r.Context(), c, silences, max(-14*60, min(tz, 14*60)))
	thresholdsOut := h.shippedThresholdsOf(c, set, silences)
	var cover *coverageOut
	if g := r.URL.Query().Get("group"); g != "" {
		cover = h.coverageOf(r.Context(), c, g, thresholds, shipped)
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Items []any `json:"items"`
		// Environment is the environment of the cluster ("" when it declares none), CanWrite whether the
		// caller may write the rules (a super administrator), Shipped the problems that Koncierge recognises.
		Environment string `json:"environment"`
		CanWrite    bool   `json:"can_write"`
		Shipped     []any  `json:"shipped"`
		// Coverage, with ?group=, says what watches that group on this cluster.
		Coverage *coverageOut `json:"coverage,omitempty"`
		// SilentSince is the date of the last reading of the cluster (ms) when it no longer answers, absent when it does:
		// the rules and their replays are those of the history kept up to then.
		SilentSince int64 `json:"silent_since,omitempty"`
		// MinDuration is how long a problem must last before its alert opens (ms), absent without alerts.
		MinDuration *int64 `json:"min_duration_ms,omitempty"`
		// Channels are those of the alerts, absent without alerts.
		Channels []ruleChannel `json:"channels,omitzero"`
	}{items, c.Cfg.Environment, h.s.User(r).Super, slices.Concat(anyOf(shipped), anyOf(thresholdsOut)), cover, c.silentSince(), h.minDurationMs(), h.ruleChannels(r.Context(), c.Cfg.ID)})
}
