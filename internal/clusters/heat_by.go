package clusters

import (
	"cmp"
	"context"
	"maps"
	"math"
	"net/http"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

// The grid of the lag summed over what holds the partitions of a group (lag-grid?by=): a member, a machine, a topic or a
// family of topics.
// What holds them is what does now (at the date of the view), over the whole window.

const (
	byMember = "member"
	byHost   = "host"
	byTopic  = "topic"
	byFamily = "family"
	// byAll gives the machines, the members and lines of one reading.
	byAll = "all"
)

// crowdMaxRead is how many partitions by=all reads at most: a single reading serves the whole page of a consumer group, so
// it goes further than heatMaxRead. A variable so that a test can lower it.
var crowdMaxRead = 5000

// by=all draws from lagLinesMin to lagLinesMax lines, lagLinesDefault unless asked; past them the first lagLinesAlone
// keep their own and the others fold by neighbours.
const (
	lagLinesMin     = 10
	lagLinesDefault = 40
	lagLinesMax     = 200
	lagLinesAlone   = 8
)

// lagByQuery is the window and the axis of a grid by=; topic is empty for all the topics of the group.
type lagByQuery struct {
	by, topic      string
	first, to, end int64
	// past says that the view is at a date, which reads no slice in progress.
	past    bool
	colStep int64
	lost    bool
	cols    int
	// lines is how many lines by=all draws.
	lines int
	// fine asks by=all for lines of partitions, whatever the number of topics.
	fine bool
	// filter is q, the filter of the page (groupFilter).
	filter string
}

// lagSums is what a row by= says of its partitions, column by column: Lag, Produced and Read are sums over those
// measured, Behind is the worst age; null where none is measured.
type lagSums struct {
	Partitions int        `json:"partitions"`
	Late       int        `json:"late"`
	Lag        []*int64   `json:"lag"`
	Behind     []*int64   `json:"behind"`
	Produced   []*float64 `json:"produced"`
	Read       []*float64 `json:"read"`
	Lost       []*int64   `json:"lost,omitempty"`
	Now        *int64     `json:"now"`
	Open       bool       `json:"open,omitempty"`
	// ReadSize and ProducedSize are the mean size, bytes, of the messages read and produced over the window: what makes bytes of a speed of
	// Read or of Produced. Live only. Partial: some messages are of a topic whose size is not known, the bytes are a floor.
	ReadSize            *float64 `json:"read_size,omitempty"`
	ReadSizePartial     bool     `json:"read_size_partial,omitempty"`
	ProducedSize        *float64 `json:"produced_size,omitempty"`
	ProducedSizePartial bool     `json:"produced_size_partial,omitempty"`
	reads, made         sizeSum
	// openAt says, column by column, that the worst age is a lower bound; Open is any of them.
	openAt []bool
}

// sizeSum adds up messages of several topics, and their bytes for those whose mean size is known.
type sizeSum struct {
	messages, bytes float64
	short           bool
}

// add counts what the speeds of a partition stand for, its messages being of mean bytes (0: not known).
func (s *sizeSum) add(speeds []*float64, mean int64) {
	sum := 0.0
	for _, v := range speeds {
		if v != nil {
			sum += *v
		}
	}
	s.messages += sum
	s.bytes += sum * float64(mean)
	s.short = s.short || mean == 0 && sum > 0
}

// join adds up what another sum counts.
func (s *sizeSum) join(o sizeSum) {
	s.messages, s.bytes, s.short = s.messages+o.messages, s.bytes+o.bytes, s.short || o.short
}

// known is these messages in bytes, `rate` being what they are said to be: a floor when some are counted without being weighed, 0 when there
// is none; nil when the rate is not known, or when none is weighed.
func (s *sizeSum) known(rate *float64) (*float64, bool) {
	if rate == nil || s.bytes == 0 && *rate > 0 {
		return nil, false
	}
	return &s.bytes, s.short
}

// size is the mean size of these messages, to a tenth of a byte, and whether some are counted without being weighed; nil when none is weighed.
func (s *sizeSum) size() (*float64, bool) {
	if s.bytes == 0 {
		return nil, false
	}
	v := math.Round(10*s.bytes/s.messages) / 10
	return &v, s.short
}

// LagByRow is one member, machine, topic or family; Key is empty for the partitions that no member holds.
type LagByRow struct {
	Key      string `json:"key"`
	ClientID string `json:"client_id,omitempty"`
	Host     string `json:"host,omitempty"`
	// Topics counts the topics of the group that a family adds up (by=family only).
	Topics int `json:"topics,omitempty"`
	lagSums
}

// LagByRest folds the Count rows past gridMaxKeys.
type LagByRest struct {
	Count  int `json:"count"`
	Topics int `json:"topics,omitempty"`
	lagSums
}

// newLagSums is a sum of nothing over cols columns.
func newLagSums(cols int) lagSums {
	return lagSums{Lag: make([]*int64, cols), Behind: make([]*int64, cols), Produced: make([]*float64, cols), Read: make([]*float64, cols)}
}

// plus adds v to the sum at p, which is nil while nothing was added.
func plus[T int64 | float64](p *T, v T) *T {
	if p == nil {
		return &v
	}
	*p += v
	return p
}

// add counts one partition in the sums; a partition that was not read has noCell or nil everywhere, or no column at all.
func (s *lagSums) add(p *heatRanked) {
	s.Partitions += max(p.of, 1)
	if p.age >= diag.DelayWarn {
		s.Late++
	}
	if p.now != nil {
		s.Now = plus(s.Now, *p.now)
	}
	for i, v := range p.cells {
		if v != noCell {
			s.Lag[i] = plus(s.Lag[i], v)
		}
	}
	for i, v := range p.lost {
		if v != noCell {
			if s.Lost == nil {
				s.Lost = make([]*int64, len(p.lost))
			}
			s.Lost[i] = plus(s.Lost[i], v)
		}
	}
	if s.openAt == nil {
		s.openAt = make([]bool, len(s.Behind))
	}
	for i, v := range p.behind {
		if v == noCell {
			continue
		}
		open := p.open && (p.openAt == nil || p.openAt[i])
		switch cur := s.Behind[i]; {
		case cur == nil || v > *cur:
			s.Behind[i], s.openAt[i] = &p.behind[i], open
		case v == *cur:
			s.openAt[i] = s.openAt[i] || open
		}
	}
	s.Open = slices.Contains(s.openAt, true)
	for i, v := range p.produced {
		if v != nil {
			s.Produced[i] = plus(s.Produced[i], *v)
		}
	}
	for i, v := range p.read {
		if v != nil {
			s.Read[i] = plus(s.Read[i], *v)
		}
	}
	s.made.add(p.produced, p.mean)
	s.reads.add(p.read, p.mean)
	s.ProducedSize, s.ProducedSizePartial = s.made.size()
	s.ReadSize, s.ReadSizePartial = s.reads.size()
}

// peak is the greatest lag of the row over the window and the sum of its columns, the order of the rows.
func (s *lagSums) peak() (peak, sum int64) {
	peak = noCell
	for _, v := range s.Lag {
		if v != nil {
			peak, sum = max(peak, *v), sum+*v
		}
	}
	return peak, sum
}

// foldLagBy sums the partitions by the row that keyOf gives each, the most late first, and folds those past limit
// into one; the row of the partitions that nothing holds (empty key) is never folded.
func foldLagBy(parts []heatRanked, keyOf func(*heatRanked) LagByRow, cols, limit int) ([]LagByRow, *LagByRest) {
	at := map[string]int{}
	rows := []LagByRow{}
	of := []int{} // the row of each partition
	for i := range parts {
		row := keyOf(&parts[i])
		k, ok := at[row.Key]
		if !ok {
			k = len(rows)
			at[row.Key] = k
			row.lagSums = newLagSums(cols)
			rows = append(rows, row)
		}
		rows[k].add(&parts[i])
		of = append(of, k)
	}
	order := make([]int, len(rows))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int {
		pa, sa := rows[a].peak()
		pb, sb := rows[b].peak()
		return cmp.Or(cmp.Compare(pb, pa), cmp.Compare(sb, sa), cmp.Compare(rows[a].Key, rows[b].Key))
	})
	if len(order) > limit {
		if k := slices.IndexFunc(order[limit:], func(i int) bool { return rows[i].Key == "" }); k >= 0 {
			order[limit-1], order[limit+k] = order[limit+k], order[limit-1]
		}
	}
	sorted := make([]LagByRow, 0, min(len(order), limit))
	for _, i := range order[:min(len(order), limit)] {
		sorted = append(sorted, rows[i])
	}
	if len(order) <= limit {
		return sorted, nil
	}
	rest := &LagByRest{Count: len(order) - limit, lagSums: newLagSums(cols)}
	folded := map[int]bool{}
	for _, i := range order[limit:] {
		folded[i] = true
	}
	for i := range parts {
		if folded[of[i]] {
			rest.add(&parts[i])
		}
	}
	return sorted, rest
}

