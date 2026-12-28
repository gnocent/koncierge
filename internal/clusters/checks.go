package clusters

import (
	"cmp"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/checks"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The checks of the configuration (internal/checks) on what the collection holds: the route of one cluster and the
// morning check of one or all. Nothing here asks a cluster, and nothing is written.

func registerChecks(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/checks", api.Reader, h.checks)
	s.Handle("GET /api/v1/checks/morning", api.Reader, h.morningCheck)
}

// checksInput gathers what the checks judge from a topology.
func (c *Cluster) checksInput(t *source.Topology) checks.Input {
	in := checks.Input{Brokers: make([]checks.BrokerConfig, 0, len(t.Brokers)), Topics: make([]checks.Topic, 0, len(t.Topics)),
		ReplicationUnread: t.MovesUnread}
	for _, b := range t.Brokers {
		in.Brokers = append(in.Brokers, checks.BrokerConfig{ID: b.ID, Config: b.Config})
	}
	declared := c.declaredTopics()
	fams := model.NewFamilies(c.Cfg.Families)
	sizes := topicBytes(t)
	for i := range t.Topics {
		tp := &t.Topics[i]
		// A topic not described or not checked (Err) was not read either: its minimum is not the default.
		unread := tp.ConfigUnread || tp.Err != ""
		ct := checks.Topic{Name: tp.Name, ConfigUnread: unread, Set: tp.Config, Partitions: len(tp.Partitions),
			Skip: declared.natureOf(tp) != NatureUser}
		if n, ok := sizes[tp.Name]; ok {
			ct.Bytes = &n
		}
		ct.Family, ct.FamilyDeclared = fams.TopicDeclared(tp.Name)
		for _, p := range tp.Partitions {
			// The replicas being added are not yet part of the factor; without a reading of the moves it is unknown (0).
			if !t.MovesUnread {
				ct.Replication = max(ct.Replication, len(p.Replicas)-len(p.Adding))
			}
			if len(p.Adding) > 0 {
				ct.Reassigning = true
			}
		}
		if !unread {
			ct.Settings = map[string]string{checks.KeyMinISR: strconv.Itoa(int(tp.MinISR))}
			if tp.RetentionRead {
				ct.Settings[checks.KeyRetentionMs] = strconv.FormatInt(tp.RetentionMs, 10)
			}
			if tp.CleanupPolicy != "" {
				ct.Settings[checks.KeyCleanupPolicy] = tp.CleanupPolicy
			}
		}
		in.Topics = append(in.Topics, ct)
	}
	return in
}

// checksReport is the judgement of the configuration held in a topology: the checks of the package, plus the gaps
// between brokers and the listeners that differ, which diag already finds.
func (c *Cluster) checksReport(t *source.Topology) checks.Report {
	rep := checks.Run(c.checksInput(t))
	if !brokersRead(t) { // the comparison of the brokers has nothing to compare: not judged, which is not "no gap"
		rep.Skipped = append(rep.Skipped, checks.Skipped{Check: checks.CheckBrokerConfigDiffers, Reason: checks.ReasonNoBrokerRead},
			checks.Skipped{Check: checks.CheckListenersDiffer, Reason: checks.ReasonNoBrokerRead})
	}
	rep.Merge(brokerGapFindings(diag.ComparePeers(t.Brokers, t.At))...)
	rep.Merge(listenerFindings(diag.Identities(t))...)
	return rep
}

// brokersRead is true when the configuration of at least one broker was read.
func brokersRead(t *source.Topology) bool {
	return slices.ContainsFunc(t.Brokers, func(b source.Broker) bool { return len(b.Config) > 0 })
}

// brokerGapFindings turns the gaps between brokers into findings, one per key; diag.ComparePeers already leaves out
// the throttle keys and process.roles, which are not gaps.
func brokerGapFindings(p diag.ConfigPeers) []checks.Finding {
	var out []checks.Finding
	for _, g := range p.Gaps {
		val := func(v diag.PeerValue) string {
			if v.Absent {
				return g.Key + " not set"
			}
			return g.Key + "=" + v.Value
		}
		var ids, found []string
		byValue := map[string][]string{} // the brokers by what they hold; "\x00" stands for the key absent
		for _, v := range g.Differ {
			id := strconv.Itoa(int(v.Broker))
			ids = append(ids, id)
			if s := val(v); !slices.Contains(found, s) {
				found = append(found, s)
			}
			k := v.Value
			if v.Absent {
				k = "\x00"
			}
			byValue[k] = append(byValue[k], id)
		}
		slices.Sort(found)
		expected := "the same value on every broker"
		switch {
		case g.Tie:
		case g.MajorityAbsent:
			expected = g.Key + " not set"
		default:
			expected = g.Key + "=" + g.Majority
		}
		f := checks.Finding{Check: checks.CheckBrokerConfigDiffers, Severity: diag.Warn, Scope: checks.ScopeBroker,
			Objects: ids, Expected: expected, Found: strings.Join(found, "; "), Key: g.Key, Of: p.Brokers}
		for _, k := range slices.Sorted(maps.Keys(byValue)) {
			f.Values = append(f.Values, checks.NewValue(strings.TrimPrefix(k, "\x00"), k == "\x00", byValue[k]))
		}
		f.Tie = g.Tie
		if !g.Tie {
			f.MajorityValue, f.MajorityAbsent, f.MajorityCount = g.Majority, g.MajorityAbsent, p.Brokers-len(g.Differ)-len(g.AtDefault)
		}
		out = append(out, f)
	}
	return out
}

// listenerFindings is one finding for the brokers whose set of listener names is not the majority's.
func listenerFindings(ids map[int32]diag.Identity) []checks.Finding {
	var odd []string
	read := 0 // the brokers whose listeners were read: the others say nothing of their network
	found, expected := map[string]bool{}, ""
	bySet := map[string][]string{}
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		i := ids[id]
		names := make([]string, len(i.Listeners))
		for k, l := range i.Listeners {
			names[k] = l.Name
		}
		slices.Sort(names)
		set := strings.Join(names, ",")
		if i.Source != diag.IdentityCollected {
			read++
		}
		if slices.Contains(i.Odd, diag.OddListeners) {
			odd = append(odd, strconv.Itoa(int(id)))
			found[set] = true
			bySet[set] = append(bySet[set], strconv.Itoa(int(id)))
		} else if expected == "" && i.Source != diag.IdentityCollected {
			expected = set
		}
	}
	if len(odd) == 0 {
		return nil
	}
	return []checks.Finding{{Check: checks.CheckListenersDiffer, Severity: diag.Warn, Scope: checks.ScopeBroker, Objects: odd,
		Expected: "listeners " + expected, Found: "listeners " + strings.Join(slices.Sorted(maps.Keys(found)), "; "),
		Key: "listeners", MajorityValue: expected, MajorityCount: read - len(odd), Of: read, Values: listenerValues(bySet)}}
}

