package dashboard

import (
	"strings"
)

// Objects, reductions, windows and selection modes.
const (
	ObjCluster = "cluster"
	ObjBroker  = "broker"
	ObjRack    = "rack"
	ObjTopic   = "topic"
	ObjGroup   = "group"
	ObjHost    = "host"
)

var (
	Objects    = []string{ObjCluster, ObjBroker, ObjRack, ObjTopic, ObjGroup, ObjHost}
	Reduces    = []string{"each", "sum", "max"}
	Windows    = []string{"now", "1h", "6h", "24h", "72h", "7d", "15d"}
	Selections = []string{"names", "pattern", "top", "readers", "all"}
)

// MaxSelection is the most objects a sum or a maximum folds.
const MaxSelection = 30

// Size is a size in cells.
type Size struct{ W, H int }

// Form is a way to draw a block.
type Form struct {
	Name              string
	Min, Default, Max Size
	MinObjects        int // objects admitted: a count for the forms that list them
	MaxObjects        int
	Sum               bool   // a sum or a maximum over a selection is admitted (one drawn object)
	Group             string // the family of the menu, one of FormGroups
}

// FormGroups lists the families of forms, in the order of the menu.
var FormGroups = []string{"now", "time", "compare", "structure"}

// Forms is the catalogue of forms, in display order.
var Forms = []Form{
	{Name: "indicator", Min: Size{2, 1}, Default: Size{3, 1}, Max: Size{4, 2}, MinObjects: 1, MaxObjects: 1, Sum: true, Group: "now"},
	{Name: "line", Min: Size{4, 2}, Default: Size{6, 3}, Max: Size{12, 4}, MinObjects: 1, MaxObjects: 4, Sum: true, Group: "time"},
	{Name: "bars", Min: Size{3, 2}, Default: Size{4, 3}, Max: Size{6, 5}, MinObjects: 2, MaxObjects: 10, Group: "now"},
	{Name: "heat", Min: Size{6, 2}, Default: Size{8, 3}, Max: Size{12, 5}, MinObjects: 2, MaxObjects: 30, Group: "time"},
	{Name: "peaks", Min: Size{6, 2}, Default: Size{8, 3}, Max: Size{12, 5}, MinObjects: 2, MaxObjects: 30, Group: "time"},
	{Name: "flow", Min: Size{6, 3}, Default: Size{8, 4}, Max: Size{12, 5}, MinObjects: 1, MaxObjects: 10, Group: "structure"},
	{Name: "cluster_state", Min: Size{3, 2}, Default: Size{4, 3}, Max: Size{6, 3}, MinObjects: 1, MaxObjects: 1 << 10, Group: "now"},
	{Name: "multiples", Min: Size{4, 2}, Default: Size{6, 3}, Max: Size{12, 4}, MinObjects: 2, MaxObjects: 30, Group: "time"},
	{Name: "treemap", Min: Size{4, 3}, Default: Size{6, 3}, Max: Size{12, 5}, MinObjects: 2, MaxObjects: 30, Group: "now"},
	{Name: "topology", Min: Size{4, 3}, Default: Size{6, 3}, Max: Size{12, 4}, MinObjects: 1, MaxObjects: 1 << 10, Group: "structure"},
	{Name: "thread", Min: Size{6, 2}, Default: Size{8, 3}, Max: Size{12, 4}, MinObjects: 1, MaxObjects: 1, Group: "time"},
	{Name: "events", Min: Size{6, 2}, Default: Size{8, 3}, Max: Size{12, 4}, MinObjects: 1, MaxObjects: 1, Group: "time"},
	{Name: "saturation", Min: Size{3, 2}, Default: Size{6, 3}, Max: Size{12, 4}, MinObjects: 1, MaxObjects: 1 << 10, Group: "structure"},
	{Name: "partitions", Min: Size{4, 2}, Default: Size{6, 3}, Max: Size{12, 4}, MinObjects: 1, MaxObjects: 1, Group: "structure"},
	{Name: "matrix", Min: Size{4, 3}, Default: Size{6, 3}, Max: Size{12, 4}, MinObjects: 1, MaxObjects: 1 << 10, Group: "compare"},
	{Name: "calendar", Min: Size{4, 2}, Default: Size{6, 3}, Max: Size{12, 4}, MinObjects: 1, MaxObjects: 1, Group: "time"},
	{Name: "quadrant", Min: Size{4, 3}, Default: Size{6, 3}, Max: Size{12, 5}, MinObjects: 3, MaxObjects: 30, Group: "compare"},
	{Name: "ranking", Min: Size{4, 3}, Default: Size{6, 3}, Max: Size{12, 4}, MinObjects: 3, MaxObjects: 10, Group: "time"},
	{Name: "beforeafter", Min: Size{4, 3}, Default: Size{6, 3}, Max: Size{12, 4}, MinObjects: 2, MaxObjects: 30, Group: "compare"},
	{Name: "waterfall", Min: Size{4, 3}, Default: Size{6, 3}, Max: Size{12, 4}, MinObjects: 1, MaxObjects: 1, Group: "compare"},
	{Name: "deviation", Min: Size{6, 2}, Default: Size{8, 3}, Max: Size{12, 5}, MinObjects: 1, MaxObjects: 30, Group: "time"},
	{Name: "balance", Min: Size{4, 2}, Default: Size{6, 3}, Max: Size{12, 4}, MinObjects: 2, MaxObjects: 1 << 10, Group: "compare"},
	{Name: "horizon", Min: Size{6, 2}, Default: Size{8, 3}, Max: Size{12, 5}, MinObjects: 2, MaxObjects: 30, Group: "time"},
	{Name: "cumulative", Min: Size{4, 3}, Default: Size{6, 3}, Max: Size{12, 4}, MinObjects: 1, MaxObjects: 1, Group: "time"},
	{Name: "candles", Min: Size{4, 2}, Default: Size{6, 3}, Max: Size{12, 4}, MinObjects: 1, MaxObjects: 1, Group: "time"},
	{Name: "ridges", Min: Size{4, 3}, Default: Size{6, 4}, Max: Size{12, 5}, MinObjects: 1, MaxObjects: 1, Group: "time"},
	{Name: "parallel", Min: Size{5, 3}, Default: Size{6, 3}, Max: Size{12, 5}, MinObjects: 3, MaxObjects: 30, Group: "compare"},
	{Name: "marimekko", Min: Size{4, 3}, Default: Size{6, 4}, Max: Size{12, 5}, MinObjects: 2, MaxObjects: 12, Group: "structure"},
}