// countTopics says how many topics each family row adds up; a topic is in one family only, so rest has those of the
// families that are in no row.
func countTopics(parts []heatRanked, families *model.Families, rows []LagByRow, rest *LagByRest) {
	topics, seen := map[string]int{}, map[string]bool{}
	for _, p := range parts {
		if !seen[p.topic] {
			seen[p.topic] = true
			topics[families.Topic(p.topic)]++
		}
	}
	for i := range rows {
		rows[i].Topics = topics[rows[i].Key]
		delete(topics, rows[i].Key)
	}
	if rest != nil {
		for _, n := range topics {
			rest.Topics += n
		}
	}
}

// ageNow is how old the message at the position was at the last point where both series were read, in the 15 minutes
// before to (as lagNow); noCell when there is none.
func ageNow(end []series.Point, commit series.Block, to int64) int64 {
	for i := len(end) - 1; i >= 0 && end[i].T > to-3*speedWindow; i-- {
		if t := end[i].T; t <= to {
			if _, ok := commit.At(t); ok {
				cells, _ := behindCells(end[:i+1], commit, t, t, 1, 1)
				return cells[0]
			}
		}
	}
	return noCell
}

// lagPartition is what the two series of a partition say of it over the window of q.
func lagPartition(topic string, id int32, end, commit series.Block, q lagByQuery) heatRanked {
	var buf lagBuffer
	return buf.partition(topic, id, end, commit, q)
}

