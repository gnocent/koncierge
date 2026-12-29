package export

import (
	"cmp"
	"slices"

	cpb "go.opentelemetry.io/proto/otlp/common/v1"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
	"koncierge/internal/hostmetrics"
)

// The metrics of the agents, as OTLP gauges: a rate is a value per second, a ratio a
// number from 0 to 1 (unit "1"). The names of the brokers follow those of the levels of
// Koncierge, kafka.broker.*; the hosts take the names of the system metrics of OpenTelemetry
// (system.cpu.utilization, system.memory.utilization, system.filesystem.utilization...) and
// add the rates where those keep counters. The attribute of a host is host.name.
//
//	name                                      unit             attributes
//	kafka.broker.bytes_in_rate                By/s             broker, rack
//	kafka.broker.bytes_out_rate               By/s             broker, rack
//	kafka.broker.bytes_rejected_rate          By/s
//	kafka.broker.messages_in_rate             {messages}/s
//	kafka.broker.produce_failed_rate          {requests}/s
//	kafka.broker.fetch_failed_rate            {requests}/s
//	kafka.broker.isr_shrinks_rate             {events}/s
//	kafka.broker.isr_expands_rate             {events}/s
//	kafka.broker.leader_elections_rate        {elections}/s    (not on a KRaft node)
//	kafka.broker.unclean_leader_elections_rate {elections}/s   (controllers)
//	kafka.broker.request_handler.idle         1                (0 saturated, 1 idle)
//	kafka.broker.request_queue.size           {requests}
//	kafka.broker.network.idle                 1
//	kafka.broker.under_replicated_partitions  {partitions}
//	kafka.broker.offline_partitions           {partitions}     (controllers)
//	kafka.broker.controller.active            1                (controllers)
//	kafka.broker.produce.p99                  ms
//	kafka.broker.fetch_consumer.p99           ms
//	kafka.broker.fetch_follower.p99           ms
//	kafka.broker.process.cpu                  1
//	kafka.broker.heap.used                    By
//	kafka.broker.produce_requests_rate        {requests}/s
//	kafka.broker.fetch_requests_rate          {requests}/s
//	kafka.broker.open_fds                     {descriptors}
//	kafka.broker.max_fds                      {descriptors}
//
//	system.cpu.utilization                    1                host.name
//	system.cpu.logical.count                  {cpus}           host.name
//	system.memory.utilization                 1                host.name
//	system.memory.limit                       By               host.name
//	system.filesystem.utilization             1                host.name, system.filesystem.mountpoint
//	system.filesystem.limit                   By               host.name, system.filesystem.mountpoint
//	system.filesystem.available               By               host.name, system.filesystem.mountpoint
//	system.disk.io.rate                       By/s             host.name, system.device, disk.io.direction (read, write)
//	system.disk.io_time.rate                  1                host.name, system.device
//	system.network.io.rate                    By/s             host.name, system.device, network.io.direction (receive, transmit)
var otlpBrokerTable = map[brokermetrics.Metric]*otlpMetric{
	brokermetrics.BytesIn:                  otlpGauge("kafka.broker.bytes_in_rate", "By/s", "Bytes per second received from producers, replication excluded."),
	brokermetrics.BytesOut:                 otlpGauge("kafka.broker.bytes_out_rate", "By/s", "Bytes per second sent to consumers, replication excluded."),
	brokermetrics.BytesRejected:            otlpGauge("kafka.broker.bytes_rejected_rate", "By/s", "Bytes per second of produce requests that the broker rejected."),
	brokermetrics.MessagesIn:               otlpGauge("kafka.broker.messages_in_rate", "{messages}/s", "Messages received per second."),
	brokermetrics.ProduceFailed:            otlpGauge("kafka.broker.produce_failed_rate", "{requests}/s", "Produce requests that failed, per second."),
	brokermetrics.FetchFailed:              otlpGauge("kafka.broker.fetch_failed_rate", "{requests}/s", "Fetch requests that failed, per second."),
	brokermetrics.IsrShrinks:               otlpGauge("kafka.broker.isr_shrinks_rate", "{events}/s", "Times per second a partition's in-sync replica set shrank."),
	brokermetrics.IsrExpands:               otlpGauge("kafka.broker.isr_expands_rate", "{events}/s", "Times per second a partition's in-sync replica set grew back."),
	brokermetrics.LeaderElections:          otlpGauge("kafka.broker.leader_elections_rate", "{elections}/s", "Partition leader elections per second, run by a ZooKeeper-mode controller."),
	brokermetrics.UncleanLeaderElections:   otlpGauge("kafka.broker.unclean_leader_elections_rate", "{elections}/s", "Elections of an out-of-sync replica per second, run by a controller."),
	brokermetrics.RequestHandlerIdle:       otlpGauge("kafka.broker.request_handler.idle", "1", "Fraction of the time that the request handler threads are idle (0 saturated, 1 idle)."),
	brokermetrics.RequestQueueSize:         otlpGauge("kafka.broker.request_queue.size", "{requests}", "Requests waiting for a request handler."),
	brokermetrics.NetworkIdle:              otlpGauge("kafka.broker.network.idle", "1", "Average idle fraction of the network threads (0 saturated, 1 idle)."),
	brokermetrics.UnderReplicatedPartition: otlpGauge("kafka.broker.under_replicated_partitions", "{partitions}", "Partitions led by the broker whose in-sync replicas are fewer than their replicas."),
	brokermetrics.OfflinePartitions:        otlpGauge("kafka.broker.offline_partitions", "{partitions}", "Partitions without a leader, as a controller sees them."),
	brokermetrics.ActiveController:         otlpGauge("kafka.broker.controller.active", "1", "1 on the active controller, 0 on the other controllers."),
	brokermetrics.ProduceP99:               otlpGauge("kafka.broker.produce.p99", "ms", "99th percentile of the total time of the produce requests."),
	brokermetrics.FetchConsumerP99:         otlpGauge("kafka.broker.fetch_consumer.p99", "ms", "99th percentile of the total time of the consumers' fetch requests."),
	brokermetrics.FetchFollowerP99:         otlpGauge("kafka.broker.fetch_follower.p99", "ms", "99th percentile of the total time of the followers' fetch requests."),
	brokermetrics.ProcessCPU:               otlpGauge("kafka.broker.process.cpu", "1", "CPU used by the broker's JVM, as a fraction of the processors it may use (its container's quota or cpuset, the whole machine otherwise)."),
	brokermetrics.HeapUsed:                 otlpGauge("kafka.broker.heap.used", "By", "Heap used by the broker's JVM."),
	brokermetrics.ProduceRequests:          otlpGauge("kafka.broker.produce_requests_rate", "{requests}/s", "Produce requests received per second."),
	brokermetrics.FetchRequests:            otlpGauge("kafka.broker.fetch_requests_rate", "{requests}/s", "Fetch requests received per second."),
	brokermetrics.OpenFDs:                  otlpGauge("kafka.broker.open_fds", "{descriptors}", "File descriptors that the broker's JVM has open."),
	brokermetrics.MaxFDs:                   otlpGauge("kafka.broker.max_fds", "{descriptors}", "File descriptors that the broker's JVM may open."),
	brokermetrics.ProduceMean:              otlpGauge("kafka.broker.produce.mean", "ms", "Mean of the total time of the produce requests, over the interval between two readings."),
	brokermetrics.FetchConsumerMean:        otlpGauge("kafka.broker.fetch_consumer.mean", "ms", "Mean of the total time of the consumers' fetch requests, over the interval between two readings."),
	brokermetrics.FetchFollowerMean:        otlpGauge("kafka.broker.fetch_follower.mean", "ms", "Mean of the total time of the followers' fetch requests, over the interval between two readings."),
	brokermetrics.ProduceQueueMean:         otlpGauge("kafka.broker.produce.queue", "ms", "Mean time of the produce requests in the request queue, over the interval between two readings."),
	brokermetrics.ProduceLocalMean:         otlpGauge("kafka.broker.produce.local", "ms", "Mean time of the produce requests in the leader, over the interval between two readings."),
	brokermetrics.ProduceRemoteMean:        otlpGauge("kafka.broker.produce.remote", "ms", "Mean time of the produce requests waiting for the followers, over the interval between two readings."),
	brokermetrics.ProduceResponseQueueMean: otlpGauge("kafka.broker.produce.response_queue", "ms", "Mean time of the produce responses in the response queue, over the interval between two readings."),
	brokermetrics.ProduceSendMean:          otlpGauge("kafka.broker.produce.send", "ms", "Mean time to send the response of the produce requests, over the interval between two readings."),
	brokermetrics.ProduceThrottleMean:      otlpGauge("kafka.broker.produce.throttle", "ms", "Mean time the produce requests were throttled, over the interval between two readings."),
}

