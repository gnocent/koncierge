package clusters

// The moment of the lanes: the worst thing that happened in the period, or the one asked for, with what it took with it.

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/alerts"
	"koncierge/internal/api"
	"koncierge/internal/chronicle"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

const (
	// momentEarly is how long before a cause its effects and its alerts are still its own.
	momentEarly = 60 * 1000
	// momentISR is how many points the curve of the partitions short of a copy has.
	momentISR = 150
	// momentGroups bounds the consumer groups named.
	momentGroups = 20
)

type lanesMoment struct {
	From      int64    `json:"from"`
	To        int64    `json:"to"`
	At        int64    `json:"at,omitempty"` // 0: the window asked for, without a cause
	End       int64    `json:"end,omitempty"`
	Kind      string   `json:"kind,omitempty"`
	Level     string   `json:"level,omitempty"`
	Episodes  []int64  `json:"episodes,omitempty"`
	Brokers   []int32  `json:"brokers,omitempty"`
	Machine   string   `json:"machine,omitempty"`
	Rack      string   `json:"rack,omitempty"`
	Dir       string   `json:"dir,omitempty"`
	How       string   `json:"how,omitempty"`
	HowBy     string   `json:"how_by,omitempty"`
	Alerts    int      `json:"alerts"`
	StillOpen int      `json:"still_open"`
	TakenBy   string   `json:"taken_by,omitempty"`
	Taken     int64    `json:"taken,omitempty"`
	Channels  []string `json:"channels,omitempty"`
	Groups    []string `json:"groups,omitempty"`
	// GroupsTotal is told when Groups is cut; AtLeast: the counts of partitions stop where the reading did.
	GroupsTotal int  `json:"groups_total,omitempty"`
	AtLeast     bool `json:"at_least,omitempty"`
	// What was told for one partition: absent when it is not kept, which is not zero.
	Partitions *int       `json:"partitions,omitempty"`
	Offline    *int       `json:"offline,omitempty"`
	OfflineMs  int64      `json:"offline_ms,omitempty"`
	Leaders    *int       `json:"leaders,omitempty"`
	ISR        [][2]int64 `json:"isr,omitempty"`
	// Explained says what stands near the fault: operation, gesture or none; absent: not looked for.
	Explained string `json:"explained,omitempty"`
}

// explainMoment looks, before the fault, for a declared operation that had started or a job of Koncierge, then for a
// gesture of a person in the journal (see: the reader may read it). What the tracking saw by itself and what Koncierge wrote
// because of the fault explain nothing. "none" is said only when all that the reader may read was read.
func (h *handlers) explainMoment(ctx context.Context, rd api.AuditReader, see bool, ans *lanesAnswer) error {
	m := ans.Moment
	if m == nil || m.At == 0 {
		return nil
	}
	if slices.ContainsFunc(ans.Operations, func(o lanesOperation) bool {
		return o.Source != "seen" && o.State != "cancelled" && o.State != "programmed" && o.From <= m.At && (o.To == 0 || o.To >= m.From)
	}) {
		m.Explained = "operation"
		return nil
	}
	if see {
		// Without the filters of the screen: what is hidden still happened.
		q := rd.Query(store.AuditQuery{From: m.From, To: m.At, Nature: store.NatureGesture, Limit: 1})
		keep := q.Keep
		q.Keep = func(e store.AuditEntry) bool {
			return !strings.HasPrefix(e.Action, "alert.") && !store.IsTechnicalActor(e.Actor) && (keep == nil || keep(e))
		}
		page, err := h.s.Store().AuditsFind(ctx, q)
		if err != nil {
			return err
		}
		if len(page.Entries) > 0 {
			m.Explained = "gesture"
			return nil
		}
		if page.Stopped {
			return nil
		}
	}
	m.Explained = "none"
	return nil
}

// momentDetails is what the events of a moment are read for.
type momentDetails struct {
	Host    string  `json:"host"`
	Port    int32   `json:"port"`
	Rack    string  `json:"rack"`
	Dir     string  `json:"dir"`
	Path    string  `json:"path"`
	How     string  `json:"how"`
	HowBy   string  `json:"how_by"`
	Removed []int32 `json:"removed"`
	Added   []int32 `json:"added"`
	From    any     `json:"from"` // the leader gone; other types write other things there
}

