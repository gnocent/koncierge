package export

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/hostmetrics"
)

// agentFixture is the fixture with the agents of its brokers and of two hosts: broker 1
// says everything, broker 2 lacks the CPU and the controller metrics, broker 3 is silent.
func agentFixture() Input {
	in := fixture()
	full := map[brokermetrics.Metric]float64{}
	for i, d := range brokermetrics.Catalog() {
		full[d.Metric] = float64(i + 1)
	}
	delete(full, brokermetrics.LeaderElections)
	partial := map[brokermetrics.Metric]float64{}
	for m, v := range full {
		partial[m] = v * 2
	}
	delete(partial, brokermetrics.ProcessCPU)
	delete(partial, brokermetrics.ActiveController)
	delete(partial, brokermetrics.OfflinePartitions)
	in.Agents = collector.Agents{
		BrokersOn: true, HostsOn: true, Source: "prometheus",
		Brokers: []collector.BrokerAgent{
			{AgentState: collector.AgentState{Name: "1", Address: "http://h1:7071", OK: true, Tried: true}, Values: full},
			{AgentState: collector.AgentState{Name: "2", Address: "http://h2:7071/metrics", OK: true, Tried: true}, Values: partial},
			{AgentState: collector.AgentState{Name: "3", Address: "http://h3:7071", Tried: true, Error: "connection refused"}, Values: full},
		},
		Hosts: []collector.HostAgent{
			{AgentState: collector.AgentState{Name: "kafka-a", Address: "http://kafka-a:9100", OK: true, Tried: true}, Brokers: []int32{1, 2}, Values: map[hostmetrics.Key]float64{
				{Metric: hostmetrics.CPUBusy}: 0.25, {Metric: hostmetrics.CPUCores}: 16,
				{Metric: hostmetrics.MemoryTotal}: 64e9, {Metric: hostmetrics.MemoryAvailable}: 40e9, {Metric: collector.HostMemoryUsed}: 0.375,
				{Metric: hostmetrics.FSSize, Item: "/"}: 100e9, {Metric: hostmetrics.FSFree, Item: "/"}: 62e9, {Metric: hostmetrics.FSAvail, Item: "/"}: 60e9, {Metric: collector.HostFSUsed, Item: "/"}: 0.4,
				{Metric: hostmetrics.FSSize, Item: "/data"}: 1e12, {Metric: hostmetrics.FSFree, Item: "/data"}: 120e9, {Metric: hostmetrics.FSAvail, Item: "/data"}: 100e9, {Metric: collector.HostFSUsed, Item: "/data"}: 0.9,
				{Metric: hostmetrics.DiskRead, Item: "sda"}: 1e6, {Metric: hostmetrics.DiskWritten, Item: "sda"}: 2e6, {Metric: hostmetrics.DiskIOTime, Item: "sda"}: 0.3,
				{Metric: hostmetrics.NetReceived, Item: "eth0"}: 3e6, {Metric: hostmetrics.NetTransmitted, Item: "eth0"}: 4e6,
			}},
			{AgentState: collector.AgentState{Name: "kafka-b", Address: "http://kafka-b:9100", Tried: true, Error: "refused"}, Brokers: []int32{3}, Values: map[hostmetrics.Key]float64{{Metric: hostmetrics.CPUBusy}: 0.9}},
		},
	}
	return in
}

func TestTheFrameCarriesWhatTheAgentsSaidAndNotWhatASilentOneSaidBefore(t *testing.T) {
	f := Build(agentFixture(), 1_000_000)
	if len(f.BrokerMetrics) != 2 || f.BrokerMetrics[0].Broker != 1 || f.BrokerMetrics[1].Broker != 2 {
		t.Fatalf("brokers: %+v", f.BrokerMetrics)
	}
	b := f.BrokerMetrics[0]
	if b.Rack != "a" || b.Host != "h1" || b.Port != 9092 || b.Agent != "h1:7071" {
		t.Errorf("%+v", b)
	}
	if got := f.BrokerMetrics[1].Agent; got != "h2:7071" {
		t.Errorf("agent %q", got)
	}
	if len(f.HostMetrics) != 1 || f.HostMetrics[0].Host != "kafka-a" || f.HostMetrics[0].Agent != "kafka-a:9100" {
		t.Errorf("hosts: %+v", f.HostMetrics)
	}
	// A series is a document of Elastic: one for each broker; for the host one for its CPU, one for
	// its memory, two file systems, a disk and an interface.
	want := fixtureSeries + 2 + (1 + 1 + 2 + 1 + 1)
	if f.Series != want || f.Dropped != 0 || f.Cut != "" {
		t.Errorf("series %d (want %d), dropped %d, cut %q", f.Series, want, f.Dropped, f.Cut)
	}
}

