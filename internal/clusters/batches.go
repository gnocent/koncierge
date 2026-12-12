package clusters

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// The bounds of the reading of the batches of a topic (K-33): the partitions that are read, and the topics whose last
// result stays in memory.
const (
	batchPartitions = 8
	batchTopicsKept = 200
)

// batchPart is the count of the batches of one partition, from the position read to the end it had: numbers only, never
// a byte of a message.
type batchPart struct {
	Partition  int32                   `json:"partition"`
	From       int64                   `json:"from"`
	End        int64                   `json:"end"`
	Batches    int64                   `json:"batches"`
	Records    int64                   `json:"records"`
	Bytes      int64                   `json:"bytes"`
	Control    int64                   `json:"control,omitempty"`
	Codecs     kafkaclient.BatchCodecs `json:"codecs"`
	Cut        bool                    `json:"cut,omitempty"`
	Unreadable bool                    `json:"unreadable,omitempty"`
	Denied     bool                    `json:"denied,omitempty"`
	Failed     bool                    `json:"failed,omitempty"`
}

// batchesOut is the last reading of a topic: a dated finding, kept in memory only (lost at the restart).
type batchesOut struct {
	Topic string `json:"topic"`
	// Examined is false for the answer of a topic whose batches were never read since the start: nothing is counted.
	Examined bool  `json:"examined"`
	At       int64 `json:"at"`
	// Of is the number of partitions of the topic, Partitions the (at most 8) that were read, the most written of the day.
	Of int `json:"of"`
	// Median is the median of the records of a batch over the partitions read; Spread counts the batches by size (1, 2 to 9,
	// 10 to 99, 100 and more records). By is who made the reading: given only to who may read the messages.
	Median    float64     `json:"median,omitempty"`
	Spread    batchSpread `json:"spread"`
	By        string      `json:"by,omitempty"`
	Compacted bool        `json:"compacted,omitempty"`
	// Gain is what the uncompressed batches read would weigh compressed; absent when none was uncompressed (and whole).
	Gain       *batchGain  `json:"gain,omitempty"`
	Partitions []batchPart `json:"partitions"`
}

// batchGain is, in bytes, the size of the uncompressed batches measured over the partitions read and what they would weigh
// with lz4 and with zstd: numbers only, estimated by compressing the records of the batches already received.
type batchGain struct {
	Batches int64 `json:"batches"`
	Sample  int64 `json:"sample"`
	Lz4     int64 `json:"lz4"`
	Zstd    int64 `json:"zstd"`
}

// batchSpread is the number of batches that hold 1 message, 2 to 9, 10 to 99, 100 or more.
type batchSpread struct {
	One  int64 `json:"one"`
	Few  int64 `json:"few"`
	Many int64 `json:"many"`
	Huge int64 `json:"huge"`
}

// batchShape gives the median and the spread of the records of a batch, from the counts by size of all the partitions. A
// median that falls among the batches of 256 messages and more is their mean size (the exact sizes are not kept above 255).
func batchShape(z kafkaclient.BatchSizes) (median float64, sp batchSpread) {
	total := z.Over
	for k, n := range z.Per {
		total += n
		switch {
		case k <= 1:
			sp.One += n
		case k < 10:
			sp.Few += n
		case k < 100:
			sp.Many += n
		default:
			sp.Huge += n
		}
	}
	sp.Huge += z.Over
	if total == 0 {
		return 0, sp
	}
	at := func(rank int64) float64 { // the batch of that rank (from 0) in the order of size
		for k, n := range z.Per {
			if rank < n {
				return float64(k)
			}
			rank -= n
		}
		return float64(z.OverRecords) / float64(max(z.Over, 1))
	}
	return (at((total-1)/2) + at(total/2)) / 2, sp
}

// batchRun is a reading in progress: whoever asks for the same topic meanwhile waits for it and takes its result.
type batchRun struct {
	done chan struct{}
	out  *batchesOut
	err  error
}

// batchMemo keeps the last result of each topic (200 at most, the oldest dropped) and the readings in progress.
type batchMemo struct {
	mu   sync.Mutex
	kept map[string]*batchesOut
	busy map[string]*batchRun
}

