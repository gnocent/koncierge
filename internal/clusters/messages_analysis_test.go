package clusters

import (
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/source"
)

// analysisRig gives the route of the analysis to the rig (the routes come in a later step), a cluster that answers nothing, and
// twenty-one messages of audit-log (the topic under a rule on value.customer.email), the last of them big.
func analysisRig(t *testing.T) (*maskRig, int64) {
	t.Helper()
	m := newMaskRig(t)
	at := m.produce("audit-log", "k", []byte(customerJSON))
	for i := 1; i < 20; i++ {
		m.produce("audit-log", "k", []byte(customerJSON))
	}
	m.produce("audit-log", "k", []byte(`{"id":"X1","customer":{"email":"a@b.c","name":"`+strings.Repeat("x", 2000)+`"}}`))
	return m, at
}

type analysisIn struct {
	Examined  bool `json:"examined"`
	Messages  int  `json:"messages"`
	Structure *struct {
		Fields []struct {
			Path  []string `json:"path"`
			Genre string   `json:"genre"`
		} `json:"fields"`
		Odd struct {
			Median   int `json:"median"`
			BigCount int `json:"big_count"`
			Big      []struct {
				Size int `json:"size"`
			} `json:"big"`
		} `json:"odd"`
	} `json:"structure"`
}

func (m *maskRig) analysis(p *person, topic string) (analysisIn, string) {
	m.t.Helper()
	status, out := p.do("GET", "/api/v1/clusters/demo/topics/"+topic+"/messages/analysis", nil)
	if status != 200 {
		m.t.Fatalf("%d %s", status, out)
	}
	var a analysisIn
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		m.t.Fatal(err)
	}
	return a, out
}

// The GET asks nothing of the cluster; an account that read nothing gets "not examined".
func TestAnalysisGetAsksNothingOfTheCluster(t *testing.T) {
	m, at := analysisRig(t)
	if a, _ := m.analysis(m.carol, "audit-log"); a.Examined {
		t.Fatalf("nothing read yet: %+v", a)
	}
	m.structure(m.carol, "audit-log", at, "&limit=50")
	real := m.c.src
	m.c.src = struct{ source.Source }{} // any call to the cluster panics
	defer func() { m.c.src = real }()
	if a, _ := m.analysis(m.carol, "audit-log"); !a.Examined || a.Messages != 21 {
		t.Errorf("read: %+v", a)
	}
	if a, _ := m.analysis(m.alice, "audit-log"); a.Examined {
		t.Errorf("the analysis of another account: %+v", a)
	}
}

// A rule on the topic for the caller: the screen keeps the sizes as today (decision 8); the plain view (the tools) gives none, whatever
// the side the rule covers (the size of a hidden side comes by subtraction).
func TestAnalysisGetNoSizeUnderARule(t *testing.T) {
	m, at := analysisRig(t)
	m.structure(m.alice, "audit-log", at, "&limit=50")
	m.structure(m.carol, "audit-log", at, "&limit=50")
	masked, body := m.analysis(m.alice, "audit-log")
	if !masked.Examined || masked.Messages != 21 || masked.Structure == nil {
		t.Fatalf("masked caller: %s", body)
	}
	if o := masked.Structure.Odd; o.Median == 0 || len(o.Big) != 1 {
		t.Errorf("the screen keeps the sizes under a rule: %+v", o)
	}
	e, _ := m.c.analyses.get(analysisKey{topic: "audit-log", account: "alice"})
	if o := e.viewOf(&maskView{}, true).Odd; o.Median != 0 || o.BigCount != 0 || len(o.Big) != 0 {
		t.Errorf("a size in the plain view under a rule: %+v", o)
	}
	clear, _ := m.analysis(m.carol, "audit-log")
	if o := clear.Structure.Odd; o.Median == 0 || len(o.Big) != 1 || o.Big[0].Size < 2000 {
		t.Errorf("exempted, no rule: the sizes are given: %+v", o)
	}
	for _, f := range clear.Structure.Fields {
		if f.Genre == "masked" {
			t.Errorf("exempted: %v", f)
		}
	}
}

// The view without names and sizes (the tools): sizes go when a rule reads for the caller; a field that no schema declares has no name; a retyped path
// neither.
func TestAnalysisGetPlainViewHasNoNameNorSize(t *testing.T) {
	st := &structureOut{
		Fields:  []fieldOut{{Path: []string{"id"}, Genre: "text"}, {Path: []string{"alice"}, Genre: "number"}},
		Changes: []changeOut{{Retyped: []retypeOut{{Path: []string{"id"}}, {Path: []string{"alice"}}}}},
		Odd:     oddOut{Median: 9, BigCount: 1, Big: []bigOut{{Size: 400}}},
		named:   []bool{true, false},
	}
	e := summaryOf(st, t0, 30)
	p := e.viewOf(nil, true)
	if p.Fields[0].Path == nil || p.Fields[1].Path != nil || p.Changes[0].Retyped[0].Path == nil || p.Changes[0].Retyped[1].Path != nil {
		t.Errorf("names: %+v", p)
	}
	if p.Odd.Median != 9 || len(p.Odd.Big) != 1 {
		t.Errorf("no rule: the sizes stay: %+v", p.Odd)
	}
	if r := e.viewOf(&maskView{}, true); r.Odd.Median != 0 || r.Odd.Big != nil || r.Odd.BigCount != 0 {
		t.Errorf("sizes under a rule: %+v", r.Odd)
	}
	if s := e.viewOf(nil, false); s.Fields[1].Path == nil || s.Odd.Median != 9 || len(s.Odd.Big) != 1 {
		t.Errorf("the screen view is whole: %+v", s)
	}
	if e.Structure.Fields[1].Path == nil || e.Structure.Odd.Median != 9 {
		t.Error("the view changed what is kept")
	}
}

// A change of the masking forgets what was kept under the rules that are gone.
func TestAnalysisGetForgottenWhenTheMaskingChanges(t *testing.T) {
	m, at := analysisRig(t)
	m.structure(m.carol, "audit-log", at, "&limit=50")
	if !m.kept("audit-log", "carol", true) {
		t.Fatal("not kept")
	}
	m.clusters.SetMasking(nil)
	if a, _ := m.analysis(m.carol, "audit-log"); a.Examined {
		t.Error("kept past a change of the rules")
	}
}

// Over HTTP, plain=1 under a rule (what the tools ask for): no size and no name, where the screen view gives the sizes.
func TestAnalysisGetPlainOverHTTPUnderARule(t *testing.T) {
	m, at := analysisRig(t)
	m.structure(m.alice, "audit-log", at, "&limit=50")
	screen, _ := m.analysis(m.alice, "audit-log")
	if screen.Structure == nil || screen.Structure.Odd.Median == 0 {
		t.Fatalf("the screen view keeps the sizes: %+v", screen)
	}
	status, out := m.alice.do("GET", "/api/v1/clusters/demo/topics/audit-log/messages/analysis?plain=1", nil)
	if status != 200 {
		t.Fatalf("%d %s", status, out)
	}
	var plain analysisIn
	if err := json.Unmarshal([]byte(out), &plain); err != nil {
		t.Fatal(err)
	}
	if !plain.Examined || plain.Structure == nil {
		t.Fatalf("plain: %s", out)
	}
	if o := plain.Structure.Odd; o.Median != 0 || o.BigCount != 0 || len(o.Big) != 0 {
		t.Errorf("a size in the plain view under a rule: %s", out)
	}
	for _, f := range plain.Structure.Fields {
		if f.Path != nil {
			t.Errorf("a name in the plain view of a field no schema declares: %v", f)
		}
	}
}
