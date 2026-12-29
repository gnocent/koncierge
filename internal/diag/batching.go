package diag

import (
	"cmp"
	"math"
	"slices"
)

const (
	// batchBase is the size of a lot Kafka producers send by default (16 KiB).
	batchBase = 16384
	// batchHold is how many messages a lot must hold to be worth its size.
	batchHold = 10
	// batchSaving is the part of the lots of the cluster that regrouping must spare to be said.
	batchSaving = 0.05
	// batchBufferDefault is the default buffer.memory of a producer (32 MiB).
	batchBufferDefault = 33554432
	// batchWorkerMax is the most a worker of Logstash holds in a batch, in bytes.
	batchWorkerMax = 16 << 20
	// batchPipelineMin is the default pipeline.batch.size of Logstash.
	batchPipelineMin = 125
	// batchLinger is the wait before sending, in ms: what a worker of Logstash sends at once for a partition then leaves in one lot. Measured on
	// Logstash 8.19 with 25 topics of 10 KiB messages, batch_size and pipeline.batch.size raised: 3.8 messages a lot without it, 5.6 with 5 ms,
	// 7.7 with 10, 9 with 20, 9.1 with 50. Alone it harms: a worker waits for all the answers to its batch before it takes the next one, and each
	// of these waits grows. Measured with 1 worker, 10 topics and a source without limit: 6100 messages a second with batch_size alone, 3100
	// with linger_ms at 20 added, 6300 once pipeline.batch.size is at 500 too.
	batchLinger = 20
	// batchPipelineLinger is the smallest pipeline.batch.size with which linger_ms is said.
	batchPipelineLinger = 500
	// batchPipelineSpare is how many times the default batch must hold what fills the lots aimed at to be enough. Measured with batch_size alone,
	// the default pipeline.batch.size of 125, 1 worker and 12 messages aimed at a lot: 10.0 messages a lot for 1 topic, 7.5 for 3, 6.4 for 5, 4.8 for 10.
	batchPipelineSpare = 3
	// batchPipelineRate is the messages a second under which a worker of Logstash stops waiting before the next one comes (pipeline.batch.delay,
	// 50 ms): its batch leaves almost empty, and neither a bigger one nor linger_ms changes anything.
	batchPipelineRate = 20
	// batchWorkers is the number of workers the wait is said for beside one: Logstash has as many as its machine has cores by default.
	batchWorkers = 4
	// batchFilled is how many times the lots aimed at a topic must send to gain from regrouping: a lot filled to half is full. A real
	// producer with the settings advised goes little further when the messages have keys (measured on Logstash 8.19: 12.6 messages of the 23
	// aimed at), and the advice must stop once it is followed.
	batchFilled = 2
	// batchAlike is the ratio of the gains up to which topics are alike, and said together.
	batchAlike = 2
)

// The states of a judged topic: to regroup; with lots to spare but too little to be said; with too few messages to fill a lot; full.
const (
	BatchRegroup = "regroup"
	BatchLittle  = "little"
	BatchFew     = "few"
	BatchFull    = "full"
)

// batchSizes are the sizes of lot advised, in order.
var batchSizes = []float64{batchBase, 131072, 262144, 524288}

// BatchTopic is what is measured of a topic: rates per second over Seconds, MaxMessageBytes 0 when unknown.
type BatchTopic struct {
	Topic                 string
	Partitions            int
	Messages, Bytes, Lots float64
	Seconds               float64
	MaxMessageBytes       int64
}

// BatchInput is the cluster at one moment; ClusterLots is the lots a second counted by the brokers over ClusterSeconds, nil when they
// are not read.
type BatchInput struct {
	ClusterLots    *float64
	ClusterSeconds float64
	// Partial is true when the collector says that other topics are written without being read.
	Partial bool
	Topics  []BatchTopic
}

// BatchLogstash is the block to copy to the producer, every field being what to set: absent when the default of Logstash is enough.
type BatchLogstash struct {
	BatchSize    *int64 `json:"batch_size,omitempty"`
	BufferMemory *int64 `json:"buffer_memory,omitempty"`
	// LingerMs is never said without a PipelineBatchSize of 500 at least: alone it makes each worker wait at every send.
	LingerMs          *int64 `json:"linger_ms,omitempty"`
	PipelineBatchSize *int64 `json:"pipeline_batch_size,omitempty"`
	// PipelineFor is why pipeline_batch_size is said: key (the batch is shared between the partitions) or topics (between the topics).
	PipelineFor string `json:"pipeline_for,omitempty"`
	// PipelineWaitMs is how long a message may wait with one worker: the time the messages of that batch take to arrive at the rate read, as
	// long as one comes at least every 50 ms. Never over 25 s for 500 messages: under batchPipelineRate no batch is said.
	PipelineWaitMs *float64 `json:"pipeline_wait_ms,omitempty"`
	// PipelineWait4WorkersMs is the same with batchWorkers workers, that share what arrives (measured on Logstash 8.19, 500 messages, 250 a
	// second: 4 s on average, 8 at most). Absent when each would receive less than batchPipelineRate: its batch then leaves before it is full.
	PipelineWait4WorkersMs *float64 `json:"pipeline_wait_4_workers_ms,omitempty"`
	WorkerBytes            int64    `json:"worker_bytes"`
}

