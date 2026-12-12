package export

import (
	"time"

	cpb "go.opentelemetry.io/proto/otlp/common/v1"
	mpb "go.opentelemetry.io/proto/otlp/metrics/v1"
	rpb "go.opentelemetry.io/proto/otlp/resource/v1"

	"koncierge/internal/buildinfo"
)

// otlpMetric is a metric of the OTLP output: a gauge, or a cumulative sum that
// goes up and down. The table at the top of otlp.go lists them.
type otlpMetric struct {
	name, unit, description string
	sum                     bool
}

func otlpGauge(name, unit, description string) *otlpMetric {
	return &otlpMetric{name: name, unit: unit, description: description}
}

func otlpSum(name, unit, description string) *otlpMetric {
	return &otlpMetric{name: name, unit: unit, description: description, sum: true}
}

// The metrics of the kafkametrics receiver.
var (
	otlpBrokers              = otlpSum("kafka.brokers", "{brokers}", "Number of brokers in the cluster.")
	otlpTopicPartitions      = otlpSum("kafka.topic.partitions", "{partitions}", "Number of partitions in topic.")
	otlpPartitionOffset      = otlpGauge("kafka.partition.current_offset", "1", "Current offset of partition of topic.")
	otlpPartitionOldest      = otlpGauge("kafka.partition.oldest_offset", "1", "Oldest offset of partition of topic.")
	otlpPartitionReplicas    = otlpSum("kafka.partition.replicas", "{replicas}", "Number of replicas for topic partition.")
	otlpPartitionInSync      = otlpSum("kafka.partition.replicas_in_sync", "{replicas}", "Number of synchronized replicas of topic partition.")
	otlpGroupLag             = otlpGauge("kafka.consumer_group.lag", "1", "Current approximate lag of consumer group at partition of topic.")
	otlpGroupLagSum          = otlpGauge("kafka.consumer_group.lag_sum", "1", "Current approximate sum of consumer group lag across all partitions of topic.")
	otlpGroupOffset          = otlpGauge("kafka.consumer_group.offset", "1", "Current offset of the consumer group at partition of topic.")
	otlpGroupMembers         = otlpSum("kafka.consumer_group.members", "{members}", "Count of members in the consumer group.")
	otlpBrokersLost          = otlpSum("kafka.brokers.lost", "{brokers}", "Brokers that a replica or the quorum still names and that no longer answer.")
	otlpBrokerOnline         = otlpGauge("kafka.broker.online", "1", "1 when the broker answers, 0 when it was lost.")
	otlpBrokerDiskUsed       = otlpGauge("kafka.broker.disk.used", "By", "Bytes used on the log directories of the broker.")
	otlpBrokerDiskTotal      = otlpGauge("kafka.broker.disk.total", "By", "Size of the log directories of the broker.")
	otlpBrokerPartitions     = otlpSum("kafka.broker.partitions", "{partitions}", "Replicas held by the broker.")
	otlpBrokerLeaders        = otlpSum("kafka.broker.leaders", "{partitions}", "Partitions led by the broker.")
	otlpTopicSize            = otlpGauge("kafka.topic.size", "By", "Bytes held by all the replicas of the topic.")
	otlpTopicRate            = otlpGauge("kafka.topic.produce_rate", "{messages}/s", "Messages produced into the topic per second.")
	otlpTopicUnderReplicated = otlpSum("kafka.topic.under_replicated_partitions", "{partitions}", "Partitions with a leader and fewer replicas in sync than replicas.")
	otlpPartitionSize        = otlpGauge("kafka.partition.size", "By", "Bytes held by all the replicas of the partition.")
	otlpPartitionRate        = otlpGauge("kafka.partition.produce_rate", "{messages}/s", "Messages produced into the partition per second.")
	otlpPartitionLeader      = otlpGauge("kafka.partition.leader", "{broker}", "ID of the broker that leads the partition, -1 when offline.")
	otlpGroupLagTotal        = otlpGauge("kafka.consumer_group.lag_total", "1", "Lag of the consumer group on all its partitions.")
	otlpGroupReadRate        = otlpGauge("kafka.consumer_group.read_rate", "{messages}/s", "Messages read per second by the consumer group, on all its topics.")
	otlpPairReadRate         = otlpGauge("kafka.consumer_group.topic.read_rate", "{messages}/s", "Messages read per second by the consumer group on the topic.")
	otlpGroupLagLower        = otlpGauge("kafka.consumer_group.lag_seconds.lower", "s", "Lower bound of the delay of the consumer group.")
	otlpGroupLagUpper        = otlpGauge("kafka.consumer_group.lag_seconds.upper", "s", "Upper bound of the delay of the consumer group, left out when unbounded.")
	otlpPairLagLower         = otlpGauge("kafka.consumer_group.topic.lag_seconds.lower", "s", "Lower bound of the delay of the consumer group on the topic.")
	otlpPairLagUpper         = otlpGauge("kafka.consumer_group.topic.lag_seconds.upper", "s", "Upper bound of the delay of the consumer group on the topic, left out when unbounded.")
	otlpGroupLost            = otlpGauge("kafka.consumer_group.commit_before_log_start", "1", "1 when the commit stands before the start of the log: messages went unread.")
	otlpProblems             = otlpSum("kafka.problems", "{problems}", "Problems open, by severity.")
	otlpProblemOpen          = otlpGauge("kafka.problem.open", "1", "Objects that an open problem concerns.")
)