// Without agents, the frame is what it was: nothing is added to the levels or to the count.
func TestWithoutAgentsTheFrameDoesNotChange(t *testing.T) {
	f := Build(fixture(), 1_000_000)
	if f.BrokerMetrics != nil || f.HostMetrics != nil || f.Series != fixtureSeries {
		t.Errorf("%+v %d", f, f.Series)
	}
}

// The metrics of the agents come right after the brokers: a cap that cuts a level cuts the
// topics and the partitions before them.
func TestTheCapTakesTheAgentsBeforeTheTopics(t *testing.T) {
	in := agentFixture()
	whole := Build(in, 1_000_000)
	host := whole.HostMetrics[0].series()
	if host != 6 {
		t.Fatalf("the host is %d series", host)
	}
	room := 1 + 4 + 2 + host // the cluster, the four brokers, the two with an agent, the host
	f := Build(in, room)
	if len(f.BrokerMetrics) != 2 || len(f.HostMetrics) != 1 || len(f.Topics) != 0 || f.Cut != LevelTopic {
		t.Errorf("brokers %d hosts %d topics %d cut %q", len(f.BrokerMetrics), len(f.HostMetrics), len(f.Topics), f.Cut)
	}
	// One series less than the host needs: the host goes whole, the brokers are complete.
	f = Build(in, room-1)
	if len(f.BrokerMetrics) != 2 || len(f.HostMetrics) != 0 || f.Cut != LevelHostMetrics {
		t.Errorf("brokers %d hosts %d cut %q", len(f.BrokerMetrics), len(f.HostMetrics), f.Cut)
	}
}

func TestOTLPSendsTheMetricsOfTheAgents(t *testing.T) {
	rc := newOTLPFake(t)
	s, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
	f := Build(agentFixture(), 1_000_000)
	if err := s.SendMetrics(context.Background(), []Frame{f}); err != nil {
		t.Fatal(err)
	}
	v := rc.metricsOf("Production")
	for _, c := range []struct {
		name, unit, key string
		value           float64
	}{
		{"kafka.broker.bytes_in_rate", "By/s", pk("broker", 1, "rack", "a"), 1},
		{"kafka.broker.request_handler.idle", "1", pk("broker", 1, "rack", "a"), 11},
		{"kafka.broker.produce.p99", "ms", pk("broker", 2, "rack", "b"), 2 * 17},
		{"kafka.broker.heap.used", "By", pk("broker", 1, "rack", "a"), 21},
		{"system.cpu.utilization", "1", pk("host.name", "kafka-a"), 0.25},
		{"system.cpu.logical.count", "{cpus}", pk("host.name", "kafka-a"), 16},
		{"system.memory.utilization", "1", pk("host.name", "kafka-a"), 0.375},
		{"system.memory.limit", "By", pk("host.name", "kafka-a"), 64e9},
		{"system.filesystem.utilization", "1", pk("host.name", "kafka-a", "system.filesystem.mountpoint", "/data"), 0.9},
		{"system.filesystem.limit", "By", pk("host.name", "kafka-a", "system.filesystem.mountpoint", "/"), 100e9},
		{"system.filesystem.available", "By", pk("host.name", "kafka-a", "system.filesystem.mountpoint", "/data"), 100e9},
		{"system.disk.io.rate", "By/s", pk("host.name", "kafka-a", "system.device", "sda", "disk.io.direction", "read"), 1e6},
		{"system.disk.io.rate", "By/s", pk("host.name", "kafka-a", "system.device", "sda", "disk.io.direction", "write"), 2e6},
		{"system.disk.io_time.rate", "1", pk("host.name", "kafka-a", "system.device", "sda"), 0.3},
		{"system.network.io.rate", "By/s", pk("host.name", "kafka-a", "system.device", "eth0", "network.io.direction", "receive"), 3e6},
		{"system.network.io.rate", "By/s", pk("host.name", "kafka-a", "system.device", "eth0", "network.io.direction", "transmit"), 4e6},
	} {
		got, ok := v.value(c.name, c.key)
		if !ok || got != c.value || v[c.name].unit != c.unit || v[c.name].sum {
			t.Errorf("%s{%s} = %v (%v) in %q, want %v in %q as a gauge", c.name, c.key, got, ok, v[c.name].unit, c.value, c.unit)
		}
	}
	// What a broker lacks is not sent as zero, a silent agent and its host send nothing.
	if _, ok := v.value("kafka.broker.process.cpu", pk("broker", 2, "rack", "b")); ok {
		t.Error("a missing CPU is not zero")
	}
	if _, ok := v.value("kafka.broker.bytes_in_rate", pk("broker", 3, "rack", "c")); ok {
		t.Error("a silent agent has no figures")
	}
	if _, ok := v.value("system.cpu.utilization", pk("host.name", "kafka-b")); ok {
		t.Error("a silent host has no figures")
	}
	if _, ok := v.value("kafka.broker.leader_elections_rate", pk("broker", 1, "rack", "a")); ok {
		t.Error("an election meter that a KRaft node does not have")
	}
	// The names are those of the table, once each: no name is used for two things.
	seen := map[string]string{}
	for m, om := range otlpBrokerTable {
		if prev, dup := seen[om.name]; dup {
			t.Errorf("%s is named like %s", m, prev)
		}
		seen[om.name] = string(m)
	}
	for _, d := range brokermetrics.Catalog() {
		if otlpBrokerTable[d.Metric] == nil {
			t.Errorf("%s has no OTLP name", d.Metric)
		}
	}
}