func (m *batchMemo) get(topic string) *batchesOut {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.kept[topic]
}

func (m *batchMemo) put(o *batchesOut) {
	if m.kept == nil {
		m.kept = map[string]*batchesOut{}
	}
	m.kept[o.Topic] = o
	for len(m.kept) > batchTopicsKept {
		oldest := ""
		for k, v := range m.kept {
			if oldest == "" || v.At < m.kept[oldest].At || (v.At == m.kept[oldest].At && k < oldest) {
				oldest = k
			}
		}
		delete(m.kept, oldest)
	}
}

// batchPlan chooses the partitions and the position of each: the 8 most written over the day (the rate of writeRates; those
// without a rate come last, by number), only those that hold something. The position is the end minus what one Fetch holds
// (1 MiB over the mean size of a message), never under the start. A compacted topic has no mean size: its offsets count
// messages that compaction removed, so the bytes per position come from the partition (its size over end − start).
func batchPlan(tp *source.Topic, off *source.OffsetsSample, sizes map[source.PartitionRef]int64, rates map[string]float64) (from, ends map[int32]int64, compacted bool) {
	compacted = hasCompaction(tp)
	mean, haveMean := int64(0), false
	if !compacted {
		mean, haveMean = meanSizeOf(tp, sizes, off)
	}
	type cand struct {
		id    int32
		rate  float64
		known bool
	}
	var cands []cand
	for _, p := range tp.Partitions {
		end, okE := off.End[tp.Name][p.ID]
		start, okS := off.Start[tp.Name][p.ID]
		if !okE || !okS || end <= start {
			continue
		}
		r, ok := rates[source.PartitionKey(tp.Name, p.ID)]
		cands = append(cands, cand{p.ID, r, ok})
	}
	slices.SortFunc(cands, func(a, b cand) int {
		switch {
		case a.known != b.known:
			if a.known {
				return -1
			}
			return 1
		case a.rate != b.rate:
			if a.rate > b.rate {
				return -1
			}
			return 1
		}
		return int(a.id) - int(b.id)
	})
	cands = cands[:min(len(cands), batchPartitions)]
	from, ends = map[int32]int64{}, map[int32]int64{}
	for _, c := range cands {
		end, start := off.End[tp.Name][c.id], off.Start[tp.Name][c.id]
		per, ok := mean, haveMean
		if compacted {
			size := sizes[source.PartitionRef{Topic: tp.Name, Partition: c.id}]
			per, ok = 0, size > 0
			if ok {
				per = max(size/(end-start), 1)
			}
		}
		pos := start
		if ok && per > 0 {
			pos = max(start, end-(kafkaclient.BatchesBytes+per-1)/per)
		}
		from[c.id], ends[c.id] = pos, end
	}
	return from, ends, compacted
}

// readBatches runs the reading of a topic once at a time: a second caller meanwhile waits and takes the same result.
func (c *Cluster) readBatches(ctx context.Context, tp *source.Topic, v *view, now int64, by string) (*batchesOut, error) {
	reader, ok := c.src.(source.BatchReader)
	if !ok {
		return nil, errNoBatchReader
	}
	m := &c.batches
	m.mu.Lock()
	if run := m.busy[tp.Name]; run != nil {
		m.mu.Unlock()
		select {
		case <-run.done:
			return run.out, run.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	run := &batchRun{done: make(chan struct{})}
	if m.busy == nil {
		m.busy = map[string]*batchRun{}
	}
	m.busy[tp.Name] = run
	m.mu.Unlock()
	// The reading is shared by the callers that wait: it does not end with the first one, and it has its own delay.
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), batchTimeout)
	defer cancel()
	run.out, run.err = c.batchesFetch(rctx, reader, tp, v, now)
	if run.out != nil {
		run.out.By = by
	}
	m.mu.Lock()
	delete(m.busy, tp.Name)
	if run.err == nil {
		m.put(run.out)
	}
	m.mu.Unlock()
	close(run.done)
	return run.out, run.err
}

var errNoBatchReader = errors.New("this source cannot count batches")

