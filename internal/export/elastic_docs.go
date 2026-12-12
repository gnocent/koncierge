package export

import (
	"math"
	"net"
	"strconv"
	"strings"
	"time"
)

// esEmit takes one document for a data stream. id is the _id of the document,
// empty when Elasticsearch makes it (a time series makes it of its dimensions
// and its timestamp). An error stops the build: nothing more can be sent.
type esEmit func(stream, id string, doc map[string]any) error

const (
	// esModule is the event.module of the levels of Koncierge; the metricsets of
	// Metricbeat keep theirs, kafka.
	esModule = "koncierge"
	// esKafkaModule is the event.module of the documents that follow Metricbeat.
	esKafkaModule = "kafka"
)

// esWhole says that a figure was measured: Unknown is negative, and so is no
// figure of the frame that was.
func esWhole(v int64) bool { return v >= 0 }

// esFinite says that a rate was measured and can be written.
func esFinite(v float64) bool { return v >= 0 && !math.IsInf(v, 0) }

// esSeconds turns a delay in milliseconds into seconds.
func esSeconds(ms int64) float64 { return float64(ms) / 1000 }

// esFrameDocs turns a frame into documents, a level after the other, handing each
// to emit as soon as it is made: a cluster at the cap holds half a million of
// them, which are never all in memory.
//
// Metricbeat documents: partition, one per replica of a partition, and
// consumergroup, one per group on a partition. Koncierge documents, in the same
// stream under event.dataset koncierge.*: cluster, broker, topic, group and
// problem. The lag stream holds one per group on a topic. A figure that is
// Unknown is left out.
func esFrameDocs(f *Frame, emit esEmit) error {
	d := newEsDocs(f)
	for _, level := range []func(esEmit) error{d.cluster, d.brokers, d.brokerMetrics, d.hostMetrics, d.topics, d.groups, d.problems, d.partitions, d.positions, d.pairs} {
		if err := level(emit); err != nil {
			return err
		}
	}
	return nil
}

// esDocs makes the documents of one frame.
type esDocs struct {
	f      *Frame
	at     string // @timestamp
	period int64  // in milliseconds, 0 when the frame has none
	// What the documents of a level take from another.
	address   map[int32]string
	groupByID map[string]*Group
	rates     map[string]float64
}

func newEsDocs(f *Frame) *esDocs {
	at := f.At
	if at.IsZero() {
		at = time.Now()
	}
	d := &esDocs{f: f, at: at.UTC().Format(time.RFC3339Nano), period: f.Period.Milliseconds(),
		address: make(map[int32]string, len(f.Brokers)), groupByID: make(map[string]*Group, len(f.Groups)), rates: make(map[string]float64, len(f.Topics))}
	for i := range f.Brokers {
		if b := &f.Brokers[i]; b.Host != "" {
			d.address[b.ID] = esBrokerAddress(b)
		}
	}
	for i := range f.Groups {
		d.groupByID[f.Groups[i].ID] = &f.Groups[i]
	}
	for i := range f.Topics {
		if esFinite(f.Topics[i].Rate) {
			d.rates[f.Topics[i].Name] = f.Topics[i].Rate
		}
	}
	return d
}

func esBrokerAddress(b *Broker) string {
	return net.JoinHostPort(b.Host, strconv.Itoa(int(b.Port)))
}

// start makes a document of the metrics stream with what all of them hold, and
// gives it with its kafka object.
func (d *esDocs) start(dataset, module, metricset string) (doc, kafka map[string]any) {
	cluster := map[string]any{"name": d.f.Cluster}
	if d.f.KafkaID != "" {
		cluster["id"] = d.f.KafkaID
	}
	kafka = map[string]any{"cluster": cluster}
	set := map[string]any{"name": metricset}
	if d.period > 0 {
		set["period"] = d.period
	}
	doc = map[string]any{
		"@timestamp": d.at,
		"event":      map[string]any{"dataset": dataset, "module": module},
		"metricset":  set,
		"service":    map[string]any{"type": "kafka"},
		"kafka":      kafka,
	}
	return doc, kafka
}

func (d *esDocs) cluster(emit esEmit) error {
	doc, kafka := d.start("koncierge.cluster", esModule, "cluster")
	t := &d.f.Totals
	c := kafka["cluster"].(map[string]any)
	for name, v := range map[string]int{"brokers_online": t.BrokersOnline, "brokers_lost": t.BrokersLost,
		"topics": t.Topics, "partitions": t.Partitions, "groups": t.Groups} {
		if esWhole(int64(v)) { // a cluster that could not be read has no count
			c[name] = v
		}
	}
	c["problems"] = map[string]any{"severe": t.Severe, "warn": t.Warn, "info": t.Info}
	return emit(esStreamMetrics, "", doc)
}