func TestElasticWritesTheBrokerMetricsetOfMetricbeat(t *testing.T) {
	f := withPeriod(Build(agentFixture(), 1_000_000))
	docs := byDataset(collectDocs(t, f), "kafka.broker")
	if len(docs) != 2 {
		t.Fatalf("%d broker documents", len(docs))
	}
	expect(t, "broker 1", docs[0].Doc, map[string]any{
		"event.module": "kafka", "metricset.name": "broker", "kafka.cluster.name": "prod", "kafka.broker.id": 1, "kafka.broker.address": "h1:9092", "kafka.broker.rack": "a",
		"service.address": "h1:7071",
		// The names Metricbeat has...
		"kafka.broker.net.in.bytes_per_sec": 1, "kafka.broker.net.out.bytes_per_sec": 2, "kafka.broker.net.rejected.bytes_per_sec": 3, "kafka.broker.messages_in": 4,
		"kafka.broker.request.produce.failed_per_second": 5, "kafka.broker.request.fetch.failed_per_second": 6, "kafka.broker.request.channel.queue.size": 12,
		"kafka.broker.replication.unclean_leader_elections": 10,
		// ...and those it has not.
		"kafka.broker.replication.isr_shrinks": 7, "kafka.broker.replication.isr_expands": 8, "kafka.broker.request.handler.idle": 11,
		"kafka.broker.controller.active": 16, "kafka.broker.request.produce.p99_ms": 17, "kafka.broker.process.cpu": 20, "kafka.broker.heap.used_bytes": 21,
		"kafka.broker.replication.leader_elections": nil,
	})
	expect(t, "broker 2", docs[1].Doc, map[string]any{"kafka.broker.id": 2, "kafka.broker.process.cpu": nil, "kafka.broker.controller.active": nil, "kafka.broker.net.in.bytes_per_sec": 2})
}