// lagBuffer holds the points of the partition at hand, reused from one to the next.
type lagBuffer struct{ end, commit []series.Point }

// partition is lagPartition; the series are laid out in points once for all that reads them.
func (b *lagBuffer) partition(topic string, id int32, end, commit series.Block, q lagByQuery) heatRanked {
	at := min(q.to, q.end-1)
	b.end = end.AppendPoints(b.end[:0], 0, q.end)
	b.commit = commit.AppendPoints(b.commit[:0], q.first-int64(collector.StepCoarse), q.end)
	points := b.end
	p := heatRanked{topic: topic, id: id, cells: lagCellsOf(points, commit, q.first, q.colStep, q.cols), now: lagNow(end, commit, at), age: ageNow(points, commit, at)}
	p.behind, p.open = behindCells(points, commit, q.first, q.end, q.colStep, q.cols)
	p.produced, p.read = rateCellsOf(points, q.first, q.colStep, q.cols), rateCellsOf(b.commit, q.first, q.colStep, q.cols)
	return p
}

// heldPartitions lists the partitions of the group, the most late first: those a member is assigned and those it has a
// position on, of the topic only when it is named.
func (h *handlers) heldPartitions(ctx context.Context, c *Cluster, v *view, g *source.Group, owner map[string]string, only string) []source.PartitionRef {
	lag := map[source.PartitionRef]int64{}
	add := func(topic string, id int32, l int64) {
		if only == "" || topic == only {
			ref := source.PartitionRef{Topic: topic, Partition: id}
			if old, ok := lag[ref]; !ok || l > old {
				lag[ref] = l
			}
		}
	}
	for _, po := range h.positionsOf(ctx, c, v, g, owner, only) {
		if v.Topology.Topic(po.Topic) != nil {
			l := int64(0)
			if po.Lag != nil {
				l = *po.Lag
			}
			add(po.Topic, po.Partition, l)
		}
	}
	for _, m := range g.Members {
		for topic, ids := range m.Assigned {
			if v.Topology.Topic(topic) != nil {
				for _, id := range ids {
					add(topic, id, -1)
				}
			}
		}
	}
	return slices.SortedFunc(maps.Keys(lag), func(a, b source.PartitionRef) int {
		return cmp.Or(cmp.Compare(lag[b], lag[a]), cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Partition, b.Partition))
	})
}

