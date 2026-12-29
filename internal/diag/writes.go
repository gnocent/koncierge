package diag

import (
	"cmp"
	"slices"

	"koncierge/internal/rules"
)

// The states of the writes of a broker, and of the cluster.
const (
	WriteSlow    = "slow"    // three times its habit and over the limit, for 5 minutes
	WriteHigh    = "high"    // over the limit, without a verdict: habit unknown, or slow since always
	WriteOK      = "ok"      // nothing to say
	WriteQuiet   = "quiet"   // under one write a second: nothing is judged
	WriteUnknown = "unknown" // not measured
	WriteSilent  = "silent"  // the agent does not answer
	WriteEmpty   = "empty"   // the broker holds no partition
)

// The steps of a write, in the order they are tied.
const (
	StepQueue    = "queue"
	StepLeader   = "leader"
	StepCopies   = "copies"
	StepResponse = "response"
)

// CPUWarn is the part of a processor from which it is taken to saturate: the one source of the lot of the brokers, of the writes and of
// the advice of the objects.
const CPUWarn = 0.70

const (
	// writeFactor is how many times its habit a mean must reach to be slow.
	writeFactor = 3.0
	// writeRatioFloor is the lots written a second under which nothing is judged (brokermetrics.RatioFloor, which diag does not import):
	// Kafka counts the batches written, not the requests.
	writeRatioFloor = 1.0
	// writeCallsFloor is the Produce requests a second under which nothing is judged (ten a minute): Kafka counts a commit of offsets as a
	// lot, not as a request.
	writeCallsFloor = 1.0 / 6
	// writeBusyShare is the share of the time a request is under way (requests a second times the mean in seconds) from which a broker is
	// not quiet: half the time, a broker nearly blocked completing few requests, each one long.
	writeBusyShare = 0.5
)

// WriteSteps are the five steps Kafka times, in ms, each one missing when it is not read.
type WriteSteps struct {
	Queue, Leader, Copies, ResponseQueue, ResponseSend *float64
}

// WriteBroker is what is measured of a broker; every pointer is nil when the value is not read.
type WriteBroker struct {
	ID   int32
	Rack string
	// Silent: its agent is mute. Empty: it holds no partition.
	Silent, Empty bool
	// Mean is the mean of a write over the last minute (shown); Mean5 and Usual those of the last slice of 5 minutes and its habit at this hour (compared).
	Mean, Mean5, Usual, P99 *float64
	Steps                   WriteSteps
	ThrottleMs              *float64
	// Lots are the batches written a second (the weight of the means, the base of "quiet"); Messages and Bytes too; PartitionsRead those read a second.
	Lots, Messages, Bytes, PartitionsRead *float64
	// Calls are the Produce requests a second (nil at a date of the past): Lots also count the commits of offsets.
	Calls               *float64
	QueueSize, QueueMax *float64
	// HandlersFree and NetworksFree are the idle parts of the threads, from 0 to 1, Handlers and Networks their counts.
	HandlersFree, NetworksFree *float64
	Handlers, Networks         *int
	CPU                        *float64
	// CPUOfMachine says that CPU is the processor of the machine, for want of a measure of the process of the broker.
	CPUOfMachine bool
	// Machine is the processor of its machine, read when the processor above is the broker's own process.
	Machine *float64
	// SharesMachine says that other brokers run on its machine.
	SharesMachine bool
	// Unsynced: copies out of the ISR, or a reassignment under way.
	Unsynced bool
	// Fetchers is num.replica.fetchers.
	Fetchers *int
	// Led is how many partitions the broker leads, Replicas how many copies it holds.
	Led, Replicas int
}

// WriteLink counts the partitions led by Leader whose ISR holds Follower.
type WriteLink struct {
	Leader, Follower int32
	Partitions       int
}

// WriteInput is the cluster at one moment.
type WriteInput struct {
	Brokers []WriteBroker
	Links   []WriteLink
	// LimitMs is the limit in ms (the threshold slow_writes), ThrottleMs the throttling from which a quota is said (writes_throttled);
	// a throttling at 0 is the default.
	LimitMs, ThrottleMs float64
	// Named is the follower that each broker waited for at the last pass (broker -> follower): a name that does not flicker.
	Named map[int32]int32
}