func TestElasticWritesTheSystemModuleOfTheHosts(t *testing.T) {
	docs := collectDocs(t, withPeriod(Build(agentFixture(), 1_000_000)))
	one := func(dataset string) map[string]any { return only(t, dataset, byDataset(docs, dataset)) }
	expect(t, "cpu", one("system.cpu"), map[string]any{
		"event.module": "system", "metricset.name": "cpu", "host.name": "kafka-a", "kafka.cluster.name": "prod",
		"system.cpu.total.norm.pct": 0.25, "system.cpu.cores": 16, "service.address": "kafka-a:9100",
	})
	expect(t, "memory", one("system.memory"), map[string]any{
		"host.name": "kafka-a", "system.memory.total": 64e9, "system.memory.actual.free": 40e9, "system.memory.actual.used.bytes": 24e9, "system.memory.actual.used.pct": 0.375,
	})
	fs := byDataset(docs, "system.filesystem")
	if len(fs) != 2 {
		t.Fatalf("%d file system documents", len(fs))
	}
	expect(t, "root", fs[0].Doc, map[string]any{"system.filesystem.mount_point": "/", "system.filesystem.total": 100e9, "system.filesystem.available": 60e9, "system.filesystem.used.pct": 0.4, "system.filesystem.used.bytes": 38e9})
	// Used bytes are the size less the free blocks, as Metricbeat says them, not the share df shows times the size.
	expect(t, "data", fs[1].Doc, map[string]any{"system.filesystem.mount_point": "/data", "system.filesystem.used.pct": 0.9, "system.filesystem.used.bytes": 880e9})
	expect(t, "disk", one("system.diskio"), map[string]any{"system.diskio.name": "sda", "system.diskio.read.bytes_per_sec": 1e6, "system.diskio.write.bytes_per_sec": 2e6, "system.diskio.busy.pct": 0.3})
	expect(t, "network", one("system.network"), map[string]any{"system.network.name": "eth0", "system.network.in.bytes_per_sec": 3e6, "system.network.out.bytes_per_sec": 4e6})
	// The brokers of the host are told, and the silent host has no document.
	if b, ok := at(one("system.cpu"), "kafka.host.brokers"); !ok || fmt.Sprint(b) != "[1 2]" {
		t.Errorf("brokers of the host: %v", b)
	}
	for _, l := range docs {
		if h, _ := at(l.Doc, "host.name"); h == "kafka-b" {
			t.Errorf("a document for the silent host: %v", l.Doc)
		}
	}
}

// The documents of the agents are told apart by their dimensions, and fit the mapping of
// their stream: the same two properties the other levels have.
func TestElasticDocumentsOfTheAgentsHaveTheirOwnDimensionsAndFitTheMapping(t *testing.T) {
	f := withPeriod(Build(agentFixture(), 1_000_000))
	other := f
	other.Cluster = "other"
	seen := map[string]bool{}
	mapping := esMetricsMapping()
	for _, l := range append(collectDocs(t, f), collectDocs(t, other)...) {
		if l.Index != esStreamMetrics {
			continue // the lag stream has its own mapping and dimensions
		}
		var key []string
		for _, d := range esMetricsDimensions {
			if v, ok := at(l.Doc, d); ok {
				key = append(key, fmt.Sprintf("%s=%v", d, v))
			}
		}
		k := strings.Join(key, " ")
		if len(key) < 2 || seen[k] {
			t.Errorf("dimensions %q", k)
		}
		seen[k] = true

		var walk func(prefix string, v any)
		walk = func(prefix string, v any) {
			switch x := v.(type) {
			case map[string]any:
				for name, child := range x {
					p := name
					if prefix != "" {
						p = prefix + "." + name
					}
					walk(p, child)
				}
			case []any: // the brokers of a host
				for _, e := range x {
					walk(prefix, e)
				}
			default:
				typ := mappingType(mapping, prefix)
				ok := false
				switch x.(type) {
				case float64:
					ok = typ == "long" || typ == "integer" || typ == "double"
				case string:
					ok = typ == "keyword" || typ == "date"
				case bool:
					ok = typ == "boolean"
				}
				if !ok {
					t.Errorf("%s = %v (%T) does not fit the mapping type %q", prefix, v, v, typ)
				}
			}
		}
		walk("", l.Doc)
	}
	// Every field the documents carry that is a dimension is a keyword of the mapping.
	for _, d := range esMetricsDimensions {
		if mappingType(mapping, d) != "keyword" && mappingType(mapping, d) != "long" {
			t.Errorf("the dimension %s is a %q", d, mappingType(mapping, d))
		}
	}
}

func TestTheElasticTemplateGoesUpWithTheAgents(t *testing.T) {
	if esTemplateVersion < 3 {
		t.Errorf("the version %d of the templates is older than the mappings of the agents", esTemplateVersion)
	}
}

// Without the free blocks of a file system its bytes used are not worked out from the share: they are left out.
func TestWithoutTheFreeBlocksThereAreNoBytesUsed(t *testing.T) {
	in := agentFixture()
	delete(in.Agents.Hosts[0].Values, hostmetrics.Key{Metric: hostmetrics.FSFree, Item: "/"})
	fs := byDataset(collectDocs(t, withPeriod(Build(in, 1_000_000))), "system.filesystem")
	if len(fs) != 2 {
		t.Fatalf("%d file system documents", len(fs))
	}
	expect(t, "root", fs[0].Doc, map[string]any{"system.filesystem.used.pct": 0.4, "system.filesystem.used.bytes": nil})
	expect(t, "data", fs[1].Doc, map[string]any{"system.filesystem.used.bytes": 880e9})
}
