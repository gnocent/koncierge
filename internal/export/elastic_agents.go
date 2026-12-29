package export

import (
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
	"koncierge/internal/hostmetrics"
)

// The metrics of the agents of the brokers go out as the broker metricset of Metricbeat
// (event.dataset kafka.broker, the fields kafka.broker.*), as kafkabeat writes it: a
// document for each broker. The names that Metricbeat has keep its words (net.in.bytes_per_sec,
// request.produce.failed_per_second, replication.leader_elections...); those it has not
// (Metricbeat 8.19 has no kafka.broker.rack, replication.isr_shrinks, isr_expands,
// under_replicated_partitions, offline_partitions, controller.active, request.handler.idle,
// network.idle, request.*.p99_ms, process.cpu nor heap.used_bytes) are additions of Koncierge
// under the same object. A counter is a rate per second.
//
// The metrics of the hosts go out as the system module (event.module system), a document
// for each host and, for the file systems, the disks and the interfaces, for each of them:
// cpu (system.cpu.total.norm.pct, system.cpu.cores), memory (system.memory.total,
// system.memory.actual.free, system.memory.actual.used.bytes and .pct), filesystem
// (system.filesystem.mount_point, .total, .available, .used.bytes and .pct), diskio
// (system.diskio.name, .read.bytes_per_sec, .write.bytes_per_sec, .busy.pct) and network
// (system.network.name, .in.bytes_per_sec, .out.bytes_per_sec). The name of the host is
// host.name, as ECS has it; the brokers that run on it are in kafka.host.brokers, an addition of
// Koncierge, as are system.diskio.read.bytes_per_sec, write.bytes_per_sec and busy.pct and
// system.network.in.bytes_per_sec and out.bytes_per_sec: Metricbeat keeps counters there. The
// bytes used of a file system are its size less its free blocks, as Metricbeat says them, its
// share used (used.pct) as df says it.
var esBrokerFields = map[brokermetrics.Metric]string{
	brokermetrics.BytesIn:                  "net.in.bytes_per_sec",
	brokermetrics.BytesOut:                 "net.out.bytes_per_sec",
	brokermetrics.BytesRejected:            "net.rejected.bytes_per_sec",
	brokermetrics.MessagesIn:               "messages_in",
	brokermetrics.ProduceFailed:            "request.produce.failed_per_second",
	brokermetrics.FetchFailed:              "request.fetch.failed_per_second",
	brokermetrics.RequestQueueSize:         "request.channel.queue.size",
	brokermetrics.LeaderElections:          "replication.leader_elections",
	brokermetrics.UncleanLeaderElections:   "replication.unclean_leader_elections",
	brokermetrics.IsrShrinks:               "replication.isr_shrinks",
	brokermetrics.IsrExpands:               "replication.isr_expands",
	brokermetrics.UnderReplicatedPartition: "replication.under_replicated_partitions",
	brokermetrics.OfflinePartitions:        "replication.offline_partitions",
	brokermetrics.ActiveController:         "controller.active",
	brokermetrics.RequestHandlerIdle:       "request.handler.idle",
	brokermetrics.NetworkIdle:              "network.idle",
	brokermetrics.ProduceP99:               "request.produce.p99_ms",
	brokermetrics.FetchConsumerP99:         "request.fetch_consumer.p99_ms",
	brokermetrics.FetchFollowerP99:         "request.fetch_follower.p99_ms",
	brokermetrics.ProcessCPU:               "process.cpu",
	brokermetrics.HeapUsed:                 "heap.used_bytes",
	brokermetrics.ProduceRequests:          "request.produce.per_second",
	brokermetrics.FetchRequests:            "request.fetch.per_second",
	brokermetrics.OpenFDs:                  "process.open_fds",
	brokermetrics.MaxFDs:                   "process.max_fds",
	brokermetrics.ProduceMean:              "request.produce.mean_ms",
	brokermetrics.FetchConsumerMean:        "request.fetch_consumer.mean_ms",
	brokermetrics.FetchFollowerMean:        "request.fetch_follower.mean_ms",
	brokermetrics.ProduceQueueMean:         "request.produce.queue_ms",
	brokermetrics.ProduceLocalMean:         "request.produce.local_ms",
	brokermetrics.ProduceRemoteMean:        "request.produce.remote_ms",
	brokermetrics.ProduceResponseQueueMean: "request.produce.response_queue_ms",
	brokermetrics.ProduceSendMean:          "request.produce.send_ms",
	brokermetrics.ProduceThrottleMean:      "request.produce.throttle_ms",
}

// esSet puts v at a dotted path of a nested document.
func esSet(doc map[string]any, path string, v any) {
	parts := strings.Split(path, ".")
	for _, p := range parts[:len(parts)-1] {
		next, ok := doc[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			doc[p] = next
		}
		doc = next
	}
	doc[parts[len(parts)-1]] = v
}

func (d *esDocs) brokerMetrics(emit esEmit) error {
	for i := range d.f.BrokerMetrics {
		m := &d.f.BrokerMetrics[i]
		doc, kafka := d.start("kafka.broker", esKafkaModule, "broker")
		broker := map[string]any{"id": m.Broker}
		if m.Host != "" {
			broker["address"] = net.JoinHostPort(m.Host, strconv.Itoa(int(m.Port)))
		}
		if m.Rack != "" {
			broker["rack"] = m.Rack
		}
		for metric, path := range esBrokerFields {
			if v, ok := m.Values[metric]; ok && esFinite(v) {
				esSet(broker, path, v)
			}
		}
		kafka["broker"] = broker
		if m.Agent != "" {
			doc["service"].(map[string]any)["address"] = m.Agent
		}
		if err := emit(esStreamMetrics, "", doc); err != nil {
			return err
		}
	}
	return nil
}

