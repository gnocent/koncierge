package clusters

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/masking"
	"koncierge/internal/offsets"
	"koncierge/internal/replay"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The replay of a topic: a range of its messages produced again on a topic of the
// same cluster, itself or another, or on a topic of another cluster of the configuration
// (target_cluster). The plan reads the range to count it; the execution leaves a job, which
// the runner of the cluster of the source carries out.

const (
	// replayScanBudget bounds the reading that counts a range. A range that cannot
	// be counted within it is too wide to be replayed on faith: the plan is blocked.
	// It stays under the budget of an action as a whole, which the execution spends
	// again to check the plan.
	replayScanBudget = 20 * time.Second
	// replayScanners is how many partitions the plan reads at once: each read has
	// its own connection, and a topic of many partitions would not be counted in
	// time one after the other.
	replayScanners = 4
)

// replayBound is a bound of the range: none, an offset the same for every
// partition, or a date.
type replayBound struct {
	mode string // "", offset or date
	n    int64
}

func parseReplayBound(name, text string) (replayBound, error) {
	if text == "" {
		return replayBound{}, nil
	}
	mode, digits := "offset", text
	if ms, ok := strings.CutPrefix(text, "date:"); ok {
		mode, digits = "date", ms
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || n < 0 {
		return replayBound{}, api.BadRequest(name + " is an offset or date:<ms>")
	}
	return replayBound{mode: mode, n: n}, nil
}

// replayRow is one partition of a replay: the range it reads, the end of its log,
// and what the filters let through of it.
type replayRow struct {
	Partition int32 `json:"partition"`
	// From is the first offset of the range, Until the offset it stops before, End
	// where the log is readable up to when the plan read it: its last stable offset,
	// before the first transaction still open.
	From     int64 `json:"from"`
	Until    int64 `json:"until"`
	End      int64 `json:"end"`
	Messages int64 `json:"messages"`
	Bytes    int64 `json:"bytes"`

	low        int64  // the start of the log, which a range that follows it does not fix
	open       bool   // a transaction is still open past End: the log goes on beyond it
	incomplete bool   // the read did not finish, in time or on a silence, before Until
	undecided  string // why a filter could not tell for a message (the registry did not answer)
}

// replayView is what a replay does.
type replayView struct {
	Source string `json:"source"`
	Target string `json:"target"`
	// TargetCluster is the cluster that Target is on, when it is not the one of the source.
	TargetCluster string `json:"target_cluster,omitempty"`
	// Keep says that each message goes to the partition it came from, the two
	// topics having as many.
	Keep             bool   `json:"keep_partitions"`
	SourcePartitions int    `json:"source_partitions"`
	TargetPartitions int    `json:"target_partitions"`
	Key              string `json:"key,omitempty"`
	Value            string `json:"value,omitempty"`
	// Partitions are those chosen, with what the filters let through; Messages
	// and Bytes add them up. When the bound is passed, they count what was read
	// before it was.
	Partitions []replayRow `json:"partitions"`
	Messages   int64       `json:"messages"`
	Bytes      int64       `json:"bytes"`
	Limit      int         `json:"limit"`
	// Rate is the most messages per second the replay produces, 0 for no brake; it is a
	// ceiling, not a promise.
	Rate int `json:"rate,omitempty"`
	// Groups are those that read the target.
	Groups []string `json:"groups"`
	// Masked says that the filters were judged on the masked messages (and will be): the
	// caller does not read the masked fields of this topic in the clear. The copy is not masked.
	Masked bool `json:"masked,omitempty"`
}

// foldField lower-cases the name of a header field: header names have no case.
func foldField(f string) string {
	if strings.HasPrefix(f, "headers.") {
		return strings.ToLower(f)
	}
	return f
}

// uncoveredFields lists the fields that the source masks and that the target does not mask by the
// same method (a rule on value does not cover value.email).
func uncoveredFields(src, dst *masking.Plan) []string {
	have := map[[2]string]bool{}
	for _, a := range dst.Rules() {
		have[[2]string{foldField(a.Field), a.Method}] = true
	}
	var out []string
	for _, a := range src.Rules() {
		if a.Method != "none" && !have[[2]string{foldField(a.Field), a.Method}] && !slices.Contains(out, a.Field) {
			out = append(out, a.Field)
		}
	}
	return out
}

// maxReplayRate is the most messages per second that a replay may be asked for.
const maxReplayRate = 100_000

func clamp(n, low, high int64) int64 { return min(max(n, low), high) }

// planReplay plans a replay. mv is the masking of the topic for the one who acts, nil when
// the filters see the messages in the clear: the count, and then the job, judge them masked. tmask is
// the masking of the target topic: the copy is not masked, so a target that does not hide what the
// source hides would give the clear value to whoever reads the target.
func planReplay(ctx context.Context, c *Cluster, topo *source.Topology, b actionBody, mv *maskView, tmask *masking.Plan) (*prepared, error) {
	tp, err := existing(topo, b.Topic)
	if err != nil {
		return nil, err
	}
	if b.Target == "" {
		return nil, api.BadRequest("target is required: the topic that receives the messages")
	}
	start, err := parseReplayBound("start", b.Start)
	if err != nil {
		return nil, err
	}
	end, err := parseReplayBound("end", b.End)
	if err != nil {
		return nil, err
	}
	limit := c.Cfg.Actions.Guardrails.ReplayLimit()
	if b.Rate < 0 || b.Rate > maxReplayRate {
		return nil, api.BadRequest(fmt.Sprintf("rate: expected a number of messages per second from 0 (no brake) to %d", maxReplayRate))
	}
	wantKey, wantValue := strings.ToLower(b.Key), strings.ToLower(b.Value)

	// Typing the name of the target again is what confirms it.
	p := &prepared{plan: planOut{Target: b.Topic, Destructive: true, Confirm: b.Target}, quiet: true}
	block := func(code, detail string) { p.plan.Blockers = append(p.plan.Blockers, note{Code: code, Detail: detail}) }
	warn := func(code, detail string) { p.plan.Warnings = append(p.plan.Warnings, note{Code: code, Detail: detail}) }

	// The cluster written to: this one, or another of which only the target topic is read, never its
	// whole topology.
	dst, target := c, topo.Topic(b.Target)
	if b.to != nil {
		dst = b.to
		var err error
		if target, err = dst.src.Topic(ctx, b.Target); err != nil {
			return nil, api.Error(http.StatusBadGateway, "cluster_unreachable", dst.Cfg.ID+": "+err.Error())
		}
	}
	switch {
	case target == nil:
		block("target_unknown", b.Target)
	case target.Internal:
		block("replay_target_internal", b.Target)
	}
	if tp.Internal {
		block("replay_source_internal", b.Topic)
	}
	if mv != nil {
		if bare := uncoveredFields(mv.plan, tmask); len(bare) > 0 {
			block("replay_target_not_masked", strings.Join(bare, ", "))
		}
	}
	// Writing to another cluster is writing messages there: the door of message.produce is the one to open.
	if b.to != nil && !dst.Cfg.Actions.Produce {
		block("produce_actions_disabled", dst.Cfg.ID)
	}
	// A partition that has no leader holds the replay up for good.
	if target != nil {
		var offline []string
		for _, part := range target.Partitions {
			if part.Leader < 0 {
				offline = append(offline, strconv.Itoa(int(part.ID)))
			}
		}
		if len(offline) > 0 {
			block("replay_target_offline", firstFive(offline))
		}
	}
	if job, err := c.replays.Active(ctx); err != nil {
		return nil, err
	} else if job != nil {
		block("replay_running", strconv.FormatInt(job.ID, 10))
	}

	// The partitions: those named, else all.
	known := make(map[int32]bool, len(tp.Partitions))
	for _, part := range tp.Partitions {
		known[part.ID] = true
	}
	ids := slices.Clone(b.Only)
	if len(ids) == 0 {
		ids = slices.Collect(maps.Keys(known))
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	chosen := ids[:0:0]
	for _, id := range ids {
		if !known[id] {
			block("unknown_partition", strconv.Itoa(int(id)))
			continue
		}
		chosen = append(chosen, id)
	}

	// A target kept by compaction keeps the last message of each key: the replay
	// replaces some, and the order of the others no longer says what happened.
	if target != nil {
		entries, err := dst.src.TopicConfig(ctx, b.Target)
		if err != nil {
			return nil, configReadError(b.Target, err)
		}
		for _, e := range entries {
			if e.Key == "cleanup.policy" && strings.Contains(e.Value, "compact") {
				warn("replay_target_compacted", e.Value)
			}
		}
	}

	sample, err := c.src.Offsets(ctx, []string{b.Topic}, []string{})
	if err != nil {
		return nil, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error())
	}
	// A replay reads what a consumer in read_committed reads: the messages of an aborted
	// transaction are left out, and the range stops at the last stable offset, before the
	// first transaction still open. The sample says where the log ends, to tell the
	// partitions where the two differ.
	starts, stable, err := c.src.StableOffsets(ctx, b.Topic)
	if err != nil {
		return nil, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error())
	}
	// The partitions whose start or end did not come cannot be counted: their
	// bounds would pass for 0.
	var parts []offsets.Partition
	read := make(map[int32]offsets.Partition, len(chosen))
	open := map[int32]bool{}
	for _, id := range chosen {
		lo, okLo := starts[id]
		hi, okHi := stable[id]
		if okLo && okHi {
			part := offsets.Partition{Topic: b.Topic, Partition: id, Start: lo, End: hi}
			parts, read[id] = append(parts, part), part
			if end, ok := sample.End[b.Topic][id]; ok && hi < end {
				open[id] = true
			}
		}
	}
	var datedStart, datedEnd map[string]map[int32]int64
	if start.mode == "date" {
		if datedStart, err = offsetsAfter(ctx, c.src, parts, start.n); err != nil {
			return nil, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error())
		}
	}
	if end.mode == "date" {
		if datedEnd, err = offsetsAfter(ctx, c.src, parts, end.n); err != nil {
			return nil, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error())
		}
	}

	// The range of each partition, which stops where the log stands now: a message
	// written meanwhile, by the replay itself on its own topic included, is not in it.
	var unread []string
	rows := make([]replayRow, 0, len(chosen))
	for _, id := range chosen {
		part, ok := read[id]
		if !ok {
			unread = append(unread, strconv.Itoa(int(id)))
			continue
		}
		lo, hi := part.Start, part.End
		from, until := lo, hi
		switch {
		case start.mode == "offset":
			from = clamp(start.n, lo, hi)
		case start.mode == "date":
			o, ok := datedStart[b.Topic][id]
			if !ok {
				unread = append(unread, strconv.Itoa(int(id)))
				continue
			}
			from = clamp(o, lo, hi)
		}
		switch {
		case end.mode == "offset":
			until = clamp(end.n, lo, hi)
		case end.mode == "date":
			o, ok := datedEnd[b.Topic][id]
			if !ok {
				unread = append(unread, strconv.Itoa(int(id)))
				continue
			}
			until = clamp(o, lo, hi)
		}
		rows = append(rows, replayRow{Partition: id, From: from, Until: max(until, from), End: hi, low: lo, open: open[id] && max(until, from) == hi})
	}
	if len(unread) > 0 {
		block("offsets_unread", firstFive(unread))
	}

	keep := target != nil && len(target.Partitions) == len(tp.Partitions)
	view := replayView{
		Source: b.Topic, Target: b.Target, TargetCluster: b.TargetCluster, Keep: keep, SourcePartitions: len(tp.Partitions), TargetPartitions: 0,
		Key: b.Key, Value: b.Value, Limit: limit, Rate: int(b.Rate), Groups: []string{}, Masked: mv.applied(),
	}
	if target != nil {
		view.TargetPartitions = len(target.Partitions)
		if !keep {
			warn("replay_partitions_differ", fmt.Sprintf("%d → %d", len(tp.Partitions), len(target.Partitions)))
		}
	}
	if b.Target == b.Topic && b.to == nil {
		warn("replay_same_topic", b.Topic)
	}
	if b.to != nil && registriesDiffer(c, dst) {
		// The bytes are copied as they are: an id of schema in them means what the registry of the
		// source says, which the registry of the target may say otherwise. The detail is the target cluster, and
		// says the case when only one of the two clusters has a registry (":one_side"), and Side which one has none:
		// the screen words the three cases apart.
		detail, side := dst.Cfg.ID, ""
		switch {
		case len(registryAddresses(dst)) == 0:
			detail, side = detail+":one_side", "target"
		case len(registryAddresses(c)) == 0:
			detail, side = detail+":one_side", "source"
		}
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "schema_ids_untranslated", Detail: detail, Side: side})
	}

	// Counted, so that the preview says how many messages, and how many bytes,
	// come out of the filters; not before the plan is otherwise sound.
	if len(p.plan.Blockers) == 0 {
		res, err := countReplay(ctx, c, b.Topic, rows, wantKey, wantValue, limit, mv)
		if errors.Is(err, kerr.TopicAuthorizationFailed) {
			// Found on a real Kafka: the cluster answers, it is the account that may not read the source.
			return nil, api.Error(http.StatusBadGateway, "kafka_denied", "Kafka refuses the account of Koncierge the right to read "+b.Topic+" (Read on the topic): "+err.Error())
		}
		if err != nil {
			return nil, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error())
		}
		for _, row := range rows {
			view.Messages += row.Messages
			view.Bytes += row.Bytes
		}
		switch {
		case res.exceeded:
			block("replay_too_large", strconv.Itoa(limit))
		case res.undecided != "":
			block("replay_undecodable", res.undecided)
		case len(res.incomplete) > 0:
			block("replay_incomplete", firstFive(res.incomplete))
		case view.Messages == 0:
			block("replay_empty", "")
		}
		// The range stops before a transaction that is still open: what it writes
		// afterwards, if it commits, is not in this replay.
		var pending []string
		for _, row := range rows {
			if row.open {
				pending = append(pending, strconv.Itoa(int(row.Partition)))
			}
		}
		if len(pending) > 0 && !res.exceeded {
			warn("replay_open_transaction", firstFive(pending))
		}
	}
	view.Partitions = rows

	// The groups that read the target will read what comes: they have a position on
	// it, or members that are assigned some of it, as last read.
	// Of the target cluster, as it was last read: its topology is not read for this.
	readers := map[string]bool{}
	groups := topo.Groups
	if b.to != nil {
		groups = nil
		if t := dst.coll.Latest().Topology; t != nil {
			groups = t.Groups
		}
	}
	if s := dst.coll.Latest().Offsets; s != nil {
		for group, topics := range s.Commits {
			if _, ok := topics[b.Target]; ok {
				readers[group] = true
			}
		}
	}
	for _, g := range groups {
		for _, m := range g.Members {
			if _, ok := m.Assigned[b.Target]; ok {
				readers[g.Name] = true
			}
		}
	}
	view.Groups = slices.Sorted(maps.Keys(readers))
	if len(view.Groups) > 0 {
		warn("replay_groups_read", firstFive(view.Groups))
	}

	p.plan.After = view
	// What the plan depends on: both topics (their identifiers, so that one made
	// again under the same name is another), the partitions, and where each range
	// stops, unless it follows the log, which moves under traffic; the bounds that
	// follow it are fixed when the job starts.
	type stop struct {
		Partition   int32
		From, Until int64
	}
	stops := make([]stop, len(rows))
	items := make([]store.ReplayItem, 0, len(rows))
	for i, row := range rows {
		stops[i] = stop{row.Partition, row.From, row.Until}
		if row.From == row.low {
			stops[i].From = -1
		}
		if row.Until == row.End {
			stops[i].Until = -1
		}
		if row.Messages > 0 {
			items = append(items, store.ReplayItem{Partition: row.Partition, From: row.From, Until: row.Until, Messages: row.Messages, Bytes: row.Bytes})
		}
	}
	targetID := ""
	if target != nil {
		targetID = target.ID
	}
	p.basis = struct {
		Source, Target string
		Keep           bool
		Stops          []stop
	}{tp.ID, targetID, keep, stops}
	if b.to != nil {
		p.extra = map[string]any{"target_cluster": b.TargetCluster}
	}
	spec := store.ReplaySpec{Key: wantKey, Value: wantValue, Keep: keep, Limit: limit, Rate: int(b.Rate), Masked: mv.applied()}
	p.run = func(ctx context.Context) (any, error) {
		id, err := c.replays.Start(ctx, store.ReplayJob{Actor: b.actor, Source: b.Topic, Target: b.Target, TargetCluster: b.TargetCluster, Spec: spec}, items)
		if err != nil {
			return nil, err
		}
		return map[string]any{"replay": id}, nil
	}
	return p, nil
}

