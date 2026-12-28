package diag

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// What touched a broker over a period: its stops, its arrivals and the changes of its settings.
const (
	ChangeStop   = "stop"
	ChangeJoined = "joined"
	ChangeConfig = "config"
	ChangeMoved  = "moved"
	ChangeISR    = "isr"
	ChangeDirs   = "dirs"
	ChangeDisk   = "disk"
)

// joinSlack is how near a stop an arrival is the same fact, in ms: the clocks of the capture and of the log differ.
const joinSlack = 60_000

// moveGap is how far apart two changes of replicas that no job explains are still one move, in ms.
const moveGap = 15 * 60_000

// diskFull is the second limit whose passage is told, after the objective.
const diskFull = 0.95

// StopRun is a departure and its return (ms). LeftAt 0: the departure was not seen; BackAt 0: no return is told.
// Ref names its first event.
type StopRun struct {
	Ref            string
	LeftAt, BackAt int64
	DownMs         int64
	How, HowBy     string
	// SyncedAt and LedAt: its copies all back in the ISR, and it leading again what it prefers; 0 when not measured.
	SyncedAt, LedAt int64
}

// JoinSeen is a broker that appeared in the cluster.
type JoinSeen struct {
	Ref string
	At  int64
}

// ConfigSeen is one event of a change of the settings of a broker: keys "key", and "from", "to" when it had a value.
type ConfigSeen struct {
	Ref     string
	At      int64
	Lo      int64 // the reading before, 0 when not known
	Changes []map[string]string
}

// ConfigLine is a setting before and after; nil is a setting that was not there.
type ConfigLine struct {
	Key string  `json:"key"`
	Old *string `json:"old,omitempty"`
	New *string `json:"new,omitempty"`
}

// EventSeen is an event of a partition or of a log directory, as the history keeps it: Type is its type, Details its details.
type EventSeen struct {
	Ref     string
	Type    string
	At      int64
	Subject string // "topic/partition" for a partition
	Details json.RawMessage
	Job     int64 // the job of Koncierge that explains a change of replicas, 0 when none
	// JobActor is who started that job.
	JobActor string
}

// Peer is another broker with which something was exchanged.
type Peer struct {
	Broker int32 `json:"broker"`
	Count  int   `json:"count"`
	From   int64 `json:"from"`
	To     int64 `json:"to"`
}

// LedLeft are the partitions whose leader left the broker during a stop; Offline of them found no other.
type LedLeft struct {
	Count   int    `json:"count"`
	Offline int    `json:"offline"`
	Peers   []Peer `json:"peers,omitempty"`
	// Subjects are the partitions, as "topic/partition".
	Subjects []string `json:"-"`
}

// BrokerChangesInput is what is read about one broker over a period. Events are those of the partitions of the whole
// cluster, of the directories and of the deleted topics, in any order; Sizes the size of today of the partitions, by subject; Disk the share
// used of the fullest directory, in time order, and DiskTarget the objective, 0 to 1.
type BrokerChangesInput struct {
	Broker     int32
	Stops      []StopRun
	Joins      []JoinSeen
	Configs    []ConfigSeen
	Events     []EventSeen
	Sizes      map[string]int64
	Disk       []Sample
	DiskTarget float64
}

// BrokerChange is one thing that touched the broker. To 0: still going on. ID stays from a reading to the next.
type BrokerChange struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	From int64  `json:"from"`
	To   int64  `json:"to,omitempty"`
	// Lo of a change of settings is the reading before it, which ties it to its job.
	Lo int64 `json:"-"`
	// Of a stop.
	DownMs int64    `json:"down_ms,omitempty"`
	How    string   `json:"how,omitempty"`
	HowBy  string   `json:"how_by,omitempty"`
	Led    *LedLeft `json:"led,omitempty"`
	// SyncedAt and LedAt of a stop: see StopRun.
	SyncedAt int64 `json:"synced_at,omitempty"`
	LedAt    int64 `json:"led_at,omitempty"`
	// By is who made a change of settings or a move, told only to who may read the journal; JobActor is what it is drawn from.
	By       string `json:"by,omitempty"`
	JobActor string `json:"-"`
	// ByHidden: someone is known to have made it, and who asks may not read the name.
	ByHidden bool `json:"by_hidden,omitempty"`
	// Of a change of settings.
	Lines []ConfigLine `json:"lines,omitempty"`
	// Of a move: partitions received and given, their topics, the dates they came in, the size of today of those
	// received (absent when one is not known) and the job.
	Received int    `json:"received,omitempty"`
	Given    int    `json:"given,omitempty"`
	Topics   int    `json:"topics,omitempty"`
	Batches  int    `json:"batches,omitempty"`
	Bytes    *int64 `json:"bytes,omitempty"`
	Job      int64  `json:"job,omitempty"`
	Peers    []Peer `json:"peers,omitempty"`
	// Of an ISR left: the most partitions out at once, and the stop that covers it; none when the cause is not known.
	PartitionsMax int    `json:"partitions_max,omitempty"`
	Cause         string `json:"cause,omitempty"`
	// Before: it had begun before the window, at a date that is not known; From is then the start of the window.
	Before bool `json:"before,omitempty"`
	// Of a log directory.
	Dir     string `json:"dir,omitempty"`
	Offline bool   `json:"offline,omitempty"`
	// Of the disk: the limit passed, 0 to 1.
	Limit float64 `json:"limit,omitempty"`
}