func momentDetailsOf(e store.Event) (d momentDetails) {
	_ = json.Unmarshal(e.Details, &d) // what is not there stays empty
	return d
}

// lanesMoment chooses the moment of [from, to) and tells it. nil: nothing to show.
func (h *handlers) lanesMoment(ctx context.Context, c *Cluster, out *lanesAnswer, asked int64, episodes []store.Episode, expected []Expecting, shift Shift) (*lanesMoment, bool, error) {
	from, to := out.From, out.To
	events, next, err := c.hist.SearchEvents(ctx, from, to-1, store.EventFilter{Types: []string{store.EvBrokerLeft, store.EvBrokerJoined,
		store.EvLogDirOffline, store.EvLogDirOnline, store.EvPartitionOffline, store.EvPartitionOnline}}, levelEvents, nil)
	if err != nil {
		return nil, false, err
	}
	partial := next != nil
	shown := map[store.EventRef]string{}
	for _, m := range shift {
		shown[m.EventRef] = m.To
	}
	var happenings []chronicle.Happening
	for _, e := range events {
		d := momentDetailsOf(e)
		x := chronicle.Happening{At: e.TsHi, Type: e.Type, Level: e.Severity, Subject: e.Subject, Dir: d.Dir,
			Expected: slices.ContainsFunc(expected, func(x Expecting) bool { return x.Is(e) })}
		if level, ok := shown[e.Ref()]; ok && level != LevelExpected {
			x.Level = level
		}
		if x.Dir == "" {
			x.Dir = d.Path
		}
		if e.Type != store.EvPartitionOffline && e.Type != store.EvPartitionOnline {
			if id, err := strconv.Atoi(e.Subject); err == nil {
				x.Broker, x.Subject = int32(id), ""
				brokers, _ := model.GroupBrokers([]model.Broker{{ID: x.Broker, Host: d.Host, Port: d.Port, Rack: d.Rack}}, c.Cfg.Hosts)
				x.Machine, x.Rack = brokers[0].Machine, brokers[0].Rack
			}
		}
		happenings = append(happenings, x)
	}

	var told []chronicle.Alert
	follows := map[int64]int64{}
	for _, e := range episodes {
		root, _ := alerts.Follow(e, episodes)
		follows[e.ID] = root
		told = append(told, chronicle.Alert{ID: e.ID, Root: root, Level: e.Severity, From: e.Opened, To: e.Closed})
	}
	causes := chronicle.Causes(happenings, told)
	members := make([][]store.Episode, len(causes)) // the roots and what follows them
	for i := range causes {
		members[i] = momentAlerts(&causes[i], c.Cfg.ID, episodes, follows)
	}
	best, window, ok := chronicle.Choose(causes, chronicle.Window{From: from, To: to}, h.s.Now().UnixMilli(), asked)
	if !ok {
		return nil, partial, nil
	}
	m := &lanesMoment{From: window.From, To: window.To}
	if best == nil {
		return m, partial, nil
	}
	i := 0
	for &causes[i] != best {
		i++
	}
	m.At, m.End, m.Kind, m.Level = best.At, best.End, best.Kind, best.Level
	m.Episodes, m.Brokers, m.Machine, m.Rack, m.Dir, m.Alerts = best.Episodes, best.Brokers, best.Machine, best.Rack, best.Dir, best.Alerts
	if best.Kind == chronicle.CauseBrokers {
		// The departure that dates the cause: the same broker may have left before.
		for _, e := range events {
			id, err := strconv.Atoi(e.Subject)
			if err == nil && e.Type == store.EvBrokerLeft && e.TsHi == best.At && slices.Contains(best.Brokers, int32(id)) {
				d := momentDetailsOf(e)
				m.How, m.HowBy = d.How, d.HowBy
				break
			}
		}
	}
	var roots []int64
	for _, e := range members[i] {
		if e.Closed == 0 {
			m.StillOpen++
		}
		if slices.Contains(best.Episodes, e.ID) {
			roots = append(roots, e.ID)
			if m.TakenBy == "" {
				m.TakenBy, m.Taken = e.TakenBy, e.Taken
			}
		}
	}
	sent, err := h.channelsOf(ctx, roots)
	if err != nil {
		return nil, false, err
	}
	for _, id := range roots {
		m.Channels = append(m.Channels, sent[id]...)
	}
	slices.Sort(m.Channels)
	m.Channels = slices.Compact(m.Channels)
	if best.Kind == chronicle.CauseAlert {
		return m, partial, nil
	}
	cut, err := momentEffects(ctx, c.hist, m, best.Subjects, out.PartitionsFrom, h.s.Now().UnixMilli())
	return m, partial || cut, err
}

