package dashboard

import (
	"strings"
	"testing"
)

// expected restates the rules from the properties of the catalogue, not from a table of cases.
func expected(f Form, m Measure, window string) bool {
	switch {
	case f.Name == "thread" || f.Name == "events" || f.Name == "saturation":
		return false // no measure
	case f.Name == "partitions":
		return has(PartitionsWindows[m.Name], window) && m.Object == ObjTopic
	case f.Name == "matrix":
		return m.Name == "group_topic_delay" && window == "now"
	case f.Name == "calendar":
		return m.Series && (window == "7d" || window == "15d")
	case f.Name == "topology":
		return m.Object == ObjBroker && m.Series
	case f.Name == "treemap":
		return window != "now" && (m.Name == "topic_size" || m.Name == "topic_rate" || m.Name == "topic_bytes_in")
	case f.Name == "multiples":
		return window != "now" && m.Series && m.Name != TopicGrowth && m.Object != ObjCluster
	case m.Name == TopicGrowth:
		return f.Name == "bars" && window != "now"
	case m.Object == ObjCluster && !m.Series:
		return f.Name == "indicator" && window == "now"
	case m.Object == ObjCluster:
		return f.Name == "indicator" || (f.Name == "line" && window != "now")
	case !m.Series:
		return f.Name == "indicator" || f.Name == "bars" // a measure with no series has a present value only
	case f.Name == "line" || f.Name == "heat" || f.Name == "peaks":
		return window != "now"
	}
	return true
}

var newForms = []string{"quadrant", "ranking", "beforeafter", "waterfall", "deviation", "balance", "horizon",
	"cumulative", "candles", "ridges", "parallel", "marimekko"}

func TestAllowedEnumerated(t *testing.T) {
	for _, f := range Forms {
		if has(newForms, f.Name) {
			continue // these forms have their own cases
		}
		for _, w := range Windows {
			switch f.Name {
			case "flow", "cluster_state", "thread", "events", "saturation":
				obj, ok := ObjCluster, func(w string) bool { return w == "now" }
				switch f.Name {
				case "flow":
					obj = ObjTopic
				case "thread":
					obj, ok = ObjTopic, func(w string) bool { return w != "now" && w != "15d" }
				case "events":
					ok = func(w string) bool { return w != "now" && w != "1h" }
				case "saturation":
					obj = ObjBroker
				}
				if got := Allowed(f.Name, obj, "", w) == nil; got != ok(w) {
					t.Errorf("%s window %s: allowed=%v", f.Name, w, got)
				}
				if Allowed(f.Name, obj, "topic_size", w) == nil {
					t.Errorf("%s must refuse a measure", f.Name)
				}
				continue
			}
			for _, m := range Measures {
				got := Allowed(f.Name, m.Object, m.Name, w) == nil
				if want := expected(f, m, w); got != want {
					t.Errorf("%s %s %s: allowed=%v, want %v", f.Name, m.Name, w, got, want)
				}
			}
		}
	}
}

func TestCatalogueShape(t *testing.T) {
	if len(Forms) != 28 {
		t.Fatalf("forms: %d", len(Forms))
	}
	for _, f := range Forms {
		if !has(FormGroups, f.Group) {
			t.Errorf("%s: unknown family %q", f.Name, f.Group)
		}
		if f.Min.W > f.Default.W || f.Default.W > f.Max.W || f.Min.H > f.Default.H || f.Default.H > f.Max.H {
			t.Errorf("%s: sizes not ordered", f.Name)
		}
	}
	n := 0
	seen := map[string]bool{}
	for _, m := range Measures {
		if seen[m.Name] || !has(Objects, m.Object) {
			t.Errorf("measure %s duplicated or on an unknown object", m.Name)
		}
		seen[m.Name] = true
		if m.Series && m.Object != ObjRack {
			n++
		}
	}
	if n != 43 { // count at this step of lot M; the names are checked one by one by TestCatalogueComplete
		t.Errorf("series measures outside racks: %d, want 43", n)
	}
}