// BatchTopicOut is a topic of the answer of the route batching (without at, measured and window_s, which the route adds). The fields
// of the judgment are absent when the topic is not judged.
type BatchTopicOut struct {
	Topic          string   `json:"topic"`
	Partitions     int      `json:"partitions"`
	Messages       float64  `json:"messages"`
	Lots           float64  `json:"lots"`
	MessagesPerLot *float64 `json:"messages_per_lot,omitempty"`
	BytesPerLot    *float64 `json:"bytes_per_lot,omitempty"`
	MessageBytes   *float64 `json:"message_bytes,omitempty"`
	TargetBytes    *int64   `json:"target_bytes,omitempty"`
	TargetMessages *float64 `json:"target_messages,omitempty"`
	TargetLots     *float64 `json:"target_lots,omitempty"`
	WaitMs         *float64 `json:"wait_ms,omitempty"`
	// KeyedMessages is what a lot holds when the messages have keys (one partition fills alone), when that is less than TargetMessages.
	KeyedMessages *float64 `json:"keyed_messages,omitempty"`
	// State is regroup, little, few or full; absent when the topic is not judged.
	State    string         `json:"state,omitempty"`
	Regroup  bool           `json:"regroup"`
	Logstash *BatchLogstash `json:"logstash,omitempty"`
}

// BatchResult is the answer of the route batching, without at, measured and window_s. Lots is the total the saving is compared to;
// Judged the topics judged, Regroup those to regroup.
type BatchResult struct {
	// Partial is true when only the most written topics are read while others are written too: Spared is then a part of the lots of the
	// topics judged.
	Partial bool     `json:"partial,omitempty"`
	Lots    *float64 `json:"lots,omitempty"`
	Judged  int      `json:"judged"`
	Regroup int      `json:"regroup"`
	// Spared is the part of the lots the topics to regroup would spare (of the cluster, or of the topics judged when Partial); absent when none is.
	Spared *float64 `json:"spared,omitempty"`
	// State is that of the cluster: regroup, few, little or full; absent when no topic is judged.
	State  string          `json:"state,omitempty"`
	Topics []BatchTopicOut `json:"topics"`
}

// sig2 rounds to two significant digits, never above max (0 for no ceiling).
func sig2(v, max float64) float64 {
	r := math.Round(v)
	if v >= 100 {
		m := math.Pow(10, math.Floor(math.Log10(v))-1)
		r = math.Round(v/m) * m
		if max > 0 && r > max {
			r = math.Floor(v/m) * m
		}
	}
	return r
}

// batchTarget is the size of lot aimed at for messages of size msg: 16 KiB if 10 messages fit, else the smallest larger size where
// they do (the largest by default), lowered to the largest multiple of 16 KiB not over the limit of the topic when it is known.
func batchTarget(msg float64, maxBytes int64) float64 {
	target := batchSizes[len(batchSizes)-1]
	for _, s := range batchSizes {
		if batchHold*msg <= s {
			target = s
			break
		}
	}
	if maxBytes > 0 && target > float64(maxBytes) {
		// Between two sizes the largest multiple of 16 KiB that fits, so that the lots still hold messages (100 000 gives 98 304).
		target = max(math.Floor(float64(maxBytes)/batchBase)*batchBase, batchBase)
	}
	return target
}

// batchTake picks the topics to regroup among the candidates, the biggest gain first: the first and those that gain at least half as much go
// together, while what is left is worth saying of base lots a second. It gives them, and the lots a second they spare.
func batchTake(cands []int, gain func(int) float64, base float64) (map[int]bool, float64) {
	taken := map[int]bool{}
	var left, spared float64
	for _, i := range cands {
		left += gain(i)
	}
	for base > 0 && len(cands) > 0 && left > batchSaving*base {
		first := gain(cands[0])
		var rest []int
		for _, i := range cands {
			if gain(i) >= first/batchAlike {
				taken[i] = true
				spared += gain(i)
				left -= gain(i)
			} else {
				rest = append(rest, i)
			}
		}
		cands = rest
	}
	return taken, spared
}