// Measure is something the collection already provides about an object.
type Measure struct {
	Name   string
	Object string
	Unit   string
	Series bool // kept over time

	// Where the series comes from in the collection (the kinds of internal/collector, as strings).
	Kind       string // stored kind; empty for a rack, which has none of its own
	Suffix     string // the key is the object, then "|"+Suffix when set (a broker: <id>|bytes_in)
	Counter    bool   // a counter: the value shown is its rise per second
	SumPairs   bool   // kept per group|topic: the measure of a group sums the pairs of its topics
	SumReaders bool   // kept per group|topic: the measure of a topic sums the pairs of the groups that read it
	OfBroker   string // a rack: the measure of a broker it sums over its brokers

	Family   string  // the group of the menu of measures, one of Families
	Agent    string  // "" or AgentBroker or AgentHost: the measure comes from an agent
	Usual    bool    // the curve can draw the usual range of the series
	Fold     string  // "" or FoldSum or FoldMax: how the items of a machine fold into one value
	Additive bool    // values of several objects add up (a count, a size, a rate); a share, a latency, an age or a fill does not: the worst one stands for them
	Scale    float64 // 0 or 1: nothing; else the factor applied to the value once read, so that it is ready to show (100 for a share stored from 0 to 1)
}

// Families of measures, Agents that provide some and Folds of the items of a machine.
const (
	FamLag         = "lag"
	FamReading     = "reading"
	FamRate        = "rate"
	FamSize        = "size"
	FamTraffic     = "traffic"
	FamStorage     = "storage"
	FamState       = "state"
	FamRequests    = "requests"
	FamProcess     = "process"
	FamReplication = "replication"
	FamSystem      = "system"
	FamDisk        = "disk"
	FamNetwork     = "network"

	AgentBroker = "broker"
	AgentHost   = "host"

	FoldSum = "sum"
	FoldMax = "max"
)

// Families lists the families of measures.
var Families = []string{FamLag, FamReading, FamRate, FamSize, FamTraffic, FamStorage, FamState, FamRequests,
	FamProcess, FamReplication, FamSystem, FamDisk, FamNetwork}