// seriesByKind reads the series of several kinds at once, one reader a kind: keys[i] are those of kinds[i].
func seriesByKind(ctx context.Context, c *Cluster, kinds []string, keys [][]string, step int32, first, to int64) ([]map[string]series.Block, error) {
	out, errs := make([]map[string]series.Block, len(kinds)), make([]error, len(kinds))
	var wg sync.WaitGroup
	for i := range kinds {
		wg.Go(func() { out[i], errs[i] = c.coll.SeriesOf(ctx, kinds[i], keys[i], step, first, to) })
	}
	wg.Wait()
	return out, cmp.Or(errs...)
}

// LagAxis is the machines or the members of by=all, as by=host and by=member give them.
type LagAxis struct {
	Rows []LagByRow `json:"rows"`
	Rest *LagByRest `json:"rest,omitempty"`
}

// LagLine is one partition, topic or family of by=all. A folded line runs from Key to Last and adds up Count of them.
type LagLine struct {
	Key   string `json:"key"`
	Last  string `json:"last,omitempty"`
	Count int    `json:"count,omitempty"`
	// Topics counts the topics that a line of families adds up.
	Topics int `json:"topics,omitempty"`
	lagSums
}

// LagLines is the lines of by=all and what one is: a partition, a topic or a family.
type LagLines struct {
	By   string    `json:"by"`
	Rows []LagLine `json:"rows"`
}

// topicsOf counts the distinct topics of the partitions.
func topicsOf(parts []heatRanked) int {
	seen := map[string]bool{}
	for _, p := range parts {
		seen[p.topic] = true
	}
	return len(seen)
}

// lagLines gives the lines of by=all at the grain that holds: the partitions of a single topic; else the topics when they
// are lagLinesAlone at most or of one family; else the families. Those with a late partition come first, the most messages
// now first, then the others, the most produced first. Past limit lines the first lagLinesAlone keep their own and the
// next ones fold by neighbours of the same size. With fine, the lines are the partitions of all the topics, keyed
// « topic/partition », the first limit of them and no fold.
func lagLines(parts []heatRanked, families *model.Families, cols, limit int, fine bool) (string, []LagLine) {
	topics, of := map[string]bool{}, map[string]bool{}
	for _, p := range parts {
		if !topics[p.topic] {
			topics[p.topic] = true
			of[families.Topic(p.topic)] = true
		}
	}
	by := byFamily
	switch {
	case fine || len(topics) == 1:
		by = "partition"
	case len(topics) <= lagLinesAlone || len(of) == 1:
		by = byTopic
	}
	return foldLines(parts, by, families, cols, limit, fine)
}