func TestRefusals(t *testing.T) {
	cases := []struct{ form, obj, measure, window string }{
		{"line", ObjCluster, "cluster_issues", "24h"},
		{"bars", ObjCluster, "cluster_issues", "now"},
		{"indicator", ObjCluster, "cluster_alerts", "1h"},
		{"line", ObjGroup, "group_lag", "now"},
		{"indicator", ObjTopic, TopicGrowth, "24h"},
		{"bars", ObjTopic, "group_lag", "24h"},
		{"flow", ObjTopic, "", "24h"},
		{"bars", ObjTopic, "topic_size", "yesterday"},
		{"multiples", ObjTopic, "topic_size", "now"},
		{"multiples", ObjTopic, TopicGrowth, "24h"},
		{"multiples", ObjCluster, "cluster_issues", "24h"},
		{"treemap", ObjTopic, "topic_size", "now"},
		{"treemap", ObjGroup, "group_lag", "24h"},
		{"treemap", ObjBroker, "broker_disk", "24h"},
		{"topology", ObjRack, "rack_disk", "24h"},
		{"topology", ObjTopic, "topic_size", "24h"},
		{"thread", ObjTopic, "", "now"},
		{"thread", ObjTopic, "", "15d"},
		{"thread", ObjTopic, "topic_size", "24h"},
		{"thread", ObjBroker, "", "24h"},
		{"events", ObjCluster, "", "now"},
		{"events", ObjCluster, "", "1h"},
		{"events", ObjCluster, "cluster_alerts", "24h"},
		{"events", ObjTopic, "", "24h"},
		{"saturation", ObjBroker, "", "24h"},
		{"saturation", ObjBroker, "broker_disk", "now"},
		{"saturation", ObjTopic, "", "now"},
		{"saturation", ObjCluster, "", "now"},
		{"saturation", ObjHost, "", "24h"},
		{"saturation", ObjHost, "broker_disk", "now"},
		{"bars", ObjHost, "broker_disk", "now"},
		{"line", ObjHost, "", "24h"},
		{"thread", ObjHost, "", "24h"},
		{"topology", ObjHost, "", "now"},
		{"partitions", ObjGroup, "", "now"},
		{"partitions", ObjTopic, "", "24h"},
		{"partitions", ObjTopic, "topic_size", "now"},
		{"matrix", ObjTopic, "", "now"},
		{"matrix", ObjGroup, "", "1h"},
		{"matrix", ObjGroup, "group_lag", "now"},
		{"calendar", ObjTopic, "topic_size", "24h"},
		{"calendar", ObjTopic, "topic_size", "now"},
		{"calendar", ObjTopic, TopicGrowth, "7d"},
		{"calendar", ObjCluster, "cluster_issues", "7d"},
		{"calendar", ObjTopic, "group_lag", "7d"},
		{"calendar", ObjTopic, "", "7d"},
	}
	for _, c := range cases {
		if err := Allowed(c.form, c.obj, c.measure, c.window); err == nil {
			t.Errorf("%+v must be refused", c)
		}
	}
	if err := Allowed("indicator", ObjCluster, "cluster_issues", "1h"); err == nil || err.Error() !=
		"the measure cluster_issues has no history: use indicator with window now" {
		t.Errorf("message: %v", err)
	}
}

func TestCheckObjects(t *testing.T) {
	for _, f := range Forms {
		if f.Name == "cluster_state" {
			continue
		}
		if err := CheckObjects(f.Name, f.MinObjects); err != nil {
			t.Errorf("%s min: %v", f.Name, err)
		}
		if err := CheckObjects(f.Name, f.MaxObjects); err != nil {
			t.Errorf("%s max: %v", f.Name, err)
		}
		if CheckObjects(f.Name, f.MaxObjects+1) == nil || CheckObjects(f.Name, 0) == nil {
			t.Errorf("%s: out of range must be refused", f.Name)
		}
	}
	if err := CheckObjects("bars", 11); err == nil || err.Error() != "bars takes 2 to 10 objects" {
		t.Errorf("message: %v", err)
	}
	if err := Allowed("saturation", ObjHost, "", "now"); err != nil {
		t.Errorf("saturation of hosts: %v", err)
	}
	if err := Allowed("bars", ObjHost, "topic_size", "now"); err == nil || !strings.Contains(err.Error(), "belongs to topic, not host") {
		t.Errorf("host message: %v", err)
	}
	if err := CheckObjects("thread", 2); err == nil || err.Error() != "thread draws one topic or one group: name exactly one" {
		t.Errorf("thread message: %v", err)
	}
	if CheckObjects("cluster_state", 3) != nil || CheckObjects("cluster_state", 0) == nil {
		t.Error("cluster_state takes one or more clusters")
	}
}

func TestMeasureSources(t *testing.T) {
	for _, m := range Measures {
		switch {
		case !m.Series:
			if m.Kind != "" || m.OfBroker != "" {
				t.Errorf("%s has no series but names a source", m.Name)
			}
		case m.Object == ObjRack || m.OfBroker != "": // a rack or a cluster sums its brokers
			b, ok := MeasureByName(m.OfBroker)
			if !ok || b.Object != ObjBroker || b.Kind == "" {
				t.Errorf("%s must sum an existing broker measure, has %q", m.Name, m.OfBroker)
			}
		default:
			if m.Kind == "" {
				t.Errorf("%s has a series but no kind", m.Name)
			}
		}
	}
}