func (d *esDocs) brokers(emit esEmit) error {
	for i := range d.f.Brokers {
		b := &d.f.Brokers[i]
		doc, kafka := d.start("koncierge.broker", esModule, "broker")
		broker := map[string]any{"id": b.ID, "online": b.Online, "partitions": b.Partitions, "leaders": b.Leaders}
		if b.Rack != "" {
			broker["rack"] = b.Rack
		}
		if b.Host != "" {
			broker["host"] = b.Host
			broker["address"] = esBrokerAddress(b)
		}
		disk := map[string]any{}
		if esWhole(b.DiskUsed) {
			disk["used_bytes"] = b.DiskUsed
		}
		if esWhole(b.DiskTotal) {
			disk["total_bytes"] = b.DiskTotal
		}
		if len(disk) > 0 {
			broker["disk"] = disk
		}
		kafka["broker"] = broker
		if err := emit(esStreamMetrics, "", doc); err != nil {
			return err
		}
	}
	return nil
}

func (d *esDocs) topics(emit esEmit) error {
	for i := range d.f.Topics {
		t := &d.f.Topics[i]
		doc, kafka := d.start("koncierge.topic", esModule, "topic")
		topic := map[string]any{"name": t.Name, "partitions": t.Partitions, "under_replicated": t.UnderReplicated}
		if esWhole(t.Bytes) {
			topic["size_bytes"] = t.Bytes
		}
		if esFinite(t.Rate) {
			topic["produce_rate"] = t.Rate
		}
		kafka["topic"] = topic
		if err := emit(esStreamMetrics, "", doc); err != nil {
			return err
		}
	}
	return nil
}

func (d *esDocs) problems(emit esEmit) error {
	for i := range d.f.Problems {
		p := &d.f.Problems[i]
		doc, kafka := d.start("koncierge.problem", esModule, "problem")
		problem := map[string]any{"id": p.ID, "kind": p.Kind, "severity": p.Severity, "total": p.Total}
		if p.Subject != "" {
			problem["subject"] = p.Subject
		}
		if !p.Since.IsZero() {
			problem["since"] = p.Since.UTC().Format(time.RFC3339Nano)
		}
		kafka["problem"] = problem
		if err := emit(esStreamMetrics, "", doc); err != nil {
			return err
		}
	}
	return nil
}

// esBracket gives the bounds of a delay in seconds. A delay with no bounds is
// caught up when nothing is behind, and unknown otherwise; hasHi is false for a
// delay with no known end.
func esBracket(lag int64, b *Behind) (lo, hi float64, hasLo, hasHi bool) {
	switch {
	case b != nil:
		return esSeconds(b.Lo), esSeconds(b.Hi), true, !b.Open
	case lag == 0:
		return 0, 0, true, true
	}
	return 0, 0, false, false
}

func (d *esDocs) groups(emit esEmit) error {
	for i := range d.f.Groups {
		g := &d.f.Groups[i]
		doc, kafka := d.start("koncierge.group", esModule, "group")
		group := map[string]any{"id": g.ID, "state": g.State, "members": g.Members}
		if esWhole(g.Lag) {
			group["lag_sum"] = g.Lag
		}
		if esFinite(g.Read) {
			group["consume_rate"] = g.Read
		}
		kafka["consumergroup"] = group
		if lo, hi, hasLo, hasHi := esBracket(g.Lag, g.Behind); hasLo && !g.Share {
			lag := map[string]any{"seconds_lower": lo}
			if hasHi {
				lag["seconds_upper"] = hi
			}
			kafka["lag"] = lag
		}
		if err := emit(esStreamMetrics, "", doc); err != nil {
			return err
		}
	}
	return nil
}

// partitions makes the partition metricset of Metricbeat: a document for each
// replica, with the size that this replica holds, and the speed of production
// on the one of the leader.
func (d *esDocs) partitions(emit esEmit) error {
	for i := range d.f.Partitions {
		p := &d.f.Partitions[i]
		replicas := p.Replicas
		if len(replicas) == 0 {
			replicas = []int32{p.Leader} // as kafkabeat does, so that the partition has a document
		}
		for j, r := range replicas {
			doc, kafka := d.start("kafka.partition", esKafkaModule, "partition")
			id := strconv.Itoa(int(p.ID))
			part := map[string]any{"id": p.ID, "topic_id": id + "-" + p.Topic}
			inner := map[string]any{"id": p.ID, "leader": p.Leader, "is_leader": r == p.Leader}
			if r >= 0 {
				inner["replica"] = r
				inner["insync_replica"] = esHas(p.ISR, r)
				part["topic_broker_id"] = id + "-" + p.Topic + "-" + strconv.Itoa(int(r))
				broker := map[string]any{"id": r}
				if a, ok := d.address[r]; ok {
					broker["address"] = a
				}
				kafka["broker"] = broker
			}
			part["partition"] = inner
			offset := map[string]any{}
			if esWhole(p.Newest) {
				offset["newest"] = p.Newest
			}
			if esWhole(p.Oldest) {
				offset["oldest"] = p.Oldest
			}
			if len(offset) > 0 {
				part["offset"] = offset
			}
			if j < len(p.ReplicaBytes) && esWhole(p.ReplicaBytes[j]) {
				part["size_bytes"] = p.ReplicaBytes[j]
			}
			if r == p.Leader && esFinite(p.Rate) {
				part["produce_rate"] = p.Rate
			}
			kafka["topic"] = map[string]any{"name": p.Topic}
			kafka["partition"] = part
			if a, ok := d.address[p.Leader]; ok {
				doc["service"].(map[string]any)["address"] = a
			}
			if err := emit(esStreamMetrics, "", doc); err != nil {
				return err
			}
		}
	}
	return nil
}

