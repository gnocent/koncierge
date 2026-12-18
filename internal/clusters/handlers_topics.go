package clusters

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// topicOut is one topic in a list.
type topicOut struct {
	// Live only, from the collection (partitioning_world.go): Skew is the heaviest partition over the median, on the writes
	// (SkewOn "produced") or the size ("size"); Split the verdict on the number of partitions (under, over, fine, unknown);
	// Concentrated a topic held by few brokers; RuleBroken the partitions that break the rule of the racks.
	Skew         *float64 `json:"skew,omitempty"`
	SkewOn       string   `json:"skew_on,omitempty"`
	Split        string   `json:"split,omitempty"`
	Concentrated bool     `json:"concentrated,omitempty"`
	RuleBroken   int      `json:"rule_broken,omitempty"`

	// Level is the level of the topic (diag.LevelsOf): live, from the last cycle of the alerts; absent for a topic that is not judged.
	Level *diag.Level `json:"level,omitempty"`

	Name            string  `json:"name"`
	Internal        bool    `json:"internal"`
	Partitions      int     `json:"partitions"`
	Replication     int     `json:"replication"`
	MinISR          int32   `json:"min_isr"`
	Offline         int     `json:"offline"`
	UnderReplicated int     `json:"under_replicated"`
	UnderMinISR     int     `json:"under_min_isr"`
	Brokers         []int32 `json:"brokers"`
	// Live only: total end offset. Rate is what is produced into it, in msg/s.
	End  *int64   `json:"end,omitempty"`
	Rate *float64 `json:"rate,omitempty"`
	// RateOver is set to "flux" in a list when Rate is not that of the last two readings of the offsets but of the window of the flow
	// (the first reading of a server has no reading before it): the figure then holds on the readings the window has.
	RateOver string `json:"rate_over,omitempty"`
	Err      string `json:"err,omitempty"`
	// Bytes is what its replicas hold, known live only; Lag the sum of its readers.
	Bytes int64 `json:"bytes,omitempty"`
	Lag   int64 `json:"lag,omitempty"`
	// LagUnreadable says that a group did not give its lag on the topic (a share group, whose broker
	// did not say): Lag is the sum of the others.
	LagUnreadable bool `json:"lag_unreadable,omitempty"`
	// Read is what its Readers, the groups, read of it, added up, in msg/s;
	// absent when no group reads it. A list only.
	Read    *float64 `json:"read,omitempty"`
	Readers int      `json:"readers,omitempty"`
	// Team owns it, by its name; Tags are those of its entry in the catalogue, and
	// Description too, in the detail only. All are left out when empty.
	Team        string   `json:"team,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Description string   `json:"description,omitempty"`
	// Family is the one the rules of the families of the cluster give its name; in a list only.
	Family string `json:"family,omitempty"`
	// Critical says that an operator marked the topic "critical" (critical.go); left out otherwise.
	Critical bool `json:"critical,omitempty"`
	// Activity is, live and on request (activity=true), what is kept of the activity of the topic beyond the series
	// (lastwrite_kept.go).
	Activity *TopicActivity `json:"activity,omitempty"`
	// Live, in a list only. LastWrite is when an end offset of the topic last
	// rose (ms; lastwrite.go): absent when unknown, with LastWriteOpen when the
	// data show no write and it is the start of the data, the write being older,
	// and NeverWritten when every end is 0. MeanSize is the mean size of a message
	// in bytes and PurgeRate what retention purges in msg/s over 24 hours, both
	// absent when unknown and for a compacted topic.
	// In the detail, live: MessagesApprox is what the logs keep, the ends minus the starts added up (offsets, so
	// more than the messages of a compacted topic or of one with transactions), and Policy its cleanup.policy.
	MessagesApprox *int64 `json:"messages_approx,omitempty"`
	Policy         string `json:"policy,omitempty"`
	LastWrite      *int64 `json:"last_write,omitempty"`
	LastWriteOpen  bool   `json:"last_write_open,omitempty"`
	NeverWritten   bool   `json:"never_written,omitempty"`
	// LastRead is when a group last moved its position on the topic (ms; lastread.go), live or at a date; LastReadOpen
	// says the data show none (older than 15 days), LastReadGone that the group that read last no longer exists. All
	// three are absent for a topic no group reads, or when the data cover too little.
	LastRead     *int64 `json:"last_read,omitempty"`
	LastReadOpen bool   `json:"last_read_open,omitempty"`
	LastReadGone bool   `json:"last_read_gone,omitempty"`
	// Newest is the latest date of the messages (the largest timestamps the collector reads in the background), only where the
	// last write is open or unknown; Future names the partitions that hold a message dated beyond alerts.future_timestamp.ahead.
	// Live; absent when nothing was read.
	Newest    *topicNewest `json:"newest,omitempty"`
	Future    *topicFuture `json:"future,omitempty"`
	MeanSize  *int64       `json:"mean_size,omitempty"`
	PurgeRate *float64     `json:"purge_rate,omitempty"`
	// Live, in a list: what the effective retention says of the topic (retention_effective.go). RetentionBy is its
	// verdict, RetentionKeptMs the median real duration of its partitions, RetentionFill the highest fill, each absent
	// when not known; NearMax says the mean size of a message is at least half of max.message.bytes.
	// RetentionSetMs is the retention.ms in force (the time that is set, against the real duration); absent without one.
	// MaxMessageBytes is max.message.bytes, given with NearMax so that the screen says how near the limit the mean size is.
	RetentionBy     string   `json:"retention_by,omitempty"`
	RetentionSetMs  *int64   `json:"retention_set_ms,omitempty"`
	RetentionKeptMs *int64   `json:"retention_kept_ms,omitempty"`
	RetentionFill   *float64 `json:"retention_fill,omitempty"`
	NearMax         bool     `json:"near_max,omitempty"`
	MaxMessageBytes int64    `json:"max_message_bytes,omitempty"`
	// Nature is what the topic is (nature.go); ShownForProblem says a technical topic is listed though the nature asked
	// would hide it, because it is in trouble. A list only.
	Nature          string `json:"nature,omitempty"`
	ShownForProblem bool   `json:"shown_for_problem,omitempty"`
	// DeclaredBy is the Connect cluster that declares the topic as internal (the detail only; absent for any other topic).
	DeclaredBy string `json:"declared_by,omitempty"`
	// BytesRate is Rate times MeanSize, in bytes/s: an estimate, Kafka measures bytes by broker and not by topic.
	// Absent when either is unknown, so for a compacted topic, whose size does not follow its messages.
	BytesRate *float64 `json:"bytes_rate,omitempty"`
	// Compacted says that the topic is compacted: it has neither mean size nor purge rate.
	Compacted bool `json:"compacted,omitempty"`
	// Silent says that the topic is usually written to and has gone silent: the problem
	// producer_silent names it. Live only.
	Silent bool `json:"silent,omitempty"`
	// Usual is what the topic usually does at this hour of the day (usual.go): live only, left out until the
	// first reading of the series is there and for a topic that has none.
	Usual *TopicUsual `json:"usual,omitempty"`
}

// writeFields spells a last write for the JSON of a topic or a partition.
func writeFields(w lastWrite) (at *int64, open, never bool) {
	if w.At != 0 {
		at = &w.At
	}
	return at, w.Open, w.Never
}

func summarizeTopic(tp *source.Topic, snap *collector.Snapshot) topicOut {
	o := topicOut{Name: tp.Name, Internal: tp.Internal, Partitions: len(tp.Partitions), MinISR: tp.MinISR, Err: tp.Err}
	brokers := map[int32]bool{}
	for _, p := range tp.Partitions {
		if len(p.Replicas) > o.Replication {
			o.Replication = len(p.Replicas)
		}
		for _, b := range p.Replicas {
			brokers[b] = true
		}
		switch {
		case p.Leader < 0:
			o.Offline++
		case len(p.ISR) < len(p.Replicas):
			o.UnderReplicated++
		}
		if p.Leader >= 0 && tp.MinISR > 0 && int32(len(p.ISR)) < tp.MinISR {
			o.UnderMinISR++
		}
	}
	for b := range brokers {
		o.Brokers = append(o.Brokers, b)
	}
	sort.Slice(o.Brokers, func(i, j int) bool { return o.Brokers[i] < o.Brokers[j] })
	if snap != nil && snap.Offsets != nil {
		var end int64
		var rate float64
		rated, ended := false, false
		for _, p := range tp.Partitions {
			if e, ok := snap.Offsets.End[tp.Name][p.ID]; ok {
				end += e
				ended = true
			}
			if r, ok := snap.Rate(tp.Name, p.ID); ok {
				rate += r
				rated = true
			}
		}
		// A topic the reading did not list (hidden, or created since) has no
		// known end: 0 would pass for an empty topic.
		if ended {
			o.End = &end
		}
		if rated {
			o.Rate = &rate
		}
	}
	return o
}

func (h *handlers) topics(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	q := strings.ToLower(r.URL.Query().Get("q"))
	family := r.URL.Query().Get("family")
	team, byTeam := teamParam(r)
	tag := tagParam(r)
	only, err := topicFiltersOf(r)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	readIdle, err := choiceParam(r, "read_idle", readIdleNames...)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	splitFilter, err := choiceParam(r, "split", "under", "over", "concentrated", "rule")
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// The verdicts of the partitioning come from the collection, kept by capture: live only.
	var split map[string]*topicSplit
	if v.Live && v.Snapshot.Offsets != nil {
		split = c.partMemo.world(r.Context(), c, v).summaries()
	}
	// The nature that is listed: the topics of the users by default; everything with internal=true (as it always meant) and
	// for a search by name, which also finds the technical topics (the patterns of nature are not a certainty).
	nature, err := choiceParam(r, "nature", topicNatures...)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if nature == "" {
		nature = NatureUser
		if api.BoolParam(r, "internal", false) || q != "" {
			nature = NatureAll
		}
	}
	hidden, natures := map[string]int{}, map[string]int{}
	families := model.NewFamilies(c.Cfg.Families)
	var snap *collector.Snapshot
	if v.Live {
		snap = &v.Snapshot
	}
	in, err := c.input(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	catalog, err := h.catalogByTopic(r, c.Cfg.ID)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	critical, err := h.criticalSet(r, c.Cfg.ID, store.CriticalTopic)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	onlyCritical := api.BoolParam(r, "critical", false)
	withActivity := api.BoolParam(r, "activity", false) // what is kept of the activity of each topic, on request (lastwrite_kept.go)
	// Live, the columns drawn from the series: last write, mean size, purge.
	var writes map[string]lastWrite
	var means map[string]int64
	var purges map[string]float64
	if snap != nil && snap.Offsets != nil {
		// A series that cannot be read leaves its columns unknown; the list itself still answers.
		if wr, werr := c.topicWrites(r.Context(), v.Topology, snap.Offsets); werr == nil {
			writes = wr
		} else {
			c.log.Warn("topics: the last writes could not be read", "cluster", c.Cfg.ID, "err", werr)
		}
		if pr, perr := c.topicPurges(r.Context(), v.Topology, snap.Offsets.At/1000); perr == nil {
			purges = pr
		} else {
			c.log.Warn("topics: the purge rates could not be read", "cluster", c.Cfg.ID, "err", perr)
		}
		means = c.topicMeans(v.Topology, snap.Offsets)
	}
	// The last reads come from the series of the commits, live or up to the date of the view.
	var reads map[string]lastRead
	if c.coll != nil && v.Topology != nil {
		to := v.At / 1000
		if snap != nil && snap.Offsets != nil {
			to = snap.Offsets.At / 1000
		}
		if rd, rerr := c.topicReadsAt(r.Context(), v.Topology, to, v.Live && snap != nil && snap.Offsets != nil); rerr == nil {
			reads = rd
		} else {
			c.log.Warn("topics: the last reads could not be read", "cluster", c.Cfg.ID, "err", rerr)
		}
	}
	idles := map[string]int{}
	silent := map[string]bool{}
	for _, s := range diag.SilentTopics(in) {
		silent[s.Topic] = true
	}
	stored, lags, unread := map[string]int64{}, map[string]int64{}, map[string]bool{}
	read, readers := map[string]float64{}, map[string]int{}
	for _, s := range v.Topology.ReplicaSizes {
		stored[s.Topic] += s.Size
	}
	// One position per group and topic: each counts one reader.
	for _, g := range in.Lags {
		// A lag that was not read adds nothing, and the topic says that its lag is partly unknown.
		if g.Unreadable != "" {
			unread[g.Topic] = true
		}
		lags[g.Topic] += g.Lag
		read[g.Topic] += g.Rate
		readers[g.Topic]++
	}
	lv, err := c.levelsOf(r.Context(), v, in, nil)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	usual := c.usualForList(v)
	declared := c.declaredTopics()
	items := make([]topicOut, 0, len(v.Topology.Topics))
	for i := range v.Topology.Topics {
		tp := &v.Topology.Topics[i]
		if (q != "" && !strings.Contains(strings.ToLower(tp.Name), q)) || (family != "" && families.Topic(tp.Name) != family) {
			continue
		}
		kind := declared.natureOf(tp)
		owner := h.reg.teamsNow().Topic(tp.Name)
		entry := catalog[tp.Name]
		if (byTeam && owner != team) || (tag != "" && !slices.Contains(entry.Tags, tag)) || (onlyCritical && !critical[tp.Name]) {
			continue
		}
		o := summarizeTopic(tp, snap)
		o.Team, o.Tags, o.Critical = owner, entry.Tags, critical[tp.Name]
		o.Level = levelOfTopic(lv, tp.Name)
		o.Family = families.Topic(tp.Name)
		o.Bytes, o.Lag, o.LagUnreadable = stored[tp.Name], lags[tp.Name], unread[tp.Name]
		rated := o.Rate != nil
		if rate, ok := in.Rates[tp.Name]; ok && o.Rate == nil {
			o.Rate = &rate
			if snap != nil {
				o.RateOver = "flux"
			}
			rated = !in.RateUnknown[tp.Name] // a 0 that nothing measured is not a rate
		}
		if n := readers[tp.Name]; n > 0 {
			rd := read[tp.Name]
			o.Read, o.Readers = &rd, n
		}
		o.LastWrite, o.LastWriteOpen, o.NeverWritten = writeFields(writes[tp.Name])
		if v.Live {
			o.setNewest(c, tp)
		}
		o.LastRead, o.LastReadOpen, o.LastReadGone = readFields(reads[tp.Name])
		if snap != nil && snap.Offsets != nil {
			o.MessagesApprox = messagesKept(tp, snap.Offsets)
		}
		if writes != nil && withActivity {
			o.Activity = c.topicActivity(writes[tp.Name])
		}
		o.Compacted = hasCompaction(tp)
		o.Silent = silent[tp.Name]
		o.Usual = usual.topic(tp.Name)
		if m, ok := means[tp.Name]; ok {
			o.MeanSize = &m
			if rated {
				o.BytesRate = bytesRate(o.Rate, m)
			}
		}
		if rate, ok := purges[tp.Name]; ok {
			o.PurgeRate = &rate
		}
		o.NearMax = o.MeanSize != nil && tp.MaxMessageBytes > 0 && *o.MeanSize*2 >= tp.MaxMessageBytes
		if o.NearMax {
			o.MaxMessageBytes = tp.MaxMessageBytes
		}
		if sp := split[tp.Name]; sp != nil {
			o.Skew, o.SkewOn, o.Concentrated, o.RuleBroken = sp.Skew, sp.SkewOn, sp.Concentrated, sp.RuleBroken
			o.Split = sp.Verdict.Verdict
		}
		if !only.keep(&o) || !splitKeeps(splitFilter, &o) {
			continue
		}
		// The blocks of the filter by idle time count what the other filters keep.
		for _, name := range readIdleNames {
			if o.readIdleFor(name, v.At) {
				idles[name]++
			}
		}
		if readIdle != "" && !o.readIdleFor(readIdle, v.At) {
			continue
		}
		// The topics that the filters keep, by nature, whichever nature is listed: the blocks of the nature say what each would give.
		natures[kind]++
		if nature != NatureAll && nature != NatureUser && kind != nature {
			continue
		}
		o.Nature = kind
		if nature == NatureUser && kind != NatureUser {
			// A technical topic is hidden, unless it is in trouble: that one stays listed, and says why.
			if problemsOf(&o) == 0 {
				hidden[kind]++
				continue
			}
			o.ShownForProblem = true
		}
		items = append(items, o)
	}
	// The retention of each topic is read when the page is made, unless the sort needs it for all of them.
	retentionOf := func(list []topicOut) {}
	if snap != nil && snap.Offsets != nil {
		retentionOf = func(list []topicOut) {
			data := c.retentionDataOf(r.Context(), v.Topology, snap)
			if data == nil {
				return
			}
			data.sizes = replicaSizesByTopic(v.Topology)
			byName := make(map[string]*source.Topic, len(list))
			for _, o := range list {
				byName[o.Name] = nil
			}
			for i := range v.Topology.Topics {
				if _, ok := byName[v.Topology.Topics[i].Name]; ok {
					byName[v.Topology.Topics[i].Name] = &v.Topology.Topics[i]
				}
			}
			for i := range list {
				if tp := byName[list[i].Name]; tp != nil {
					list[i].setRetention(c.effectiveRetentionWith(data, v.Topology, tp, snap))
				}
			}
		}
	}
	sorted := r.URL.Query().Get("sort")
	if sorted == "fill" || sorted == "kept" {
		retentionOf(items)
		retentionOf = func([]topicOut) {}
	}
	if err := sortList(items, r, "name", map[string]func(a, b *topicOut) int{
		"fill":       func(a, b *topicOut) int { return cmp.Compare(orZero(a.RetentionFill), orZero(b.RetentionFill)) },
		"kept":       func(a, b *topicOut) int { return cmp.Compare(orZero(a.RetentionKeptMs), orZero(b.RetentionKeptMs)) },
		"mean_size":  func(a, b *topicOut) int { return cmp.Compare(orZero(a.MeanSize), orZero(b.MeanSize)) },
		"bytes":      func(a, b *topicOut) int { return cmp.Compare(a.Bytes, b.Bytes) },
		"bytes_rate": func(a, b *topicOut) int { return cmp.Compare(orZero(a.BytesRate), orZero(b.BytesRate)) },
		"lag":        func(a, b *topicOut) int { return cmp.Compare(a.Lag, b.Lag) },
		"last_write": func(a, b *topicOut) int { return cmp.Compare(newestSortKey(a), newestSortKey(b)) },
		"last_read":  func(a, b *topicOut) int { return cmp.Compare(orZero(a.LastRead), orZero(b.LastRead)) },
		"messages":   func(a, b *topicOut) int { return cmp.Compare(orZero(a.MessagesApprox), orZero(b.MessagesApprox)) },
		"name":       func(a, b *topicOut) int { return cmp.Compare(a.Name, b.Name) },
		"partitions": func(a, b *topicOut) int { return cmp.Compare(a.Partitions, b.Partitions) },
		"rate":       func(a, b *topicOut) int { return cmp.Compare(orZero(a.Rate), orZero(b.Rate)) },
		"skew":       func(a, b *topicOut) int { return cmp.Compare(orZero(a.Skew), orZero(b.Skew)) },
		"read":       func(a, b *topicOut) int { return cmp.Compare(orZero(a.Read), orZero(b.Read)) },
		"readers":    func(a, b *topicOut) int { return cmp.Compare(a.Readers, b.Readers) },
		"problems": func(a, b *topicOut) int {
			return cmp.Compare(problemsOf(a), problemsOf(b))
		},
	}, map[string]func(*topicOut) bool{
		"last_write": func(o *topicOut) bool { return newestSortKey(o) == 0 },
		"last_read":  func(o *topicOut) bool { return o.LastRead == nil },
		"messages":   func(o *topicOut) bool { return o.MessagesApprox == nil },
		"bytes_rate": func(o *topicOut) bool { return o.BytesRate == nil },
		"fill":       func(o *topicOut) bool { return o.RetentionFill == nil },
		"kept":       func(o *topicOut) bool { return o.RetentionKeptMs == nil },
		"mean_size":  func(o *topicOut) bool { return o.MeanSize == nil },
		"skew":       func(o *topicOut) bool { return o.Skew == nil },
	}); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	page, err := api.Paginate(r, items)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	retentionOf(page.Items)
	api.WriteJSON(w, http.StatusOK, struct {
		At   int64 `json:"at"`
		Live bool  `json:"live"`
		// Hidden counts, by nature, the technical topics that the nature asked left out (those that pass the other filters).
		Hidden map[string]int `json:"hidden,omitempty"`
		// Natures counts the topics that the other filters keep, by nature, whichever nature is listed (the nature of the
		// topics is not one of the filters it answers): the filter by nature reads it from the list itself.
		Natures map[string]int `json:"natures,omitempty"`
		// ReadIdles counts, by idle time (24h, 7d, 15d), the topics that the other filters keep and that no group read for longer.
		ReadIdles map[string]int `json:"read_idles,omitempty"`
		api.Page[topicOut]
	}{v.At, v.Live, hidden, natures, idles, page})
}

// setRetention puts the verdict of the effective retention on a row of the list.
func (o *topicOut) setRetention(er *EffectiveRetention) {
	if er == nil {
		return
	}
	o.RetentionBy, o.RetentionKeptMs, o.RetentionFill = er.Verdict, er.MedianMs, er.FillMax
	if er.SetMs >= 0 && er.Verdict != RetUnknown {
		o.RetentionSetMs = &er.SetMs
	}
}

// problemsOf is what the sort by health counts of a topic: its partitions at fault, and a silent topic as one warning.
func problemsOf(t *topicOut) int {
	n := t.Offline + t.UnderReplicated + t.UnderMinISR
	if t.Silent {
		n++
	}
	return n
}

// partitionOut is one partition with its offsets when known.
type partitionOut struct {
	source.Partition
	Start *int64   `json:"start,omitempty"`
	End   *int64   `json:"end,omitempty"`
	Rate  *float64 `json:"rate,omitempty"`
	Size  int64    `json:"size,omitempty"`
	// Live only: when its end offset last rose (ms), as for a topic (topicOut).
	LastWrite     *int64 `json:"last_write,omitempty"`
	LastWriteOpen bool   `json:"last_write_open,omitempty"`
	NeverWritten  bool   `json:"never_written,omitempty"`
	// Live only: the largest timestamp of the partition (newest.go), absent when not read or when it has no message.
	Newest *partNewest `json:"newest,omitempty"`
	// Live only: the producers active within producer_window (idempotent and transactional
	// ones: Kafka tells no other), absent when the leader did not answer, and where the oldest
	// transaction still open began, whatever its age, absent when none is open.
	Producers     *int   `json:"producers,omitempty"`
	OpenTxnOffset *int64 `json:"open_txn_offset,omitempty"`
	// The eligible leader replicas (Kafka 4.x) and the last known ones, only when they were read
	// for the partition: a pointer, so that an empty list that was read is told (`[]`) and one that
	// was not is left out. Live only; source.Partition keeps them out of its own JSON.
	ELR          *[]int32 `json:"elr,omitempty"`
	LastKnownELR *[]int32 `json:"last_known_elr,omitempty"`
	// The preferred replica (the first of the replicas), only when the partition has a leader that is not it.
	Preferred *int32 `json:"preferred,omitempty"`
	// Live only: why the partition breaks the rule of the racks (`rack`, `host`, `lost`), absent when it holds it.
	Rule string `json:"rule,omitempty"`
}

// readIDs is the list of a field that is told only when it was read (not nil).
func readIDs(ids []int32) *[]int32 {
	if ids == nil {
		return nil
	}
	return &ids
}

func (h *handlers) topic(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	tp := v.Topology.Topic(r.PathValue("name"))
	if tp == nil {
		h.s.Fail(w, r, api.NotFound("unknown topic"))
		return
	}
	// Describe was lost (or the topic is gone: the answer 29 does not tell): nothing more is known of it, and no partition is invented.
	if tp.Undescribable {
		api.WriteJSON(w, http.StatusOK, struct {
			At            int64          `json:"at"`
			Live          bool           `json:"live"`
			Undescribable bool           `json:"undescribable"`
			Summary       topicOut       `json:"summary"`
			ID            string         `json:"id"`
			Partitions    []partitionOut `json:"partitions"`
			Groups        []string       `json:"groups"`
		}{v.At, v.Live, true, topicOut{Name: tp.Name, Internal: tp.Internal, Err: tp.Err}, tp.ID, []partitionOut{}, []string{}})
		return
	}
	var snap *collector.Snapshot
	if v.Live {
		snap = &v.Snapshot
	}
	sizes := map[int32]int64{}
	for _, rs := range v.Topology.ReplicaSizes {
		if rs.Topic == tp.Name {
			sizes[rs.Partition] += rs.Size
		}
	}
	// Without offsets in the reading, the stored series say where the partitions stand.
	var ends, starts map[string]int64
	if snap == nil || snap.Offsets == nil {
		keys := partitionKeys(tp)
		ends = h.pastValues(r.Context(), c, collector.KindEnd, keys, v.At)
		starts = h.pastValues(r.Context(), c, collector.KindStart, keys, v.At)
	}
	var writes map[int32]lastWrite
	if snap != nil && snap.Offsets != nil {
		var err error
		if writes, err = c.partitionWrites(r.Context(), tp, snap.Offsets); err != nil {
			c.log.Warn("topic: the last writes of the partitions could not be read", "cluster", c.Cfg.ID, "err", err)
		}
	}
	// The producers go through the cache of the flow: a topic shown within the minute is not asked
	// again. A topic too large for the flow's bound is not asked.
	var prods map[int32]source.PartitionProducers
	if v.Live && len(tp.Partitions) <= maxProducerPartitions {
		prods = c.producers.get(r.Context(), c.src, []string{tp.Name})[tp.Name]
	}
	// The rule of the racks is judged now, whatever the date (as the list does).
	broken := map[int32]string{}
	if v.Live {
		for _, b := range h.distributionAt(r, c, v, tp).RuleBroken {
			broken[b.Partition] = b.Why
		}
	}
	parts := make([]partitionOut, 0, len(tp.Partitions))
	for _, p := range tp.Partitions {
		po := partitionOut{Partition: p, Size: sizes[p.ID], ELR: readIDs(p.ELR), LastKnownELR: readIDs(p.LastKnownELR), Rule: broken[p.ID]}
		if p.Leader >= 0 && len(p.Replicas) > 0 && p.Leader != p.Replicas[0] {
			pr := p.Replicas[0]
			po.Preferred = &pr
		}
		if pp, ok := prods[p.ID]; ok && !pp.Unknown {
			n := len(pp.Active)
			po.Producers = &n
			if pp.OpenTxn >= 0 {
				po.OpenTxnOffset = &pp.OpenTxn
			}
		}
		po.LastWrite, po.LastWriteOpen, po.NeverWritten = writeFields(writes[p.ID])
		if v.Live {
			po.Newest = c.partNewestOf(tp.Name, p.ID, c.futureAhead())
		}
		if snap != nil && snap.Offsets != nil {
			if e, ok := snap.Offsets.End[tp.Name][p.ID]; ok {
				po.End = &e
			}
			if s, ok := snap.Offsets.Start[tp.Name][p.ID]; ok {
				po.Start = &s
			}
			if rt, ok := snap.Rate(tp.Name, p.ID); ok {
				po.Rate = &rt
			}
		} else {
			if e, ok := ends[source.PartitionKey(tp.Name, p.ID)]; ok {
				po.End = &e
			}
			if s, ok := starts[source.PartitionKey(tp.Name, p.ID)]; ok {
				po.Start = &s
			}
		}
		parts = append(parts, po)
	}
	// Groups reading this topic.
	var readers []string
	if snap != nil && snap.Offsets != nil {
		for g, topics := range snap.Offsets.Commits {
			if _, ok := topics[tp.Name]; ok {
				readers = append(readers, g)
			}
		}
	}
	for _, g := range v.Topology.Groups {
		for _, m := range g.Members {
			if _, ok := m.Assigned[tp.Name]; ok {
				readers = append(readers, g.Name)
				break
			}
		}
	}
	readers = uniq(readers)
	summary := summarizeTopic(tp, snap)
	summary.Compacted = hasCompaction(tp)
	if snap != nil && snap.Offsets != nil && !hasCompaction(tp) {
		if m, ok := meanSizeOf(tp, replicaSizes(v.Topology, map[string]bool{tp.Name: true}), snap.Offsets); ok {
			summary.BytesRate = bytesRate(summary.Rate, m)
		}
	}
	if snap != nil && snap.Offsets != nil && api.BoolParam(r, "activity", false) {
		if wr, werr := c.topicWrites(r.Context(), v.Topology, snap.Offsets); werr == nil {
			summary.Activity = c.topicActivity(wr[tp.Name])
		}
	}
	var retention *EffectiveRetention
	if snap != nil && snap.Offsets != nil {
		summary.Policy = cmp.Or(tp.CleanupPolicy, tp.Config["cleanup.policy"])
		var kept int64
		for _, p := range tp.Partitions {
			e, okE := snap.Offsets.End[tp.Name][p.ID]
			st, okS := snap.Offsets.Start[tp.Name][p.ID]
			if okE && okS {
				kept += e - st
			}
		}
		summary.MessagesApprox = &kept
		for _, po := range parts {
			if po.LastWrite != nil && (summary.LastWrite == nil || *po.LastWrite > *summary.LastWrite) {
				summary.LastWrite = po.LastWrite
				summary.LastWriteOpen = po.LastWriteOpen
			}
		}
		summary.NeverWritten = len(parts) > 0 && !slices.ContainsFunc(parts, func(po partitionOut) bool { return !po.NeverWritten })
		retention = c.effectiveRetentionOf(r.Context(), v.Topology, tp, snap)
		summary.setNewest(c, tp)
	}
	if c.coll != nil {
		to := v.At / 1000
		if snap != nil && snap.Offsets != nil {
			to = snap.Offsets.At / 1000
		}
		if rd, rerr := c.topicReadsAt(r.Context(), v.Topology, to, v.Live && snap != nil && snap.Offsets != nil); rerr == nil {
			summary.LastRead, summary.LastReadOpen, summary.LastReadGone = readFields(rd[tp.Name])
		} else {
			c.log.Warn("topic: the last read could not be read", "cluster", c.Cfg.ID, "err", rerr)
		}
	}
	declared := c.declaredTopics()
	summary.Nature, summary.DeclaredBy = declared.natureOf(tp), declared.declaredBy(tp.Name)
	summary.Team = h.reg.teamsNow().Topic(tp.Name)
	summary.Usual = c.usualFor(v).topic(tp.Name)
	// Live, the levels are the memo of the cycle: the input only serves the computation at a past date.
	var err error
	lv, live := c.liveLevels(v)
	if !live {
		in, err := c.input(r.Context(), v)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		if lv, err = c.levelsOf(r.Context(), v, in, nil); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	summary.Level = levelOfTopic(lv, tp.Name)
	if summary.Critical, err = h.isCritical(r, c.Cfg.ID, store.CriticalTopic, tp.Name); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	switch entry, err := h.s.Store().CatalogEntry(r.Context(), c.Cfg.ID, tp.Name); {
	case err == nil:
		summary.Description, summary.Tags = entry.Description, entry.Tags
	case !errors.Is(err, store.ErrNotFound):
		h.s.Fail(w, r, err)
		return
	}
	// The offsets are read apart from the topology: they have their own date, live only.
	var offsetsAt int64
	if snap != nil && snap.Offsets != nil {
		offsetsAt = snap.Offsets.At
	}
	var tour *tourOut
	if v.Live {
		tour = c.tourOut()
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At         int64             `json:"at"`
		Live       bool              `json:"live"`
		OffsetsAt  int64             `json:"offsets_at,omitempty"`
		Summary    topicOut          `json:"summary"`
		ID         string            `json:"id"`
		Config     map[string]string `json:"config,omitempty"`
		Partitions []partitionOut    `json:"partitions"`
		Groups     []string          `json:"groups"`
		// Retention is the effective retention (live only; absent when the series could not be read).
		Retention *EffectiveRetention `json:"retention,omitempty"`
		// Tour says how far the first reading of the largest timestamps goes, while it is not done (live only).
		Tour *tourOut `json:"tour,omitempty"`
	}{v.At, v.Live, offsetsAt, summary, tp.ID, tp.Config, parts, readers, retention, tour})
}

// pastValues reads the last stored value of every key of a kind at or before
// t (ms), the keys without one left out: fine where the fine retention still
// reaches t, coarse for what remains. A view at a date asks this once per kind
// for all its partitions: one key at a time, a group reading thousands of
// topics cost a hundred thousand queries per click on the band.
func (h *handlers) pastValues(ctx context.Context, c *Cluster, kind string, keys []string, tMs int64) map[string]int64 {
	t := tMs / 1000
	out := make(map[string]int64, len(keys))
	steps := []int32{collector.StepCoarse}
	if t >= h.reg.clk.Now().Add(-c.Cfg.Retention.Fine).Unix() {
		steps = []int32{collector.StepFine, collector.StepCoarse}
	}
	left := keys
	for _, step := range steps {
		if len(left) == 0 {
			break
		}
		got, err := c.coll.LastValues(ctx, kind, left, step, t-3600, t)
		if err != nil {
			continue
		}
		var missed []string
		for _, k := range left {
			if v, ok := got[k]; ok {
				out[k] = v
			} else {
				missed = append(missed, k)
			}
		}
		left = missed
	}
	return out
}

// partitionKeys names the partitions of a topic in the series.
func partitionKeys(tp *source.Topic) []string {
	keys := make([]string, len(tp.Partitions))
	for i, p := range tp.Partitions {
		keys[i] = source.PartitionKey(tp.Name, p.ID)
	}
	return keys
}

// splitKeeps applies the filter split of the list: under or over partitioned, concentrated, or breaking the rule of the racks.
func splitKeeps(filter string, o *topicOut) bool {
	switch filter {
	case "under", "over":
		return o.Split == filter
	case "concentrated":
		return o.Concentrated
	case "rule":
		return o.RuleBroken > 0
	}
	return true
}

// readIdleNames are the blocks of the filter by time since the last read, and their lengths.
var (
	readIdleNames = []string{"24h", "7d", "15d"}
	readIdleMs    = map[string]int64{"24h": 24 * 3600_000, "7d": 7 * 24 * 3600_000, "15d": 15 * 24 * 3600_000}
)

// readIdleFor says whether no group read the topic for longer than name, at now (ms): judged on the date of the last read, which for
// a read older than the data is the start of the data (the read is at least that old); without a date, a read older than the data
// counts for every block, a topic no group reads for none.
func (o *topicOut) readIdleFor(name string, now int64) bool {
	if o.LastRead == nil {
		return o.LastReadOpen
	}
	return now-*o.LastRead > readIdleMs[name]
}

// readFields spells a last read for the JSON of a topic.
func readFields(l lastRead) (at *int64, open, gone bool) {
	if l.At != 0 && !l.None {
		at = &l.At
	}
	return at, l.Open, l.Gone
}

// messagesKept is what the logs keep of a topic: the ends minus the starts added up; nil when a partition lacks one.
func messagesKept(tp *source.Topic, off *source.OffsetsSample) *int64 {
	var kept int64
	for _, p := range tp.Partitions {
		e, okE := off.End[tp.Name][p.ID]
		st, okS := off.Start[tp.Name][p.ID]
		if !okE || !okS {
			return nil
		}
		kept += e - st
	}
	return &kept
}