// otlpMetricsBatch turns frames into requests: it fills the ResourceMetrics of
// the cluster it is given, one metric per name with all its data points, and
// hands them to send as soon as a request is full. Past a failure of send it
// does nothing more and done gives the error.
type otlpMetricsBatch struct {
	start uint64
	send  func(data *mpb.MetricsData, points int) error

	// The cluster being filled: its resource, the date of its frame, and the
	// data points of each metric in the request being filled.
	res    *rpb.Resource
	at     uint64
	rms    []*mpb.ResourceMetrics
	scope  *mpb.ScopeMetrics
	series map[*otlpMetric]*[]*mpb.NumberDataPoint

	points, size int
	err          error
}

func newOTLPMetricsBatch(start uint64, send func(*mpb.MetricsData, int) error) *otlpMetricsBatch {
	return &otlpMetricsBatch{start: start, send: send, series: map[*otlpMetric]*[]*mpb.NumberDataPoint{}}
}

// done sends what is left and says whether everything went through.
func (b *otlpMetricsBatch) done() error {
	b.flush()
	return b.err
}

// flush sends the request being filled, if it holds anything.
func (b *otlpMetricsBatch) flush() {
	if b.err == nil && b.points > 0 {
		b.err = b.send(&mpb.MetricsData{ResourceMetrics: b.rms}, b.points)
	}
	b.rms, b.scope, b.points, b.size = nil, nil, 0, 0
	clear(b.series)
}

// int adds a data point with an integer value.
func (b *otlpMetricsBatch) int(m *otlpMetric, v int64, attrs []*cpb.KeyValue) {
	b.add(m, &mpb.NumberDataPoint{Value: &mpb.NumberDataPoint_AsInt{AsInt: v}}, attrs)
}

// float adds a data point with a value that has a fraction.
func (b *otlpMetricsBatch) float(m *otlpMetric, v float64, attrs []*cpb.KeyValue) {
	b.add(m, &mpb.NumberDataPoint{Value: &mpb.NumberDataPoint_AsDouble{AsDouble: v}}, attrs)
}

func (b *otlpMetricsBatch) add(m *otlpMetric, dp *mpb.NumberDataPoint, attrs []*cpb.KeyValue) {
	if b.err != nil {
		return
	}
	dp.Attributes, dp.TimeUnixNano = attrs, b.at
	if m.sum {
		dp.StartTimeUnixNano = b.start
	}
	points, ok := b.series[m]
	if !ok {
		points = b.open(m)
	}
	*points = append(*points, dp)
	b.points++
	b.size += 40 + otlpAttrsSize(attrs)
	if b.points >= otlpMaxItems || b.size >= otlpMaxBytes {
		b.flush()
	}
}