// BrokerChanges tells what touched one broker, newest first. An arrival near a stop is its return; without a log of the metadata a return is only an arrival, which then ends the stop.
// The changes read by one capture are one change.
func BrokerChanges(in BrokerChangesInput) []BrokerChange {
	stops, joins, configs := in.Stops, in.Joins, in.Configs
	events := slices.Clone(in.Events)
	slices.SortStableFunc(events, func(a, b EventSeen) int { return cmp.Compare(a.At, b.At) })
	log := newPartitionLog(events)
	var out []BrokerChange
	for _, s := range stops {
		c := BrokerChange{ID: s.Ref, Kind: ChangeStop, From: s.LeftAt, To: s.BackAt, DownMs: s.DownMs, How: s.How, HowBy: s.HowBy, SyncedAt: s.SyncedAt, LedAt: s.LedAt}
		if c.From == 0 {
			c.From = s.BackAt - s.DownMs
		}
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b BrokerChange) int { return cmp.Compare(a.From, b.From) })
	// A return whose duration is not known is not paired with its departure: the two lines are one stop.
	for k := 1; k < len(out); k++ {
		left, back := &out[k-1], out[k]
		if left.To != 0 || back.From != back.To || back.DownMs != 0 {
			continue
		}
		left.To, left.DownMs = back.To, back.To-left.From
		left.SyncedAt, left.LedAt = back.SyncedAt, back.LedAt
		if back.How != "" && (left.How == "" || left.How == "unknown") {
			left.How, left.HowBy = back.How, back.HowBy
		}
		out = slices.Delete(out, k, k+1)
		k--
	}
	joins = slices.Clone(joins)
	slices.SortFunc(joins, func(a, b JoinSeen) int { return cmp.Compare(a.At, b.At) })
	used := make([]bool, len(joins))
	near := func(j JoinSeen, c BrokerChange) bool {
		return j.At >= c.From-joinSlack && j.At <= max(c.To, c.From)+joinSlack
	}
	// The arrivals that tell a return already known first, then those that end a stop, however soon after it began.
	for i, j := range joins {
		used[i] = slices.ContainsFunc(out, func(c BrokerChange) bool { return c.To != 0 && near(j, c) })
	}
	for k := range out {
		if out[k].To != 0 {
			continue
		}
		for i, j := range joins {
			if !used[i] && j.At > out[k].From && (k+1 == len(out) || j.At < out[k+1].From) {
				used[i], out[k].To, out[k].DownMs = true, j.At, j.At-out[k].From
				break
			}
		}
	}
	for i, j := range joins {
		used[i] = used[i] || slices.ContainsFunc(out, func(c BrokerChange) bool { return near(j, c) })
	}
	for i, j := range joins {
		if !used[i] {
			out = append(out, BrokerChange{ID: j.Ref, Kind: ChangeJoined, From: j.At, To: j.At})
		}
	}
	for i := range out {
		if out[i].Kind == ChangeStop {
			out[i].Led = ledLeft(in.Broker, out[i], log)
		}
	}
	byCapture := map[int64]int{}
	for _, e := range configs {
		i, ok := byCapture[e.At]
		if !ok {
			i = len(out)
			byCapture[e.At] = i
			out = append(out, BrokerChange{ID: e.Ref, Kind: ChangeConfig, From: e.At, To: e.At, Lo: e.Lo})
		}
		for _, m := range e.Changes {
			line := ConfigLine{Key: m["key"]}
			if v, ok := m["from"]; ok {
				line.Old = &v
			}
			if v, ok := m["to"]; ok {
				line.New = &v
			}
			out[i].Lines = append(out[i].Lines, line)
		}
	}
	out = append(out, brokerMoves(in.Broker, log, in.Sizes)...)
	out = append(out, isrLeft(in.Broker, log, out)...)
	out = append(out, dirChanges(in.Broker, events)...)
	out = append(out, diskPassages(in.Disk, in.DiskTarget)...)
	slices.SortFunc(out, func(a, b BrokerChange) int { return cmp.Or(cmp.Compare(b.From, a.From), cmp.Compare(a.ID, b.ID)) })
	return out
}