// Measures is the catalogue of measures; the names of history are those of internal/assistant/tools_history.go.
var Measures = []Measure{
	{Name: "group_lag", Object: ObjGroup, Unit: "messages", Series: true, Kind: "group_total", Additive: true, Family: FamLag, Usual: true},
	{Name: "group_delay", Object: ObjGroup, Unit: "seconds", Series: true, Kind: "group_behind", Family: FamLag},
	{Name: "group_read", Object: ObjGroup, Unit: "messages per second (committed)", Series: true, Kind: "group_commit", Counter: true, SumPairs: true, Additive: true, Family: FamReading},
	{Name: "topic_size", Object: ObjTopic, Unit: "bytes (all replicas)", Series: true, Kind: "topic_bytes", Additive: true, Family: FamSize},
	{Name: "topic_rate", Object: ObjTopic, Unit: "messages per second", Series: true, Kind: "topic_end", Counter: true, Additive: true, Family: FamRate, Usual: true},
	{Name: "topic_bytes_in", Object: ObjTopic, Unit: "bytes per second (estimated)", Series: true, Kind: "topic_est", Counter: true, Additive: true, Family: FamRate},
	{Name: TopicGrowth, Object: ObjTopic, Unit: "bytes (growth over the window)", Additive: true, Family: FamSize},
	{Name: "broker_disk", Object: ObjBroker, Unit: "bytes", Series: true, Kind: "broker_disk", Additive: true, Family: FamStorage},
	{Name: "broker_leaders", Object: ObjBroker, Unit: "partitions led", Series: true, Kind: "broker_leaders", Additive: true, Family: FamStorage},
	{Name: "broker_out_of_isr", Object: ObjBroker, Unit: "replicas out of the ISR", Series: true, Kind: "broker_out_of_isr", Additive: true, Family: FamStorage},
	{Name: "broker_in", Object: ObjBroker, Unit: "bytes per second", Series: true, Kind: "broker_rate", Suffix: "bytes_in", Additive: true, Family: FamTraffic},
	{Name: "broker_out", Object: ObjBroker, Unit: "bytes per second", Series: true, Kind: "broker_rate", Suffix: "bytes_out", Additive: true, Family: FamTraffic},
	{Name: "broker_replicated", Object: ObjBroker, Unit: "bytes per second (estimated)", Series: true, Kind: "broker_est", Suffix: "bytes_replicated", Counter: true, Additive: true, Family: FamTraffic},
	{Name: "rack_disk", Object: ObjRack, Unit: "bytes", Series: true, OfBroker: "broker_disk", Additive: true, Family: FamStorage},
	{Name: "rack_in", Object: ObjRack, Unit: "bytes per second", Series: true, OfBroker: "broker_in", Additive: true, Family: FamTraffic},
	{Name: "rack_out", Object: ObjRack, Unit: "bytes per second", Series: true, OfBroker: "broker_out", Additive: true, Family: FamTraffic},
	{Name: "group_commits", Object: ObjGroup, Unit: "commits per second", Series: true, Kind: "group_commits", Additive: true, Family: FamReading, Scale: 1.0 / 30},
	{Name: "topic_readers_lag", Object: ObjTopic, Unit: "messages", Series: true, Kind: "group_lag", SumReaders: true, Additive: true, Family: FamReading},
	{Name: "topic_readers", Object: ObjTopic, Unit: "groups", Additive: true, Family: FamReading},
	{Name: "group_topic_delay", Object: ObjGroup, Unit: "seconds", Series: true, Kind: "group_pair_behind", Family: FamLag},
	{Name: "group_parts", Object: ObjGroup, Unit: "partitions", Series: true, Kind: "group_parts", Additive: true, Family: FamReading},
	{Name: "broker_messages_in", Object: ObjBroker, Unit: "messages per second", Series: true, Kind: "broker_rate", Suffix: "messages_in", Additive: true, Family: FamTraffic},
	{Name: "broker_disk_ratio", Object: ObjBroker, Unit: "percent of the fullest log dir", Series: true, Kind: "broker_disk_ratio", Family: FamStorage, Scale: 100},
	{Name: "broker_replicas", Object: ObjBroker, Unit: "replicas", Series: true, Kind: "broker_replicas", Additive: true, Family: FamStorage},
	{Name: "rack_leaders", Object: ObjRack, Unit: "partitions led", Series: true, OfBroker: "broker_leaders", Additive: true, Family: FamStorage},
	{Name: "rack_out_of_isr", Object: ObjRack, Unit: "replicas out of the ISR", Series: true, OfBroker: "broker_out_of_isr", Additive: true, Family: FamStorage},
	{Name: "cluster_issues", Object: ObjCluster, Unit: "problems", Additive: true, Family: FamState},
	{Name: "cluster_partitions", Object: ObjCluster, Unit: "partitions", Additive: true, Family: FamState},
	{Name: "cluster_alerts", Object: ObjCluster, Unit: "open alerts", Additive: true, Family: FamState},
	{Name: "cluster_rate", Object: ObjCluster, Unit: "bytes per second", Series: true, OfBroker: "broker_in", Additive: true, Family: FamTraffic},
	{Name: "cluster_size", Object: ObjCluster, Unit: "bytes", Series: true, OfBroker: "broker_disk", Additive: true, Family: FamStorage},
	{Name: "cluster_lag", Object: ObjCluster, Unit: "messages", Additive: true, Family: FamLag},
	{Name: "broker_produce_p99_ms", Object: ObjBroker, Unit: "milliseconds (99th percentile)", Series: true, Kind: "broker_metric", Suffix: "produce_p99_ms", Family: FamRequests, Agent: AgentBroker},
	{Name: "broker_fetch_consumer_p99_ms", Object: ObjBroker, Unit: "milliseconds (99th percentile)", Series: true, Kind: "broker_metric", Suffix: "fetch_consumer_p99_ms", Family: FamRequests, Agent: AgentBroker},
	{Name: "broker_request_handler_idle", Object: ObjBroker, Unit: "percent idle", Series: true, Kind: "broker_metric", Suffix: "request_handler_idle", Family: FamRequests, Scale: 100, Agent: AgentBroker},
	{Name: "broker_network_idle", Object: ObjBroker, Unit: "percent idle", Series: true, Kind: "broker_metric", Suffix: "network_idle", Family: FamRequests, Scale: 100, Agent: AgentBroker},
	{Name: "broker_request_queue_size", Object: ObjBroker, Unit: "requests queued", Series: true, Kind: "broker_metric", Suffix: "request_queue_size", Additive: true, Family: FamRequests, Agent: AgentBroker},
	{Name: "broker_produce_failed", Object: ObjBroker, Unit: "requests per second", Series: true, Kind: "broker_metric", Suffix: "produce_failed", Additive: true, Family: FamRequests, Agent: AgentBroker},
	{Name: "broker_fetch_failed", Object: ObjBroker, Unit: "requests per second", Series: true, Kind: "broker_metric", Suffix: "fetch_failed", Additive: true, Family: FamRequests, Agent: AgentBroker},
	{Name: "broker_process_cpu", Object: ObjBroker, Unit: "percent of the CPU of the machine", Series: true, Kind: "broker_metric", Suffix: "process_cpu", Family: FamProcess, Usual: true, Scale: 100, Agent: AgentBroker},
	{Name: "broker_heap_used_bytes", Object: ObjBroker, Unit: "bytes", Series: true, Kind: "broker_metric", Suffix: "heap_used_bytes", Additive: true, Family: FamProcess, Agent: AgentBroker},
	{Name: "broker_fd_used_ratio", Object: ObjBroker, Unit: "percent of the file descriptors", Series: true, Kind: "broker_metric", Suffix: "fd_used_ratio", Family: FamProcess, Scale: 100, Agent: AgentBroker},
	{Name: "broker_under_replicated_partitions", Object: ObjBroker, Unit: "partitions", Series: true, Kind: "broker_metric", Suffix: "under_replicated_partitions", Additive: true, Family: FamReplication, Agent: AgentBroker},
	{Name: "broker_offline_partitions", Object: ObjBroker, Unit: "partitions", Series: true, Kind: "broker_metric", Suffix: "offline_partitions", Additive: true, Family: FamReplication, Agent: AgentBroker},
	{Name: "broker_isr_shrinks", Object: ObjBroker, Unit: "changes per second", Series: true, Kind: "broker_metric", Suffix: "isr_shrinks", Additive: true, Family: FamReplication, Agent: AgentBroker},
	{Name: "broker_isr_expands", Object: ObjBroker, Unit: "changes per second", Series: true, Kind: "broker_metric", Suffix: "isr_expands", Additive: true, Family: FamReplication, Agent: AgentBroker},
	{Name: "host_cpu_busy", Object: ObjHost, Unit: "percent busy", Series: true, Kind: "host_metric", Suffix: "cpu_busy", Family: FamSystem, Scale: 100, Agent: AgentHost},
	{Name: "host_memory_used_ratio", Object: ObjHost, Unit: "percent used", Series: true, Kind: "host_metric", Suffix: "memory_used_ratio", Family: FamSystem, Scale: 100, Agent: AgentHost},
	{Name: "host_fs_used_ratio", Object: ObjHost, Unit: "percent of the fullest file system", Series: true, Kind: "host_metric", Suffix: "fs_used_ratio", Family: FamDisk, Fold: FoldMax, Scale: 100, Agent: AgentHost},
	{Name: "host_disk_read_bytes", Object: ObjHost, Unit: "bytes per second", Series: true, Kind: "host_metric", Suffix: "disk_read_bytes", Additive: true, Family: FamDisk, Fold: FoldSum, Agent: AgentHost},
	{Name: "host_disk_written_bytes", Object: ObjHost, Unit: "bytes per second", Series: true, Kind: "host_metric", Suffix: "disk_written_bytes", Additive: true, Family: FamDisk, Fold: FoldSum, Agent: AgentHost},
	{Name: "host_disk_io_seconds", Object: ObjHost, Unit: "percent of the time busy (busiest disk)", Series: true, Kind: "host_metric", Suffix: "disk_io_seconds", Family: FamDisk, Fold: FoldMax, Scale: 100, Agent: AgentHost},
	{Name: "host_net_receive_bytes", Object: ObjHost, Unit: "bytes per second", Series: true, Kind: "host_metric", Suffix: "net_receive_bytes", Additive: true, Family: FamNetwork, Fold: FoldSum, Agent: AgentHost},
	{Name: "host_net_transmit_bytes", Object: ObjHost, Unit: "bytes per second", Series: true, Kind: "host_metric", Suffix: "net_transmit_bytes", Additive: true, Family: FamNetwork, Fold: FoldSum, Agent: AgentHost},
}