// open starts the metric in the request being filled, and in the ResourceMetrics
// of the cluster, which it starts too when the request is new.
func (b *otlpMetricsBatch) open(m *otlpMetric) *[]*mpb.NumberDataPoint {
	if b.scope == nil {
		b.scope = &mpb.ScopeMetrics{Scope: &cpb.InstrumentationScope{Name: otlpScope, Version: buildinfo.Version}}
		b.rms = append(b.rms, &mpb.ResourceMetrics{Resource: b.res, ScopeMetrics: []*mpb.ScopeMetrics{b.scope}})
	}
	metric := &mpb.Metric{Name: m.name, Description: m.description, Unit: m.unit}
	var points *[]*mpb.NumberDataPoint
	if m.sum {
		s := &mpb.Sum{AggregationTemporality: mpb.AggregationTemporality_AGGREGATION_TEMPORALITY_CUMULATIVE}
		metric.Data, points = &mpb.Metric_Sum{Sum: s}, &s.DataPoints
	} else {
		g := &mpb.Gauge{}
		metric.Data, points = &mpb.Metric_Gauge{Gauge: g}, &g.DataPoints
	}
	b.scope.Metrics = append(b.scope.Metrics, metric)
	b.series[m] = points
	b.size += 100 + len(m.name) + len(m.unit) + len(m.description)
	return points
}

// frame adds the figures of a cluster, level by level in the order of the cap,
// so that a failure leaves the most important levels sent.
func (b *otlpMetricsBatch) frame(f *Frame, res *rpb.Resource) {
	if b.err != nil {
		return
	}
	// The metrics of a request belong to one resource: the next cluster opens its own.
	b.res, b.scope = res, nil
	clear(b.series)
	at := f.At
	if at.IsZero() {
		at = time.Now()
	}
	b.at = uint64(at.UnixNano())

	t := &f.Totals
	if t.BrokersOnline != Unknown {
		b.int(otlpBrokers, int64(t.BrokersOnline), nil)
	}
	if t.BrokersLost != Unknown {
		b.int(otlpBrokersLost, int64(t.BrokersLost), nil)
	}
	b.int(otlpProblems, int64(t.Severe), []*cpb.KeyValue{otlpStr("severity", "severe")})
	b.int(otlpProblems, int64(t.Warn), []*cpb.KeyValue{otlpStr("severity", "warn")})
	b.int(otlpProblems, int64(t.Info), []*cpb.KeyValue{otlpStr("severity", "info")})
	b.brokers(f.Brokers)
	b.brokerMetrics(f.BrokerMetrics)
	b.hostMetrics(f.HostMetrics)
	b.topics(f.Topics)
	b.groups(f.Groups)
	b.pairs(f.Pairs)
	b.partitions(f.Partitions)
	b.positions(f.Positions)
	b.problems(f.Problems)
}

func (b *otlpMetricsBatch) brokers(brokers []Broker) {
	for i := range brokers {
		if b.err != nil {
			return
		}
		br := &brokers[i]
		attrs := []*cpb.KeyValue{otlpInt("broker", int64(br.ID))}
		if br.Rack != "" {
			attrs = append(attrs, otlpStr("rack", br.Rack))
		}
		b.int(otlpBrokerOnline, otlpFlag(br.Online), attrs)
		if br.DiskUsed != Unknown {
			b.int(otlpBrokerDiskUsed, br.DiskUsed, attrs)
		}
		if br.DiskTotal != Unknown {
			b.int(otlpBrokerDiskTotal, br.DiskTotal, attrs)
		}
		b.int(otlpBrokerPartitions, int64(br.Partitions), attrs)
		b.int(otlpBrokerLeaders, int64(br.Leaders), attrs)
	}
}

func (b *otlpMetricsBatch) topics(topics []Topic) {
	for i := range topics {
		if b.err != nil {
			return
		}
		t := &topics[i]
		attrs := []*cpb.KeyValue{otlpStr("topic", t.Name)}
		b.int(otlpTopicPartitions, int64(t.Partitions), attrs)
		if t.Bytes != Unknown {
			b.int(otlpTopicSize, t.Bytes, attrs)
		}
		if t.Rate != Unknown {
			b.float(otlpTopicRate, t.Rate, attrs)
		}
		b.int(otlpTopicUnderReplicated, int64(t.UnderReplicated), attrs)
	}
}