// replicaEvent is the details of the events of a partition.
type replicaEvent struct {
	From            json.RawMessage `json:"from"` // a leader, or the replicas before
	To              json.RawMessage `json:"to"`
	Removed         []int32         `json:"removed"`
	Added           []int32         `json:"added"`
	ReturnedAfterMs int64           `json:"returned_after_ms"`
}

func detailsOf(e EventSeen) (d replicaEvent) {
	_ = json.Unmarshal(e.Details, &d)
	return d
}

// partitionLog is the events in time order, each decoded once, and where those of a partition and of a job are.
type partitionLog struct {
	events         []EventSeen
	details        []replicaEvent
	added, removed [][]int32 // of a change of replicas
	bySubject      map[string][]int
	byJob          map[int64][]int
	loose          []int // the changes of replicas that no job explains
}

func newPartitionLog(events []EventSeen) *partitionLog {
	l := &partitionLog{events: events, details: make([]replicaEvent, len(events)), added: make([][]int32, len(events)),
		removed: make([][]int32, len(events)), bySubject: map[string][]int{}, byJob: map[int64][]int{}}
	for i, e := range events {
		l.details[i] = detailsOf(e)
		if e.Type != "replicas_changed" {
			continue
		}
		var from, to []int32
		_ = json.Unmarshal(l.details[i].From, &from)
		_ = json.Unmarshal(l.details[i].To, &to)
		for _, b := range to {
			if !slices.Contains(from, b) {
				l.added[i] = append(l.added[i], b)
			}
		}
		for _, b := range from {
			if !slices.Contains(to, b) {
				l.removed[i] = append(l.removed[i], b)
			}
		}
		l.bySubject[e.Subject] = append(l.bySubject[e.Subject], i)
		if e.Job != 0 {
			l.byJob[e.Job] = append(l.byJob[e.Job], i)
		} else {
			l.loose = append(l.loose, i)
		}
	}
	return l
}

// peerSet counts what is exchanged with other brokers.
type peerSet map[int32]*Peer

func (s peerSet) add(broker int32, at int64) {
	p := s[broker]
	if p == nil {
		p = &Peer{Broker: broker, From: at, To: at}
		s[broker] = p
	}
	p.Count++
	p.From, p.To = min(p.From, at), max(p.To, at)
}

// list is the peers, the ones with the most first.
func (s peerSet) list() []Peer {
	var out []Peer
	for _, p := range s {
		out = append(out, *p)
	}
	slices.SortFunc(out, func(a, b Peer) int { return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Broker, b.Broker)) })
	return out
}

// ledLeft are the partitions that the broker led and lost during the stop, each once; nil when none is told.
func ledLeft(broker int32, stop BrokerChange, log *partitionLog) *LedLeft {
	seen := map[string]bool{}
	peers := peerSet{}
	led := &LedLeft{}
	offline := map[string]bool{}
	for i, e := range log.events {
		if e.Type == "partition_online" && offline[e.Subject] && (stop.To == 0 || e.At < stop.To) {
			var to int32
			if json.Unmarshal(log.details[i].To, &to) == nil && to != broker {
				delete(offline, e.Subject)
				peers.add(to, e.At)
			}
		}
		if e.Type != "leader_changed" && e.Type != "partition_offline" || seen[e.Subject] {
			continue
		}
		if e.At < stop.From-joinSlack || stop.To != 0 && e.At >= stop.To {
			continue
		}
		d := log.details[i]
		var from, to int32
		if json.Unmarshal(d.From, &from) != nil || from != broker {
			continue
		}
		seen[e.Subject] = true
		led.Subjects = append(led.Subjects, e.Subject)
		led.Count++
		if e.Type == "partition_offline" {
			offline[e.Subject] = true
		} else if json.Unmarshal(d.To, &to) == nil {
			peers.add(to, e.At)
		}
	}
	if led.Count == 0 {
		return nil
	}
	led.Offline, led.Peers = len(offline), peers.list()
	return led
}

