package dashboard

import (
	"strings"
	"testing"
)

// expected restates the rules from the properties of the catalogue, not from a table of cases.
func expected(f Form, m Measure, window string) bool {
	switch {
	case f.Name == "thread" || f.Name == "events" || f.Name == "saturation" || f.Name == "partitions" || f.Name == "matrix":
		return false // no measure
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
	case f.Name == "line" || f.Name == "heat":
		return window != "now"
	}
	return true
}

func TestAllowedEnumerated(t *testing.T) {
	for _, f := range Forms {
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
	if len(Forms) != 15 {
		t.Fatalf("forms: %d", len(Forms))
	}
	for _, f := range Forms {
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
	if n != 42 { // count at this step of lot M; the names are checked one by one by TestCatalogueComplete
		t.Errorf("series measures outside racks: %d, want 42", n)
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