func esHas(ids []int32, id int32) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

// positions makes the consumergroup metricset of Metricbeat: a document for a
// group on a partition. The frame holds no time lag of a partition, so there is
// none in them.
func (d *esDocs) positions(emit esEmit) error {
	for i := range d.f.Positions {
		p := &d.f.Positions[i]
		doc, kafka := d.start("kafka.consumergroup", esKafkaModule, "consumergroup")
		group := map[string]any{"id": p.Group, "topic": p.Topic, "partition": p.Partition, "offset": p.Committed}
		if esWhole(p.Lag) {
			group["consumer_lag"] = p.Lag
		}
		kafka["topic"] = map[string]any{"name": p.Topic}
		kafka["partition"] = map[string]any{"id": p.Partition, "topic_id": strconv.Itoa(int(p.Partition)) + "-" + p.Topic}
		kafka["consumergroup"] = group
		if err := emit(esStreamMetrics, "", doc); err != nil {
			return err
		}
	}
	return nil
}

// pairs makes the lag stream: a document for a group on a topic, with the names
// of the lag documents of kafkabeat where the frame holds the figure.
func (d *esDocs) pairs(emit esEmit) error {
	for i := range d.f.Pairs {
		p := &d.f.Pairs[i]
		cluster := map[string]any{"name": d.f.Cluster}
		if d.f.KafkaID != "" {
			cluster["id"] = d.f.KafkaID
		}
		group := map[string]any{"id": p.Group}
		if g, ok := d.groupByID[p.Group]; ok {
			group["state"], group["members"] = g.State, g.Members
		}
		lag := map[string]any{"commit_before_log_start": p.Lost}
		if esWhole(p.Lag) {
			lag["offsets_sum"] = p.Lag
		}
		if lo, hi, hasLo, hasHi := esBracket(p.Lag, p.Behind); hasLo && !p.Share {
			lag["seconds_lower"] = lo
			lag["method"] = "bracket"
			if hasHi {
				lag["seconds_upper"] = hi
			} else {
				lag["method"] = "bracket_open"
			}
		}
		if esFinite(p.Read) {
			lag["consume_rate"] = p.Read
		}
		if r, ok := d.rates[p.Topic]; ok {
			lag["produce_rate"] = r
		}
		if p.Retention > 0 {
			lag["retention_ms"] = p.Retention
		}
		doc := map[string]any{
			"@timestamp": d.at,
			"event":      map[string]any{"dataset": "koncierge.lag", "module": esModule},
			"kafka": map[string]any{
				"cluster":       cluster,
				"topic":         map[string]any{"name": p.Topic},
				"consumergroup": group,
				"lag":           lag,
			},
		}
		if err := emit(esStreamLag, "", doc); err != nil {
			return err
		}
	}
	return nil
}

// esEventDoc makes the document of an event, and its _id, which is the one of the
// event: a send that is made again meets the same _id and is refused with a 409.
func esEventDoc(e *Event) (id string, doc map[string]any) {
	ev := map[string]any{"dataset": "koncierge.event", "kind": "event", "module": esModule, "id": e.ID}
	if e.Type != "" {
		ev["type"] = e.Type
	}
	if e.Severity != "" {
		ev["severity"] = e.Severity
	}
	if e.Source != "" {
		ev["category"] = e.Source
	}
	doc = map[string]any{
		"@timestamp": e.At.UTC().Format(time.RFC3339Nano),
		"event":      ev,
		"message":    e.Message,
	}
	if e.Cluster != "" {
		doc["kafka"] = map[string]any{"cluster": map[string]any{"name": e.Cluster}}
	}
	if e.Link != "" {
		doc["url"] = map[string]any{"path": e.Link}
	}
	fields := make(map[string]any, len(e.Fields)+1)
	for k, v := range e.Fields {
		// A dot in a name would make a path of it, and a name used twice as a
		// value and as an object would not map.
		if k = strings.ReplaceAll(k, ".", "_"); k != "" {
			fields[k] = v
		}
	}
	if e.Subject != "" {
		fields["subject"] = e.Subject
	}
	if len(fields) > 0 {
		doc["koncierge"] = fields
	}
	return e.ID, doc
}