// hostDoc starts the document of a metricset of the system module.
func (d *esDocs) hostDoc(hm *HostMetrics, metricset string) (doc map[string]any, system map[string]any) {
	doc, kafka := d.start("system."+metricset, "system", metricset)
	doc["host"] = map[string]any{"name": hm.Host}
	if len(hm.Brokers) > 0 {
		kafka["host"] = map[string]any{"brokers": hm.Brokers}
	}
	if hm.Agent != "" {
		doc["service"].(map[string]any)["address"] = hm.Agent
	}
	system = map[string]any{}
	doc["system"] = system
	return doc, system
}

// itemsOf lists the items of a metric of a host: the mount points, the disks or the
// interfaces that have it, sorted.
func itemsOf(hm *HostMetrics, metric hostmetrics.Metric) []string {
	var items []string
	for k := range hm.Values {
		if k.Metric == metric && k.Item != "" {
			items = append(items, k.Item)
		}
	}
	slices.Sort(items)
	return items
}

func (d *esDocs) hostMetrics(emit esEmit) error {
	for i := range d.f.HostMetrics {
		hm := &d.f.HostMetrics[i]
		val := func(metric hostmetrics.Metric, item string) (float64, bool) {
			v, ok := hm.Values[hostmetrics.Key{Metric: metric, Item: item}]
			return v, ok && esFinite(v)
		}
		// cpu
		doc, system := d.hostDoc(hm, "cpu")
		if v, ok := val(hostmetrics.CPUBusy, ""); ok {
			esSet(system, "cpu.total.norm.pct", v)
		}
		if v, ok := val(hostmetrics.CPUCores, ""); ok {
			esSet(system, "cpu.cores", v)
		}
		if _, ok := system["cpu"]; ok {
			if err := emit(esStreamMetrics, "", doc); err != nil {
				return err
			}
		}
		// memory
		doc, system = d.hostDoc(hm, "memory")
		total, hasTotal := val(hostmetrics.MemoryTotal, "")
		avail, hasAvail := val(hostmetrics.MemoryAvailable, "")
		if hasTotal {
			esSet(system, "memory.total", total)
		}
		if hasAvail {
			esSet(system, "memory.actual.free", avail)
		}
		if hasTotal && hasAvail {
			esSet(system, "memory.actual.used.bytes", total-avail)
		}
		if v, ok := val(collector.HostMemoryUsed, ""); ok {
			esSet(system, "memory.actual.used.pct", v)
		}
		if _, ok := system["memory"]; ok {
			if err := emit(esStreamMetrics, "", doc); err != nil {
				return err
			}
		}
		// filesystem, diskio, network: a document for each item
		for _, mount := range itemsOf(hm, hostmetrics.FSSize) {
			doc, system = d.hostDoc(hm, "filesystem")
			fs := map[string]any{"mount_point": mount}
			size, hasSize := val(hostmetrics.FSSize, mount)
			if hasSize {
				fs["total"] = size
			}
			if v, ok := val(hostmetrics.FSAvail, mount); ok {
				fs["available"] = v
			}
			if v, ok := val(collector.HostFSUsed, mount); ok {
				esSet(fs, "used.pct", v) // as df says it: the blocks taken over those a user can reach
			}
			// The bytes used are the size less the free blocks, as Metricbeat says them. Without the free
			// blocks they are left out, not worked out from the share.
			if free, ok := val(hostmetrics.FSFree, mount); ok && hasSize && free <= size {
				esSet(fs, "used.bytes", size-free)
			}
			system["filesystem"] = fs
			if err := emit(esStreamMetrics, "", doc); err != nil {
				return err
			}
		}
		disks := map[string]bool{}
		for _, m := range []hostmetrics.Metric{hostmetrics.DiskRead, hostmetrics.DiskWritten, hostmetrics.DiskIOTime} {
			for _, it := range itemsOf(hm, m) {
				disks[it] = true
			}
		}
		for _, dev := range slices.Sorted(maps.Keys(disks)) {
			doc, system = d.hostDoc(hm, "diskio")
			io := map[string]any{"name": dev}
			if v, ok := val(hostmetrics.DiskRead, dev); ok {
				esSet(io, "read.bytes_per_sec", v)
			}
			if v, ok := val(hostmetrics.DiskWritten, dev); ok {
				esSet(io, "write.bytes_per_sec", v)
			}
			if v, ok := val(hostmetrics.DiskIOTime, dev); ok {
				esSet(io, "busy.pct", v)
			}
			system["diskio"] = io
			if err := emit(esStreamMetrics, "", doc); err != nil {
				return err
			}
		}
		nics := map[string]bool{}
		for _, m := range []hostmetrics.Metric{hostmetrics.NetReceived, hostmetrics.NetTransmitted} {
			for _, it := range itemsOf(hm, m) {
				nics[it] = true
			}
		}
		for _, name := range slices.Sorted(maps.Keys(nics)) {
			doc, system = d.hostDoc(hm, "network")
			nic := map[string]any{"name": name}
			if v, ok := val(hostmetrics.NetReceived, name); ok {
				esSet(nic, "in.bytes_per_sec", v)
			}
			if v, ok := val(hostmetrics.NetTransmitted, name); ok {
				esSet(nic, "out.bytes_per_sec", v)
			}
			system["network"] = nic
			if err := emit(esStreamMetrics, "", doc); err != nil {
				return err
			}
		}
	}
	return nil
}
