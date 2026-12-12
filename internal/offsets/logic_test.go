package offsets

import (
	"strconv"
	"strings"
	"testing"
)

// testState construit un état : topic « t » à n partitions (log 10..100) et
// des groupes dont les offsets sont donnés par partition (none = absent).
func testState(n int, groups map[string][]int64, active ...string) *state {
	s := &state{start: map[tp]int64{}, end: map[tp]int64{}, groups: map[string]*group{}}
	for p := range int32(n) {
		s.partitions = append(s.partitions, tp{"t", p})
		s.start[tp{"t", p}] = 10
		s.end[tp{"t", p}] = 100
	}
	for name, offs := range groups {
		g := s.group(name)
		g.matched, g.state = true, "Empty"
		for p, o := range offs {
			if o != none {
				g.offsets[tp{"t", int32(p)}] = o
			}
		}
	}
	for _, name := range active {
		s.groups[name].state = "Stable"
	}
	return s
}

// planText résume un plan en « groupe:partition:ancien>nouveau ».
func planText(cs []change) string {
	var out []string
	for _, c := range cs {
		out = append(out, c.group+":"+strconv.Itoa(int(c.p.partition))+":"+offsetText(c.old, "-")+">"+offsetText(c.new, "x"))
	}
	return strings.Join(out, " ")
}

func TestAlign(t *testing.T) {
	groups := map[string][]int64{
		"g1": {50, 60, none},
		"g2": {40, 70, 20},
		"g3": {none, none, none},
	}
	for _, c := range []struct{ from, to, want string }{
		{"g1", "g2", "g2:0:40>50 g2:1:70>60"},
		{"g1", "g3", "g3:0:->50 g3:1:->60"},
		{"g1", "new", "new:0:->50 new:1:->60"},
		{"oldest", "all", "g1:0:50>40 g1:2:->20 g2:1:70>60"},
		{"newest", "all", "g1:1:60>70 g1:2:->20 g2:0:40>50"},
		{"earliest", "g1", "g1:0:50>10 g1:1:60>10 g1:2:->10"},
		{"latest", "g2", "g2:0:40>100 g2:1:70>100 g2:2:20>100"},
		{"55", "g1", "g1:0:50>55 g1:1:60>55 g1:2:->55"},
		{"g2", "all", "g1:0:50>40 g1:1:60>70 g1:2:->20"},
	} {
		cs, err := alignChanges(testState(3, groups), c.from, c.to)
		if err != nil {
			t.Fatalf("%s -> %s : %v", c.from, c.to, err)
		}
		if got := planText(cs); got != c.want {
			t.Errorf("%s -> %s : %s, attendu %s", c.from, c.to, got, c.want)
		}
	}
	// Offset hors de [log-start, log-end] = [10, 100] : refusé.
	for _, c := range [][2]string{{"g1", "g1"}, {"absent", "g2"}, {"-3", "g2"}, {"5", "g2"}, {"101", "g2"}} {
		if _, err := alignChanges(testState(3, groups), c[0], c[1]); err == nil {
			t.Errorf("%s -> %s accepté", c[0], c[1])
		}
	}
}

func TestClean(t *testing.T) {
	for _, c := range []struct {
		name    string
		groups  map[string][]int64
		active  []string
		keep    string
		want    string
		warn    bool
		refused string
	}{
		{name: "actif en retard", groups: map[string][]int64{"g1": {10, 10}, "g2": {50, 50}}, active: []string{"g1"}, want: "g2:0:50>x g2:1:50>x", warn: true},
		{name: "actif en tête", groups: map[string][]int64{"g1": {50, 50}, "g2": {10, 10}}, active: []string{"g1"}, want: "g2:0:10>x g2:1:10>x"},
		{name: "plus avancé partout", groups: map[string][]int64{"g1": {50, 30}, "g2": {50, 20}, "g3": {none, 30}}, want: "g2:0:50>x g2:1:20>x g3:1:30>x"},
		{name: "conflit", groups: map[string][]int64{"g1": {50, 10}, "g2": {10, 50}}, refused: "p0: g1=50, p1: g2=50"},
		{name: "identiques", groups: map[string][]int64{"g1": {50, 50}, "g2": {50, 50}}, refused: "identical"},
		{name: "keep", groups: map[string][]int64{"g1": {50, 10}, "g2": {10, 50}, "g3": {1, 1}}, keep: "g2", want: "g1:0:50>x g1:1:10>x g3:0:1>x g3:1:1>x"},
		{name: "seul", groups: map[string][]int64{"g1": {50, 10}}, want: ""},
	} {
		cs, warns, err := cleanChanges(testState(2, c.groups, c.active...), c.keep)
		if c.refused != "" {
			if err == nil || !strings.Contains(err.Error(), c.refused) || cs != nil {
				t.Errorf("%s : refus attendu contenant %q, obtenu %v / %v", c.name, c.refused, err, cs)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s : %v", c.name, err)
		}
		if got := planText(cs); got != c.want {
			t.Errorf("%s : %s, attendu %s", c.name, got, c.want)
		}
		if (len(warns) > 0) != c.warn {
			t.Errorf("%s : avertissements %v", c.name, warns)
		}
	}
}

func offsetText(o int64, absent string) string {
	if o == none {
		return absent
	}
	return strconv.FormatInt(o, 10)
}