// foldLines is lagLines at the grain by.
func foldLines(parts []heatRanked, by string, families *model.Families, cols, limit int, fine bool) (string, []LagLine) {
	type line struct {
		key      string
		id       int32
		parts    []int
		produced float64
		now      int64
		late     bool
	}
	at := map[string]*line{}
	var all []*line
	for i := range parts {
		p := &parts[i]
		var key string
		switch by {
		case byFamily:
			key = families.Topic(p.topic)
		case byTopic:
			key = p.topic
		default:
			key = strconv.Itoa(int(p.id))
			if fine {
				key = p.topic + "/" + key
			}
		}
		l := at[key]
		if l == nil {
			l = &line{key: key}
			if by == "partition" {
				l.id = p.id
			}
			at[key] = l
			all = append(all, l)
		}
		l.parts = append(l.parts, i)
		l.late = l.late || p.age >= diag.DelayWarn
		if p.now != nil {
			l.now += *p.now
		}
		for _, v := range p.produced {
			if v != nil {
				l.produced += *v
			}
		}
	}
	slices.SortFunc(all, func(a, b *line) int {
		if a.late != b.late {
			if a.late {
				return -1
			}
			return 1
		}
		var first int
		if a.late {
			first = cmp.Compare(b.now, a.now)
		} else {
			first = cmp.Compare(b.produced, a.produced)
		}
		// Partitions have their number, the others are all 0 and go by name.
		return cmp.Or(first, cmp.Compare(a.id, b.id), cmp.Compare(a.key, b.key))
	})
	if fine {
		all = all[:min(len(all), limit)]
	}
	alone, size := len(all), 1
	if len(all) > limit {
		alone = lagLinesAlone
		size = (len(all) - alone + limit - alone - 1) / (limit - alone)
	}
	rows := []LagLine{}
	for i := 0; i < len(all); {
		n := 1
		if i >= alone {
			n = min(size, len(all)-i)
		}
		row := LagLine{Key: all[i].key, lagSums: newLagSums(cols)}
		if n > 1 {
			row.Last, row.Count = all[i+n-1].key, n
		}
		seen := map[string]bool{}
		for _, l := range all[i : i+n] {
			for _, k := range l.parts {
				row.add(&parts[k])
				seen[parts[k].topic] = true
			}
		}
		if by == byFamily {
			row.Topics = len(seen)
		}
		rows = append(rows, row)
		i += n
	}
	return by, rows
}

// lagHeld is what by= reads: the partitions held, the Read first of them measured where their series say something.
type lagHeld struct {
	parts          []heatRanked
	read, measured int
	owner          map[string]string
	members        map[string]source.Member
}

// keptPartitions is heldPartitions less what the filter of the page leaves out.
func (h *handlers) keptPartitions(ctx context.Context, c *Cluster, v *view, g *source.Group, of *lagHeld, q lagByQuery) []source.PartitionRef {
	if strings.TrimSpace(q.filter) == "" {
		return h.heldPartitions(ctx, c, v, g, of.owner, q.topic)
	}
	// An exact topic or family is one of the whole group, whatever topic is asked.
	all := h.heldPartitions(ctx, c, v, g, of.owner, "")
	seen := map[string]bool{}
	holders := map[string]source.Member{}
	for _, p := range all {
		seen[p.Topic] = true
		if m, ok := of.members[of.owner[source.PartitionKey(p.Topic, p.Partition)]]; ok {
			holders[m.ID] = m
		}
	}
	topics := slices.Collect(maps.Keys(seen))
	keep := groupFilter(q.filter, topics, model.NewFamilies(c.Cfg.Families).Topic, slices.Collect(maps.Values(holders)))
	return slices.DeleteFunc(all, func(p source.PartitionRef) bool {
		return (q.topic != "" && p.Topic != q.topic) || !keep(p.Topic, p.Partition, of.members[of.owner[source.PartitionKey(p.Topic, p.Partition)]])
	})
}

// readLagHeld reads and prepares the partitions of the group for by=, maxRead series pairs at most.
func (h *handlers) readLagHeld(ctx context.Context, c *Cluster, v *view, g *source.Group, q lagByQuery, maxRead int) (*lagHeld, error) {
	out := &lagHeld{owner: ownerOf(g), members: map[string]source.Member{}}
	for _, m := range g.Members {
		out.members[m.ID] = m
	}
	held := h.keptPartitions(ctx, c, v, g, out, q)
	read := held[:min(len(held), maxRead)]
	out.read = len(read)
	endKeys, commitKeys := make([]string, len(read)), make([]string, len(read))
	for i, p := range read {
		endKeys[i], commitKeys[i] = source.PartitionKey(p.Topic, p.Partition), source.CommitKey(g.Name, p.Topic, p.Partition)
	}
	// The partitions past the cap are counted in their row, with nothing measured.
	out.parts = make([]heatRanked, len(held))
	for i := len(read); i < len(held); i++ {
		out.parts[i] = heatRanked{topic: held[i].Topic, id: held[i].Partition, age: noCell}
	}
	if err := h.measureLag(ctx, c, g.Name, read, out.parts, q); err != nil {
		return nil, err
	}
	if v.Live && v.Snapshot.Offsets != nil {
		means := c.topicMeans(v.Topology, v.Snapshot.Offsets)
		for i := range out.parts {
			out.parts[i].mean = means[out.parts[i].topic]
		}
	}
	for _, p := range out.parts {
		if peak, _ := peakOf(p.cells); peak != noCell {
			out.measured++
		}
	}
	return out, nil
}