func TestMeasureAttributes(t *testing.T) {
	for _, m := range Measures {
		if !has(Families, m.Family) {
			t.Errorf("%s: family %q is not one of the list", m.Name, m.Family)
		}
		if m.Agent != "" && m.Agent != AgentBroker && m.Agent != AgentHost {
			t.Errorf("%s: agent %q", m.Name, m.Agent)
		}
		if m.Fold != "" && m.Fold != FoldSum && m.Fold != FoldMax {
			t.Errorf("%s: fold %q", m.Name, m.Fold)
		}
	}
}

// a measure with no series has no curve and no heat map, only a present value.
func TestAMeasureWithoutSeriesIsNotDrawnOverTime(t *testing.T) {
	for _, f := range []string{"line", "heat"} {
		if got := CodeOf(Allowed(f, ObjTopic, "topic_readers", "24h")).Code; got != CodeMeasure {
			t.Errorf("%s: code %q, want %q", f, got, CodeMeasure)
		}
	}
	for _, f := range []string{"indicator", "bars"} {
		if err := Allowed(f, ObjTopic, "topic_readers", "now"); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}

// the measures of a machine are drawn like the other series measures, not by treemap or topology; their folds and scales
// are those of the table of the plan.
func TestMachineMeasures(t *testing.T) {
	want := map[string]struct {
		fold  string
		scale float64
	}{
		"host_cpu_busy": {"", 100}, "host_memory_used_ratio": {"", 100}, "host_fs_used_ratio": {FoldMax, 100},
		"host_disk_read_bytes": {FoldSum, 0}, "host_disk_written_bytes": {FoldSum, 0}, "host_disk_io_seconds": {FoldMax, 100},
		"host_net_receive_bytes": {FoldSum, 0}, "host_net_transmit_bytes": {FoldSum, 0},
	}
	n := 0
	for _, m := range Measures {
		if m.Object != ObjHost {
			continue
		}
		n++
		w, ok := want[m.Name]
		if !ok || m.Fold != w.fold || m.Scale != w.scale || m.Agent != AgentHost || m.Kind != "host_metric" || !m.Series {
			t.Errorf("%s: %+v", m.Name, m)
		}
	}
	if n != len(want) {
		t.Errorf("machine measures: %d, want %d", n, len(want))
	}
	for _, f := range []string{"indicator", "bars", "treemap", "topology"} {
		err := Allowed(f, ObjHost, "host_cpu_busy", "now")
		if ok := f == "indicator" || f == "bars"; ok != (err == nil) {
			t.Errorf("%s: %v", f, err)
		}
	}
}

func TestSixAndSeventyTwoHours(t *testing.T) {
	for _, c := range []struct {
		form, object, measure, window string
		ok                            bool
	}{
		{"line", ObjTopic, "topic_size", "6h", true},
		{"line", ObjTopic, "topic_size", "72h", true},
		{"thread", ObjTopic, "", "6h", true},
		{"thread", ObjTopic, "", "72h", true},
		{"calendar", ObjTopic, "topic_size", "72h", false},
	} {
		if got := Allowed(c.form, c.object, c.measure, c.window) == nil; got != c.ok {
			t.Errorf("%s %s %s: allowed=%v, want %v", c.form, c.object, c.window, got, c.ok)
		}
	}
}

// the seven forms of the transverse renderings: one case admitted, one refused for the object, the measure and the window.
func TestTransverseForms(t *testing.T) {
	cases := []struct {
		form, obj, measure, window string
		code                       string // "" admitted, else the code of the refusal
	}{
		{"quadrant", ObjTopic, "topic_size", "now", ""},
		{"quadrant", ObjGroup, "group_lag", "now", ""},
		{"quadrant", ObjTopic, "topic_readers", "now", ""},
		{"quadrant", ObjRack, "rack_disk", "now", CodeObject},
		{"quadrant", ObjTopic, "group_lag", "now", CodeMeasure},
		{"quadrant", ObjTopic, TopicGrowth, "now", CodeMeasure},
		{"quadrant", ObjTopic, "topic_size", "24h", CodeWindow},
		{"ranking", ObjTopic, "topic_rate", "24h", ""},
		{"ranking", ObjRack, "rack_in", "15d", ""},
		{"ranking", ObjCluster, "cluster_rate", "24h", CodeObject},
		{"ranking", ObjTopic, "topic_readers", "24h", CodeMeasure},
		{"ranking", ObjTopic, "topic_rate", "1h", CodeWindow},
		{"ranking", ObjTopic, "topic_rate", "now", CodeWindow},
		{"horizon", ObjBroker, "broker_in", "6h", ""},
		{"horizon", ObjHost, "host_cpu_busy", "7d", ""},
		{"horizon", ObjCluster, "cluster_rate", "24h", CodeObject},
		{"horizon", ObjBroker, "topic_rate", "24h", CodeMeasure},
		{"horizon", ObjBroker, "broker_in", "1h", CodeWindow},
		{"beforeafter", ObjGroup, "group_lag", "72h", ""},
		{"beforeafter", ObjRack, "rack_disk", "7d", ""},
		{"beforeafter", ObjCluster, "cluster_rate", "24h", CodeObject},
		{"beforeafter", ObjTopic, "topic_readers", "24h", CodeMeasure},
		{"beforeafter", ObjTopic, "topic_size", "6h", CodeWindow},
		{"deviation", ObjTopic, "topic_rate", "7d", ""},
		{"deviation", ObjGroup, "group_topic_delay", "24h", ""},
		{"deviation", ObjBroker, "broker_process_cpu", "72h", ""},
		{"deviation", ObjRack, "rack_in", "24h", CodeMeasure},
		{"deviation", ObjTopic, "topic_size", "24h", CodeMeasure},
		{"deviation", ObjGroup, "topic_rate", "24h", CodeMeasure},
		{"deviation", ObjTopic, "topic_rate", "6h", CodeWindow},
		{"balance", ObjBroker, "broker_disk", "now", ""},
		{"balance", ObjBroker, "broker_disk_ratio", "now", ""},
		{"balance", ObjTopic, "topic_size", "now", CodeObject},
		{"balance", ObjBroker, "topic_size", "now", CodeMeasure},
		{"balance", ObjBroker, "broker_disk", "24h", CodeWindow},
		{"waterfall", ObjCluster, "cluster_rate", "24h", ""},
		{"waterfall", ObjRack, "rack_disk", "1h", ""},
		{"waterfall", ObjGroup, "group_lag", "7d", ""},
		{"waterfall", ObjTopic, "topic_readers_lag", "6h", ""},
		{"waterfall", ObjBroker, "cluster_rate", "24h", CodeObject},
		{"waterfall", ObjTopic, "topic_size", "24h", CodeMeasure},
		{"waterfall", ObjCluster, "cluster_issues", "24h", CodeMeasure},
		{"waterfall", ObjCluster, "cluster_rate", "now", CodeWindow},
	}
	for _, c := range cases {
		err := Allowed(c.form, c.obj, c.measure, c.window)
		if c.code == "" {
			if err != nil {
				t.Errorf("%+v must be admitted: %v", c, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%+v must be refused", c)
		} else if got := CodeOf(err).Code; got != c.code {
			t.Errorf("%+v: code %q, want %q (%v)", c, got, c.code, err)
		}
	}
	for p := range WaterfallChildren {
		m, ok := MeasureByName(p)
		if !ok {
			t.Errorf("waterfall parent %s is not a measure", p)
			continue
		}
		c := WaterfallChildren[p] // group_lag by topic is the pair of a group and a topic: the measure is not the object's own
		if cm, ok := MeasureByName(c.Measure); !ok || !has(Objects, c.Object) || !cm.Series {
			t.Errorf("waterfall child of %s: %+v", p, c)
		}
		if err := Allowed("waterfall", m.Object, p, "24h"); err != nil {
			t.Errorf("waterfall %s: %v", p, err)
		}
	}
	if n := len(WaterfallParents()); n != len(WaterfallChildren) {
		t.Errorf("waterfall parents: %d, want %d", n, len(WaterfallChildren))
	}
}

// the five forms added after the transverse ones: one case admitted, one refused for the object, the measure and the window.
func TestFiveMoreForms(t *testing.T) {
	cases := []struct {
		form, obj, measure, window string
		code                       string // "" admitted, else the code of the refusal
	}{
		{"cumulative", ObjGroup, "", "6h", ""},
		{"cumulative", ObjGroup, "", "15d", ""},
		{"cumulative", ObjTopic, "", "24h", CodeObject},
		{"cumulative", ObjGroup, "group_lag", "24h", CodeMeasure},
		{"cumulative", ObjGroup, "", "1h", CodeWindow},
		{"candles", ObjTopic, "topic_rate", "24h", ""},
		{"candles", ObjCluster, "cluster_rate", "15d", ""},
		{"candles", ObjCluster, "topic_rate", "24h", CodeMeasure},
		{"candles", "partition", "topic_rate", "24h", CodeObject},
		{"candles", ObjTopic, "topic_readers", "24h", CodeMeasure},
		{"candles", ObjTopic, "topic_rate", "6h", CodeWindow},
		{"ridges", ObjGroup, "group_lag", "7d", ""},
		{"ridges", ObjCluster, "cluster_size", "15d", ""},
		{"ridges", "partition", "group_lag", "7d", CodeObject},
		{"ridges", ObjTopic, "group_lag", "7d", CodeMeasure},
		{"ridges", ObjGroup, "group_lag", "72h", CodeWindow},
		{"parallel", ObjBroker, "broker_disk", "now", ""},
		{"parallel", ObjHost, "host_cpu_busy", "now", ""},
		{"parallel", ObjRack, "rack_disk", "now", CodeObject},
		{"parallel", ObjTopic, "group_lag", "now", CodeMeasure},
		{"parallel", ObjTopic, TopicGrowth, "now", CodeMeasure},
		{"parallel", ObjTopic, "topic_size", "24h", CodeWindow},
		{"marimekko", ObjTopic, "topic_size", "now", ""},
		{"marimekko", ObjBroker, "topic_size", "now", CodeObject},
		{"marimekko", ObjTopic, "topic_rate", "now", CodeMeasure},
		{"marimekko", ObjTopic, "topic_size", "24h", CodeWindow},
	}
	for _, c := range cases {
		err := Allowed(c.form, c.obj, c.measure, c.window)
		if c.code == "" {
			if err != nil {
				t.Errorf("%+v must be admitted: %v", c, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%+v must be refused", c)
			continue
		}
		if got := CodeOf(err).Code; got != c.code {
			t.Errorf("%+v: code %q, want %q (%v)", c, got, c.code, err)
		}
	}
	// A case shared by several forms names the one that is judged.
	for _, c := range []struct{ form, object, measure, window string }{
		{"parallel", ObjRack, "rack_disk", "now"},
		{"parallel", ObjTopic, TopicGrowth, "now"},
		{"parallel", ObjTopic, "topic_size", "24h"},
		{"candles", ObjTopic, "topic_readers", "24h"},
		{"ridges", ObjGroup, "group_lag", "24h"},
	} {
		if err := Allowed(c.form, c.object, c.measure, c.window); err == nil || !strings.Contains(err.Error(), c.form) {
			t.Errorf("%+v: the message must name the form: %v", c, err)
		}
	}
}

func TestSaturationPartitionsMatrixMeasures(t *testing.T) {
	ok := []struct{ form, object, measure, window string }{
		{"saturation", ObjGroup, "", "now"},
		{"saturation", ObjRack, "", "now"},
		{"saturation", ObjBroker, "broker_fd_used_ratio", "now"},
		{"saturation", ObjHost, "host_memory_used_ratio", "now"},
		{"partitions", ObjTopic, "", "now"},
		{"partitions", ObjTopic, "topic_rate", "6h"},
		{"partitions", ObjTopic, "topic_size", "15d"},
		{"partitions", ObjTopic, "topic_readers", "15d"},
		{"matrix", ObjGroup, "group_topic_delay", "now"},
	}
	for _, c := range ok {
		if err := Allowed(c.form, c.object, c.measure, c.window); err != nil {
			t.Errorf("%v: %v", c, err)
		}
	}
	no := []struct{ form, object, measure, window, want string }{
		{"saturation", ObjGroup, "group_lag", "now", "no measure"},
		{"saturation", ObjRack, "broker_fd_used_ratio", "now", "no measure"},
		{"saturation", ObjBroker, "host_memory_used_ratio", "now", "broker_fd_used_ratio"},
		{"saturation", ObjTopic, "", "now", "brokers, racks, hosts or groups"},
		{"partitions", ObjTopic, "topic_rate", "7d", "6h, 24h, 72h"},
		{"partitions", ObjTopic, "topic_size", "6h", "24h, 72h, 7d, 15d"},
		{"partitions", ObjTopic, "group_lag", "24h", "topic_rate, topic_readers, topic_size"},
		{"matrix", ObjGroup, "group_lag", "now", "group_topic_delay"},
		{"matrix", ObjGroup, "group_topic_delay", "24h", "window now"},
	}
	for _, c := range no {
		err := Allowed(c.form, c.object, c.measure, c.window)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v", c, err)
		}
	}
}