// replayCount is how the reading of the ranges ended.
type replayCount struct {
	// exceeded says that the filters let more than the bound through.
	exceeded bool
	// incomplete lists the partitions that were not read to the end of their range:
	// the time was spent, or the read went quiet. A silence is never an end.
	incomplete []string
	// undecided is why a filter could not tell for a message, when the registry that
	// decodes did not answer; the count cannot be given then.
	undecided string
}

// countReplay reads the range of each partition, a few at once, and counts the
// messages that pass the filters and their bytes in its rows. It stops as soon as
// the count passes limit, or when its time is spent.
func countReplay(ctx context.Context, c *Cluster, topic string, rows []replayRow, wantKey, wantValue string, limit int, mv *maskView) (replayCount, error) {
	ctx, cancel := context.WithTimeout(ctx, replayScanBudget)
	defer cancel()
	// The reads end together when the bound is passed: nothing more is worth counting.
	stop, halt := context.WithCancel(ctx)
	defer halt()
	var (
		total    atomic.Int64
		exceeded atomic.Bool
		wg       sync.WaitGroup
		mu       sync.Mutex
		failure  error
	)
	slots := make(chan struct{}, replayScanners)
	for i := range rows {
		row := &rows[i]
		if row.From >= row.Until {
			continue
		}
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			err := c.src.ScanCommitted(stop, topic, row.Partition, row.From, func(rec source.Record) bool {
				if rec.Offset >= row.Until {
					return false
				}
				if rec.Control {
					return true // the marker of a transaction holds no message
				}
				pass, err := c.judge(stop, topic, rec, wantKey, wantValue, mv)
				if err != nil {
					row.undecided = err.Error()
					return false
				}
				if !pass {
					return true
				}
				row.Messages++
				row.Bytes += replay.SizeOf(rec)
				if total.Add(1) > int64(limit) {
					exceeded.Store(true)
					halt()
					return false
				}
				return true
			})
			switch {
			case exceeded.Load():
			case row.undecided != "":
				// The read was stopped here: the count of the partition is short.
			case err == nil:
			case errors.Is(err, kafkaclient.ErrScanIdle), stop.Err() != nil:
				row.incomplete = true
			default:
				mu.Lock()
				failure = errors.Join(failure, fmt.Errorf("partition %d: %w", row.Partition, err))
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if failure != nil {
		return replayCount{}, failure
	}
	out := replayCount{exceeded: exceeded.Load()}
	for _, row := range rows {
		if row.incomplete {
			out.incomplete = append(out.incomplete, strconv.Itoa(int(row.Partition)))
		}
		if row.undecided != "" && out.undecided == "" {
			out.undecided = row.undecided
		}
	}
	return out, nil
}

// registryAddresses is the Schema Registry that a cluster reads, as the set of its addresses: none
// when it declares none. A simulated registry is the cluster's own.
func registryAddresses(c *Cluster) []string {
	sr := c.Cfg.SchemaRegistry
	switch {
	case sr == nil:
		return nil
	case sr.Sim:
		return []string{"sim:" + c.Cfg.ID}
	}
	out := make([]string, len(sr.URLs))
	for i, u := range sr.URLs {
		out[i] = strings.TrimRight(u, "/")
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// registriesDiffer says that two clusters may not give the same meaning to an id of schema: the sets
// of their registry addresses differ, or only one of them has a registry. Two without any differ
// from nothing.
func registriesDiffer(a, b *Cluster) bool {
	ra, rb := registryAddresses(a), registryAddresses(b)
	return (len(ra) > 0 || len(rb) > 0) && !slices.Equal(ra, rb)
}

// openTo gives the cluster of the id for a replay that writes to it: configured, started, open to
// actions, and operated by the caller (the role of an operator, on it, is what writing there asks).
func (h *handlers) openTo(r *http.Request, id string) (*Cluster, bool) {
	if h.s.User(r).RoleOn(id) != auth.RoleOperator {
		return nil, false
	}
	to, err := h.reg.openCluster(id)
	return to, err == nil
}

// replayTo resolves the cluster that a topic.replay of the cluster c writes to, when it names one
// other than c (the cluster of the source is the same cluster: it is left out). A cluster that does
// not exist, that is closed to actions, that did not start, or that the caller does not operate,
// answers as a cluster that does not exist, whichever it is: the answer does not tell that it is there.
func (h *handlers) replayTo(w http.ResponseWriter, r *http.Request, c *Cluster, b *actionBody) bool {
	if b.Kind != actTopicReplay {
		return true
	}
	if b.TargetCluster == c.Cfg.ID {
		b.TargetCluster = ""
	}
	b.to = nil
	if b.TargetCluster == "" {
		return true
	}
	to, ok := h.openTo(r, b.TargetCluster)
	if !ok {
		h.s.Fail(w, r, api.NotFound("unknown cluster"))
		return false
	}
	b.to = to
	return true
}
