// Package brokermetrics reads the internal metrics of a Kafka broker from the
// agent that runs in its JVM, and gives them the same names whatever the agent:
// the jmx_exporter (a Prometheus page) or Jolokia (JSON over HTTP). Both readers
// return the same Sample, so that what is built on it (series, problems, export)
// does not know which agent a cluster uses.
//
// Only the cumulative counters of the meters (`Count`) are read, never their
// `OneMinuteRate`: that one is 0 until its first computation and does not mean the
// same thing in the two agents. Rates computes the rates from two samples. The
// package has no loop and no storage: the caller decides when to read and what to
// keep.
package brokermetrics

import "slices"

// Metric is the normalized name of a metric, the same for every agent.
type Metric string

// The normalized metrics.
const (
	BytesIn                Metric = "bytes_in"
	BytesOut               Metric = "bytes_out"
	BytesRejected          Metric = "bytes_rejected"
	MessagesIn             Metric = "messages_in"
	ProduceFailed          Metric = "produce_failed"
	FetchFailed            Metric = "fetch_failed"
	IsrShrinks             Metric = "isr_shrinks"
	IsrExpands             Metric = "isr_expands"
	LeaderElections        Metric = "leader_elections"
	UncleanLeaderElections Metric = "unclean_leader_elections"
	RequestHandlerIdle     Metric = "request_handler_idle"

	RequestQueueSize         Metric = "request_queue_size"
	NetworkIdle              Metric = "network_idle"
	UnderReplicatedPartition Metric = "under_replicated_partitions"
	OfflinePartitions        Metric = "offline_partitions"
	ActiveController         Metric = "active_controller"
	ProduceP99               Metric = "produce_p99_ms"
	FetchConsumerP99         Metric = "fetch_consumer_p99_ms"
	FetchFollowerP99         Metric = "fetch_follower_p99_ms"
	ProcessCPU               Metric = "process_cpu"
	HeapUsed                 Metric = "heap_used_bytes"
	// Added in v31, at the end of the catalog: the totals of the requests (the
	// base of the failure shares) and the file descriptors. All optional: an agent
	// whose rules file predates v31 does not export them.
	ProduceRequests Metric = "produce_requests"
	FetchRequests   Metric = "fetch_requests"
	OpenFDs         Metric = "open_fds"
	MaxFDs          Metric = "max_fds"
	// Added in v32, at the end of the catalog: the mean time of the requests over
	// the interval between two readings (MeanOf). All optional.
	ProduceMean       Metric = "produce_mean_ms"
	FetchConsumerMean Metric = "fetch_consumer_mean_ms"
	FetchFollowerMean Metric = "fetch_follower_mean_ms"
	// Added in 0.61, at the end of the catalog: where the time of a produce request goes
	// (MeanOf, one per step of its life in the broker), the time it was throttled, and the
	// lag of the slowest replica fetcher. All optional.
	ProduceQueueMean         Metric = "produce_queue_ms"
	ProduceLocalMean         Metric = "produce_local_ms"
	ProduceRemoteMean        Metric = "produce_remote_ms"
	ProduceResponseQueueMean Metric = "produce_response_queue_ms"
	ProduceSendMean          Metric = "produce_send_ms"
	ProduceThrottleMean      Metric = "produce_throttle_ms"
)

// Kind says how a metric is read and what Rates makes of it.
type Kind int

const (
	// Gauge is a value read as it is; it is in Sample.Gauges.
	Gauge Kind = iota
	// Counter is a cumulative count; it is in Sample.Counters, and Rates gives its
	// rate per second.
	Counter
	// IdleCounter is a cumulative count of idle nanoseconds (the meters of the
	// idle time of the request handler threads); it is in Sample.Counters, and
	// Rates gives the fraction of the time that was idle.
	IdleCounter
	// MeanOf is the mean of a histogram over the interval between two readings. The
	// agent gives two cumulative numbers since the start of the broker, the mean (Def's
	// own sources) and the count (CountJolokia, CountPrometheus). The Sample keeps the
	// count in Counters and the sum (mean times count) in Sums; Rates makes the
	// quotient of the differences: (Mean2*Count2 - Mean1*Count1) / (Count2 - Count1).
	// Nothing is given at the first reading, after a reset (the count went down) or
	// when no request came in the interval.
	MeanOf
)

