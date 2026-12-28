package clusters

import (
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// The ways to ask for a reading, as the screen and the assistant name them.
const (
	modeLast   = "last"
	modeDate   = "date"
	modeAround = "around"
	modeOffset = "from_offset"
	modeTail   = "tail"
)

// What the estimate says to the person, as codes the screen turns into sentences.
const (
	noteApproxRate     = "approx_rate"    // the rate of a partition is the rate of the topic over its partitions
	noteMeanFromDisk   = "mean_from_disk" // the mean size comes from the size on disk, and Kafka gives whole batches
	noteHoles          = "holes"          // a compacted or transactional topic can hold fewer messages than offsets
	noteOnePer         = "one_per_partition"
	noteNoBrokerFilter = "no_broker_filter" // Kafka does not filter on the broker: a filter reads the whole window
	noteRateUnknown    = "rate_unknown"
	noteMeanUnknown    = "mean_unknown"
)

// estimateIn is what the estimate of a reading is made of: the partitions of the topic with their start and end
// as the last reading of the offsets has them, its rate and mean size, and what the reading asks. Nothing in it
// comes from the cluster at the time of the request.
type estimateIn struct {
	Mode string
	// Partitions are the ids of the topic; Start and End their offsets (a partition missing from End is unknown).
	Partitions []int32
	Start, End map[int32]int64
	// Leaders is the broker that leads each partition, as the collection knows it (a partition without one is left out).
	Leaders map[int32]int32
	// Rate is the speed of the topic in messages a second; RateKnown says that it was measured.
	Rate      float64
	RateKnown bool
	// Mean is the mean size of a message in bytes (the size on disk over the offsets), 0 when it is not known
	// (a compacted topic).
	Mean int64
	// Compacted says that the topic keeps the last message of each key, or may hold transactions: fewer messages than offsets.
	Compacted bool
	// Partition is the partition asked, nil for all of them.
	Partition *int32
	// Subset is the partitions of a list such as "5,8-15", sorted; nil when the request names none.
	Subset   []int32
	N, Limit int
	// FromMS and UntilMS bound a reading by dates (UntilMS is the time of the request when the caller gives none).
	FromMS, UntilMS int64
	Around          int64
	Before, After   int
	Offset          int64
	Filtered        bool
	// KeyPartition is the partition of the exact key asked for, nil for none (see exactKeyPartition); KeyPartitionCRC32 is the one that librdkafka gives.
	KeyPartition, KeyPartitionCRC32 *int
}

// readEstimate is what a reading is expected to cost, from the collection alone.
type readEstimate struct {
	Mode string `json:"mode"`
	// Partitions is the partitions that the reading goes over.
	Partitions int `json:"partitions"`
	// Brokers is the brokers that lead those partitions, as the collection knows them: where the reading goes to fetch.
	Brokers int `json:"brokers"`
	// Held is the offsets that those partitions hold now.
	Held int64 `json:"held"`
	// Messages is the offsets that the reading goes through, nil when it cannot be told (no rate measured for a
	// reading by dates). With a filter it is the whole window, up to the 200,000 messages of a reading.
	Messages *int64 `json:"messages,omitempty"`
	// Kept is the most messages that the reading gives.
	Kept *int64 `json:"kept,omitempty"`
	// Bytes is the size on disk of the messages that the reading goes through, nil when it is not known.
	Bytes *int64 `json:"bytes,omitempty"`
	// MeanSize is the mean size of a message used for Bytes, nil when not known.
	MeanSize *int64 `json:"mean_size,omitempty"`
	// Rate is the messages a second of what the reading goes over (the topic, or one partition of it).
	Rate *float64 `json:"rate,omitempty"`
	// DurationMS is the time that the reading may take, at most: the bound of a reading, which is all that is
	// known of its latency (a tail goes on for its 10 minutes).
	DurationMS int64 `json:"duration_ms"`
	// Filtered says that a filter is in the request, so that the whole window is read: Kafka does not filter on the broker.
	Filtered bool `json:"filtered"`
	// StopsOn lists what bounds the reading before its window is over: scan (200,000 messages) or bytes (8 MiB).
	StopsOn []string `json:"stops_on,omitempty"`
	// KeyPartition is the partition that the key of the only block "key equals" is written to by the default partitioner of Kafka
	// clients: the reading could go to that one partition. Only for a single block of that kind, on a key read as text, and for a
	// caller whose masking does not aim at the key; nothing otherwise. It is the key as typed, where the block ignores the case; a
	// producer with a partitioner of its own writes elsewhere: the screen says so.
	KeyPartition *int `json:"key_partition,omitempty"`
	// KeyPartitionCRC32 is the partition of the same key for librdkafka (CRC32 of the key, its default partitioner), told in the same case as
	// KeyPartition, and to be verified: it is nil when it is the same as KeyPartition (one partition for both).
	KeyPartitionCRC32 *int `json:"key_partition_crc32,omitempty"`
	// UnknownPartitions names the partitions whose end is not known: Held leaves them out, and Messages and Bytes are not told.
	UnknownPartitions []int32 `json:"unknown_partitions,omitempty"`
	// Refusal is a reason that the request is refused for, a code (too_many_partitions); nothing else is told then.
	Refusal string   `json:"refusal,omitempty"`
	Notes   []string `json:"notes,omitempty"`
}

func i64(n int64) *int64 { return &n }

// estimateRead says what a reading costs: the offsets it goes through, the size of those, the time it is given.
// It is a pure function of what the collection knows.
func estimateRead(in estimateIn) readEstimate {
	out := readEstimate{Mode: in.Mode, DurationMS: scanBudget.Milliseconds(), Filtered: in.Filtered, KeyPartition: in.KeyPartition}
	if in.KeyPartition != nil && in.KeyPartitionCRC32 != nil && *in.KeyPartition != *in.KeyPartitionCRC32 {
		out.KeyPartitionCRC32 = in.KeyPartitionCRC32
	}
	targets := in.Partitions
	if in.Subset != nil {
		targets = in.Subset
	}
	if in.Partition != nil {
		targets = []int32{*in.Partition}
	}
	sizes := map[int32]int64{}
	for _, id := range targets {
		if e, ok := in.End[id]; ok {
			sizes[id] = max(0, e-in.Start[id])
			out.Held += sizes[id]
		} else if in.Mode != modeTail {
			out.UnknownPartitions = append(out.UnknownPartitions, id)
		}
	}
	out.Partitions = len(targets)
	out.Brokers = leaderCount(in.Leaders, targets)
	if in.Mean > 0 {
		out.MeanSize = i64(in.Mean)
	} else {
		out.Notes = append(out.Notes, noteMeanUnknown)
	}
	if in.Compacted {
		out.Notes = append(out.Notes, noteHoles)
	}
	if in.Filtered {
		out.Notes = append(out.Notes, noteNoBrokerFilter)
	}
	perPartition := 0.0
	if len(in.Partitions) > 0 && in.RateKnown {
		perPartition = in.Rate / float64(len(in.Partitions))
	}
	// rate is the speed of what the reading goes over.
	if in.RateKnown {
		rate := rateOf(in, perPartition, len(targets))
		if in.Partition != nil || in.Subset != nil {
			out.Notes = append(out.Notes, noteApproxRate)
		}
		out.Rate = &rate
	} else {
		out.Notes = append(out.Notes, noteRateUnknown)
	}

	if in.Partition == nil && (in.Mode == modeAround || in.Mode == modeOffset) {
		out.Refusal = "partition_needed"
		return out
	}
	var window int64 // the offsets that the window holds, -1 for not known
	switch in.Mode {
	case modeLast:
		// The reading refuses on the partitions the topic has, not on those that hold something now.
		if in.Partition == nil && len(targets) > maxLastPartitions {
			out.Refusal = "too_many_partitions"
			return out
		}
		share, onePer := lastShares(in.N, targets, sizes)
		for _, n := range share {
			window += n
		}
		out.Partitions = len(share)
		out.Brokers = leaderCount(in.Leaders, slices.Collect(maps.Keys(share)))
		if onePer {
			out.Notes = append(out.Notes, noteOnePer)
		}
		out.Kept = i64(min(window, int64(in.N)))
	case modeDate:
		secs := float64(in.UntilMS-in.FromMS) / 1000
		switch {
		case in.UntilMS <= in.FromMS:
			window = 0
		case !in.RateKnown:
			window = -1
		default:
			window = min(out.Held, int64(math.Ceil(secs*rateOf(in, perPartition, len(targets)))))
		}
		out.Kept = i64(int64(in.Limit))
	case modeAround:
		window = min(int64(in.Before+in.After+1), max(0, in.End[*in.Partition]-max(0, in.Around-int64(in.Before))))
		out.Kept = i64(min(window, int64(in.Limit)))
	case modeOffset:
		window = max(0, in.End[*in.Partition]-in.Offset)
		out.Kept = i64(min(window, int64(in.Limit)))
	case modeTail:
		out.DurationMS = tailFor.Milliseconds()
		window = -1
	}
	// What an unknown partition holds is not 0: no total is told, but a window of dates that is empty stays empty.
	if len(out.UnknownPartitions) > 0 && !(in.Mode == modeDate && in.UntilMS <= in.FromMS) {
		window = -1
		if in.Mode == modeLast {
			out.Partitions, out.Brokers = len(targets), leaderCount(in.Leaders, targets)
		}
		if in.Mode != modeDate {
			out.Kept = nil
		}
	}
	if window >= 0 && in.Mode != modeTail {
		// Without a filter the reading stops at its page; with one it goes through the whole window.
		through := window
		if !in.Filtered && in.Mode != modeLast && in.Kept() > 0 {
			page := in.Kept()
			// The first round of several partitions judges a chunk of each, which can exceed the page.
			if active := activeOf(sizes); in.Partition == nil && active > 0 {
				page = int64(active * roundChunk(in.Limit, 0, active))
			}
			through = min(window, page)
		}
		if through > maxScanned {
			through = maxScanned
			out.StopsOn = append(out.StopsOn, "scan")
		}
		out.Messages = i64(through)
		if in.Mean > 0 {
			b := through * in.Mean
			if b > maxReadBytes {
				out.StopsOn = append(out.StopsOn, "bytes")
			}
			out.Bytes = i64(b)
			out.Notes = append(out.Notes, noteMeanFromDisk)
		}
	}
	return out
}

// activeOf counts the partitions that hold something.
func activeOf(sizes map[int32]int64) int {
	n := 0
	for _, size := range sizes {
		if size > 0 {
			n++
		}
	}
	return n
}

// Kept is the most messages that the page of the reading holds.
func (in estimateIn) Kept() int64 {
	if in.Mode == modeDate || in.Mode == modeAround || in.Mode == modeOffset {
		return int64(in.Limit)
	}
	return 0
}

// leaderCount is how many brokers lead the partitions: the collection's leaders, those without one not counted.
func leaderCount(leaders map[int32]int32, ids []int32) int {
	seen := map[int32]bool{}
	for _, id := range ids {
		if l, ok := leaders[id]; ok && l >= 0 {
			seen[l] = true
		}
	}
	return len(seen)
}

func rateOf(in estimateIn, perPartition float64, targets int) float64 {
	if in.Partition != nil || in.Subset != nil {
		return perPartition * float64(targets)
	}
	return in.Rate
}

// estimate serves the cost of a reading before it is asked, from the collection alone: no call to the cluster.
// The request carries what the reading would: mode, partition (none: all), the bounds of the mode and the filters.
func (h *handlers) estimate(w http.ResponseWriter, r *http.Request) {
	c, topic, ok := h.messageAccess(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	tp := v.Topology.Topic(topic)
	if tp == nil {
		h.s.Fail(w, r, api.NotFound("unknown topic"))
		return
	}
	q := r.URL.Query()
	in := estimateIn{Mode: q.Get("mode"), Limit: defaultMessages}
	switch in.Mode {
	case modeLast, modeDate, modeAround, modeOffset, modeTail:
	default:
		h.s.Fail(w, r, api.BadRequest("mode is last, date, around, from_offset or tail"))
		return
	}
	want, err := readFilters(q)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	mv := h.maskView(r, topic)
	if h.refuseForcedValue(w, r, want, mv, topic) { // the estimate refuses what the reading refuses
		return
	}
	in.Filtered = want.any()
	in.KeyPartition = exactKeyPartition(want, len(tp.Partitions), mv)
	in.KeyPartitionCRC32 = exactKeyPartitionCRC32(want, len(tp.Partitions), mv)
	if p := q.Get("partition"); strings.ContainsAny(p, ",-") {
		ranges, ok := partitionRanges(p)
		if !ok {
			h.s.Fail(w, r, api.BadRequest("partition is a number, a list such as 5,8-15, or all"))
			return
		}
		ids := make([]int32, len(tp.Partitions))
		for i := range tp.Partitions {
			ids[i] = tp.Partitions[i].ID
		}
		slices.Sort(ids)
		if in.Subset, ok = idsInRanges(ranges, ids); !ok {
			h.s.Fail(w, r, api.NotFound("unknown partition"))
			return
		}
	} else if p != "" && p != "all" {
		id, err := strconv.ParseInt(p, 10, 32)
		if err != nil || id < 0 {
			h.s.Fail(w, r, api.BadRequest("partition is a number, or all"))
			return
		}
		part := int32(id)
		if !tpHas(tp, part) {
			h.s.Fail(w, r, api.NotFound("unknown partition"))
			return
		}
		in.Partition = &part
	}
	if in.Subset != nil && in.Mode == modeTail {
		h.s.Fail(w, r, api.BadRequest("tail takes one partition, or all"))
		return
	}
	if in.Partition == nil && (in.Mode == modeAround || in.Mode == modeOffset) {
		h.s.Fail(w, r, api.BadRequest(in.Mode+" needs a partition: an offset means a message on one partition only"))
		return
	}
	if in.Limit, err = api.IntParam(r, "limit", defaultMessages, 1, maxMessages); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	switch in.Mode {
	case modeLast:
		if in.N, err = api.IntParam(r, "last", defaultMessages, 1, maxMessages); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	case modeDate:
		from, err := h.s.TimeOrSpanParam(r, "from")
		if err != nil || q.Get("from") == "" {
			if err == nil {
				err = api.BadRequest("date needs from")
			}
			h.s.Fail(w, r, err)
			return
		}
		until, err := h.s.TimeOrSpanParam(r, "until") // none: now
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		in.FromMS, in.UntilMS = from.UnixMilli(), until.UnixMilli()
	case modeAround:
		if in.Around, err = strconv.ParseInt(q.Get("around"), 10, 64); err != nil || in.Around < 0 {
			h.s.Fail(w, r, api.BadRequest("around must be a positive number"))
			return
		}
		if in.Before, err = api.IntParam(r, "before", defaultBefore, 0, maxMessages); err != nil {
			h.s.Fail(w, r, err)
			return
		}
		if in.After, err = api.IntParam(r, "after", defaultAfter, 0, maxMessages); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	case modeOffset:
		if q.Get("offset") != "" {
			if in.Offset, err = strconv.ParseInt(q.Get("offset"), 10, 64); err != nil || in.Offset < 0 {
				h.s.Fail(w, r, api.BadRequest("offset must be a positive number"))
				return
			}
		}
	}
	input, err := c.input(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	in.Leaders = map[int32]int32{}
	for i := range tp.Partitions {
		in.Partitions = append(in.Partitions, tp.Partitions[i].ID)
		in.Leaders[tp.Partitions[i].ID] = tp.Partitions[i].Leader
	}
	if s := v.Snapshot.Offsets; v.Live && s != nil {
		in.Start, in.End = s.Start[topic], s.End[topic]
	}
	in.Rate, in.RateKnown = input.Rates[topic], input.Rates != nil && !input.RateUnknown[topic]
	in.Mean = input.Means[topic]
	in.Compacted = hasCompaction(tp)
	if in.Start == nil {
		in.Start = map[int32]int64{}
	}
	if in.End == nil {
		in.End = map[int32]int64{}
	}
	api.WriteJSON(w, http.StatusOK, estimateRead(in))
}

func tpHas(tp *source.Topic, id int32) bool {
	for i := range tp.Partitions {
		if tp.Partitions[i].ID == id {
			return true
		}
	}
	return false
}

// exactKey is the exact key of a reading, when the reading asks for nothing else than that: one block "key equals" in where, no other
// filter, the key read as text. A caller whose masking aims at the key gets none: the block would judge the mask.
func exactKey(f filters, partitions int, mv *maskView) []byte {
	w := f.where
	if w == nil || len(w.And) != 1 || len(w.Or) != 0 || partitions < 1 || (mv != nil && mv.key) {
		return nil
	}
	if f.key != "" || f.value != "" || f.decoded != "" || f.header != nil || f.field != nil || (f.keyAs != "" && f.keyAs != asAuto && f.keyAs != asText) || f.valueAs == asKafka {
		return nil
	}
	if b := w.And[0]; b.On != onKey || b.Op != opEq || b.Value == "" {
		return nil
	}
	return []byte(w.And[0].Value)
}

// exactKeyPartition is the partition that the exact key of a reading is written to by the partitioner of the Java clients and of franz-go
// (the murmur2 of the key); a producer with a partitioner of its own, or a topic whose partitions were added since the key was written, puts
// it elsewhere. See exactKey for when there is one.
func exactKeyPartition(f filters, partitions int, mv *maskView) *int {
	key := exactKey(f, partitions, mv)
	if key == nil {
		return nil
	}
	p := kafkaclient.KeyPartition(key, partitions)
	return &p
}

// exactKeyPartitionCRC32 is the partition of the same key for librdkafka (the CRC32 of the key), in the same cases as exactKeyPartition.
func exactKeyPartitionCRC32(f filters, partitions int, mv *maskView) *int {
	key := exactKey(f, partitions, mv)
	if key == nil {
		return nil
	}
	p := kafkaclient.KeyPartitionCRC32(key, partitions)
	return &p
}
