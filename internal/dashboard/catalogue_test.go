package dashboard

import "testing"

// expected restates the rules from the properties of the catalogue, not from a table of cases.
func expected(f Form, m Measure, window string) bool {
	switch {
	case m.Name == TopicGrowth:
		return f.Name == "bars" && window != "now"
	case m.Object == ObjCluster:
		return f.Name == "indicator" && window == "now"
	case !m.Series:
		return false
	case f.Name == "line" || f.Name == "heat":
		return window != "now"
	}
	return true
}

func TestAllowedEnumerated(t *testing.T) {
	for _, f := range Forms {
		for _, w := range Windows {
			switch f.Name {
			case "flow", "cluster_state":
				obj := ObjCluster
				if f.Name == "flow" {
					obj = ObjTopic
				}
				if got := Allowed(f.Name, obj, "", w) == nil; got != (w == "now") {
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
	if len(Forms) != 6 {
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
	if n != 12 { // the 12 measures of history of the assistant, without the rack ones
		t.Errorf("series measures outside racks: %d, want 12", n)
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
		case m.Object == ObjRack:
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