// TopicGrowth ranks topics by the growth of their size over the window: only for bars and as the By of a selection.
const TopicGrowth = "topic_growth"

// FormByName returns a form of the catalogue.
func FormByName(name string) (Form, bool) {
	for _, f := range Forms {
		if f.Name == name {
			return f, true
		}
	}
	return Form{}, false
}

// MeasureByName returns a measure of the catalogue.
func MeasureByName(name string) (Measure, bool) {
	for _, m := range Measures {
		if m.Name == name {
			return m, true
		}
	}
	return Measure{}, false
}

func formNames() string {
	var n []string
	for _, f := range Forms {
		n = append(n, f.Name)
	}
	return strings.Join(n, ", ")
}

func measureNames(object string) string {
	var n []string
	for _, m := range Measures {
		if m.Object == object {
			n = append(n, m.Name)
		}
	}
	return strings.Join(n, ", ")
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// CheckObjects refuses a number of drawn objects the form does not take.
func CheckObjects(form string, n int) error {
	f, ok := FormByName(form)
	if !ok {
		return refuse(CodeOther, "unknown form %q: use one of %s", form, formNames())
	}
	if f.Name == "cluster_state" {
		if n < 1 {
			return refuseObjects(1, 1<<10, n, "cluster_state takes at least 1 cluster")
		}
		return nil
	}
	if n < f.MinObjects || n > f.MaxObjects {
		if f.Name == "thread" {
			return refuseObjects(f.MinObjects, f.MaxObjects, n, "thread draws one topic or one group: name exactly one")
		}
		if f.MinObjects == f.MaxObjects {
			return refuseObjects(f.MinObjects, f.MaxObjects, n, "%s takes %d object; use sum or max to fold a selection", f.Name, f.MinObjects)
		}
		return refuseObjects(f.MinObjects, f.MaxObjects, n, "%s takes %d to %d objects", f.Name, f.MinObjects, f.MaxObjects)
	}
	return nil
}

// Allowed says whether a form can draw a measure of an object over a window; the error is written to be read by a
// model. It does not check against the retention of a cluster.
func Allowed(form, object, measure, window string) error {
	f, ok := FormByName(form)
	if !ok {
		return refuse(CodeOther, "unknown form %q: use one of %s", form, formNames())
	}
	if !has(Windows, window) {
		return refuse(CodeWindow, "unknown window %q: use one of %s", window, strings.Join(Windows, ", "))
	}
	if !has(Objects, object) {
		return refuse(CodeObject, "unknown object %q: use one of %s", object, strings.Join(Objects, ", "))
	}
	switch f.Name {
	case "flow":
		if object != ObjTopic && object != ObjGroup {
			return refuse(CodeObject, "flow takes topics or one group, not %s", object)
		}
		if measure != "" {
			return refuse(CodeMeasure, "flow has no measure: it shows the rate and the lag of each link")
		}
		if window != "now" {
			return refuse(CodeWindow, "flow only shows the present: use window now")
		}
		return nil
	case "cluster_state":
		if object != ObjCluster {
			return refuse(CodeObject, "cluster_state takes clusters, not %s", object)
		}
		if measure != "" {
			return refuse(CodeMeasure, "cluster_state has no measure: it shows issues, partitions at risk and freshness")
		}
		if window != "now" {
			return refuse(CodeWindow, "cluster_state only shows the present: use window now")
		}
		return nil
	case "thread":
		if object != ObjTopic && object != ObjGroup {
			return refuse(CodeObject, "thread takes one topic or one group, not %s", object)
		}
		if measure != "" {
			return refuse(CodeMeasure, "thread has no measure: it follows the production and the consumption of the topic or the group")
		}
		if window != "1h" && window != "6h" && window != "24h" && window != "72h" && window != "7d" {
			return refuse(CodeWindow, "thread shows 1h, 6h, 24h, 72h or 7d: use one of them, not %s", window)
		}
		return nil
	case "cumulative":
		if object != ObjGroup {
			return refuse(CodeObject, "cumulative takes one group, not %s", object)
		}
		if measure != "" {
			return refuse(CodeMeasure, "cumulative has no measure: it adds up the messages written and read for the group")
		}
		if window != "6h" && window != "24h" && window != "72h" && window != "7d" && window != "15d" {
			return refuse(CodeWindow, "cumulative shows 6h, 24h, 72h, 7d or 15d: use one of them, not %s", window)
		}
		return nil
	case "marimekko":
		if object != ObjTopic {
			return refuse(CodeObject, "marimekko takes topics, not %s", object)
		}
		if measure != "topic_size" {
			return refuse(CodeMeasure, "marimekko shares out the size of the topics: use topic_size, not %q", measure)
		}
		if window != "now" {
			return refuse(CodeWindow, "marimekko only shows the present: use window now")
		}
		return nil
	case "events":
		if object != ObjCluster {
			return refuse(CodeObject, "events takes the cluster, not %s", object)
		}
		if measure != "" {
			return refuse(CodeMeasure, "events has no measure: it shows the events of the cluster over the window")
		}
		if window != "6h" && window != "24h" && window != "72h" && window != "7d" && window != "15d" {
			return refuse(CodeWindow, "events shows 6h, 24h, 72h, 7d or 15d: use one of them, not %s", window)
		}
		return nil
	case "saturation":
		if object != ObjBroker && object != ObjRack && object != ObjHost && object != ObjGroup {
			return refuse(CodeObject, "saturation takes brokers, racks, hosts or groups, not %s", object)
		}
		if measure != "" && measure != SaturationMeasures[object] {
			return refuse(CodeMeasure, "saturation of %s takes %s: leave the measure empty for %s", object, saturationTakes(object), saturationDefault(object))
		}
		if window != "now" {
			return refuse(CodeWindow, "saturation only shows the present: use window now")
		}
		return nil
	case "partitions":
		if object != ObjTopic {
			return refuse(CodeObject, "partitions takes one topic, not %s", object)
		}
		if measure == "" {
			if window != "now" {
				return refuse(CodeWindow, "partitions without a measure draws the present: use window now, or a measure over time (%s)", strings.Join(PartitionsMeasureNames(), ", "))
			}
			return nil
		}
		ws, ok := PartitionsWindows[measure]
		if !ok {
			return refuse(CodeMeasure, "partitions takes no measure (the present) or one of %s, not %s", strings.Join(PartitionsMeasureNames(), ", "), measure)
		}
		if !has(ws, window) {
			return refuse(CodeWindow, "partitions with %s shows %s: use one of them, not %s", measure, strings.Join(ws, ", "), window)
		}
		return nil
	case "matrix":
		if object != ObjGroup {
			return refuse(CodeObject, "matrix takes groups, not %s", object)
		}
		if measure != "" && measure != "group_topic_delay" {
			return refuse(CodeMeasure, "matrix takes no measure (the lag) or group_topic_delay (the delay), not %s", measure)
		}
		if window != "now" {
			return refuse(CodeWindow, "matrix only shows the present: use window now")
		}
		return nil
	case "quadrant", "parallel":
		if object != ObjTopic && object != ObjGroup && object != ObjBroker && object != ObjHost {
			return refuse(CodeObject, "%s takes topics, groups, brokers or hosts, not %s", f.Name, object)
		}
		m, err := formMeasure(f.Name, object, measure)
		if err != nil {
			return err
		}
		if m.Name == TopicGrowth {
			return refuse(CodeMeasure, "%s cannot place topic_growth: it needs a window, and %s only shows the present", f.Name, f.Name)
		}
		if window != "now" {
			return refuse(CodeWindow, "%s only shows the present: use window now", f.Name)
		}
		return nil
	case "ranking", "horizon", "beforeafter":
		if object != ObjTopic && object != ObjGroup && object != ObjBroker && object != ObjRack && object != ObjHost {
			return refuse(CodeObject, "%s takes topics, groups, brokers, racks or hosts, not %s", f.Name, object)
		}
		if _, err := formSeries(f.Name, object, measure); err != nil {
			return err
		}
		if f.Name == "beforeafter" {
			if window != "24h" && window != "72h" && window != "7d" {
				return refuse(CodeWindow, "beforeafter compares the first and the last hour of 24h, 72h or 7d: use one of them, not %s", window)
			}
		} else if window != "6h" && window != "24h" && window != "72h" && window != "7d" && window != "15d" {
			return refuse(CodeWindow, "%s shows 6h, 24h, 72h, 7d or 15d: use one of them, not %s", f.Name, window)
		}
		return nil
	case "deviation":
		if !has(DeviationMeasures, measure) {
			return refuse(CodeMeasure, "deviation takes one of %s, not %q", strings.Join(DeviationMeasures, ", "), measure)
		}
		if _, err := formSeries("deviation", object, measure); err != nil {
			return err
		}
		if window != "24h" && window != "72h" && window != "7d" {
			return refuse(CodeWindow, "deviation shows 24h, 72h or 7d: use one of them, not %s", window)
		}
		return nil
	case "balance":
		if object != ObjBroker {
			return refuse(CodeObject, "balance takes the brokers of the cluster, not %s", object)
		}
		if _, err := formMeasure("balance", object, measure); err != nil {
			return err
		}
		if window != "now" {
			return refuse(CodeWindow, "balance only shows the present: use window now")
		}
		return nil
	case "waterfall":
		if _, ok := WaterfallChildren[measure]; !ok {
			return refuse(CodeMeasure, "waterfall takes the measure of a parent that is the sum of its children: use one of %s, not %q",
				strings.Join(WaterfallParents(), ", "), measure)
		}
		if m, _ := MeasureByName(measure); m.Object != object {
			return refuse(CodeObject, "the measure %s belongs to %s, not %s", measure, m.Object, object)
		}
		if window == "now" {
			return refuse(CodeWindow, "waterfall compares the first and the last hour of the window: use a window other than now")
		}
		return nil
	case "calendar", "candles", "ridges":
		m, ok := MeasureByName(measure)
		if !ok {
			return refuse(CodeMeasure, "unknown measure %q for %s: use one of %s", measure, object, measureNames(object))
		}
		if m.Object != object {
			return refuse(CodeMeasure, "the measure %s belongs to %s, not %s", m.Name, m.Object, object)
		}
		if !m.Series {
			return refuse(CodeMeasure, "%s draws a series over time: the measure %s has none", f.Name, m.Name)
		}
		if f.Name == "candles" {
			if window != "24h" && window != "72h" && window != "7d" && window != "15d" {
				return refuse(CodeWindow, "candles shows 24h, 72h, 7d or 15d: use one of them, not %s", window)
			}
		} else if window != "7d" && window != "15d" {
			return refuse(CodeWindow, "%s shows 7d or 15d: use one of them, not %s", f.Name, window)
		}
		return nil
	}
	m, ok := MeasureByName(measure)
	if !ok {
		return refuse(CodeMeasure, "unknown measure %q for %s: use one of %s", measure, object, measureNames(object))
	}
	if m.Object != object {
		return refuse(CodeMeasure, "the measure %s belongs to %s, not %s", m.Name, m.Object, object)
	}
	if m.Name == TopicGrowth {
		if f.Name != "bars" {
			return refuse(CodeMeasure, "topic_growth only ranks topics: use bars, or use it as the By of a top selection")
		}
		if window == "now" {
			return refuse(CodeWindow, "topic_growth needs a window other than now")
		}
		return nil
	}
	if object == ObjCluster && m.Series {
		if f.Name != "indicator" && f.Name != "line" {
			return refuse(CodeMeasure, "the measure %s of a cluster is drawn by indicator, line, calendar, candles or ridges, not %s", m.Name, f.Name)
		}
	} else if object == ObjCluster {
		if f.Name != "indicator" {
			return refuse(CodeMeasure, "the measure %s has no history: use indicator with window now, or cluster_state", m.Name)
		}
		if window != "now" {
			return refuse(CodeWindow, "the measure %s has no history: use indicator with window now", m.Name)
		}
		return nil
	}
	switch f.Name {
	case "line", "heat", "peaks":
		if !m.Series {
			return refuse(CodeMeasure, "%s draws a series over time: the measure %s has none, use indicator or bars with window now", f.Name, m.Name)
		}
	case "multiples":
		if !m.Series {
			return refuse(CodeMeasure, "multiples draws a series per object: the measure %s has none", m.Name)
		}
	case "treemap":
		if object != ObjTopic || (m.Name != "topic_size" && m.Name != "topic_rate" && m.Name != "topic_bytes_in") {
			return refuse(CodeMeasure, "treemap takes topics with topic_size, topic_rate or topic_bytes_in, not %s %s", object, m.Name)
		}
	case "topology":
		if object != ObjBroker {
			return refuse(CodeObject, "topology takes brokers, not %s", object)
		}
	}
	if (f.Name == "line" || f.Name == "heat" || f.Name == "peaks" || f.Name == "multiples" || f.Name == "treemap") && window == "now" {
		return refuse(CodeWindow, "%s draws a series over time: use a window other than now", f.Name)
	}
	return nil
}

// DeviationMeasures are the measures the deviation form takes: those whose usual range of a time slot is meaningful.
var DeviationMeasures = []string{"topic_rate", "group_lag", "group_delay", "group_topic_delay", "broker_process_cpu",
	"broker_in", "broker_out"}

// WaterfallChild is what the children of a waterfall parent are: their object and the measure drawn for each.
type WaterfallChild struct{ Object, Measure string }

// WaterfallChildren is the table of the couples of the waterfall, by the measure of the parent (which fixes its object).
var WaterfallChildren = map[string]WaterfallChild{
	"cluster_rate":      {ObjBroker, "broker_in"},
	"cluster_size":      {ObjTopic, "topic_size"},
	"cluster_lag":       {ObjGroup, "group_lag"},
	"rack_in":           {ObjBroker, "broker_in"},
	"rack_out":          {ObjBroker, "broker_out"},
	"rack_disk":         {ObjBroker, "broker_disk"},
	"group_lag":         {ObjTopic, "group_lag"},
	"topic_readers_lag": {ObjGroup, "group_lag"},
}

// WaterfallParents lists the measures a waterfall takes, in the order of the catalogue.
func WaterfallParents() []string {
	var n []string
	for _, m := range Measures {
		if _, ok := WaterfallChildren[m.Name]; ok {
			n = append(n, m.Name)
		}
	}
	return n
}

// formMeasure checks that a measure exists and belongs to the object, for the forms that take any measure.
func formMeasure(form, object, measure string) (Measure, error) {
	m, ok := MeasureByName(measure)
	if !ok {
		return m, refuse(CodeMeasure, "unknown measure %q for %s: use one of %s", measure, object, measureNames(object))
	}
	if m.Object != object {
		return m, refuse(CodeMeasure, "the measure %s belongs to %s, not %s", m.Name, m.Object, object)
	}
	return m, nil
}

// formSeries is formMeasure for the forms that draw a series.
func formSeries(form, object, measure string) (Measure, error) {
	m, err := formMeasure(form, object, measure)
	if err != nil {
		return m, err
	}
	if !m.Series {
		return m, refuse(CodeMeasure, "%s draws a series over time: the measure %s has none", form, m.Name)
	}
	return m, nil
}

// SaturationMeasures is the one measure, besides the empty one, that each object of the saturation takes.
var SaturationMeasures = map[string]string{ObjBroker: "broker_fd_used_ratio", ObjHost: "host_memory_used_ratio"}

func saturationTakes(object string) string {
	if m := SaturationMeasures[object]; m != "" {
		return "no measure or " + m
	}
	return "no measure"
}

func saturationDefault(object string) string {
	if object == ObjGroup {
		return "the retention"
	}
	return "the disk"
}

// PartitionsWindows lists, by measure, the windows of the partitions drawn over time (the empty measure is the present).
var PartitionsWindows = map[string][]string{
	"topic_rate":    {"6h", "24h", "72h"},
	"topic_size":    {"24h", "72h", "7d", "15d"},
	"topic_readers": {"6h", "24h", "72h", "7d", "15d"},
}

// PartitionsMeasureNames lists the measures of the partitions over time, sorted.
func PartitionsMeasureNames() []string {
	return []string{"topic_rate", "topic_readers", "topic_size"}
}