// throttleMs is the throttling from which a quota is said.
func (in WriteInput) throttleMs() float64 {
	if in.ThrottleMs > 0 {
		return in.ThrottleMs
	}
	return rules.DefaultThrottleMs
}

// WriteAdvice is what to do; the fields that do not apply are absent.
type WriteAdvice struct {
	Code   string `json:"code"`
	Broker *int32 `json:"broker,omitempty"`
	Key    string `json:"key,omitempty"`
	Value  *int   `json:"value,omitempty"`
	// Times is how many times the broker named carries more than the others, to one decimal, absent under 1.5: for follower its
	// replicas against the median of the others, for relieve its lots against their mean.
	Times *float64 `json:"times,omitempty"`
	// Machine says that the processor is the machine's, not the broker's own: to lighten (relieve), or to look at first (check_cpu, which
	// Koncierge does not read there). Key, for check_cpu, is the setting of threads to try if the machine is free.
	Machine bool `json:"machine,omitempty"`
	// LeaderMs and OthersMs are why a follower is named when its own time as a leader stands out: that time, and the median of the
	// others. Absent when it is named as the only copy that the brokers that wait have in common.
	LeaderMs *float64 `json:"leader_ms,omitempty"`
	OthersMs *float64 `json:"others_ms,omitempty"`
}

// WriteStepsOut are the four steps shown; the response is the queue of the response and its sending.
type WriteStepsOut struct {
	Queue    *float64 `json:"queue,omitempty"`
	Leader   *float64 `json:"leader,omitempty"`
	Copies   *float64 `json:"copies,omitempty"`
	Response *float64 `json:"response,omitempty"`
}

// WriteBrokerOut is a broker of the answer of the route writes (without at, live and since, which the route adds).
type WriteBrokerOut struct {
	ID             int32          `json:"id"`
	Rack           string         `json:"rack,omitempty"`
	State          string         `json:"state"`
	MeanMs         *float64       `json:"mean_ms,omitempty"`
	UsualMs        *float64       `json:"usual_ms,omitempty"`
	P99Ms          *float64       `json:"p99_ms,omitempty"`
	Steps          *WriteStepsOut `json:"steps,omitempty"`
	Step           string         `json:"step,omitempty"`
	WaitsFor       *int32         `json:"waits_for,omitempty"`
	Lots           *float64       `json:"lots,omitempty"`
	PartitionsRead *float64       `json:"partitions_read,omitempty"`
	MessagesPerLot *float64       `json:"messages_per_lot,omitempty"`
	BytesPerLot    *float64       `json:"bytes_per_lot,omitempty"`
	QueueSize      *float64       `json:"queue_size,omitempty"`
	QueueMax       *float64       `json:"queue_max,omitempty"`
	Handlers       *int           `json:"handlers,omitempty"`
	HandlersBusy   *float64       `json:"handlers_busy,omitempty"`
	Networks       *int           `json:"networks,omitempty"`
	NetworkBusy    *float64       `json:"network_busy,omitempty"`
	CPU            *float64       `json:"cpu,omitempty"`
	MachineCPU     *float64       `json:"machine_cpu,omitempty"`
	ThrottleMs     *float64       `json:"throttle_ms,omitempty"`
	AcksAll        *bool          `json:"acks_all,omitempty"`
	Fetchers       *int           `json:"fetchers,omitempty"`
	Advice         *WriteAdvice   `json:"advice,omitempty"`
	// Led is the partitions the broker leads, Followers the brokers that hold a copy of them in the ISR, with how many.
	Led       *int            `json:"led,omitempty"`
	Followers []WriteFollower `json:"followers,omitempty"`
}

// WriteFollower is a broker whose ISR copies Partitions of the partitions that another leads.
type WriteFollower struct {
	Broker     int32 `json:"broker"`
	Partitions int   `json:"partitions"`
}

// WriteBusiest is the pool of threads the most occupied of the cluster.
type WriteBusiest struct {
	Broker int32   `json:"broker"`
	Pool   string  `json:"pool"` // "handlers" or "network"
	Busy   float64 `json:"busy"`
}

// WriteCause is what makes the slow brokers wait: Broker is absent when no one is named.
type WriteCause struct {
	Broker  *int32  `json:"broker,omitempty"`
	Step    string  `json:"step"`
	Waiting []int32 `json:"waiting"`
}