// lagBatch is how many partitions a reader of measureLag holds the series of. A variable so that a test can lower it.
var lagBatch = 100

// lagReaders bounds the readers of measureLag: what they hold at once, and the connections of the history they wait for.
const lagReaders = 8

// measureLag fills parts[i] with what the series of read[i] say. The series are read, computed and dropped batch by
// batch, several batches at once: a group of thousands of partitions is never whole in memory.
func (h *handlers) measureLag(ctx context.Context, c *Cluster, group string, read []source.PartitionRef, parts []heatRanked, q lagByQuery) error {
	// The batches follow the names: the series of neighbours are stored together.
	order := make([]int, len(read))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int {
		return cmp.Or(cmp.Compare(read[a].Topic, read[b].Topic), cmp.Compare(read[a].Partition, read[b].Partition))
	})
	batches := slices.Collect(slices.Chunk(order, lagBatch))
	workers := min(runtime.GOMAXPROCS(0), lagReaders, len(batches))
	errs := make([]error, workers)
	var next atomic.Int64
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			var buf lagBuffer
			for errs[w] == nil {
				n := int(next.Add(1)) - 1
				if n >= len(batches) {
					return
				}
				errs[w] = h.measureLagBatch(ctx, c, group, read, parts, batches[n], q, &buf)
			}
		})
	}
	wg.Wait()
	if err := cmp.Or(errs...); err != nil {
		return err
	}
	// Once all are read: the age kept by topic stands for the worst of its partitions, whatever the size of a batch.
	return h.completeBehind(ctx, c, group, parts[:len(read)], q.first, h.agesEnd(q.to, q.past), q.colStep, q.cols)
}

// measureLagBatch is measureLag for the partitions batch of read.
func (h *handlers) measureLagBatch(ctx context.Context, c *Cluster, group string, read []source.PartitionRef, parts []heatRanked, batch []int, q lagByQuery, buf *lagBuffer) error {
	endKeys, commitKeys := make([]string, len(batch)), make([]string, len(batch))
	for i, k := range batch {
		p := read[k]
		endKeys[i], commitKeys[i] = source.PartitionKey(p.Topic, p.Partition), source.CommitKey(group, p.Topic, p.Partition)
	}
	step := collector.StepCoarse
	ends, err := c.coll.SeriesOf(ctx, collector.KindEnd, endKeys, step, q.first, q.to)
	if err != nil {
		return err
	}
	commits, err := c.coll.SeriesOf(ctx, collector.KindCommit, commitKeys, step, q.first, q.to)
	if err != nil {
		return err
	}
	var starts map[string]series.Block
	if q.lost {
		if starts, err = c.coll.SeriesOf(ctx, collector.KindStart, endKeys, step, q.first, q.to); err != nil {
			return err
		}
	}
	out := make([]heatRanked, len(batch))
	for i, k := range batch {
		p := read[k]
		out[i] = buf.partition(p.Topic, p.Partition, ends[endKeys[i]], commits[commitKeys[i]], q)
		if q.lost {
			out[i].lost = lostCellsIn(starts[endKeys[i]], ends[endKeys[i]], commits[commitKeys[i]], q.first, q.end, q.colStep, q.cols)
		}
	}
	if err := h.deepenBehind(ctx, c, group, out, ends, commits, step, q.first, q.end, q.colStep, q.cols); err != nil {
		return err
	}
	for i, k := range batch {
		parts[k] = out[i]
	}
	return nil
}