// Batching says if the lots of each topic are too small to be worth sending, and what to set to regroup them. It is pure.
func Batching(in BatchInput) BatchResult {
	res := BatchResult{Topics: []BatchTopicOut{}, Partial: in.Partial}
	gains := map[string]float64{}
	var sumLots, sumJudged float64
	// Per topic, in the order of the input: the lots a second spared over the time read, the keyed messages, and the state.
	type judged struct {
		gain, keyed, full, fullGain float64
		candidate, held             bool
	}
	js := make([]judged, len(in.Topics))
	for i, t := range in.Topics {
		o := BatchTopicOut{Topic: t.Topic, Partitions: t.Partitions, Messages: t.Messages, Lots: t.Lots}
		sumLots += max(t.Lots, 0)
		if t.Messages <= 0 || t.Bytes <= 0 || t.Lots <= 0 || t.Partitions <= 0 {
			res.Topics = append(res.Topics, o)
			continue
		}
		res.Judged++
		parts := float64(t.Partitions)
		msg := t.Bytes / t.Messages
		perLot := t.Messages / t.Lots
		o.MessagesPerLot, o.BytesPerLot, o.MessageBytes = ptr(perLot), ptr(t.Bytes/t.Lots), ptr(msg)
		target := batchTarget(msg, t.MaxMessageBytes)
		perPart := t.Messages / parts
		full := max(math.Floor(target/msg), 1)
		// batch_size is what holds the lots back when the target is above its default and they fit in that default, or hold one message (each
		// larger than it). Raising it then helps whatever the partitions receive: without keys, a producer fills a lot of one partition
		// before the next (measured on Logstash 8.19: 1 message a lot, 8 with batch_size raised, at 1.25 message a second a partition).
		held := target > batchBase && (perLot < 2 || t.Bytes/t.Lots <= batchBase)
		// The messages aimed at: as many as the target holds, no more than arrive in a second, never fewer than a lot holds.
		hold := func(rate float64) float64 { return max(math.Floor(min(target/msg, rate)), 1, perLot) }
		keyed := hold(perPart)
		tm := keyed
		if held {
			tm = hold(t.Messages)
		}
		tl := t.Messages / tm
		o.TargetBytes, o.TargetMessages, o.TargetLots = ptr(int64(target)), ptr(tm), ptr(tl)
		// Nothing is waited for when a lot already holds the messages aimed at.
		switch {
		case keyed < tm:
			o.KeyedMessages = ptr(keyed)
			o.WaitMs = ptr(sig2(tm/t.Messages*1000, 0))
		case tm > perLot:
			o.WaitMs = ptr(sig2(tm/perPart*1000, 0))
		}
		// The saving and the total are compared in lots, not in rates: a topic whose broker was mute for a while is counted over less time.
		over := 1.0
		if t.Seconds > 0 && in.ClusterSeconds > 0 {
			over = min(t.Seconds/in.ClusterSeconds, 1)
		}
		js[i] = judged{gain: (t.Lots - tl) * over, keyed: keyed, full: full, fullGain: (t.Lots - t.Messages/full) * over, candidate: t.Lots >= batchFilled*tl, held: held}
		sumJudged += t.Lots * over
		gains[t.Topic] = t.Lots - tl
		res.Topics = append(res.Topics, o)
	}
	res.Lots = in.ClusterLots
	total := sumLots
	if in.ClusterLots != nil && *in.ClusterLots > 0 {
		total = *in.ClusterLots
	} else if in.ClusterLots == nil && sumLots > 0 {
		res.Lots = &sumLots
	}
	// What the saving must exceed: the total, or, when the brokers may write topics that are not read, no more than what the judged ones
	// send.
	base := total
	if in.Partial {
		base = min(total, sumJudged)
	}
	// The candidates, the biggest gain first.
	var cands []int
	for i := range res.Topics {
		if res.Topics[i].TargetLots != nil && js[i].candidate {
			cands = append(cands, i)
		}
	}
	slices.SortStableFunc(cands, func(a, b int) int {
		return cmp.Or(cmp.Compare(js[b].gain, js[a].gain), cmp.Compare(res.Topics[a].Topic, res.Topics[b].Topic))
	})
	taken, spared := batchTake(cands, func(i int) float64 { return js[i].gain }, base)
	// The topics taken may share the batch of one pipeline: what fills their lots, the messages and bytes a second.
	var sumTarget, sumMsgs, sumBytes float64
	var shared bool
	for {
		sumTarget, sumMsgs, sumBytes = 0, 0, 0
		for _, i := range cands {
			if taken[i] {
				sumTarget += *res.Topics[i].TargetMessages
				sumMsgs += in.Topics[i].Messages
				sumBytes += in.Topics[i].Bytes
			}
		}
		shared = len(taken) >= 2 && sumTarget*batchPipelineSpare > batchPipelineMin
		// Lots that batch_size does not hold back have only the batch of the pipeline: with too few messages for it to fill, nothing regroups them.
		rest := slices.DeleteFunc(slices.Clone(cands), func(i int) bool {
			rate := in.Topics[i].Messages
			if shared {
				rate = sumMsgs
			}
			return taken[i] && !js[i].held && rate < batchPipelineRate
		})
		if len(rest) == len(cands) {
			break
		}
		for _, i := range cands {
			js[i].candidate = slices.Contains(rest, i)
		}
		cands = rest
		taken, spared = batchTake(cands, func(i int) float64 { return js[i].gain }, base)
	}
	if spared > 0 && base > 0 {
		res.Spared = ptr(min(spared/base, 1))
	}
	var fewGain float64
	var little bool
	for i := range res.Topics {
		o := &res.Topics[i]
		if o.TargetLots == nil {
			continue
		}
		switch {
		case taken[i]:
			o.State = BatchRegroup
			o.Regroup = true
			res.Regroup++
		case js[i].candidate:
			o.State = BatchLittle
			little = true
		case *o.MessagesPerLot*batchFilled < js[i].full:
			o.State = BatchFew
			fewGain += js[i].fullGain
		default:
			o.State = BatchFull
		}
	}
	// The state of the cluster: full only when the lots are, whatever a few almost empty topics weigh.
	switch {
	case res.Judged == 0:
	case res.Regroup > 0:
		res.State = BatchRegroup
	case base > 0 && fewGain > batchSaving*base:
		res.State = BatchFew
	case little:
		res.State = BatchLittle
	default:
		res.State = BatchFull
	}
	// The blocks, once the topics to regroup are known: pipeline.batch.size is one setting of the pipeline, shared between the partitions when
	// the messages have keys, and between the topics that one Logstash feeds. With several topics to regroup it is their sum when the default
	// does not hold it batchPipelineSpare times, one value and one worker size for all of them.
	var keyMax float64
	for i := range taken {
		if js[i].keyed > *res.Topics[i].MessagesPerLot {
			keyMax = max(keyMax, js[i].keyed*float64(in.Topics[i].Partitions))
		}
	}
	for i := range res.Topics {
		o, t := &res.Topics[i], in.Topics[i]
		if !o.Regroup {
			continue
		}
		parts, msg := float64(t.Partitions), *o.MessageBytes
		l := &BatchLogstash{}
		if float64(*o.TargetBytes) > batchBase {
			l.BatchSize = ptr(*o.TargetBytes)
		}
		if need := float64(*o.TargetBytes) * parts; need > batchBufferDefault {
			l.BufferMemory = ptr(int64(math.Exp2(math.Ceil(math.Log2(need)))))
		}
		pb, why, rate := float64(batchPipelineMin), "", o.Messages
		var want float64
		if shared {
			want, why, msg, rate = max(sumTarget, keyMax), "topics", sumBytes/sumMsgs, sumMsgs
		} else if js[i].keyed > *o.MessagesPerLot {
			want, why = js[i].keyed*parts, "key"
		}
		if rate >= batchPipelineRate && (want*batchPipelineSpare > batchPipelineMin || (want > 0 && l.BatchSize == nil)) {
			limit := math.Floor(batchWorkerMax / msg)
			pb = max(sig2(min(max(want, batchPipelineLinger), limit), limit), batchPipelineMin)
		}
		if pb > batchPipelineMin {
			l.PipelineBatchSize, l.PipelineFor, l.PipelineWaitMs = ptr(int64(pb)), why, ptr(sig2(pb/rate*1000, 0))
			if rate/batchWorkers >= batchPipelineRate {
				l.PipelineWait4WorkersMs = ptr(sig2(batchWorkers*pb/rate*1000, 0))
			}
		}
		if pb >= batchPipelineLinger {
			l.LingerMs = ptr(int64(batchLinger))
		}
		l.WorkerBytes = int64(math.Round(pb * msg))
		o.Logstash = l
	}
	// Biggest saving first; ties and topics not judged by name.
	idx := make([]int, len(res.Topics))
	for i := range idx {
		idx[i] = i
	}
	g := func(i int) float64 { return gains[res.Topics[i].Topic] }
	slices.SortStableFunc(idx, func(a, b int) int {
		return cmp.Or(cmp.Compare(g(b), g(a)), cmp.Compare(res.Topics[a].Topic, res.Topics[b].Topic))
	})
	sorted := make([]BatchTopicOut, len(idx))
	for k, i := range idx {
		sorted[k] = res.Topics[i]
	}
	res.Topics = sorted
	return res
}