// WriteResult is the answer of the route writes, without at, live and since.
type WriteResult struct {
	LimitMs        float64          `json:"limit_ms"`
	State          string           `json:"state"`
	MeanMs         *float64         `json:"mean_ms,omitempty"`
	UsualMs        *float64         `json:"usual_ms,omitempty"`
	Lots           *float64         `json:"lots,omitempty"`
	MessagesPerLot *float64         `json:"messages_per_lot,omitempty"`
	BytesPerLot    *float64         `json:"bytes_per_lot,omitempty"`
	Busiest        *WriteBusiest    `json:"busiest,omitempty"`
	Cause          *WriteCause      `json:"cause,omitempty"`
	Brokers        []WriteBrokerOut `json:"brokers"`
}

func ptr[T any](v T) *T { return &v }

func ratio(a, b *float64) *float64 {
	if a == nil || b == nil || *b <= 0 {
		return nil
	}
	return ptr(*a / *b)
}

func busy(free *float64) *float64 {
	if free == nil {
		return nil
	}
	return ptr(1 - *free)
}

// responseOf is the queue of the response and its sending, summed over those that are read.
func responseOf(s WriteSteps) *float64 {
	if s.ResponseQueue == nil && s.ResponseSend == nil {
		return nil
	}
	var t float64
	for _, v := range []*float64{s.ResponseQueue, s.ResponseSend} {
		if v != nil {
			t += *v
		}
	}
	return &t
}

// longestStep is the longest of the four steps, the first in order when tied; "" when none is read.
func longestStep(s WriteStepsOut) string {
	best, step := -1.0, ""
	for _, c := range []struct {
		n string
		v *float64
	}{{StepQueue, s.Queue}, {StepLeader, s.Leader}, {StepCopies, s.Copies}, {StepResponse, s.Response}} {
		if c.v != nil && *c.v > best {
			best, step = *c.v, c.n
		}
	}
	return step
}

// quietWrites says that next to nothing is produced to a broker: under one lot a second, or under ten Produce requests a minute.
// A broker that has a request under way half the time (the requests a second times the mean in seconds reach 0.5) is not quiet: a broker nearly
// blocked completes few requests, each one long.
func quietWrites(b WriteBroker) bool {
	if m := cmp.Or(b.Mean, b.Mean5); b.Calls != nil && m != nil && *b.Calls**m/1000 >= writeBusyShare {
		return false
	}
	return b.Lots != nil && *b.Lots < writeRatioFloor || b.Calls != nil && *b.Calls < writeCallsFloor
}

// WriteStateOf is the state of a broker for a limit (ms), as the route says it.
func WriteStateOf(b WriteBroker, limit float64) string { return writeStateOf(b, limit) }

// writeStateOf is the state of a broker: slow needs a mean of 5 minutes and a habit, high is over the limit without them, and nothing is
// judged under one write a second.
func writeStateOf(b WriteBroker, limit float64) string {
	switch {
	case b.Silent:
		return WriteSilent
	case b.Empty:
		return WriteEmpty
	case quietWrites(b):
		return WriteQuiet // measured, nothing or next to nothing being written: no mean then
	case b.Mean == nil && b.Mean5 == nil:
		return WriteUnknown
	}
	// The state follows the figure shown, the last minute.
	shown := b.Mean
	if shown == nil {
		shown = b.Mean5
	}
	switch {
	case *shown <= limit:
		return WriteOK
	case b.Mean5 != nil && *b.Mean5 > limit && b.Usual != nil && *b.Usual > 0 && *b.Mean5 >= writeFactor**b.Usual:
		return WriteSlow
	}
	return WriteHigh
}

