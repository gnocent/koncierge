package clusters

import (
	"cmp"
	"context"
	"maps"
	"net/http"
	"slices"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

// readerPositions is where a reader stands on each partition of the topic, in the order of the
// partitions of the answer.
type readerPositions struct {
	// AgeS is the age in seconds of the oldest message not read: 0 when nothing waits, null when
	// messages wait and nothing dates them, or without a position.
	// Beyond readerBands partitions, the ages alone, the oldest first, folded into that many bands.
	AgeS []*int64 `json:"age_s"`
	Lag  []*int64 `json:"lag,omitempty"`
	// Lost is left out when the retention took nothing, or the starts of the logs are not read.
	Lost []*int64 `json:"lost,omitempty"`
	// Open lists the partitions whose age is only a lower bound, PastEnd those committed past the end.
	Open    []int32 `json:"open,omitempty"`
	PastEnd []int32 `json:"past_end,omitempty"`
}

type topicReaderOut struct {
	diag.TopicReader
	// Hosts counts the machines of the members, OtherTopics the other topics the group reads.
	Hosts       int    `json:"hosts"`
	Team        string `json:"team,omitempty"`
	OtherTopics int    `json:"other_topics"`
	Type        string `json:"type,omitempty"`

	Positions *readerPositions `json:"positions,omitempty"`
	Undated   int              `json:"undated"`
	GapMs     *int64           `json:"gap_ms,omitempty"`
	// Far names the worst of the partitions that trail the others, FarTotal counts them all.
	Far      []farPartition `json:"far,omitempty"`
	FarTotal int            `json:"far_total,omitempty"`
	// LastAdvance is when a commit of this group last moved forward on this topic, Unix ms; live only, absent when not seen.
	LastAdvance *int64 `json:"last_advance,omitempty"`
	// LostMessages is nil when not known, RetentionLeft when nothing waits or at a date.
	LostMessages  *int64                 `json:"lost_messages,omitempty"`
	RetentionLeft *diag.RetentionLeftOut `json:"retention_left,omitempty"`
	// NoPositions says why Positions is missing.
	NoPositions string `json:"no_positions,omitempty"`
}

type farPartition struct {
	Partition int32  `json:"partition"`
	AgeMs     int64  `json:"age_ms"`
	Lag       *int64 `json:"lag,omitempty"`
}

// Why a reader has no positions.
const (
	positionsCut       = "cut"
	positionsLagUnread = "lag_unread"
	positionsNone      = "none"
	// At a date: the positions are no longer kept, or too many readers come before this one.
	positionsNotKept = "not_kept"
	positionsPastCut = "past_cut"
)

const (
	// Beyond these, the answer weighs too much for what a screen can draw.
	readerBands    = 64
	readerDetailed = 48
	farNamed       = 8
	farGapMs       = 600_000
	// From this age a reader is late, as on the list of the groups.
	lateAgeS = 60
)

type topicReadersOut struct {
	At         int64    `json:"at"`
	Live       bool     `json:"live"`
	Produced   *float64 `json:"produced,omitempty"`
	Partitions []int32  `json:"partitions,omitempty"`
	Bands      int      `json:"bands,omitempty"`
	// SpreadMs is the oldest age of a reader less the newest, UndatedReaders those left out of it for want of a date.
	SpreadMs       *int64           `json:"spread_ms,omitempty"`
	UndatedReaders int              `json:"undated_readers"`
	Items          []topicReaderOut `json:"items"`
}

// An open age below this says nothing: it is only how long the topic has been watched.
const openAgeFloorMs = 60_000

// datedPositions dates the positions held by a group on the partitions parts, at the reading read
// (ms). undated counts the partitions with messages waiting and no known age; gap is the oldest
// known age less the newest, in ms, nil under two of them, with an undated one, or when the oldest is
// only a lower bound.
func datedPositions(parts []int32, held []positionOut, dates map[int32]collector.Bracket, read int64) (pos *readerPositions, undated int, gap *int64) {
	by := make(map[int32]positionOut, len(held))
	for _, po := range held {
		by[po.Partition] = po
	}
	pos = &readerPositions{AgeS: make([]*int64, len(parts)), Lag: make([]*int64, len(parts))}
	lost, anyLost := make([]*int64, len(parts)), false
	var known, oldest, newest int64
	oldestOpen := false
	for i, p := range parts {
		po, ok := by[p]
		if !ok {
			continue
		}
		pos.Lag[i], lost[i] = po.Lag, po.Lost
		anyLost = anyLost || po.Lost != nil && *po.Lost > 0
		if po.BeyondEnd > 0 {
			pos.PastEnd = append(pos.PastEnd, p)
		}
		if po.Lag == nil {
			continue
		}
		var age int64
		open := false
		if *po.Lag > 0 {
			b, dated := dates[p]
			ms := max(read-b.At, 0)
			if !dated || b.Open && ms < openAgeFloorMs {
				undated++
				continue
			}
			// Whole seconds, and at least 1 for a late message, as 0 says up to date.
			age, open = max(ms/1000, 1), b.Open
		}
		pos.AgeS[i] = &age
		if open {
			pos.Open = append(pos.Open, p)
		}
		if known == 0 || age > oldest {
			oldest, oldestOpen = age, open
		} else if age == oldest {
			oldestOpen = oldestOpen || open
		}
		if known == 0 || age < newest {
			newest = age
		}
		known++
	}
	if anyLost {
		pos.Lost = lost
	}
	if known > 1 && !oldestOpen && undated == 0 {
		ms := (oldest - newest) * 1000
		gap = &ms
	}
	return pos, undated, gap
}

// readerRetention is the time the retention leaves one reader on the topic. A stopped reader keeps
// losing what it has not read, however long ago it was set aside.
func readerRetention(l diag.GroupLag, undated int) *diag.RetentionLeftOut {
	l.Abandoned = false
	left := diag.RetentionLeft([]diag.GroupLag{l})
	// The age of the pair leaves the undated partitions out: the time left may be shorter still.
	if undated > 0 && left != nil && left.Ms != nil {
		left = &diag.RetentionLeftOut{Reason: diag.RetentionAgeUnknown, Topic: l.Topic}
	}
	return left
}

// lostFrom is when a reader that has lost messages lost the first one, at the reading read (ms): its oldest position
// passed the retention then. nil when that age does not say it.
func lostFrom(l diag.GroupLag, undated int, read int64) *int64 {
	// The size or the compaction may have taken messages before their age; an age that is a lower bound, or a
	// partition without one, would put the loss too late to be said "at the earliest".
	if l.Retention <= 0 || l.Compacted || l.BytesToo || undated > 0 || l.Behind == nil || l.Behind.Open {
		return nil
	}
	// The upper bound of the age, not its estimate: the date is said "at the earliest".
	past := l.Behind.Hi - l.Retention
	if past <= 0 {
		return nil // younger than the retention: something else took it
	}
	from := read - past
	return &from
}

// worstAge is the age in seconds of the oldest message a reader has not read, -1 when nothing dates it.
func worstAge(r *topicReaderOut) int64 {
	worst := int64(-1)
	if r.Positions == nil {
		if r.Delay != nil {
			worst = int64(*r.Delay)
		}
		return worst
	}
	for _, age := range r.Positions.AgeS {
		if age != nil {
			worst = max(worst, *age)
		}
	}
	return worst
}

// unmeasuredReader says that nothing tells how late a reader is: partitions without a date while the dated
// ones are not late, or nothing dated at all.
func unmeasuredReader(r *topicReaderOut) bool {
	age := worstAge(r)
	return r.Undated > 0 && age < lateAgeS || age < 0 && (r.Lag == nil || *r.Lag > 0)
}

// openAge says that the age of a reader is only a lower bound.
func openAge(r *topicReaderOut, parts []int32) bool {
	if r.Undated > 0 {
		return true
	}
	if r.Positions == nil {
		return r.Behind != nil && r.Behind.Open
	}
	age := worstAge(r)
	for i, a := range r.Positions.AgeS {
		if a != nil && *a == age && slices.Contains(r.Positions.Open, parts[i]) {
			return true
		}
	}
	return false
}

// readerSpread is the gap in ms between the most late reader and the least late one, share groups left
// out, and the number of the readers not measured. It is nil under two dated readers, or when the
// least late is only a lower bound; when the most late is one, the gap is a minimum.
func readerSpread(items []topicReaderOut, parts []int32) (*int64, int) {
	var oldest, newest int64
	dated, undated, newestOpen := 0, 0, false
	for i := range items {
		r := &items[i]
		if r.Type == "share" {
			continue
		}
		if unmeasuredReader(r) {
			undated++
			continue
		}
		// Nothing waiting is an age of 0, with or without positions.
		age := max(worstAge(r), 0)
		open := openAge(r, parts)
		if dated == 0 || age > oldest {
			oldest = age
		}
		switch {
		case dated == 0 || age < newest:
			newest, newestOpen = age, open
		case age == newest:
			newestOpen = newestOpen || open
		}
		dated++
	}
	if dated < 2 || newestOpen {
		return nil, undated
	}
	ms := (oldest - newest) * 1000
	return &ms, undated
}

// readerRank orders the readers as the screen lists them: those that lose messages, the late ones
// that read, the stopped ones, those not measured, those up to date.
func readerRank(r *topicReaderOut) int {
	lost := r.Lost || r.Positions != nil && slices.ContainsFunc(r.Positions.Lost, func(n *int64) bool { return n != nil && *n > 0 })
	waiting := r.Lag != nil && *r.Lag > 0
	stopped := r.Members == 0
	if r.Coordination == "manual" {
		stopped = r.Active == "inactive"
	}
	age := worstAge(r)
	switch {
	case lost:
		return 0
	case stopped && waiting:
		return 2
	case age >= lateAgeS:
		return 1
	case r.Lag == nil || unmeasuredReader(r):
		return 3
	}
	return 4
}

func compareReaders(a, b topicReaderOut) int {
	lag := func(r topicReaderOut) int64 {
		if r.Lag == nil {
			return 0
		}
		return *r.Lag
	}
	return cmp.Or(cmp.Compare(readerRank(&a), readerRank(&b)), cmp.Compare(worstAge(&b), worstAge(&a)), cmp.Compare(lag(b), lag(a)), cmp.Compare(a.Group, b.Group))
}

// bandAges sorts the known ages, the oldest first, and keeps the worst of each of at most
// readerBands slices of them.
func bandAges(list []*int64) []*int64 {
	known := []*int64{}
	for _, age := range list {
		if age != nil {
			known = append(known, age)
		}
	}
	slices.SortFunc(known, func(a, b *int64) int { return cmp.Compare(*b, *a) })
	if len(known) <= readerBands {
		return known
	}
	out := make([]*int64, readerBands)
	for i := range out {
		out[i] = known[i*len(known)/readerBands]
	}
	return out
}

// farPartitions gives the partitions more than half as old as the worst one, when they are few and
// the gap between the partitions is worth telling.
func farPartitions(parts []int32, pos *readerPositions, gap *int64) ([]farPartition, int) {
	if gap == nil || *gap <= farGapMs {
		return nil, 0
	}
	var worst int64
	for _, age := range pos.AgeS {
		if age != nil {
			worst = max(worst, *age)
		}
	}
	var far []farPartition
	for i, age := range pos.AgeS {
		if age != nil && *age*2 > worst {
			far = append(far, farPartition{Partition: parts[i], AgeMs: *age * 1000, Lag: pos.Lag[i]})
		}
	}
	total := len(far)
	if total*3 > len(parts) {
		return nil, 0
	}
	slices.SortStableFunc(far, func(a, b farPartition) int { return cmp.Compare(b.AgeMs, a.AgeMs) })
	return far[:min(total, farNamed)], total
}

// topicReaders is what the screen of the readers of a topic draws, in one answer, in the order of
// the screen.
func (h *handlers) topicReaders(w http.ResponseWriter, r *http.Request, c *Cluster, v *view, in diag.Input, tp *source.Topic) {
	ctx := r.Context()
	out := topicReadersOut{At: v.At, Live: v.Live, Items: []topicReaderOut{}}
	if rate, ok := in.Rates[tp.Name]; ok && !in.RateUnknown[tp.Name] {
		out.Produced = &rate
	}
	parts := make([]int32, len(tp.Partitions))
	for i, p := range tp.Partitions {
		parts[i] = p.ID
	}
	slices.Sort(parts)
	for _, r := range diag.TopicReaders(in, tp.Name) {
		item := topicReaderOut{TopicReader: r}
		g := v.Topology.Group(r.Group)
		if g == nil {
			g = &source.Group{Name: r.Group}
		}
		if g.Type == "share" {
			item.Type = g.Type
		}
		hosts := map[string]bool{}
		for _, m := range g.Members {
			hosts[m.ClientHost] = true
		}
		item.Hosts, item.Team = len(hosts), h.reg.teamsNow().Group(r.Group)
		for _, l := range in.Lags {
			if l.Group == r.Group && l.Topic != tp.Name {
				item.OtherTopics++
			}
		}
		pair := slices.IndexFunc(in.Lags, func(l diag.GroupLag) bool { return l.Group == r.Group && l.Topic == tp.Name })
		if pair >= 0 && in.Lags[pair].LostKnown {
			item.LostMessages = &in.Lags[pair].LostMessages
		}
		if v.Live {
			for ref, at := range c.coll.PartitionAdvances(r.Group) {
				if ref.Topic == tp.Name && (item.LastAdvance == nil || at > *item.LastAdvance) {
					item.LastAdvance = &at
				}
			}
		}
		if v.Live && v.Snapshot.Offsets != nil {
			var held []positionOut
			if r.Unreadable == "" {
				held = h.positionsOf(ctx, c, v, g, nil, tp.Name)
			}
			switch {
			case r.Unreadable != "":
				item.NoPositions = positionsLagUnread
			case len(held) == 0:
				item.NoPositions = positionsNone
			default:
				withLost(held, v.Snapshot.Offsets.Start)
				item.Positions, item.Undated, item.GapMs = datedPositions(parts, held, c.commitDatesOf(r.Group, tp.Name), v.Snapshot.Offsets.At)
				item.Far, item.FarTotal = farPartitions(parts, item.Positions, item.GapMs)
			}
			if pair >= 0 {
				item.RetentionLeft = readerRetention(in.Lags[pair], item.Undated)
				if left := item.RetentionLeft; left != nil && left.Lost {
					left.LostFrom = lostFrom(in.Lags[pair], item.Undated, v.Snapshot.Offsets.At)
				}
			}
		}
		out.Items = append(out.Items, item)
	}
	if !v.Live {
		if err := h.pastReaders(ctx, c, v, tp, parts, out.Items); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	// The spread and the ranks read all the readers, before the detail of the last ones is cut.
	out.SpreadMs, out.UndatedReaders = readerSpread(out.Items, parts)
	slices.SortFunc(out.Items, compareReaders)
	banded := len(parts) > readerBands
	if banded {
		out.Bands = readerBands
	} else {
		out.Partitions = parts
	}
	for i := range out.Items {
		item := &out.Items[i]
		switch {
		case item.Positions == nil:
		case i >= readerDetailed:
			item.Positions, item.NoPositions = nil, positionsCut
		case banded:
			item.Positions = &readerPositions{AgeS: bandAges(item.Positions.AgeS)}
		}
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// pastCommitKeys gives the keys of the commits to read for a view at a date: those of the most late readers first, max
// pairs (reader, partition) at most, before anything of them is read. The readers past it say so.
func pastCommitKeys(items []topicReaderOut, topic string, parts []int32, max int) []string {
	order := make([]int, 0, len(items))
	for i := range items {
		if items[i].NoPositions == "" {
			order = append(order, i)
		}
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(worstAge(&items[b]), worstAge(&items[a])) })
	var keys []string
	for n, i := range order {
		if (n+1)*len(parts) > max {
			items[i].NoPositions = positionsPastCut
			continue
		}
		for _, p := range parts {
			keys = append(keys, source.CommitKey(items[i].Group, topic, p))
		}
	}
	return keys
}

// pastReaders gives the readers of a view at a date their positions from the stored series, dated as
// on the page of a group. The ends and the starts are read once for all of them, and the
// positions of heatMaxRead pairs at most (pastCommitKeys).
func (h *handlers) pastReaders(ctx context.Context, c *Cluster, v *view, tp *source.Topic, parts []int32, items []topicReaderOut) error {
	kept := v.At >= h.reg.clk.Now().Add(-c.Cfg.Retention.Coarse).UnixMilli()
	for i := range items {
		switch item := &items[i]; {
		case item.Unreadable != "":
			item.NoPositions = positionsLagUnread
		case !kept:
			item.NoPositions = positionsNotKept
		}
	}
	commitKeys := pastCommitKeys(items, tp.Name, parts, heatMaxRead)
	if len(commitKeys) == 0 {
		return nil
	}
	endKeys := partitionKeys(tp)
	commits := h.pastValues(ctx, c, collector.KindCommit, commitKeys, v.At)
	ends := h.pastValues(ctx, c, collector.KindEnd, endKeys, v.At)
	starts := map[int32]int64{}
	for key, start := range h.pastValues(ctx, c, collector.KindStart, endKeys, v.At) {
		if _, p, ok := splitKey(key); ok {
			starts[p] = start
		}
	}

	held := make([][]positionOut, len(items))
	var read []int
	var dateCommits []string
	for i := range items {
		item := &items[i]
		if item.NoPositions != "" {
			continue
		}
		for _, p := range parts {
			commit, ok := commits[source.CommitKey(item.Group, tp.Name, p)]
			if !ok {
				continue
			}
			po := positionOut{Topic: tp.Name, Partition: p, Commit: &commit}
			if end, ok := ends[source.PartitionKey(tp.Name, p)]; ok {
				po.End = &end
				if end >= commit {
					lag := end - commit
					po.Lag = &lag
				}
			}
			held[i] = append(held[i], po)
			dateCommits = append(dateCommits, source.CommitKey(item.Group, tp.Name, p))
		}
		if len(held[i]) == 0 {
			item.NoPositions = positionsNone
		} else {
			read = append(read, i)
		}
	}
	if len(read) == 0 {
		return nil
	}

	to, step := v.At/1000, collector.StepCoarse
	q := lagByQuery{first: to - pastSpeedWindow, to: to, end: frozenEnd(to, int64(step), true, h.reg.clk.Now()), colStep: pastSpeedWindow + 1, cols: 1}
	got, err := seriesByKind(ctx, c, []string{collector.KindEnd, collector.KindCommit}, [][]string{endKeys, dateCommits}, step, q.first, q.to)
	if err != nil {
		return err
	}
	ranked := make([][]heatRanked, len(items))
	open := map[string]bool{}
	for _, i := range read {
		for _, po := range held[i] {
			key := source.PartitionKey(tp.Name, po.Partition)
			r := lagPartition(tp.Name, po.Partition, got[0][key], got[1][source.CommitKey(items[i].Group, tp.Name, po.Partition)], q)
			ranked[i] = append(ranked[i], r)
			if r.open {
				open[key] = true
			}
		}
	}
	// As deepenBehind does for one group: what the window does not date is read back once for all.
	var deep map[string]series.Block
	if len(open) > 0 {
		if deep, err = c.coll.SeriesOf(ctx, collector.KindEnd, slices.Sorted(maps.Keys(open)), step, 0, q.end); err != nil {
			return err
		}
	}
	for _, i := range read {
		item := &items[i]
		dates := map[int32]collector.Bracket{}
		for _, r := range ranked[i] {
			if r.open {
				points := deep[source.PartitionKey(tp.Name, r.id)].Points(0, q.end)
				commit := got[1][source.CommitKey(item.Group, tp.Name, r.id)]
				_, r.open = behindCells(points, commit, q.first, q.end, q.colStep, q.cols)
				r.age = ageNow(points, commit, q.end-1)
			}
			if r.age != noCell {
				dates[r.id] = collector.Bracket{At: v.At - r.age*1000, Open: r.open}
			}
		}
		withLost(held[i], map[string]map[int32]int64{tp.Name: starts})
		item.Positions, item.Undated, item.GapMs = datedPositions(parts, held[i], dates, v.At)
		item.Far, item.FarTotal = farPartitions(parts, item.Positions, item.GapMs)
	}
	return nil
}
