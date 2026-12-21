package dashboard

import (
	"fmt"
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
	Windows    = []string{"now", "1h", "24h", "7d", "15d"}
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
	Sum               bool // a sum or a maximum over a selection is admitted (one drawn object)
}

// Forms is the catalogue of forms, in display order.
var Forms = []Form{
	{Name: "indicator", Min: Size{2, 1}, Default: Size{3, 1}, Max: Size{4, 2}, MinObjects: 1, MaxObjects: 1, Sum: true},
	{Name: "line", Min: Size{4, 2}, Default: Size{6, 3}, Max: Size{12, 4}, MinObjects: 1, MaxObjects: 4, Sum: true},
	{Name: "bars", Min: Size{3, 2}, Default: Size{4, 3}, Max: Size{6, 5}, MinObjects: 2, MaxObjects: 10},
	{Name: "heat", Min: Size{6, 2}, Default: Size{8, 3}, Max: Size{12, 5}, MinObjects: 2, MaxObjects: 30},
	{Name: "flow", Min: Size{6, 3}, Default: Size{8, 4}, Max: Size{12, 5}, MinObjects: 1, MaxObjects: 10},
	{Name: "cluster_state", Min: Size{3, 2}, Default: Size{4, 3}, Max: Size{6, 3}, MinObjects: 1, MaxObjects: 1 << 10},
	{Name: "multiples", Min: Size{4, 2}, Default: Size{6, 3}, Max: Size{12, 4}, MinObjects: 2, MaxObjects: 30},
	{Name: "treemap", Min: Size{4, 3}, Default: Size{6, 3}, Max: Size{12, 5}, MinObjects: 2, MaxObjects: 30},
	{Name: "topology", Min: Size{4, 3}, Default: Size{6, 3}, Max: Size{12, 4}, MinObjects: 1, MaxObjects: 1 << 10},
	{Name: "thread", Min: Size{6, 2}, Default: Size{8, 3}, Max: Size{12, 4}, MinObjects: 1, MaxObjects: 1},
	{Name: "events", Min: Size{6, 2}, Default: Size{8, 3}, Max: Size{12, 4}, MinObjects: 1, MaxObjects: 1},
	{Name: "saturation", Min: Size{3, 2}, Default: Size{6, 3}, Max: Size{12, 4}, MinObjects: 1, MaxObjects: 1 << 10},
}

// Measure is something the collection already provides about an object.
type Measure struct {
	Name   string
	Object string
	Unit   string
	Series bool // kept over time

	// Where the series comes from in the collection (the kinds of internal/collector, as strings).
	Kind     string // stored kind; empty for a rack, which has none of its own
	Suffix   string // the key is the object, then "|"+Suffix when set (a broker: <id>|bytes_in)
	Counter  bool   // a counter: the value shown is its rise per second
	SumPairs bool   // kept per group|topic: the measure of a group sums the pairs of its topics
	OfBroker string // a rack: the measure of a broker it sums over its brokers
}

// Measures is the catalogue of measures; the names of history are those of internal/assistant/tools_history.go.
var Measures = []Measure{
	{Name: "group_lag", Object: ObjGroup, Unit: "messages", Series: true, Kind: "group_total"},
	{Name: "group_delay", Object: ObjGroup, Unit: "seconds", Series: true, Kind: "group_behind"},
	{Name: "group_read", Object: ObjGroup, Unit: "messages per second (committed)", Series: true, Kind: "group_commit", Counter: true, SumPairs: true},
	{Name: "topic_size", Object: ObjTopic, Unit: "bytes (all replicas)", Series: true, Kind: "topic_bytes"},
	{Name: "topic_rate", Object: ObjTopic, Unit: "messages per second", Series: true, Kind: "topic_end", Counter: true},
	{Name: "topic_bytes_in", Object: ObjTopic, Unit: "bytes per second (estimated)", Series: true, Kind: "topic_est", Counter: true},
	{Name: TopicGrowth, Object: ObjTopic, Unit: "bytes (growth over the window)"},
	{Name: "broker_disk", Object: ObjBroker, Unit: "bytes", Series: true, Kind: "broker_disk"},
	{Name: "broker_leaders", Object: ObjBroker, Unit: "partitions led", Series: true, Kind: "broker_leaders"},
	{Name: "broker_out_of_isr", Object: ObjBroker, Unit: "replicas out of the ISR", Series: true, Kind: "broker_out_of_isr"},
	{Name: "broker_in", Object: ObjBroker, Unit: "bytes per second (estimated)", Series: true, Kind: "broker_est", Suffix: "bytes_in", Counter: true},
	{Name: "broker_out", Object: ObjBroker, Unit: "bytes per second (estimated)", Series: true, Kind: "broker_est", Suffix: "bytes_out", Counter: true},
	{Name: "broker_replicated", Object: ObjBroker, Unit: "bytes per second (estimated)", Series: true, Kind: "broker_est", Suffix: "bytes_replicated", Counter: true},
	{Name: "rack_disk", Object: ObjRack, Unit: "bytes", Series: true, OfBroker: "broker_disk"},
	{Name: "rack_in", Object: ObjRack, Unit: "bytes per second (estimated)", Series: true, OfBroker: "broker_in"},
	{Name: "rack_out", Object: ObjRack, Unit: "bytes per second (estimated)", Series: true, OfBroker: "broker_out"},
	{Name: "cluster_issues", Object: ObjCluster, Unit: "problems"},
	{Name: "cluster_partitions", Object: ObjCluster, Unit: "partitions"},
	{Name: "cluster_alerts", Object: ObjCluster, Unit: "open alerts"},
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
		return fmt.Errorf("unknown form %q: use one of %s", form, formNames())
	}
	if f.Name == "cluster_state" {
		if n < 1 {
			return fmt.Errorf("cluster_state takes at least 1 cluster")
		}
		return nil
	}
	if n < f.MinObjects || n > f.MaxObjects {
		if f.Name == "thread" {
			return fmt.Errorf("thread draws one topic or one group: name exactly one")
		}
		if f.MinObjects == f.MaxObjects {
			return fmt.Errorf("%s takes %d object; use sum or max to fold a selection", f.Name, f.MinObjects)
		}
		return fmt.Errorf("%s takes %d to %d objects", f.Name, f.MinObjects, f.MaxObjects)
	}
	return nil
}