// listenerValues is the brokers with an odd set of listeners, grouped by their set (names joined by commas).
func listenerValues(bySet map[string][]string) []checks.Value {
	var out []checks.Value
	for _, set := range slices.Sorted(maps.Keys(bySet)) {
		out = append(out, checks.NewValue(set, false, bySet[set]))
	}
	return out
}

// checksAnswer is the answer of the checks route: the report, dated as the view is.
type checksAnswer struct {
	At   int64 `json:"at"`
	Live bool  `json:"live"`
	// AnsweredAt is the clock of the server: the age of the reading is taken against it.
	AnsweredAt int64        `json:"answered_at"`
	Checks     []checkState `json:"checks"`
	checks.Report
	Population *checksPopulation `json:"population,omitempty"`
}

// checks lists the configurations found abnormal on the cluster, from the view the collection holds.
func (h *handlers) checks(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	if r.URL.Query().Has("at") { // the history holds neither the unread configurations nor the retentions: no past state is judged
		h.s.Fail(w, r, api.BadRequest("at is not supported: the checks judge the latest reading"))
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	rep := c.checksReport(v.Topology)
	out := checksAnswer{At: v.At, Live: v.Live, AnsweredAt: h.reg.clk.Now().UnixMilli(),
		Checks: c.checkStates(v.Topology, rep), Report: rep}
	if r.URL.Query().Get("population") == "1" {
		out.Population = c.checksPopulation(v.Topology, rep)
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// morningCluster is one cluster of the morning check: what the memo of the fleet holds, the alerts going on, and how
// many configuration findings there are by severity (Config is nil when no topology was read).
type morningCluster struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Environment string         `json:"environment"`
	State       string         `json:"state"`
	Level       diag.Level     `json:"level"`
	Counts      FleetCounts    `json:"counts"`
	Issues      []FleetIssue   `json:"issues"`
	Totals      source.Counts  `json:"totals"`
	LastContact int64          `json:"last_contact,omitempty"`
	Error       string         `json:"error,omitempty"`
	Alerts      []morningAlert `json:"alerts"`
	Config      *morningConfig `json:"config,omitempty"`
}

// morningAlert is an alert going on: its episode, shortened.
type morningAlert struct {
	Alert    string `json:"alert"`
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Subject  string `json:"subject,omitempty"`
	Total    int    `json:"total"`
	Opened   int64  `json:"opened"`
}

// morningConfig is the number of configuration findings by severity.
type morningConfig struct {
	At     int64 `json:"at"` // the reading judged (epoch ms): a cluster that cannot be reached shows the age of its counts
	Severe int   `json:"severe"`
	Warn   int   `json:"warn"`
	Info   int   `json:"info"`
	// Unjudged is how many of the six checks could not be judged on this reading (skipped, or the two checks of the
	// brokers when no broker configuration was read): a card without findings is not "all judged" when it is above 0.
	Unjudged int `json:"unjudged"`
}

// configCounts is the counts of the findings by severity of the topology read at t.At, made again only when that time
// changes.
func (c *Cluster) configCounts(t *source.Topology) morningConfig {
	c.countsMu.Lock()
	defer c.countsMu.Unlock()
	if c.counts != nil && c.counts.At == t.At {
		return *c.counts
	}
	mc := morningConfig{At: t.At}
	rep := c.checksReport(t)
	mc.Unjudged = unjudged(rep, t)
	for _, f := range rep.Findings {
		switch f.Severity {
		case diag.Severe:
			mc.Severe++
		case diag.Warn:
			mc.Warn++
		default:
			mc.Info++
		}
	}
	c.counts = &mc
	return mc
}

// unjudged counts the checks, among the six, that this reading could not judge: those the report skipped, and the two
// checks of the brokers when no configuration of a broker was read.
func unjudged(rep checks.Report, t *source.Topology) int {
	not := map[string]bool{}
	for _, s := range rep.Skipped {
		if s.Reason == checks.ReasonNoMajority { // a family or a key without a norm is not a reading missing
			continue
		}
		not[s.Check] = true
	}
	if !brokersRead(t) {
		not[checks.CheckBrokerConfigDiffers], not[checks.CheckListenersDiffer] = true, true
	}
	return len(not)
}

// morningCheck tells in one reading what is wrong, for the cluster named or for all those the caller has a role on.
// The state, the level, the problems, the counts and the last contact are the memo of the fleet: the diagnosis is not
// made again.
func (h *handlers) morningCheck(w http.ResponseWriter, r *http.Request) {
	var entries []fleetEntry
	if id := r.URL.Query().Get("cluster"); id != "" {
		if !h.visible(r, id) {
			h.s.Fail(w, r, api.NotFound("unknown cluster"))
			return
		}
		c, _ := h.reg.Get(id)
		entries = append(entries, entryOf(c, h.s.User(r).RoleOn(id)))
	} else {
		me := h.s.User(r)
		for _, c := range h.reg.List() {
			if role := me.RoleOn(c.Cfg.ID); role != auth.RoleNone {
				entries = append(entries, entryOf(c, role))
			}
		}
	}
	slices.SortFunc(entries, func(a, b fleetEntry) int {
		return cmp.Or(cmp.Compare(a.item.Name, b.item.Name), cmp.Compare(a.item.ID, b.item.ID))
	})
	alerts := map[string][]morningAlert{}
	if len(entries) > 0 { // no cluster named would read the episodes of all
		ids := make([]string, len(entries))
		for i, e := range entries {
			ids[i] = e.item.ID
		}
		eps, err := h.s.Store().OpenEpisodes(r.Context(), ids)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		for _, e := range eps {
			alerts[e.Cluster] = append(alerts[e.Cluster], morningOf(e))
		}
	}
	out := make([]morningCluster, 0, len(entries))
	for _, e := range entries {
		it := e.item
		mc := morningCluster{ID: it.ID, Name: it.Name, Environment: it.Environment, State: it.State, Level: it.Level,
			Counts: it.Counts, Issues: []FleetIssue{}, Totals: it.Totals, LastContact: it.LastContact, Error: it.Error,
			Alerts: []morningAlert{}}
		if a := alerts[it.ID]; a != nil {
			mc.Alerts = a
		}
		if e.m != nil && it.State == e.m.State && e.m.Issues != nil {
			mc.Issues = e.m.Issues
		}
		if e.c.coll != nil {
			if t := e.c.coll.Latest().Topology; t != nil {
				n := e.c.configCounts(t)
				mc.Config = &n
			}
		}
		out = append(out, mc)
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At       int64            `json:"at"`
		Clusters []morningCluster `json:"clusters"`
	}{h.reg.clk.Now().UnixMilli(), out})
}

func morningOf(e store.Episode) morningAlert {
	return morningAlert{Alert: e.Alert, Kind: e.Kind, Severity: e.Severity, Subject: e.Subject, Total: max(e.Total, e.TotalPeak), Opened: e.Opened}
}