func (c *Cluster) batchesFetch(ctx context.Context, reader source.BatchReader, tp *source.Topic, v *view, now int64) (*batchesOut, error) {
	off := v.Snapshot.Offsets
	if off == nil {
		return nil, errors.New("offsets not read")
	}
	rates, _ := c.writeRates(ctx, off.At/1000) // without rates, the partitions are taken by number
	from, ends, compacted := batchPlan(tp, off, replicaSizes(v.Topology, map[string]bool{tp.Name: true}), rates)
	out := &batchesOut{Topic: tp.Name, Examined: true, At: now, Of: len(tp.Partitions), Compacted: compacted, Partitions: []batchPart{}}
	if len(from) == 0 {
		return out, nil
	}
	got, err := reader.BatchesOf(ctx, tp.Name, from)
	if err != nil {
		return nil, err
	}
	var per kafkaclient.BatchSizes
	var gain kafkaclient.BatchGain
	for id, pos := range from {
		r := got[id]
		per.Merge(r.PerBatch)
		gain.Add(r.Gain)
		out.Partitions = append(out.Partitions, batchPart{
			Partition: id, From: pos, End: ends[id], Batches: r.Batches, Records: r.Records, Bytes: r.Bytes,
			Control: r.Control, Codecs: r.Codecs, Cut: r.Cut, Unreadable: r.Unreadable, Denied: r.Denied, Failed: r.Failed || got == nil,
		})
	}
	out.Median, out.Spread = batchShape(per)
	if gain.Batches > 0 {
		out.Gain = &batchGain{Batches: gain.Batches, Sample: gain.Sample, Lz4: gain.Lz4, Zstd: gain.Zstd}
	}
	slices.SortFunc(out.Partitions, func(a, b batchPart) int { return int(a.Partition) - int(b.Partition) })
	return out, nil
}

// batchesGet gives the last result kept for the topic, and asks nothing of the cluster.
func (h *handlers) batchesGet(w http.ResponseWriter, r *http.Request) {
	c, topic, ok := h.topicAccess(w, r, false)
	if !ok {
		return
	}
	o := c.batches.get(topic)
	if o == nil {
		o = &batchesOut{Topic: topic, Partitions: []batchPart{}} // not examined yet: said, not a 404
	}
	if o.By != "" && !h.canRead(r, c) {
		cp := *o
		cp.By = "" // who examined is told to who may do the gesture
		o = &cp
	}
	api.WriteJSON(w, http.StatusOK, o)
}

// batchesPost reads the headers of the batches of the topic (one Fetch of 1 MiB on each of 8 partitions at most), keeps the
// count and gives it. The journal takes the entry before the reading; no message is decoded, none is kept.
func (h *handlers) batchesPost(w http.ResponseWriter, r *http.Request) {
	c, topic, ok := h.messageAccess(w, r)
	if !ok {
		return
	}
	if _, ok := c.src.(source.BatchReader); !ok {
		h.s.Fail(w, r, api.Error(http.StatusNotImplemented, "batches_unsupported", "this cluster's source cannot count the batches of a partition"))
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	if !v.Live {
		h.s.Fail(w, r, api.BadRequest("the batches are read now, not at a date"))
		return
	}
	tp := v.Topology.Topic(topic)
	if tp == nil {
		h.s.Fail(w, r, api.NotFound("unknown topic"))
		return
	}
	if v.Snapshot.Offsets == nil {
		h.s.Fail(w, r, api.Error(http.StatusServiceUnavailable, "no_reading", "the offsets of this cluster are not read yet"))
		return
	}
	if _, err := h.s.AuditBegin(r, "messages.batches", c.Cfg.ID+"/"+topic, map[string]any{"partitions": min(len(tp.Partitions), batchPartitions)}); err != nil {
		h.s.Fail(w, r, errJournal)
		return
	}
	o, err := c.readBatches(r.Context(), tp, v, h.reg.clk.Now().UnixMilli(), h.s.User(r).Name)
	if err != nil {
		h.s.Fail(w, r, api.Error(http.StatusBadGateway, "batches_failed", "the batches could not be read: "+err.Error()))
		return
	}
	api.WriteJSON(w, http.StatusOK, o)
}

// batchTimeout is the delay of a reading of the batches.
var batchTimeout = 5 * time.Second