// brokerMoves groups the changes of replicas that add or remove the broker: by job, or within moveGap of one another.
func brokerMoves(broker int32, log *partitionLog, sizes map[string]int64) []BrokerChange {
	events := log.events
	var groups [][]int
	byJob := map[int64]int{}
	loose := -1
	for n, e := range events {
		if e.Type != "replicas_changed" {
			continue
		}
		added, removed := log.added[n], log.removed[n]
		if !slices.Contains(added, broker) && !slices.Contains(removed, broker) {
			continue
		}
		i := -1
		if e.Job != 0 {
			if g, ok := byJob[e.Job]; ok {
				i = g
			}
		} else if loose >= 0 && e.At-events[groups[loose][len(groups[loose])-1]].At < moveGap {
			i = loose
		}
		if i < 0 {
			i = len(groups)
			groups = append(groups, nil)
			if e.Job != 0 {
				byJob[e.Job] = i
			} else {
				loose = i
			}
		}
		groups[i] = append(groups[i], n)
	}
	var out []BrokerChange
	for _, g := range groups {
		head := events[g[0]]
		c := BrokerChange{ID: head.Ref, Kind: ChangeMoved, From: head.At, To: events[g[len(g)-1]].At, Job: head.Job, JobActor: head.JobActor}
		received, given := map[string]bool{}, map[string]bool{}
		topics, dates := map[string]bool{}, map[int64]bool{}
		// A partition that the move added then removed, as a cancelled one, is left out.
		first, last := map[string]bool{}, map[string]bool{} // whether the change added the broker
		for _, n := range g {
			e, added := events[n], log.added[n]
			if _, ok := first[e.Subject]; !ok {
				first[e.Subject] = slices.Contains(added, broker)
			}
			last[e.Subject] = slices.Contains(added, broker)
		}
		for _, n := range g {
			e := events[n]
			if first[e.Subject] && !last[e.Subject] {
				continue
			}
			added, removed := log.added[n], log.removed[n]
			if slices.Contains(added, broker) {
				received[e.Subject] = true
			}
			if slices.Contains(removed, broker) {
				given[e.Subject] = true
			}
			topic, _, _ := strings.Cut(e.Subject, "/")
			topics[topic], dates[e.At] = true, true
		}
		// The other end of a move is told by another change of the partition: the old replica leaves once the new one has caught up.
		peers := peerSet{}
		if len(topics) == 0 {
			continue
		}
		// A job names its changes however long the copy takes; without one, they are near the move or they are
		// the two steps of one replacement.
		var ends []int
		if c.Job != 0 {
			ends = log.byJob[c.Job]
		} else {
			at, _ := slices.BinarySearchFunc(log.loose, c.From, func(i int, from int64) int { return cmp.Compare(events[i].At, from) })
			for _, i := range log.loose[at:] {
				if events[i].At > c.To+moveGap {
					break
				}
				ends = append(ends, i)
			}
			for _, n := range g {
				if i, ok := otherStep(broker, n, log); ok {
					ends = append(ends, i)
				}
			}
			slices.Sort(ends)
			ends = slices.Compact(ends)
		}
		for _, i := range ends {
			e, added, removed := events[i], log.added[i], log.removed[i]
			var others []int32
			if received[e.Subject] {
				others = removed
			}
			if given[e.Subject] {
				others = append(slices.Clone(others), added...)
			}
			for _, o := range others {
				if o != broker {
					peers.add(o, e.At)
					c.To = max(c.To, e.At)
				}
			}
		}
		c.Received, c.Given, c.Topics, c.Batches, c.Peers = len(received), len(given), len(topics), len(dates), peers.list()
		var bytes int64
		known := len(received) > 0
		for p := range received {
			n, ok := sizes[p]
			bytes, known = bytes+n, known && ok
		}
		if known {
			c.Bytes = &bytes
		}
		out = append(out, c)
	}
	return out
}

// otherStep finds the other half of a replacement in two steps, replicas added then as many removed: the removal
// that follows the change that added the broker, or the addition that precedes the one that removed it.
func otherStep(broker int32, n int, log *partitionLog) (int, bool) {
	added, removed := log.added[n], log.removed[n]
	received := slices.Contains(added, broker) && len(removed) == 0
	if !received && !(slices.Contains(removed, broker) && len(added) == 0) {
		return 0, false
	}
	same := log.bySubject[log.events[n].Subject]
	at, _ := slices.BinarySearch(same, n)
	if received {
		at++
	} else {
		at--
	}
	if at < 0 || at >= len(same) || log.events[same[at]].Job != 0 {
		return 0, false
	}
	i := same[at]
	if received {
		return i, len(log.added[i]) == 0 && len(log.removed[i]) == len(added)
	}
	return i, len(log.removed[i]) == 0 && len(log.added[i]) == len(removed)
}