// otlpHost is how a metric of a host goes out: its metric, the attribute that names its
// item (none for the host as a whole), and the attributes that tell it from the metric it
// shares a name with.
type otlpHost struct {
	m     *otlpMetric
	item  string
	fixed []*cpb.KeyValue
}

var otlpHostTable = map[hostmetrics.Metric]otlpHost{
	hostmetrics.CPUBusy:        {m: otlpGauge("system.cpu.utilization", "1", "Fraction of the CPU time that was busy (every mode but idle and iowait).")},
	hostmetrics.CPUCores:       {m: otlpGauge("system.cpu.logical.count", "{cpus}", "Number of CPUs.")},
	collector.HostMemoryUsed:   {m: otlpGauge("system.memory.utilization", "1", "Fraction of the memory that is not available.")},
	hostmetrics.MemoryTotal:    {m: otlpGauge("system.memory.limit", "By", "Memory of the machine.")},
	collector.HostFSUsed:       {m: otlpGauge("system.filesystem.utilization", "1", "Fraction of the file system that is used, as df says it."), item: "system.filesystem.mountpoint"},
	hostmetrics.FSSize:         {m: otlpGauge("system.filesystem.limit", "By", "Size of the file system."), item: "system.filesystem.mountpoint"},
	hostmetrics.FSAvail:        {m: otlpGauge("system.filesystem.available", "By", "Space of the file system that a user can still use."), item: "system.filesystem.mountpoint"},
	hostmetrics.DiskRead:       {m: otlpDiskIO, item: "system.device", fixed: []*cpb.KeyValue{otlpStr("disk.io.direction", "read")}},
	hostmetrics.DiskWritten:    {m: otlpDiskIO, item: "system.device", fixed: []*cpb.KeyValue{otlpStr("disk.io.direction", "write")}},
	hostmetrics.DiskIOTime:     {m: otlpGauge("system.disk.io_time.rate", "1", "Seconds of I/O per second of a disk: the fraction of the time it was busy."), item: "system.device"},
	hostmetrics.NetReceived:    {m: otlpNetIO, item: "system.device", fixed: []*cpb.KeyValue{otlpStr("network.io.direction", "receive")}},
	hostmetrics.NetTransmitted: {m: otlpNetIO, item: "system.device", fixed: []*cpb.KeyValue{otlpStr("network.io.direction", "transmit")}},
}

