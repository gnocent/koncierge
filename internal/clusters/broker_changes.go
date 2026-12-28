package clusters

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/chronicle"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/series"
	"koncierge/internal/store"
)

// What touched a broker over a period (tab History of a broker), read from the history only; see diag.BrokerChanges.
const (
	changesMax = 200
	// joinSlackMs is how long before a departure the leaders may already have left.
	joinSlackMs = 60_000
	// recentPages and recentTime bound the reading of the events of the partitions of the whole cluster.
	recentPages = 20
	recentTime  = time.Second
	// stopsTime bounds the reading of the periods of the stops, made when the first one did not reach them; stopSettle is how
	// long after its return a stop is read when the end of its catch-up was not measured.
	stopsTime  = 400 * time.Millisecond
	stopSettle = 10 * time.Minute
)

// partitionEvents are the events that touch a broker without carrying its id: their subject is "topic/partition", or the
// topic for its deletion, which ends a stretch out of an ISR.
var partitionEvents = []string{store.EvReplicasChanged, store.EvISRShrunk, store.EvISRExpanded, store.EvLeaderChanged,
	store.EvPartitionOffline, store.EvPartitionOnline, store.EvTopicDeleted}

// brokerTypes are the events that carry the id of their broker.
var brokerTypes = []string{store.EvBrokerLeft, store.EvBrokerRestarted, store.EvBrokerJoined, store.EvBrokerConfigChanged,
	store.EvBrokerLogDirsChanged, store.EvLogDirOffline, store.EvLogDirOnline}

// recentEvents reads the events of the filter between two dates, newest first, until a bound: unlike eventsOf it gives
// what it read, and reach, the date of the oldest event read when there are more (0: all were read).
func (c *Cluster) recentEvents(ctx context.Context, from, to int64, f store.EventFilter) (out []store.Event, reach int64, err error) {
	start := time.Now()
	var cur *store.EventCursor
	for page := 1; ; page++ {
		evs, next, err := c.hist.SearchEvents(ctx, from, to, f, eventsPage, cur)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, evs...)
		if next == nil {
			return out, 0, nil
		}
		if page == recentPages || time.Since(start) > recentTime {
			return out, out[len(out)-1].TsHi, nil
		}
		cur = next
	}
}

// stopEvents reads again the periods of the stops of one broker that began before reach: a rolling restart writes so many
// events that the newest of the whole cluster no longer hold those of the brokers restarted first. The changes of replicas are
// not read: they are a move, which is only told whole.
func (c *Cluster) stopEvents(ctx context.Context, stops []diag.StopRun, to, reach int64) (out []store.Event, err error) {
	f := store.EventFilter{Types: slices.DeleteFunc(slices.Clone(partitionEvents), func(t string) bool { return t == store.EvReplicasChanged })}
	start, pages := time.Now(), 0
	for _, s := range slices.Backward(stops) {
		begin := s.LeftAt
		if begin == 0 {
			begin = s.BackAt - s.DownMs
		}
		end := max(s.SyncedAt, s.LedAt)
		if end == 0 {
			end = max(s.BackAt, begin) + stopSettle.Milliseconds()
		}
		end = min(end+runsPairSlack, to)
		var cur *store.EventCursor
		for begin < reach && pages < recentPages && time.Since(start) <= stopsTime {
			evs, next, err := c.hist.SearchEvents(ctx, begin-joinSlackMs, end, f, eventsPage, cur)
			if err != nil {
				return nil, err
			}
			pages++
			out = append(out, evs...)
			if cur = next; next == nil {
				break
			}
		}
	}
	return out, nil
}

// changesWindow is how the broker stands at the end of the period against its start; a field is absent when not measured.
type changesWindow struct {
	ReplicasDelta *int64 `json:"replicas_delta,omitempty"`
	DiskDelta     *int64 `json:"disk_delta,omitempty"`
	ISRMax        *int64 `json:"isr_max,omitempty"`
}