// Def describes a normalized metric and where each agent finds it.
type Def struct {
	Metric Metric
	Kind   Kind
	// Unit is that of the value that the caller shows: the gauge as read, or the
	// rate that Rates makes ("bytes/s", "ratio"...).
	Unit string
	Doc  string
	// Optional marks a metric whose absence is normal on some brokers: the
	// controller metrics of a broker that is not a controller, the election meter
	// that only a ZooKeeper controller has. Sample.MissingRequired leaves it out.
	Optional bool
	// Jolokia and Prometheus list where the agent finds the metric, in order of
	// preference: the first source that answers is the one used.
	Jolokia    []JolokiaSource
	Prometheus []PromSource
	// CountJolokia and CountPrometheus are, for a MeanOf metric only, where the
	// agent finds the count that goes with the mean (same order of preference).
	CountJolokia    []JolokiaSource
	CountPrometheus []PromSource
}

// JolokiaSource is an MBean attribute. A Path reaches into a composite attribute
// (the "used" of HeapMemoryUsage).
type JolokiaSource struct{ MBean, Attribute, Path string }

// PromSource is a series of the jmx_exporter: its name and the labels it must
// have, exactly (a series with other labels, such as the per-topic one, is another
// series).
type PromSource struct {
	Name   string
	Labels map[string]string
}

// The names of the series come from two rule files: the one that Koncierge ships
// (bench/collect/jmx-exporter-kafka.yml, names koncierge_broker_*) and the
// Kafka example of the jmx_exporter project (kafka-2_0_0.yml, names kafka_*).
func ours(name string, labels ...string) PromSource {
	s := PromSource{Name: name}
	for i := 0; i+1 < len(labels); i += 2 {
		if s.Labels == nil {
			s.Labels = map[string]string{}
		}
		s.Labels[labels[i]] = labels[i+1]
	}
	return s
}

func upstream(name string, labels ...string) PromSource { return ours(name, labels...) }

func count(mbean string) JolokiaSource { return JolokiaSource{MBean: mbean, Attribute: "Count"} }
func value(mbean string) JolokiaSource { return JolokiaSource{MBean: mbean, Attribute: "Value"} }

const (
	topicMetrics = "kafka.server:type=BrokerTopicMetrics,name="
	replicaMgr   = "kafka.server:type=ReplicaManager,name="
	ctrlStats    = "kafka.controller:type=ControllerStats,name="
	ctrl         = "kafka.controller:type=KafkaController,name="
	handlerPool  = "kafka.server:type=KafkaRequestHandlerPool,name="
	totalTime    = "kafka.network:type=RequestMetrics,name=TotalTimeMs,request="
)

func p99(request string) JolokiaSource {
	return JolokiaSource{MBean: totalTime + request, Attribute: "99thPercentile"}
}

func mean(request string) JolokiaSource {
	return JolokiaSource{MBean: totalTime + request, Attribute: "Mean"}
}

func requestCount(request string) JolokiaSource {
	return JolokiaSource{MBean: totalTime + request, Attribute: "Count"}
}

// meanOf is the definition of the mean of a request type: only the rules file of
// Koncierge exports it (the Kafka example of the jmx_exporter does not).
func meanOf(m Metric, request, who string) Def {
	return Def{Metric: m, Kind: MeanOf, Unit: "ms", Optional: true,
		Doc: "Mean of the total time of the " + who + ", over the interval between two readings: the mean and the count that the agent gives are cumulative since the start of the broker, " +
			"and the mean of the interval is worked out from the two readings. No value at the first reading, after a restart, or when no request came in between.",
		Jolokia:         []JolokiaSource{mean(request)},
		Prometheus:      []PromSource{ours("koncierge_broker_request_time_mean_ms", "request", request)},
		CountJolokia:    []JolokiaSource{requestCount(request)},
		CountPrometheus: []PromSource{ours("koncierge_broker_request_time_requests_total", "request", request)}}
}