var (
	otlpDiskIO = otlpGauge("system.disk.io.rate", "By/s", "Bytes per second read from or written to a disk.")
	otlpNetIO  = otlpGauge("system.network.io.rate", "By/s", "Bytes per second received or sent by an interface.")
)

func (b *otlpMetricsBatch) brokerMetrics(all []BrokerMetrics) {
	for i := range all {
		if b.err != nil {
			return
		}
		bm := &all[i]
		attrs := []*cpb.KeyValue{otlpInt("broker", int64(bm.Broker))}
		if bm.Rack != "" {
			attrs = append(attrs, otlpStr("rack", bm.Rack))
		}
		for _, d := range brokermetrics.Catalog() { // in a stable order
			if v, ok := bm.Values[d.Metric]; ok && esFinite(v) {
				b.float(otlpBrokerTable[d.Metric], v, attrs)
			}
		}
	}
}

func (b *otlpMetricsBatch) hostMetrics(all []HostMetrics) {
	for i := range all {
		if b.err != nil {
			return
		}
		hm := &all[i]
		keys := make([]hostmetrics.Key, 0, len(hm.Values))
		for k := range hm.Values {
			if _, ok := otlpHostTable[k.Metric]; ok {
				keys = append(keys, k)
			}
		}
		slices.SortFunc(keys, func(x, y hostmetrics.Key) int {
			return cmp.Or(cmp.Compare(x.Metric, y.Metric), cmp.Compare(x.Item, y.Item))
		})
		for _, k := range keys {
			if v := hm.Values[k]; esFinite(v) {
				t := otlpHostTable[k.Metric]
				attrs := []*cpb.KeyValue{otlpStr("host.name", hm.Host)}
				if t.item != "" && k.Item != "" {
					attrs = append(attrs, otlpStr(t.item, k.Item))
				}
				attrs = append(attrs, t.fixed...)
				b.float(t.m, v, attrs)
			}
		}
	}
}