// Writes says the writes of a cluster: the state of each broker, the step that takes the time, what to do, and what makes the
// slow brokers wait. It is pure.
func Writes(in WriteInput) WriteResult {
	res := WriteResult{LimitMs: in.LimitMs, State: WriteUnknown, Brokers: []WriteBrokerOut{}}
	brokers := slices.SortedFunc(slices.Values(in.Brokers), func(a, b WriteBroker) int { return cmp.Compare(a.ID, b.ID) })
	outs := make([]WriteBrokerOut, len(brokers))
	var lots, msgs, bytes, wMean, wUsual, wMeanW, wUsualW float64
	var anyLots bool
	// The means are weighted by the lots; one measured broker without its lots makes the mean simple for all.
	weighted, anyLoad := true, false
	for _, b := range brokers {
		if !b.Silent && !b.Empty && b.Mean != nil {
			weighted = weighted && b.Lots != nil
			anyLoad = anyLoad || b.Lots != nil && *b.Lots > 0
		}
	}
	weighted = weighted && anyLoad
	for i, b := range brokers {
		o := WriteBrokerOut{ID: b.ID, Rack: b.Rack, State: writeStateOf(b, in.LimitMs), MeanMs: b.Mean, UsualMs: b.Usual, P99Ms: b.P99,
			Lots: b.Lots, PartitionsRead: b.PartitionsRead, QueueSize: b.QueueSize, QueueMax: b.QueueMax,
			Handlers: b.Handlers, Networks: b.Networks, HandlersBusy: busy(b.HandlersFree), NetworkBusy: busy(b.NetworksFree),
			CPU: b.CPU, MachineCPU: b.Machine, ThrottleMs: b.ThrottleMs, Fetchers: b.Fetchers,
			MessagesPerLot: ratio(b.Messages, b.Lots), BytesPerLot: ratio(b.Bytes, b.Lots), Led: ptr(b.Led)}
		for _, l := range in.Links {
			if l.Leader == b.ID && l.Partitions > 0 && l.Follower != b.ID {
				o.Followers = append(o.Followers, WriteFollower{Broker: l.Follower, Partitions: l.Partitions})
			}
		}
		slices.SortFunc(o.Followers, func(x, y WriteFollower) int {
			return cmp.Or(cmp.Compare(y.Partitions, x.Partitions), cmp.Compare(x.Broker, y.Broker))
		})
		if b.Silent || b.Empty {
			o.MeanMs, o.UsualMs, o.P99Ms = nil, nil, nil
		}
		st := WriteStepsOut{Queue: b.Steps.Queue, Leader: b.Steps.Leader, Copies: b.Steps.Copies, Response: responseOf(b.Steps)}
		if st != (WriteStepsOut{}) {
			o.Steps, o.Step = &st, longestStep(st)
		}
		if b.Steps.Copies != nil {
			switch {
			case *b.Steps.Copies > 0:
				o.AcksAll = ptr(true)
			case b.Lots != nil && *b.Lots >= writeRatioFloor:
				o.AcksAll = ptr(false)
			}
		}
		outs[i] = o
		if b.Silent || b.Empty {
			continue
		}
		if b.Lots != nil {
			lots, anyLots = lots+*b.Lots, true
			if b.Messages != nil {
				msgs += *b.Messages
			}
			if b.Bytes != nil {
				bytes += *b.Bytes
			}
		}
		if b.Mean != nil {
			w := 1.0
			if weighted {
				w = *b.Lots
			}
			wMean, wMeanW = wMean+*b.Mean*w, wMeanW+w
			if b.Usual != nil {
				wUsual, wUsualW = wUsual+*b.Usual*w, wUsualW+w
			}
		}
		for _, p := range []struct {
			pool string
			free *float64
		}{{"handlers", b.HandlersFree}, {"network", b.NetworksFree}} {
			if p.free != nil && (res.Busiest == nil || 1-*p.free > res.Busiest.Busy) {
				res.Busiest = &WriteBusiest{Broker: b.ID, Pool: p.pool, Busy: 1 - *p.free}
			}
		}
	}
	if wMeanW > 0 {
		res.MeanMs = ptr(wMean / wMeanW)
	}
	if wUsualW > 0 {
		res.UsualMs = ptr(wUsual / wUsualW)
	}
	if anyLots {
		res.Lots = &lots
		res.MessagesPerLot, res.BytesPerLot = ratio(&msgs, &lots), ratio(&bytes, &lots)
	}
	adviseWrites(in, brokers, outs, &res)
	res.Brokers = outs
	return res
}

// WriteLimitMs is the time, in ms, over which a write is long: the default of the threshold slow_writes, which sets the limit of the route and of the advice.
const WriteLimitMs = rules.DefaultSlowWriteMs