// momentAlerts fills the root episodes of a cause and the number of alerts that follow, and gives them all. A cause with no
// root alert is given one that is not there, opened with it: what opens in its window follows it in time only.
func momentAlerts(cause *chronicle.Cause, cluster string, episodes []store.Episode, follows map[int64]int64) []store.Episode {
	var members []store.Episode
	if cause.Kind == chronicle.CauseAlert {
		for _, e := range episodes {
			if slices.Contains(cause.Episodes, e.ID) || slices.Contains(cause.Episodes, follows[e.ID]) {
				members = append(members, e)
			}
		}
		return members
	}
	brokers := func(e store.Episode) bool {
		return slices.ContainsFunc(cause.Brokers, func(b int32) bool {
			id := strconv.Itoa(int(b))
			return e.Subject == id || slices.Contains(e.Items, id)
		})
	}
	if cause.Kind == chronicle.CauseBrokers {
		for _, e := range episodes {
			if !slices.Contains(raisedBy[e.Kind], store.EvBrokerLeft) || e.Opened < cause.At-momentEarly || e.Opened > cause.At+raisedWithin {
				continue
			}
			if (e.Kind == diag.KindRackLost && e.Subject == cause.Rack) || (e.Kind == diag.KindMachineLost && e.Subject == cause.Machine) || brokers(e) {
				cause.Episodes = append(cause.Episodes, e.ID)
			}
		}
	}
	roots := cause.Episodes
	if len(roots) == 0 {
		roots = []int64{-1}
		fictive := []store.Episode{{ID: -1, Cluster: cluster, Kind: diag.KindBrokerLost, Opened: cause.At}}
		for _, e := range episodes {
			if root, _ := alerts.Follow(e, fictive); root == -1 {
				members = append(members, e)
			}
		}
		cause.Alerts = len(members)
		return members
	}
	for _, e := range episodes {
		switch {
		case slices.Contains(roots, e.ID):
			members = append(members, e)
		case slices.Contains(roots, follows[e.ID]):
			members = append(members, e)
			cause.Alerts++
		}
	}
	return members
}