// produceStep is the definition of the mean of one step of the produce requests: its own
// MBean (RequestMetrics, name=<step>, request=Produce), same genre as meanOf.
func produceStep(m Metric, step, what string) Def {
	mb := "kafka.network:type=RequestMetrics,name=" + step + ",request=Produce"
	return Def{Metric: m, Kind: MeanOf, Unit: "ms", Optional: true,
		Doc: "Mean of " + what + " of the produce requests, over the interval between two readings (cumulative mean and count worked out like the mean of the total time). " +
			"No value at the first reading, after a restart, or when no request came in between.",
		Jolokia:         []JolokiaSource{{MBean: mb, Attribute: "Mean"}},
		Prometheus:      []PromSource{ours("koncierge_broker_produce_step_mean_ms", "step", step)},
		CountJolokia:    []JolokiaSource{{MBean: mb, Attribute: "Count"}},
		CountPrometheus: []PromSource{ours("koncierge_broker_produce_step_requests_total", "step", step)}}
}

// allPoolsFrom is the rank, among the sources of RequestHandlerIdle, from which a source
// counts every request handler pool of the JVM and not the broker's own (see
// Sample.AllPools).
var allPoolsFrom = map[Source]int{SourceJolokia: 1, SourcePrometheus: 3}

var catalog = []Def{
	{Metric: BytesIn, Kind: Counter, Unit: "bytes/s", Doc: "Bytes received from producers, replication excluded.",
		Jolokia:    []JolokiaSource{count(topicMetrics + "BytesInPerSec")},
		Prometheus: []PromSource{ours("koncierge_broker_bytes_in_total"), upstream("kafka_server_brokertopicmetrics_bytesin_total")}},
	{Metric: BytesOut, Kind: Counter, Unit: "bytes/s", Doc: "Bytes sent to consumers, replication excluded.",
		Jolokia:    []JolokiaSource{count(topicMetrics + "BytesOutPerSec")},
		Prometheus: []PromSource{ours("koncierge_broker_bytes_out_total"), upstream("kafka_server_brokertopicmetrics_bytesout_total")}},
	{Metric: BytesRejected, Kind: Counter, Unit: "bytes/s", Doc: "Bytes of produce requests that the broker rejected.",
		Jolokia:    []JolokiaSource{count(topicMetrics + "BytesRejectedPerSec")},
		Prometheus: []PromSource{ours("koncierge_broker_bytes_rejected_total"), upstream("kafka_server_brokertopicmetrics_bytesrejected_total")}},
	{Metric: MessagesIn, Kind: Counter, Unit: "messages/s", Doc: "Messages received.",
		Jolokia:    []JolokiaSource{count(topicMetrics + "MessagesInPerSec")},
		Prometheus: []PromSource{ours("koncierge_broker_messages_in_total"), upstream("kafka_server_brokertopicmetrics_messagesin_total")}},
	{Metric: ProduceFailed, Kind: Counter, Unit: "requests/s", Doc: "Produce requests that failed.",
		Jolokia:    []JolokiaSource{count(topicMetrics + "FailedProduceRequestsPerSec")},
		Prometheus: []PromSource{ours("koncierge_broker_produce_failed_total"), upstream("kafka_server_brokertopicmetrics_failedproducerequests_total")}},
	{Metric: FetchFailed, Kind: Counter, Unit: "requests/s", Doc: "Fetch requests that failed.",
		Jolokia:    []JolokiaSource{count(topicMetrics + "FailedFetchRequestsPerSec")},
		Prometheus: []PromSource{ours("koncierge_broker_fetch_failed_total"), upstream("kafka_server_brokertopicmetrics_failedfetchrequests_total")}},
	{Metric: IsrShrinks, Kind: Counter, Unit: "events/s", Doc: "Times a partition's in-sync replica set shrank.",
		Jolokia:    []JolokiaSource{count(replicaMgr + "IsrShrinksPerSec")},
		Prometheus: []PromSource{ours("koncierge_broker_isr_shrinks_total"), upstream("kafka_server_replicamanager_isrshrinks_total")}},
	{Metric: IsrExpands, Kind: Counter, Unit: "events/s", Doc: "Times a partition's in-sync replica set grew back.",
		Jolokia:    []JolokiaSource{count(replicaMgr + "IsrExpandsPerSec")},
		Prometheus: []PromSource{ours("koncierge_broker_isr_expands_total"), upstream("kafka_server_replicamanager_isrexpands_total")}},
	{Metric: LeaderElections, Kind: Counter, Unit: "elections/s", Optional: true,
		Doc:     "Partition leader elections run by the controller. Only a ZooKeeper-mode controller has this meter: a KRaft node (Kafka 3.9 and 4.4 alike) has none.",
		Jolokia: []JolokiaSource{count(ctrlStats + "LeaderElectionRateAndTimeMs")},
		Prometheus: []PromSource{ours("koncierge_broker_leader_elections_total"), upstream("kafka_controller_controllerstats_leaderelectionrateandtimems_count_total"),
			upstream("kafka_controller_controllerstats_leaderelectionrateandtimems_count")}},
	{Metric: UncleanLeaderElections, Kind: Counter, Unit: "elections/s", Optional: true,
		Doc:        "Leader elections of an out-of-sync replica. Registered by the controller: absent from a node that is not one.",
		Jolokia:    []JolokiaSource{count(ctrlStats + "UncleanLeaderElectionsPerSec")},
		Prometheus: []PromSource{ours("koncierge_broker_unclean_leader_elections_total"), upstream("kafka_controller_controllerstats_uncleanleaderelections_total")}},
	{Metric: RequestHandlerIdle, Kind: IdleCounter, Unit: "ratio",
		Doc: "Fraction of the time that the request handler threads are idle (0 saturated, 1 idle). Kafka 4.x counts the broker's own pool when it has the counter; " +
			"Kafka 3.9 has one counter for every pool of the process, so in KRaft combined mode (broker and controller in one JVM) it adds the two pools and can reach 2.",
		Jolokia: []JolokiaSource{count(handlerPool + "BrokerRequestHandlerAvgIdlePercent"), count(handlerPool + "RequestHandlerAvgIdlePercent")},
		Prometheus: []PromSource{
			ours("koncierge_broker_request_handler_idle_ns_total", "pool", "broker"),
			upstream("kafka_server_kafkarequesthandlerpool_brokerrequesthandleravgidlepercent_count_total"),
			upstream("kafka_server_kafkarequesthandlerpool_brokerrequesthandleravgidlepercent_count"),
			ours("koncierge_broker_request_handler_idle_ns_total", "pool", "all"),
			upstream("kafka_server_kafkarequesthandlerpool_requesthandleravgidlepercent_count_total"),
			upstream("kafka_server_kafkarequesthandlerpool_requesthandleravgidlepercent_count"),
		}},

	{Metric: RequestQueueSize, Kind: Gauge, Unit: "requests", Doc: "Requests waiting in the queue of the request handlers.",
		Jolokia:    []JolokiaSource{value("kafka.network:type=RequestChannel,name=RequestQueueSize")},
		Prometheus: []PromSource{ours("koncierge_broker_request_queue_size"), upstream("kafka_network_requestchannel_requestqueuesize")}},
	{Metric: NetworkIdle, Kind: Gauge, Unit: "ratio", Doc: "Average idle fraction of the network threads (0 saturated, 1 idle).",
		Jolokia:    []JolokiaSource{value("kafka.network:type=SocketServer,name=NetworkProcessorAvgIdlePercent")},
		Prometheus: []PromSource{ours("koncierge_broker_network_idle_ratio"), upstream("kafka_network_socketserver_networkprocessoravgidlepercent")}},
	{Metric: UnderReplicatedPartition, Kind: Gauge, Unit: "partitions", Doc: "Partitions led by this broker whose in-sync replicas are fewer than their replicas.",
		Jolokia:    []JolokiaSource{value(replicaMgr + "UnderReplicatedPartitions")},
		Prometheus: []PromSource{ours("koncierge_broker_under_replicated_partitions"), upstream("kafka_server_replicamanager_underreplicatedpartitions")}},
	{Metric: OfflinePartitions, Kind: Gauge, Unit: "partitions", Optional: true,
		Doc:        "Partitions without a leader, as the controller sees them. Registered by the controller nodes only.",
		Jolokia:    []JolokiaSource{value(ctrl + "OfflinePartitionsCount")},
		Prometheus: []PromSource{ours("koncierge_broker_offline_partitions"), upstream("kafka_controller_kafkacontroller_offlinepartitionscount")}},
	{Metric: ActiveController, Kind: Gauge, Unit: "0/1", Optional: true,
		Doc:        "1 on the active controller, 0 on the other controllers. Registered by the controller nodes only.",
		Jolokia:    []JolokiaSource{value(ctrl + "ActiveControllerCount")},
		Prometheus: []PromSource{ours("koncierge_broker_active_controller"), upstream("kafka_controller_kafkacontroller_activecontrollercount")}},
	{Metric: ProduceP99, Kind: Gauge, Unit: "ms", Doc: "99th percentile of the total time of the produce requests.",
		Jolokia:    []JolokiaSource{p99("Produce")},
		Prometheus: []PromSource{ours("koncierge_broker_request_time_p99_ms", "request", "Produce"), upstream("kafka_network_requestmetrics_totaltimems", "request", "Produce", "quantile", "0.99")}},
	{Metric: FetchConsumerP99, Kind: Gauge, Unit: "ms", Doc: "99th percentile of the total time of the consumers' fetch requests.",
		Jolokia:    []JolokiaSource{p99("FetchConsumer")},
		Prometheus: []PromSource{ours("koncierge_broker_request_time_p99_ms", "request", "FetchConsumer"), upstream("kafka_network_requestmetrics_totaltimems", "request", "FetchConsumer", "quantile", "0.99")}},
	{Metric: FetchFollowerP99, Kind: Gauge, Unit: "ms", Doc: "99th percentile of the total time of the followers' fetch requests.",
		Jolokia:    []JolokiaSource{p99("FetchFollower")},
		Prometheus: []PromSource{ours("koncierge_broker_request_time_p99_ms", "request", "FetchFollower"), upstream("kafka_network_requestmetrics_totaltimems", "request", "FetchFollower", "quantile", "0.99")}},
	{Metric: ProcessCPU, Kind: Gauge, Unit: "ratio", Doc: "Share of the processors the broker may use that its JVM takes: those of its container (quota, cpuset), the whole machine otherwise (java.lang OperatingSystem ProcessCpuLoad).",
		Jolokia:    []JolokiaSource{{MBean: "java.lang:type=OperatingSystem", Attribute: "ProcessCpuLoad"}},
		Prometheus: []PromSource{ours("koncierge_broker_process_cpu_ratio"), upstream("java_lang_operatingsystem_processcpuload")}},
	{Metric: HeapUsed, Kind: Gauge, Unit: "bytes", Doc: "Heap used by the broker's JVM.",
		Jolokia: []JolokiaSource{{MBean: "java.lang:type=Memory", Attribute: "HeapMemoryUsage", Path: "used"}},
		Prometheus: []PromSource{ours("koncierge_broker_heap_used_bytes"), upstream("jvm_memory_used_bytes", "area", "heap"),
			upstream("java_lang_memory_heapmemoryusage_used")}},
	{Metric: ProduceRequests, Kind: Counter, Unit: "requests/s", Optional: true, Doc: "Produce batches written: Kafka counts one per partition written, not one per request received (the total that the failed ones are a part of).",
		Jolokia:    []JolokiaSource{count(topicMetrics + "TotalProduceRequestsPerSec")},
		Prometheus: []PromSource{ours("koncierge_broker_produce_requests_total"), upstream("kafka_server_brokertopicmetrics_totalproducerequests_total")}},
	{Metric: FetchRequests, Kind: Counter, Unit: "requests/s", Optional: true, Doc: "Reads of a partition: Kafka counts one per partition read, not one per fetch request received (the total that the failed ones are a part of).",
		Jolokia:    []JolokiaSource{count(topicMetrics + "TotalFetchRequestsPerSec")},
		Prometheus: []PromSource{ours("koncierge_broker_fetch_requests_total"), upstream("kafka_server_brokertopicmetrics_totalfetchrequests_total")}},
	{Metric: OpenFDs, Kind: Gauge, Unit: "descriptors", Optional: true,
		Doc: "File descriptors that the broker's JVM has open. Without Koncierge's rules file, the fallback (process_open_fds) describes the process that serves the page: " +
			"the broker with the Java agent (-javaagent), the exporter itself with a standalone jmx_exporter, which Koncierge cannot tell apart.",
		Jolokia:    []JolokiaSource{{MBean: "java.lang:type=OperatingSystem", Attribute: "OpenFileDescriptorCount"}},
		Prometheus: []PromSource{ours("koncierge_broker_open_fds"), upstream("process_open_fds")}},
	{Metric: MaxFDs, Kind: Gauge, Unit: "descriptors", Optional: true,
		Doc:        "File descriptors that the broker's JVM may open. Same restriction as the open ones for the fallback (process_max_fds): the Java agent only.",
		Jolokia:    []JolokiaSource{{MBean: "java.lang:type=OperatingSystem", Attribute: "MaxFileDescriptorCount"}},
		Prometheus: []PromSource{ours("koncierge_broker_max_fds"), upstream("process_max_fds")}},
	meanOf(ProduceMean, "Produce", "produce requests"),
	meanOf(FetchConsumerMean, "FetchConsumer", "consumers' fetch requests"),
	meanOf(FetchFollowerMean, "FetchFollower", "followers' fetch requests"),
	produceStep(ProduceQueueMean, "RequestQueueTimeMs", "the time spent waiting in the request queue"),
	produceStep(ProduceLocalMean, "LocalTimeMs", "the time spent in the leader (log append)"),
	produceStep(ProduceRemoteMean, "RemoteTimeMs", "the time spent waiting for the followers (acks=all)"),
	produceStep(ProduceResponseQueueMean, "ResponseQueueTimeMs", "the time spent waiting in the response queue"),
	produceStep(ProduceSendMean, "ResponseSendTimeMs", "the time spent sending the response"),
	produceStep(ProduceThrottleMean, "ThrottleTimeMs", "the time the broker throttled the client (quota)"),
}

// Catalog lists the normalized metrics, in a stable order. The slices inside the
// definitions are shared: read them, do not change them.
func Catalog() []Def { return slices.Clone(catalog) }

// Lookup returns the definition of a metric.
func Lookup(m Metric) (Def, bool) {
	for _, d := range catalog {
		if d.Metric == m {
			return d, true
		}
	}
	return Def{}, false
}

// IsRate says that a metric is a rate that a column and a sum over brokers mean: bytes, messages and requests per
// second, whose mean over a span is the rate of that span and whose peaks of different minutes add up to no moment.
func IsRate(m Metric) bool {
	switch m {
	case BytesIn, BytesOut, MessagesIn, ProduceRequests, FetchRequests:
		return true
	}
	return false
}

// IsLow says that a metric is worse when it falls (free threads of the request handlers or of the network): over a
// span, its lowest value is the one that tells, where a minute of trouble would be lost in a mean.
func IsLow(m Metric) bool { return m == RequestHandlerIdle || m == NetworkIdle }

// IsPercentile says that a metric is a percentile: a mean of percentiles is no percentile.
func IsPercentile(m Metric) bool {
	return m == ProduceP99 || m == FetchConsumerP99 || m == FetchFollowerP99
}