// isrLeft tells each stretch during which the broker was out of an ISR at least; stops give the cause when one covers it.
func isrLeft(broker int32, log *partitionLog, stops []BrokerChange) []BrokerChange {
	events := log.events
	type step struct {
		at  int64
		ref string
		p   string
		out bool
	}
	gone := map[string]bool{} // "partition at": the broker left the replicas then, which is no lag
	for i, e := range events {
		if e.Type == "replicas_changed" {
			if slices.Contains(log.removed[i], broker) {
				gone[e.Subject+" "+strconv.FormatInt(e.At, 10)] = true
			}
		}
	}
	var steps []step
	for i, e := range events {
		d := log.details[i]
		at := strconv.FormatInt(e.At, 10)
		switch {
		case e.Type == "isr_shrunk" && slices.Contains(d.Removed, broker) && !gone[e.Subject+" "+at]:
			steps = append(steps, step{e.At, e.Ref, e.Subject, true})
			if d.ReturnedAfterMs > 0 { // a round trip between two readings is one event
				steps = append(steps, step{e.At + d.ReturnedAfterMs, "", e.Subject, false})
			}
		case e.Type == "isr_expanded" && slices.Contains(d.Added, broker):
			steps = append(steps, step{e.At, "", e.Subject, false})
		case e.Type == "replicas_changed" && gone[e.Subject+" "+at]:
			steps = append(steps, step{e.At, "", e.Subject, false})
		}
	}
	// A topic that is deleted has no ISR to come back to.
	for _, e := range events {
		if e.Type != "topic_deleted" {
			continue
		}
		for _, s := range slices.Clone(steps) {
			if topic, _, _ := strings.Cut(s.p, "/"); s.out && topic == e.Subject {
				steps = append(steps, step{e.At, "", s.p, false})
			}
		}
	}
	slices.SortStableFunc(steps, func(a, b step) int { return cmp.Compare(a.at, b.at) })
	var out []BrokerChange
	away := map[string]bool{}
	for _, s := range steps {
		if s.out {
			if len(away) == 0 {
				out = append(out, BrokerChange{ID: s.ref, Kind: ChangeISR, From: s.at})
			}
			away[s.p] = true
			out[len(out)-1].PartitionsMax = max(out[len(out)-1].PartitionsMax, len(away))
		} else if away[s.p] {
			delete(away, s.p)
			if len(away) == 0 {
				out[len(out)-1].To = s.at
			}
		}
	}
	for i := range out {
		for _, c := range stops {
			if c.Kind == ChangeStop && out[i].From >= c.From-joinSlack && (c.To == 0 || out[i].From <= c.To+joinSlack) {
				out[i].Cause = c.ID
			}
		}
	}
	return out
}

// dirChanges tells the log directories of the broker that fail, until they come back, and a list of them that changed.
func dirChanges(broker int32, events []EventSeen) []BrokerChange {
	var out []BrokerChange
	open := map[string]int{}
	for _, e := range events {
		if e.Type != "broker_log_dirs_changed" && e.Type != "log_dir_offline" && e.Type != "log_dir_online" {
			continue
		}
		if e.Subject != strconv.Itoa(int(broker)) {
			continue
		}
		var d struct {
			Dir string `json:"dir"`
		}
		_ = json.Unmarshal(e.Details, &d)
		if i, ok := open[d.Dir]; ok && e.Type == "log_dir_online" {
			out[i].To = e.At
			delete(open, d.Dir)
			continue
		}
		c := BrokerChange{ID: e.Ref, Kind: ChangeDirs, From: e.At, To: e.At, Dir: d.Dir}
		if e.Type == "log_dir_offline" {
			c.To, c.Offline, open[d.Dir] = 0, true, len(out)
		}
		out = append(out, c)
	}
	return out
}

// diskPassages tells each passage to the objective, and to diskFull, until the disk is back under it. A disk over a
// limit at the first reading did not pass it then.
func diskPassages(samples []Sample, target float64) []BrokerChange {
	var out []BrokerChange
	for _, limit := range []float64{target, diskFull} {
		if limit <= 0 || limit == diskFull && target == diskFull && len(out) > 0 {
			continue
		}
		open := -1
		for i := 1; i < len(samples); i++ {
			switch was, is := samples[i-1].V >= limit, samples[i].V >= limit; {
			case !was && is:
				open = len(out)
				from := samples[i].T * 1000
				out = append(out, BrokerChange{ID: "disk-" + strconv.FormatFloat(limit, 'f', -1, 64) + "-" + strconv.FormatInt(from, 10),
					Kind: ChangeDisk, From: from, Limit: limit})
			case was && !is && open >= 0:
				out[open].To, open = samples[i].T*1000, -1
			}
		}
	}
	return out
}