// Allowed says whether a form can draw a measure of an object over a window; the error is written to be read by a
// model. It does not check against the retention of a cluster.
func Allowed(form, object, measure, window string) error {
	f, ok := FormByName(form)
	if !ok {
		return fmt.Errorf("unknown form %q: use one of %s", form, formNames())
	}
	if !has(Windows, window) {
		return fmt.Errorf("unknown window %q: use one of now, 1h, 24h, 7d, 15d", window)
	}
	if !has(Objects, object) {
		return fmt.Errorf("unknown object %q: use one of %s", object, strings.Join(Objects, ", "))
	}
	if object == ObjHost && f.Name != "saturation" {
		return fmt.Errorf("the object host (a machine) is only for saturation, not %s", f.Name)
	}
	switch f.Name {
	case "flow":
		if object != ObjTopic && object != ObjGroup {
			return fmt.Errorf("flow takes topics or one group, not %s", object)
		}
		if measure != "" {
			return fmt.Errorf("flow has no measure: it shows the rate and the lag of each link")
		}
		if window != "now" {
			return fmt.Errorf("flow only shows the present: use window now")
		}
		return nil
	case "cluster_state":
		if object != ObjCluster {
			return fmt.Errorf("cluster_state takes clusters, not %s", object)
		}
		if measure != "" {
			return fmt.Errorf("cluster_state has no measure: it shows issues, partitions at risk and freshness")
		}
		if window != "now" {
			return fmt.Errorf("cluster_state only shows the present: use window now")
		}
		return nil
	case "thread":
		if object != ObjTopic && object != ObjGroup {
			return fmt.Errorf("thread takes one topic or one group, not %s", object)
		}
		if measure != "" {
			return fmt.Errorf("thread has no measure: it follows the production and the consumption of the topic or the group")
		}
		if window != "1h" && window != "24h" && window != "7d" {
			return fmt.Errorf("thread shows 1h, 24h or 7d: use one of them, not %s", window)
		}
		return nil
	case "events":
		if object != ObjCluster {
			return fmt.Errorf("events takes the cluster, not %s", object)
		}
		if measure != "" {
			return fmt.Errorf("events has no measure: it shows the events of the cluster over the window")
		}
		if window != "24h" && window != "7d" && window != "15d" {
			return fmt.Errorf("events shows 24h, 7d or 15d: use one of them, not %s", window)
		}
		return nil
	case "saturation":
		if object != ObjBroker && object != ObjRack && object != ObjHost {
			return fmt.Errorf("saturation takes brokers, racks or hosts, not %s", object)
		}
		if measure != "" {
			return fmt.Errorf("saturation has no measure: it projects the time left before each object is full")
		}
		if window != "now" {
			return fmt.Errorf("saturation only shows the present: use window now")
		}
		return nil
	}
	m, ok := MeasureByName(measure)
	if !ok {
		return fmt.Errorf("unknown measure %q for %s: use one of %s", measure, object, measureNames(object))
	}
	if m.Object != object {
		return fmt.Errorf("the measure %s belongs to %s, not %s", m.Name, m.Object, object)
	}
	if m.Name == TopicGrowth {
		if f.Name != "bars" {
			return fmt.Errorf("topic_growth only ranks topics: use bars, or use it as the By of a top selection")
		}
		if window == "now" {
			return fmt.Errorf("topic_growth needs a window other than now")
		}
		return nil
	}
	if object == ObjCluster {
		if f.Name != "indicator" {
			return fmt.Errorf("the measure %s has no history: use indicator with window now, or cluster_state", m.Name)
		}
		if window != "now" {
			return fmt.Errorf("the measure %s has no history: use indicator with window now", m.Name)
		}
		return nil
	}
	switch f.Name {
	case "multiples":
		if !m.Series {
			return fmt.Errorf("multiples draws a series per object: the measure %s has none", m.Name)
		}
	case "treemap":
		if object != ObjTopic || (m.Name != "topic_size" && m.Name != "topic_rate" && m.Name != "topic_bytes_in") {
			return fmt.Errorf("treemap takes topics with topic_size, topic_rate or topic_bytes_in, not %s %s", object, m.Name)
		}
	case "topology":
		if object != ObjBroker {
			return fmt.Errorf("topology takes brokers, not %s", object)
		}
	}
	if (f.Name == "line" || f.Name == "heat" || f.Name == "multiples" || f.Name == "treemap") && window == "now" {
		return fmt.Errorf("%s draws a series over time: use a window other than now", f.Name)
	}
	return nil
}