// brokerChangesRead is what is kept of one reading: nothing in it depends on who asks.
type brokerChangesRead struct {
	Changes []diag.BrokerChange `json:"changes"`
	Total   int                 `json:"total"`
	Counts  map[string]int      `json:"counts"`
	Window  changesWindow       `json:"window"`
	// Neighbours and Groups: see changeNeighbours and rebalancedDuring.
	Neighbours []changeNeighbour `json:"neighbours"`
	Groups     *changeGroups     `json:"groups,omitempty"`
	Reach      int64             `json:"reach_from,omitempty"`
	Partial    bool              `json:"partial,omitempty"`
}

type brokerChangesOut struct {
	At   int64 `json:"at"`
	Live bool  `json:"live"`
	brokerChangesRead
	PendingFrom int64 `json:"pending_from,omitempty"`
}

// changesKey keeps a reading for a minute: its dates are cut to the minute, and minute is the one of the clock.
type changesKey struct {
	broker               int32
	from, to, at, minute int64
}

func (h *handlers) brokerChanges(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	n, err := strconv.ParseInt(r.PathValue("broker"), 10, 32)
	if err != nil {
		h.s.Fail(w, r, api.NotFound("unknown broker"))
		return
	}
	id := int32(n)
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	day := (24 * time.Hour).Milliseconds()
	from, to, ok := h.window(w, r, day)
	if !ok {
		return
	}
	// The period of a past date ends at it.
	if q := r.URL.Query(); !v.Live && q.Get("to") == "" {
		to = v.At
		if q.Get("from") == "" {
			from = to - day
		}
	}
	subject := strconv.Itoa(int(id))
	// The stops and the directories that are still on began long before the period.
	all, err := c.eventsOf(r.Context(), min(from, to-runsWindow.Milliseconds()), to, store.EventFilter{Subject: subject, Types: brokerTypes})
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	mine := slices.DeleteFunc(all, func(e store.Event) bool { return e.Subject != subject })
	if len(mine) == 0 && !hasBroker(v, id) {
		h.s.Fail(w, r, api.NotFound("unknown broker"))
		return
	}
	key := changesKey{id, from / 60_000, to / 60_000, v.At / 60_000, c.clk.Now().UnixMilli() / 60_000}
	read, err := c.brokerChangesMemo.get(r.Context(), key, c.memoKept(), func(ctx context.Context) (brokerChangesRead, error) {
		return h.readBrokerChanges(ctx, c, v, id, from, to, mine)
	})
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out := brokerChangesOut{At: v.At, Live: v.Live, brokerChangesRead: read}
	if v.Live && c.clk.Now().UnixMilli()-v.At > 2*captureInterval(c.Cfg.Collect).Milliseconds() {
		out.PendingFrom = v.At
	}
	if out.Changes, err = h.signChanges(r.Context(), c, subject, from, to, out.Changes); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if h.s.User(r).RoleOn(c.Cfg.ID) != auth.RoleOperator {
		hideAuthors(out.Changes)
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// hideAuthors takes the names off signed changes, and says which ones had one.
func hideAuthors(changes []diag.BrokerChange) {
	for i := range changes {
		changes[i].ByHidden, changes[i].By = changes[i].By != "", ""
	}
}

// signChanges tells who made the moves and the changes of settings, for a reader of the journal. It copies: the reading is
// shared by all readers.
func (h *handlers) signChanges(ctx context.Context, c *Cluster, subject string, from, to int64, changes []diag.BrokerChange) ([]diag.BrokerChange, error) {
	before := (captureInterval(c.Cfg.Collect) + gestureSlack).Milliseconds()
	gestures, _, err := readChronicleGestures(ctx, h.s.Store(), c.Cfg.ID, chronicle.Object{Kind: chronicle.KindBroker, Name: subject}, nil,
		from-before, to+gestureLead.Milliseconds(), true)
	if err != nil {
		return nil, err
	}
	jobs, err := h.limitJobs(ctx, c, subject, changes)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(changes)
	for i := range out {
		ch := &out[i]
		ch.By = ch.JobActor
		if ch.Kind != diag.ChangeConfig {
			continue
		}
		if j, ok := jobs[ch.ID]; ok {
			ch.By, ch.Job = j.Actor, j.ID
			continue
		}
		for _, g := range gestures { // newest first
			if g.Ts >= ch.From-before && g.Ts <= ch.From+gestureLead.Milliseconds() {
				ch.By = g.Actor
				break
			}
		}
	}
	return out, nil
}

// limitJobs gives the jobs of Koncierge that set or took off the limit of one broker, by change of settings.
func (h *handlers) limitJobs(ctx context.Context, c *Cluster, subject string, changes []diag.BrokerChange) (map[string]store.MoveJob, error) {
	var settings []Change
	for _, ch := range changes {
		if ch.Kind != diag.ChangeConfig {
			continue
		}
		var keys []map[string]string
		for _, l := range ch.Lines {
			k := map[string]string{"key": l.Key}
			if l.Old != nil {
				k["from"] = *l.Old
			}
			if l.New != nil {
				k["to"] = *l.New
			}
			keys = append(keys, k)
		}
		details, err := json.Marshal(map[string]any{"changes": keys})
		if err != nil {
			return nil, err
		}
		settings = append(settings, Change{ID: ch.ID, Cluster: c.Cfg.ID, Event: store.Event{TsLo: ch.Lo, TsHi: ch.From, Type: store.EvBrokerConfigChanged, Subject: subject, Details: details}})
	}
	return MatchMoveJobs(ctx, h.s.Store(), settings, func(string) time.Duration { return captureInterval(c.Cfg.Collect) })
}

type neighbourChange struct {
	Kind  string `json:"kind"`
	From  int64  `json:"from"`
	To    int64  `json:"to,omitempty"`
	Count int    `json:"count,omitempty"` // the partitions exchanged; absent for a change of the neighbour itself
}

type changeNeighbour struct {
	Broker      int32             `json:"broker"`
	SameMachine bool              `json:"same_machine"`
	SameRack    bool              `json:"same_rack"`
	Changes     []neighbourChange `json:"changes"`
}

type changeGroups struct {
	Count int   `json:"count"`
	From  int64 `json:"from"`
	To    int64 `json:"to"`
}

// brokerInputOf is what the events that carry the id of one broker tell about it; events are oldest first.
func brokerInputOf(id int32, events []store.Event, at int64) diag.BrokerChangesInput {
	in := diag.BrokerChangesInput{Broker: id, Sizes: map[string]int64{}}
	var stops []store.Event
	for _, e := range events {
		switch e.Type {
		case store.EvBrokerLeft, store.EvBrokerRestarted:
			stops = append(stops, e)
		case store.EvBrokerJoined:
			in.Joins = append(in.Joins, diag.JoinSeen{Ref: eventRef(e), At: e.TsHi})
		case store.EvBrokerConfigChanged:
			var d struct {
				Changes []map[string]string `json:"changes"`
			}
			if err := json.Unmarshal(e.Details, &d); err == nil {
				in.Configs = append(in.Configs, diag.ConfigSeen{Ref: eventRef(e), At: e.TsHi, Lo: e.TsLo, Changes: d.Changes})
			}
		default:
			in.Events = append(in.Events, diag.EventSeen{Ref: eventRef(e), Type: e.Type, At: e.TsHi, Subject: e.Subject, Details: e.Details})
		}
	}
	slices.Reverse(stops) // runLines reads the newest first
	for _, l := range seenAt(runLines(stops), at) {
		s := diag.StopRun{LeftAt: l.LeftAt, BackAt: l.BackAt, DownMs: l.DownMs, How: l.How, HowBy: l.HowBy, SyncedAt: l.SyncedAt, LedAt: l.LedAt}
		for _, e := range stops {
			if e.Type == store.EvBrokerLeft && l.LeftAt != 0 && e.TsHi == l.LeftAt || l.LeftAt == 0 && e.Type == store.EvBrokerRestarted && restartAt(e) == l.BackAt {
				s.Ref = eventRef(e)
				break
			}
		}
		in.Stops = append(in.Stops, s)
	}
	return in
}

func eventRef(e store.Event) string { return fmt.Sprintf("%s-%d-%d", e.Type, e.TsHi, e.ID) }

// changeNeighbours are the other brokers that changed during the window, or exchanged partitions with this one.
func changeNeighbours(c *Cluster, v *view, id int32, changes []diag.BrokerChange, others map[int32][]store.Event, overlaps func(int64, int64) bool) []changeNeighbour {
	found := map[int32][]neighbourChange{}
	exchanged := func(kind string, peers []diag.Peer) {
		for _, p := range peers {
			list := found[p.Broker]
			i := slices.IndexFunc(list, func(n neighbourChange) bool { return n.Kind == kind })
			if i < 0 {
				found[p.Broker] = append(list, neighbourChange{Kind: kind, From: p.From, To: p.To, Count: p.Count})
				continue
			}
			list[i].From, list[i].To, list[i].Count = min(list[i].From, p.From), max(list[i].To, p.To), list[i].Count+p.Count
		}
	}
	for _, ch := range changes {
		if ch.Led != nil {
			exchanged(diag.ChangeStop, ch.Led.Peers)
		}
		exchanged(ch.Kind, ch.Peers)
	}
	for other, events := range others {
		for _, ch := range diag.BrokerChanges(brokerInputOf(other, events, v.At)) {
			if overlaps(ch.From, ch.To) {
				found[other] = append(found[other], neighbourChange{Kind: ch.Kind, From: ch.From, To: ch.To})
			}
		}
	}
	type spot struct{ rack, machine string }
	spots := map[int32]spot{}
	for _, rack := range diag.BuildMap(diag.Input{Topology: v.Topology, Hosts: c.Cfg.Hosts}).Racks {
		for _, machine := range rack.Machines {
			for _, b := range machine.Brokers {
				spots[b.ID] = spot{rack.Name, machine.Name}
			}
		}
	}
	mine, known := spots[id]
	out := []changeNeighbour{}
	for other, list := range found {
		s, ok := spots[other]
		slices.SortFunc(list, func(a, b neighbourChange) int {
			return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.Kind, b.Kind))
		})
		out = append(out, changeNeighbour{Broker: other, Changes: list,
			SameMachine: ok && known && s.machine != "" && s.machine == mine.machine, SameRack: ok && known && s.rack != "" && s.rack == mine.rack})
	}
	slices.SortFunc(out, func(a, b changeNeighbour) int { return cmp.Compare(a.Broker, b.Broker) })
	return out
}