// momentEffects counts what the fault did to the partitions and to the consumer groups. subjects are the partitions of a
// cause that is made of them. partial: more events than one reading takes.
func momentEffects(ctx context.Context, hist *store.History, m *lanesMoment, subjects []string, partitionsFrom, now int64) (bool, error) {
	groups, next, err := hist.SearchEvents(ctx, m.At-momentEarly, min(m.At+raisedWithin, m.To),
		store.EventFilter{Types: []string{store.EvGroupRebalanced, store.EvGroupStateChanged, store.EvGroupMembersChanged}}, levelEvents, nil)
	if err != nil {
		return false, err
	}
	partial := next != nil
	for _, e := range groups {
		m.Groups = append(m.Groups, e.Subject)
	}
	slices.Sort(m.Groups)
	m.Groups = slices.Compact(m.Groups)
	if len(m.Groups) > momentGroups {
		m.GroupsTotal, m.Groups = len(m.Groups), m.Groups[:momentGroups]
	}
	if m.At < partitionsFrom {
		return partial, nil
	}
	f := store.EventFilter{Types: []string{store.EvISRShrunk, store.EvISRExpanded, store.EvLeaderChanged, store.EvPartitionOffline, store.EvPartitionOnline}}
	lo, hi, err := nearestSpan(ctx, hist, f, min(m.At-momentEarly, m.From), m.To, m.At)
	if err != nil {
		return false, err
	}
	partial = partial || lo > min(m.At-momentEarly, m.From) || hi < m.To
	events, next, err := hist.SearchEvents(ctx, lo, hi, f, levelEvents, nil)
	if err != nil {
		return false, err
	}
	partial = partial || next != nil
	m.AtLeast = next != nil || lo > min(m.At-momentEarly, m.From) || hi < m.To
	slices.Reverse(events) // oldest first

	gone := func(ids ...int32) bool {
		return slices.ContainsFunc(ids, func(b int32) bool { return slices.Contains(m.Brokers, b) })
	}
	touched, offline, missing := map[string]bool{}, map[string]int64{}, map[string]map[int32]bool{}
	ever := map[string]bool{}
	leaders, i := 0, 0
	start := max(m.From, lo)
	state, _, err := hist.StateAt(ctx, start)
	if err != nil {
		return false, err
	}
	for ref, p := range partitionsOf(state) {
		for _, b := range p.Replicas {
			if !slices.Contains(p.ISR, b) && !slices.Contains(p.Adding, b) {
				subject := source.PartitionKey(ref.Topic, ref.Partition)
				if missing[subject] == nil {
					missing[subject] = map[int32]bool{}
				}
				missing[subject][b] = true
			}
		}
	}
	step := max((m.To-m.From+momentISR-1)/momentISR, 1)
	// The curve stops where the reading does: what is not read is not flat.
	for at := start; at < m.To && at <= hi; at += step {
		for ; i < len(events) && events[i].TsHi <= at+step-1; i++ {
			e, d := events[i], momentDetailsOf(events[i])
			old, isLeader := d.From.(float64)
			// The fault is what happened from just before it to its return, or to the end of the window.
			during := e.TsHi >= m.At-momentEarly && (m.End == 0 || e.TsHi <= m.End)
			mine := during && (slices.Contains(subjects, e.Subject) || (isLeader && gone(int32(old))) || gone(d.Removed...))
			if mine {
				touched[e.Subject] = true
			}
			// What the state at the start of the curve holds is not played again.
			if e.TsHi <= start && (e.Type == store.EvISRShrunk || e.Type == store.EvISRExpanded) {
				continue
			}
			switch e.Type {
			case store.EvISRShrunk:
				if missing[e.Subject] == nil {
					missing[e.Subject] = map[int32]bool{}
				}
				for _, b := range d.Removed {
					missing[e.Subject][b] = true
				}
			case store.EvISRExpanded:
				for _, b := range d.Added {
					delete(missing[e.Subject], b)
				}
				if len(missing[e.Subject]) == 0 {
					delete(missing, e.Subject)
				}
			case store.EvLeaderChanged:
				if mine {
					leaders++
				}
			case store.EvPartitionOffline:
				if mine {
					offline[e.Subject], ever[e.Subject] = e.TsHi, true
				}
			case store.EvPartitionOnline:
				if since, ok := offline[e.Subject]; ok {
					m.OfflineMs = max(m.OfflineMs, e.TsHi-since)
					delete(offline, e.Subject)
				}
			}
		}
		m.ISR = append(m.ISR, [2]int64{at, int64(len(missing))})
	}
	for _, since := range offline { // still offline
		m.OfflineMs = max(m.OfflineMs, min(now, hi)-since)
	}
	n, off := len(touched), len(ever)
	m.Partitions, m.Offline, m.Leaders = &n, &off, &leaders
	return partial, nil
}

// nearestSpan is the part of [from, to] around at whose events under f one reading takes: the columns nearest to at first.
func nearestSpan(ctx context.Context, hist *store.History, f store.EventFilter, from, to, at int64) (int64, int64, error) {
	width := max((to-from)/1000, 1000)
	offset := (width - from%width) % width
	cells, err := hist.EventCells(ctx, from, to, f, width, offset)
	if err != nil {
		return 0, 0, err
	}
	count := map[int64]int{} // by column, counted from from
	total := 0
	for start, types := range cells {
		for _, levels := range types {
			for _, n := range levels {
				count[(start-from)/width] += n
				total += n
			}
		}
	}
	if total <= levelEvents {
		return from, to, nil
	}
	first := (max(at, from) - from) / width
	lo, hi, sum := first, first, count[first]
	last := (to - from) / width
	for lo > 0 || hi < last {
		// The nearer side; after the moment when both are as far.
		if hi < last && (lo == 0 || hi-first <= first-lo) {
			if sum+count[hi+1] > levelEvents {
				break
			}
			hi++
			sum += count[hi]
		} else {
			if sum+count[lo-1] > levelEvents {
				break
			}
			lo--
			sum += count[lo]
		}
	}
	return from + lo*width, min(from+(hi+1)*width-1, to), nil
}