// rows sums the partitions by the axis by: member, machine, topic or family.
func (held *lagHeld) rows(by string, families *model.Families, cols int) ([]LagByRow, *LagByRest) {
	rows, rest := foldLagBy(held.parts, func(p *heatRanked) LagByRow {
		if by == byFamily {
			return LagByRow{Key: families.Topic(p.topic)}
		}
		if by == byTopic {
			return LagByRow{Key: p.topic}
		}
		m := held.members[held.owner[source.PartitionKey(p.topic, p.id)]]
		if by == byHost {
			return LagByRow{Key: m.ClientHost}
		}
		return LagByRow{Key: m.ID, ClientID: m.ClientID, Host: m.ClientHost}
	}, cols, gridMaxKeys)
	if by == byFamily {
		countTopics(held.parts, families, rows, rest)
	}
	return rows, rest
}

// lagGridBy answers the lag grid summed by member, machine, topic or family, or by=all.
func (h *handlers) lagGridBy(w http.ResponseWriter, r *http.Request, c *Cluster, v *view, g *source.Group, q lagByQuery) {
	if g.Type == "share" && q.by == byAll {
		h.shareLagGrid(w, r, c, v, g, q)
		return
	}
	maxRead := heatMaxRead
	if q.by == byAll {
		maxRead = crowdMaxRead
	}
	held, err := h.readLagHeld(r.Context(), c, v, g, q, maxRead)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	families := model.NewFamilies(c.Cfg.Families)
	if q.by == byAll {
		total := newLagSums(q.cols)
		for i := range held.parts {
			total.add(&held.parts[i])
		}
		var hosts, members LagAxis
		hosts.Rows, hosts.Rest = held.rows(byHost, families, q.cols)
		members.Rows, members.Rest = held.rows(byMember, families, q.cols)
		var lines LagLines
		lines.By, lines.Rows = lagLines(held.parts, families, q.cols, q.lines, q.fine)
		api.WriteJSON(w, http.StatusOK, struct {
			At         int64    `json:"at"`
			Live       bool     `json:"live"`
			Group      string   `json:"group"`
			Topic      string   `json:"topic,omitempty"`
			By         string   `json:"by"`
			From       int64    `json:"from"`
			Step       int      `json:"step"`
			Hours      int      `json:"hours"`
			Partitions int      `json:"partitions"`
			Topics     int      `json:"topics"`
			Read       int      `json:"read"`
			Measured   int      `json:"measured"`
			Complete   bool     `json:"complete"`
			Total      lagSums  `json:"total"`
			Hosts      LagAxis  `json:"hosts"`
			Members    LagAxis  `json:"members"`
			Lines      LagLines `json:"lines"`
		}{v.At, v.Live, g.Name, q.topic, q.by, q.first, int(q.colStep), q.cols, len(held.parts), topicsOf(held.parts), held.read, held.measured, held.read == len(held.parts), total, hosts, members, lines})
		return
	}
	rows, rest := held.rows(q.by, families, q.cols)
	api.WriteJSON(w, http.StatusOK, struct {
		At    int64  `json:"at"`
		Live  bool   `json:"live"`
		Group string `json:"group"`
		Topic string `json:"topic,omitempty"`
		By    string `json:"by"`
		From  int64  `json:"from"`
		Step  int    `json:"step"`
		Hours int    `json:"hours"`
		// Partitions counts those the group holds or has a position on, Read those whose series were read (at most
		// heatMaxRead), Measured those with a lag in some column.
		Partitions int        `json:"partitions"`
		Read       int        `json:"read"`
		Measured   int        `json:"measured"`
		Complete   bool       `json:"complete"`
		Rows       []LagByRow `json:"rows"`
		Rest       *LagByRest `json:"rest,omitempty"`
	}{v.At, v.Live, g.Name, q.topic, q.by, q.first, int(q.colStep), q.cols, len(held.parts), held.read, held.measured, held.read == len(held.parts), rows, rest})
}