// rebalancedDuring counts the consumer groups that rebalanced during a stop, among those that read today a partition that the
// broker led then: during, which says nothing of the cause. Nil when none did.
func (c *Cluster) rebalancedDuring(ctx context.Context, changes []diag.BrokerChange, to int64) (*changeGroups, error) {
	t := c.coll.Latest().Topology
	if t == nil {
		return nil, nil
	}
	seen := map[string]bool{}
	var out changeGroups
	for _, ch := range changes {
		if ch.Led == nil {
			continue
		}
		led := map[string]bool{}
		for _, p := range ch.Led.Subjects {
			led[p] = true
		}
		reads := map[string]bool{}
		for _, g := range t.Groups {
			for _, m := range g.Members {
				for topic, parts := range m.Assigned {
					if slices.ContainsFunc(parts, func(p int32) bool { return led[topic+"/"+strconv.Itoa(int(p))] }) {
						reads[g.Name] = true
					}
				}
			}
		}
		if len(reads) == 0 {
			continue
		}
		end := ch.To
		if end == 0 {
			end = to
		}
		events, _, err := c.recentEvents(ctx, ch.From, end, store.EventFilter{Types: []string{store.EvGroupRebalanced}})
		if err != nil {
			return nil, err
		}
		for _, e := range events {
			if !reads[e.Subject] {
				continue
			}
			if len(seen) == 0 {
				out.From, out.To = e.TsHi, e.TsHi
			}
			seen[e.Subject] = true
			out.From, out.To = min(out.From, e.TsHi), max(out.To, e.TsHi)
		}
	}
	if out.Count = len(seen); out.Count == 0 {
		return nil, nil
	}
	return &out, nil
}