func (b *otlpMetricsBatch) groups(groups []Group) {
	for i := range groups {
		if b.err != nil {
			return
		}
		g := &groups[i]
		attrs := []*cpb.KeyValue{otlpStr("group", g.ID)}
		b.int(otlpGroupMembers, int64(g.Members), attrs)
		if g.Lag != Unknown {
			b.int(otlpGroupLagTotal, g.Lag, attrs)
		}
		if g.Read != Unknown {
			b.float(otlpGroupReadRate, g.Read, attrs)
		}
		b.behind(g.Behind, otlpGroupLagLower, otlpGroupLagUpper, attrs)
	}
}

func (b *otlpMetricsBatch) pairs(pairs []Pair) {
	for i := range pairs {
		if b.err != nil {
			return
		}
		p := &pairs[i]
		attrs := []*cpb.KeyValue{otlpStr("group", p.Group), otlpStr("topic", p.Topic)}
		if p.Lag != Unknown {
			b.int(otlpGroupLagSum, p.Lag, attrs)
		}
		if p.Read != Unknown {
			b.float(otlpPairReadRate, p.Read, attrs)
		}
		b.behind(p.Behind, otlpPairLagLower, otlpPairLagUpper, attrs)
		b.int(otlpGroupLost, otlpFlag(p.Lost), attrs)
	}
}

// behind adds the bounds of a delay, in seconds: nothing when no partition is
// known to be behind, and no upper bound when it is open.
func (b *otlpMetricsBatch) behind(d *Behind, lower, upper *otlpMetric, attrs []*cpb.KeyValue) {
	if d == nil {
		return
	}
	b.float(lower, float64(d.Lo)/1000, attrs)
	if !d.Open {
		b.float(upper, float64(d.Hi)/1000, attrs)
	}
}

func (b *otlpMetricsBatch) partitions(partitions []Partition) {
	for i := range partitions {
		if b.err != nil {
			return
		}
		p := &partitions[i]
		attrs := []*cpb.KeyValue{otlpStr("topic", p.Topic), otlpInt("partition", int64(p.ID))}
		if p.Newest != Unknown {
			b.int(otlpPartitionOffset, p.Newest, attrs)
		}
		if p.Oldest != Unknown {
			b.int(otlpPartitionOldest, p.Oldest, attrs)
		}
		b.int(otlpPartitionReplicas, int64(len(p.Replicas)), attrs)
		b.int(otlpPartitionInSync, int64(len(p.ISR)), attrs)
		if p.Bytes != Unknown {
			b.int(otlpPartitionSize, p.Bytes, attrs)
		}
		if p.Rate != Unknown {
			b.float(otlpPartitionRate, p.Rate, attrs)
		}
		b.int(otlpPartitionLeader, int64(p.Leader), attrs)
	}
}

func (b *otlpMetricsBatch) positions(positions []Position) {
	for i := range positions {
		if b.err != nil {
			return
		}
		p := &positions[i]
		attrs := []*cpb.KeyValue{otlpStr("group", p.Group), otlpStr("topic", p.Topic), otlpInt("partition", int64(p.Partition))}
		if p.Lag != Unknown {
			b.int(otlpGroupLag, p.Lag, attrs)
		}
		b.int(otlpGroupOffset, p.Committed, attrs)
	}
}

func (b *otlpMetricsBatch) problems(problems []Problem) {
	for i := range problems {
		if b.err != nil {
			return
		}
		p := &problems[i]
		attrs := []*cpb.KeyValue{otlpStr("problem.id", p.ID), otlpStr("problem.kind", p.Kind), otlpStr("severity", p.Severity)}
		if p.Subject != "" {
			attrs = append(attrs, otlpStr("subject", p.Subject))
		}
		b.int(otlpProblemOpen, int64(p.Total), attrs)
	}
}

// otlpFlag is 1 for true and 0 for false.
func otlpFlag(v bool) int64 {
	if v {
		return 1
	}
	return 0
}