// readBrokerChanges gathers what diag.BrokerChanges reads; mine are the events that carry the id of the broker, newest first.
func (h *handlers) readBrokerChanges(ctx context.Context, c *Cluster, v *view, id int32, from, to int64, mine []store.Event) (brokerChangesRead, error) {
	out := brokerChangesRead{Changes: []diag.BrokerChange{}, Counts: map[string]int{}}
	overlaps := func(start, end int64) bool { return start <= to && (end == 0 || end >= from) }
	mine = slices.Clone(mine)
	slices.Reverse(mine) // oldest first, as the changes of one capture are told
	// Those of the other brokers, for the neighbours: bounded, so that their number never fails the route.
	all, _, err := c.recentEvents(ctx, min(from, to-runsWindow.Milliseconds()), to, store.EventFilter{Types: brokerTypes})
	if err != nil {
		return out, err
	}
	slices.Reverse(all)
	others := map[int32][]store.Event{}
	for _, e := range all {
		if n, err := strconv.ParseInt(e.Subject, 10, 32); err == nil && int32(n) != id {
			others[int32(n)] = append(others[int32(n)], e)
		}
	}
	in := brokerInputOf(id, mine, v.At)
	// The leaders that left are read from the start of the stop that the period begins in.
	since := from
	var during []diag.StopRun
	for _, s := range slices.Backward(in.Stops) { // oldest first
		start := s.LeftAt
		if start == 0 {
			start = s.BackAt - s.DownMs
		}
		if overlaps(start, s.BackAt) {
			since = min(since, start-runsPairSlack)
			during = append(during, s)
		}
	}

	events, reach, err := c.recentEvents(ctx, since, to, store.EventFilter{Types: partitionEvents})
	if err != nil {
		return out, err
	}
	if reach > 0 {
		older, err := c.stopEvents(ctx, during, to, reach)
		if err != nil {
			return out, err
		}
		read := map[string]bool{}
		for _, e := range events {
			read[eventRef(e)] = true
		}
		for _, e := range older {
			if !read[eventRef(e)] {
				read[eventRef(e)], events = true, append(events, e)
			}
		}
		slices.SortStableFunc(events, func(a, b store.Event) int { return cmp.Or(cmp.Compare(b.TsHi, a.TsHi), cmp.Compare(b.ID, a.ID)) })
	}
	slices.Reverse(events)
	var moved []Change
	for _, e := range events {
		if e.Type == store.EvReplicasChanged {
			moved = append(moved, Change{ID: eventRef(e), Cluster: c.Cfg.ID, Event: e})
		}
	}
	jobs, err := MatchMoveJobs(ctx, h.s.Store(), moved, func(string) time.Duration { return captureInterval(c.Cfg.Collect) })
	if err != nil {
		return out, err
	}
	for _, e := range events {
		in.Events = append(in.Events, diag.EventSeen{Ref: eventRef(e), Type: e.Type, At: e.TsHi, Subject: e.Subject, Details: e.Details, Job: jobs[eventRef(e)].ID, JobActor: jobs[eventRef(e)].Actor})
	}
	if t := c.coll.Latest().Topology; t != nil {
		for _, s := range t.ReplicaSizes {
			key := s.Topic + "/" + strconv.Itoa(int(s.Partition))
			in.Sizes[key] = max(in.Sizes[key], s.Size)
		}
	}

	points := func(kind string) ([]series.Point, error) {
		blk, err := c.coll.Series(ctx, kind, strconv.Itoa(int(id)), collector.StepAgg, from/1000, to/1000)
		if err != nil {
			return nil, err
		}
		return blk.Points(from/1000, to/1000+1), nil
	}
	ratio, err := points(collector.KindBrokerDiskRatio)
	if err != nil {
		return out, err
	}
	for _, p := range ratio {
		in.Disk = append(in.Disk, diag.Sample{T: p.T, V: float64(p.V) / collector.MetricScale})
	}
	in.DiskTarget = diag.DiskFullWarn
	if t := c.DiskTarget(); t > 0 {
		in.DiskTarget = float64(t) / 100
	}
	delta := func(kind string) (*int64, error) {
		pts, err := points(kind)
		if err != nil || len(pts) < 2 {
			return nil, err
		}
		d := int64(pts[len(pts)-1].V) - int64(pts[0].V)
		return &d, nil
	}
	if out.Window.ReplicasDelta, err = delta(collector.KindBrokerReplicas); err != nil {
		return out, err
	}
	if out.Window.DiskDelta, err = delta(collector.KindBrokerDisk); err != nil {
		return out, err
	}
	isr, err := points(collector.KindBrokerOutOfISR)
	if err != nil {
		return out, err
	}
	for _, p := range isr {
		if v := int64(p.V); out.Window.ISRMax == nil || v > *out.Window.ISRMax {
			out.Window.ISRMax = &v
		}
	}

	changes := diag.BrokerChanges(in)
	if ch := isrBefore(changes, isr, from); ch != nil {
		changes = append(changes, *ch) // the oldest there is
	}
	for _, ch := range changes {
		if !overlaps(ch.From, ch.To) {
			continue
		}
		// The series has one figure every five minutes: a stretch shorter than that is only in the journal.
		if n := int64(ch.PartitionsMax); ch.Kind == diag.ChangeISR && (out.Window.ISRMax == nil || n > *out.Window.ISRMax) {
			out.Window.ISRMax = &n
		}
		out.Total++
		out.Counts[ch.Kind]++
		if len(out.Changes) < changesMax {
			out.Changes = append(out.Changes, ch)
		}
	}

	out.Neighbours = changeNeighbours(c, v, id, out.Changes, others, overlaps)
	if out.Groups, err = c.rebalancedDuring(ctx, out.Changes, to); err != nil {
		return out, err
	}

	// The weeks that went to the archive lost the events of the partitions.
	first, err := c.hist.FirstCapture(ctx)
	if err != nil {
		return out, err
	}
	if oldest, err := c.hist.JournalSince(ctx); err != nil {
		return out, err
	} else if first > from && oldest < first {
		out.Reach = first
	}
	if reach > 0 {
		out.Partial, out.Reach = true, max(out.Reach, reach)
	}
	return out, nil
}

// isrBefore is the stretch out of an ISR that was already on when the window began, told by the series of the broker since
// its event is older than what is read; nil when there was none or when a change already tells it.
func isrBefore(changes []diag.BrokerChange, series []series.Point, from int64) *diag.BrokerChange {
	// A first point far after the start says nothing of it.
	if len(series) == 0 || series[0].V <= 0 || series[0].T*1000 > from+(10*time.Minute).Milliseconds() {
		return nil
	}
	if slices.ContainsFunc(changes, func(c diag.BrokerChange) bool {
		return c.Kind == diag.ChangeISR && c.From <= from && (c.To == 0 || c.To > from)
	}) {
		return nil
	}
	out := &diag.BrokerChange{ID: "isr-before-" + strconv.FormatInt(from, 10), Kind: diag.ChangeISR, From: from, Before: true}
	for _, p := range series {
		if p.V <= 0 {
			out.To = p.T * 1000
			break
		}
		out.PartitionsMax = max(out.PartitionsMax, int(p.V))
	}
	for _, c := range changes {
		if c.Kind == diag.ChangeStop && c.From <= from+joinSlackMs && (c.To == 0 || c.To >= from) {
			out.Cause = c.ID
		}
	}
	return out
}
