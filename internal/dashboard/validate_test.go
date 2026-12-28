package dashboard

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

func names(n ...string) Selection { return Selection{Mode: "names", Names: n} }

func okBars() Block {
	return Block{ID: "b1", Form: "bars", Clusters: []string{"prod"}, Object: ObjTopic,
		Select: Selection{Mode: "top", N: 10, By: "topic_size"}, Measure: "topic_size", Reduce: "each", Window: "now"}
}

func okCheck() Check {
	return Check{
		MaxWindow: func(string) time.Duration { return 15 * 24 * time.Hour },
		Count:     func(b Block) (int, bool, error) { return 10, true, nil },
	}
}

func TestBlockNormalised(t *testing.T) {
	b, err := okCheck().Block(okBars(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if b.W != 4 || b.H != 5 { // 1 + ceil(10/3), within [2,5]
		t.Errorf("size %dx%d", b.W, b.H)
	}
	big := okBars()
	big.W, big.H = 40, 40
	if b, _ = okCheck().Block(big, nil); b.W != 6 || b.H != 5 {
		t.Errorf("bounded size %dx%d", b.W, b.H)
	}
	h := Block{ID: "h", Form: "heat", Clusters: []string{"prod"}, Object: ObjTopic, Select: Selection{Mode: "top", N: 20, By: "topic_rate"},
		Measure: "topic_rate", Reduce: "each", Window: "24h"}
	c := okCheck()
	c.Count = func(Block) (int, bool, error) { return 20, true, nil }
	if h, err = c.Block(h, nil); err != nil || h.W != 8 || h.H != 5 {
		t.Errorf("heat %dx%d %v", h.W, h.H, err)
	}
}

func TestBlockRefusals(t *testing.T) {
	line := func() Block {
		return Block{ID: "l", Form: "line", Clusters: []string{"prod"}, Object: ObjGroup, Select: names("g"),
			Measure: "group_lag", Reduce: "each", Window: "24h"}
	}
	full := make([]Block, 12)
	for i := range full {
		full[i] = Block{ID: string(rune('a' + i)), W: 1, H: 1}
	}
	cases := []struct {
		name   string
		mod    func(b *Block)
		c      func(c *Check)
		others []Block
		want   string
	}{
		{"no id", func(b *Block) { b.ID = "" }, nil, nil, "id"},
		{"duplicate id", nil, nil, []Block{{ID: "l", W: 1, H: 1}}, "already used"},
		{"form and rules", func(b *Block) { b.Window = "now" }, nil, nil, "series over time"},
		{"long title", func(b *Block) { b.Title = strings.Repeat("é", 61) }, nil, nil, "longer than 60"},
		{"control in title", func(b *Block) { b.Title = "a\nb" }, nil, nil, "control"},
		{"no cluster", func(b *Block) { b.Clusters = nil }, nil, nil, "exactly one cluster"},
		{"two clusters", func(b *Block) { b.Clusters = []string{"a", "b"} }, nil, nil, "exactly one cluster"},
		{"other cluster in scope", nil, func(c *Check) { c.Scope = "dev" }, nil, "belongs to the cluster"},
		{"window too long", nil, func(c *Check) { c.MaxWindow = func(string) time.Duration { return time.Hour } }, nil, "keeps"},
		{"no names", func(b *Block) { b.Select = names() }, nil, nil, "1 to 12"},
		{"13 names", func(b *Block) { b.Select = names(strings.Split("a,b,c,d,e,f,g,h,i,j,k,l,m", ",")...) }, nil, nil, "1 to 12"},
		{"empty name", func(b *Block) { b.Select = names("") }, nil, nil, "empty"},
		{"bare star", func(b *Block) { b.Select = Selection{Mode: "pattern", Pattern: "*"} }, nil, nil, "prefix"},
		{"middle star", func(b *Block) { b.Select = Selection{Mode: "pattern", Pattern: "a*b"} }, nil, nil, "single *"},
		{"top without N", func(b *Block) { b.Select = Selection{Mode: "top", By: "group_lag"} }, nil, nil, "N of at least 1"},
		{"top bad By", func(b *Block) { b.Select = Selection{Mode: "top", N: 3, By: "topic_size"} }, nil, nil, "cannot rank"},
		{"readers on topics", func(b *Block) {
			b.Object, b.Measure = ObjTopic, "topic_size"
			b.Select = Selection{Mode: "readers", Of: &Selection{Mode: "names", Names: []string{"t"}}}
		}, nil, nil, "must be group"},
		{"readers without Of", func(b *Block) { b.Select = Selection{Mode: "readers"} }, nil, nil, "needs Of"},
		{"too many objects", func(b *Block) { b.Select = names("a", "b") }, func(c *Check) { c.Count = func(Block) (int, bool, error) { return 9, true, nil } }, nil, "takes 1 to 4"},
		{"too many blocks", nil, nil, full, "already has 12 blocks"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b, c := line(), okCheck()
			if tc.mod != nil {
				tc.mod(&b)
			}
			if tc.c != nil {
				tc.c(&c)
			}
			_, err := c.Block(b, tc.others)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got %v, want an error with %q", err, tc.want)
			}
		})
	}
}

func TestClusterStateAcceptsSeveralClusters(t *testing.T) {
	b := Block{ID: "s", Form: "cluster_state", Clusters: []string{"a", "b"}, Object: ObjCluster, Window: "now"}
	if _, err := okCheck().Block(b, nil); err != nil {
		t.Fatal(err)
	}
}

// The menu keeps a measure and a window for the other forms: on cluster_state they are dropped, not refused, and every
// form is judged on the same block (Verdicts).
func TestClusterStateDropsMeasureAndWindow(t *testing.T) {
	b := Block{ID: "s", Form: "cluster_state", Clusters: []string{"a"}, Object: ObjCluster, Measure: "cluster_issues", Window: "24h"}
	nb, err := okCheck().Block(b, nil)
	if err != nil || nb.Measure != "" || nb.Window != "now" {
		t.Fatalf("got %q %q %v", nb.Measure, nb.Window, err)
	}
	for _, v := range Verdicts(okCheck(), b) {
		if v.Form == "cluster_state" && !v.OK {
			t.Errorf("cluster_state refused: %+v", v)
		}
	}
}

// A block on a cluster out of the scope of the board is refused for the scope, before the agents of that cluster are told.
func TestAgentAfterScope(t *testing.T) {
	b := Block{ID: "h", Form: "line", Clusters: []string{"other"}, Object: ObjBroker, Select: Selection{Mode: "all"},
		Measure: "broker_process_cpu", Reduce: "each", Window: "24h"}
	c := okCheck()
	c.Scope = "prod"
	c.AgentsOn = func(string) (bool, bool) { return false, false }
	_, err := c.Block(b, nil)
	if err == nil || CodeOf(err).Code == CodeAgent {
		t.Fatalf("want the scope refusal, got %v", err)
	}
}

func TestDoc(t *testing.T) {
	d := Doc{Schema: 1, Blocks: []Block{okBars()}}
	if err := okCheck().Doc(d); err != nil {
		t.Fatal(err)
	}
	d.Blocks = append(d.Blocks, okBars())
	if err := okCheck().Doc(d); err == nil {
		t.Error("duplicate ids accepted")
	}
}

func TestPlace(t *testing.T) {
	blk := func(w, h int) Block { return Block{W: w, H: h} }
	t.Run("side by side", func(t *testing.T) {
		rows, pos := Place([]Block{blk(6, 2), blk(6, 3)})
		if rows != 3 || pos[0] != (Pos{0, 0}) || pos[1] != (Pos{6, 0}) {
			t.Errorf("%d %v", rows, pos)
		}
	})
	t.Run("too wide wraps", func(t *testing.T) {
		rows, pos := Place([]Block{blk(8, 2), blk(6, 1)})
		if rows != 3 || pos[1] != (Pos{0, 2}) {
			t.Errorf("%d %v", rows, pos)
		}
	})
	t.Run("a hole stays empty", func(t *testing.T) {
		// the third block fits in the gap left at row 0 but never goes back before the second.
		rows, pos := Place([]Block{blk(4, 1), blk(12, 1), blk(4, 1)})
		if rows != 3 || pos[2] != (Pos{0, 2}) {
			t.Errorf("%d %v", rows, pos)
		}
	})
	t.Run("height under a tall block", func(t *testing.T) {
		rows, pos := Place([]Block{blk(6, 4), blk(6, 1), blk(6, 1), blk(12, 1)})
		if rows != 5 || pos[1] != (Pos{6, 0}) || pos[2] != (Pos{6, 1}) || pos[3] != (Pos{0, 4}) {
			t.Errorf("%d %v", rows, pos)
		}
	})
}

func TestReduce(t *testing.T) {
	ind := func(reduce string, sel Selection) Block {
		return Block{ID: "i", Form: "indicator", Clusters: []string{"prod"}, Object: ObjGroup, Select: sel,
			Measure: "group_lag", Reduce: reduce, Window: "now"}
	}
	c := okCheck()
	c.Count = func(b Block) (int, bool, error) { return len(b.Select.Names), true, nil }
	if _, err := c.Block(ind("max", names("a", "b", "c")), nil); err != nil {
		t.Errorf("indicator max over 3 names: %v", err)
	}
	if _, err := c.Block(ind("each", names("a", "b", "c")), nil); err == nil {
		t.Error("indicator each over 3 names accepted")
	}
	if _, err := c.Block(ind("foo", names("a")), nil); err == nil || !strings.Contains(err.Error(), "each, sum, max") {
		t.Errorf("reduce foo: %v", err)
	}
	bars := okBars()
	bars.Reduce = "sum"
	if _, err := okCheck().Block(bars, nil); err == nil {
		t.Error("bars sum accepted")
	}
	c.Count = func(Block) (int, bool, error) { return 31, true, nil }
	if _, err := c.Block(ind("sum", names("a")), nil); err == nil || !strings.Contains(err.Error(), "1 to 30") {
		t.Errorf("31 objects: %v", err)
	}
}

func TestUnknownCountKeepsDefaultSize(t *testing.T) {
	c := okCheck()
	c.Count = func(Block) (int, bool, error) { return 0, false, nil }
	b := okBars()
	b.Select = Selection{Mode: "pattern", Pattern: "orders.*"}
	got, err := c.Block(b, nil)
	if err != nil || got.W != 4 || got.H != 3 {
		t.Errorf("%dx%d %v", got.W, got.H, err)
	}
}

func TestOneDimensionAskedKeepsTheDefaultOfTheOther(t *testing.T) {
	b := okBars()
	b.W, b.H = 6, 0
	if got, err := okCheck().Block(b, nil); err != nil || got.W != 6 || got.H != 3 {
		t.Errorf("width alone: %dx%d %v", got.W, got.H, err)
	}
	b.W, b.H = 0, 4
	if got, err := okCheck().Block(b, nil); err != nil || got.W != 4 || got.H != 4 {
		t.Errorf("height alone: %dx%d %v", got.W, got.H, err)
	}
}

func TestUnknownNamesListValues(t *testing.T) {
	b := okBars()
	b.Measure = "nope"
	if _, err := okCheck().Block(b, nil); err == nil || !strings.Contains(err.Error(), "topic_size") {
		t.Errorf("measure: %v", err)
	}
	b = okBars()
	b.Form = "pie"
	if _, err := okCheck().Block(b, nil); err == nil || !strings.Contains(err.Error(), "indicator, line") {
		t.Errorf("form: %v", err)
	}
}

func TestCheckCells(t *testing.T) {
	c := func(id string, w, h, col, row int) Block { return Block{ID: id, W: w, H: h, Col: col, Row: row} }
	var twelve []Block
	for i := range 13 {
		twelve = append(twelve, c(string(rune('a'+i)), 2, 1, (i%6)*2, i/6))
	}
	cases := []struct {
		name   string
		blocks []Block
		want   string // part of the error; "" when valid
	}{
		{"valid", []Block{c("a", 4, 2, 0, 0), c("b", 8, 2, 4, 0), c("c", 12, 14, 0, 2)}, ""},
		{"empty", nil, ""},
		{"13 blocks", twelve, "12 blocks"},
		{"same id", []Block{c("a", 2, 1, 0, 0), c("a", 2, 1, 2, 0)}, "already used"},
		{"past the right edge", []Block{c("a", 4, 1, 9, 0)}, "outside the grid"},
		{"negative column", []Block{c("a", 4, 1, -1, 0)}, "outside the grid"},
		{"negative row", []Block{c("a", 4, 1, 0, -1)}, "outside the grid"},
		{"overlap", []Block{c("a", 4, 2, 0, 0), c("b", 4, 2, 2, 1)}, "overlap"},
		{"17 rows", []Block{c("a", 4, 2, 0, 15)}, "17 rows"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckCells(tc.blocks)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Errorf("%v, want %q", err, tc.want)
			}
		})
	}
}

func TestAllSelectionAndNewForms(t *testing.T) {
	all := Selection{Mode: "all"}
	topo := Block{ID: "t", Form: "topology", Clusters: []string{"prod"}, Object: ObjBroker, Select: all, Measure: "broker_disk", Reduce: "each", Window: "now"}
	mult := Block{ID: "m", Form: "multiples", Clusters: []string{"prod"}, Object: ObjRack, Select: all, Measure: "rack_disk", Reduce: "each", Window: "24h"}
	tree := Block{ID: "r", Form: "treemap", Clusters: []string{"prod"}, Object: ObjTopic, Select: Selection{Mode: "top", N: 10, By: "topic_size"}, Measure: "topic_size", Reduce: "each", Window: "24h"}
	c := okCheck()
	c.Count = func(Block) (int, bool, error) { t.Error("an all selection is not counted"); return 0, false, nil }
	for _, b := range []Block{topo, mult} {
		got, err := c.Block(b, nil)
		if err != nil || got.W != 6 || got.H != 3 {
			t.Errorf("%s: %dx%d %v", b.Form, got.W, got.H, err)
		}
	}
	if _, err := okCheck().Block(tree, nil); err != nil {
		t.Errorf("treemap: %v", err)
	}
	cases := []struct {
		name string
		b    Block
		want string
	}{
		{"all on bars", func() Block { b := okBars(); b.Object, b.Measure, b.Select = ObjBroker, "broker_disk", all; return b }(), "for multiples, topology, saturation and balance"},
		{"all on topics", func() Block { b := mult; b.Object, b.Measure = ObjTopic, "topic_size"; return b }(), "every broker, rack or host"},
		{"topology by names", func() Block { b := topo; b.Select = names("1"); return b }(), "use the selection all"},
		{"topology of racks", func() Block { b := topo; b.Object, b.Measure = ObjRack, "rack_disk"; return b }(), "takes brokers"},
		{"treemap of brokers", func() Block {
			b := tree
			b.Object, b.Measure = ObjBroker, "broker_disk"
			b.Select = names("1", "2")
			return b
		}(), "treemap takes topics"},
		{"treemap now", func() Block { b := tree; b.Window = "now"; return b }(), "series over time"},
		{"multiples sum", func() Block { b := mult; b.Reduce = "sum"; return b }(), "does not take sum"},
		{"scale on line", func() Block {
			b := Block{ID: "l", Form: "line", Clusters: []string{"prod"}, Object: ObjTopic, Select: names("a"), Measure: "topic_size", Window: "24h"}
			b.Scale = "own"
			return b
		}(), "only multiples"},
		{"thread without a name", Block{ID: "t", Form: "thread", Clusters: []string{"prod"}, Object: ObjTopic, Select: Selection{Mode: "pattern", Pattern: "a*"}, Window: "24h"}, "exactly one name"},
		{"thread of two", Block{ID: "t", Form: "thread", Clusters: []string{"prod"}, Object: ObjTopic, Select: names("a", "b"), Window: "24h"}, "exactly one name"},
		{"events on a topic", Block{ID: "e", Form: "events", Clusters: []string{"prod"}, Object: ObjTopic, Select: names("a"), Window: "24h"}, "events takes the cluster"},
		{"saturation top", Block{ID: "s", Form: "saturation", Clusters: []string{"prod"}, Object: ObjBroker, Select: Selection{Mode: "top", N: 3, By: "broker_disk"}, Window: "now"}, "saturation takes the selection"},
		{"saturation of groups on all", Block{ID: "s", Form: "saturation", Clusters: []string{"prod"}, Object: ObjGroup, Select: all, Window: "now"}, "every broker, rack or host"},
		{"unknown scale", func() Block { b := mult; b.Scale = "big"; return b }(), "unknown scale"},
	}
	for _, tc := range cases {
		if _, err := okCheck().Block(tc.b, nil); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", tc.name, err, tc.want)
		}
	}
	for _, b := range []Block{
		{ID: "t", Form: "thread", Clusters: []string{"prod"}, Object: ObjGroup, Select: names("g"), Window: "7d"},
		{ID: "e", Form: "events", Clusters: []string{"prod"}, Object: ObjCluster, Window: "15d"},
		{ID: "s1", Form: "saturation", Clusters: []string{"prod"}, Object: ObjBroker, Select: all, Window: "now"},
		{ID: "s2", Form: "saturation", Clusters: []string{"prod"}, Object: ObjRack, Select: names("r1"), Window: "now"},
		{ID: "s4", Form: "saturation", Clusters: []string{"prod"}, Object: ObjGroup, Select: names("g"), Window: "now"},
		{ID: "s5", Form: "saturation", Clusters: []string{"prod"}, Object: ObjHost, Select: all, Measure: "host_memory_used_ratio", Window: "now"},
		{ID: "p1", Form: "partitions", Clusters: []string{"prod"}, Object: ObjTopic, Select: names("a"), Measure: "topic_size", Window: "7d"},
		{ID: "m1", Form: "matrix", Clusters: []string{"prod"}, Object: ObjGroup, Select: names("g"), Measure: "group_topic_delay", Window: "now"},
		{ID: "s3", Form: "saturation", Clusters: []string{"prod"}, Object: ObjBroker, Select: Selection{Mode: "pattern", Pattern: "1*"}, Window: "now"},
	} {
		c := okCheck()
		c.Count = func(Block) (int, bool, error) { return 1, true, nil }
		if _, err := c.Block(b, nil); err != nil {
			t.Errorf("%s: %v", b.Form, err)
		}
	}
	for _, s := range []string{"", "shared", "own"} {
		b := mult
		b.Scale = s
		if _, err := okCheck().Block(b, nil); err != nil {
			t.Errorf("scale %q: %v", s, err)
		}
	}
}

func TestUsualAndNewFormSelections(t *testing.T) {
	line := func() Block {
		return Block{ID: "l", Form: "line", Clusters: []string{"prod"}, Object: ObjGroup, Select: names("g"),
			Measure: "group_lag", Reduce: "each", Window: "24h", Usual: true}
	}
	one := func(c *Check) { c.Count = func(Block) (int, bool, error) { return 1, true, nil } }
	n := func(k int) func(c *Check) {
		return func(c *Check) { c.Count = func(Block) (int, bool, error) { return k, true, nil } }
	}
	cases := []struct {
		name string
		mod  func(b *Block)
		c    func(c *Check)
		code string // "" : accepted
	}{
		{"usual on one series", nil, one, ""},
		{"usual over 7d", func(b *Block) { b.Window = "7d" }, one, ""},
		{"usual on a sum", func(b *Block) {
			b.Select, b.Reduce = Selection{Mode: "pattern", Pattern: "g*"}, "sum"
		}, n(5), CodeReduce},
		{"usual on a maximum of one", func(b *Block) { b.Reduce = "max" }, one, CodeReduce},
		{"usual outside line", func(b *Block) { b.Form, b.Window = "indicator", "now" }, one, CodeOther},
		{"usual over 1h", func(b *Block) { b.Window = "1h" }, one, CodeWindow},
		{"usual over 15d", func(b *Block) { b.Window = "15d" }, one, CodeWindow},
		{"usual on a measure without", func(b *Block) { b.Measure = "group_delay" }, one, CodeMeasure},
		{"usual on two objects", func(b *Block) { b.Select = names("a", "b") }, n(2), CodeObjects},
		{"usual on a pattern of several", func(b *Block) { b.Select = Selection{Mode: "pattern", Pattern: "g*"} }, n(3), CodeObjects},
		{"partitions with one name", func(b *Block) {
			b.Form, b.Object, b.Measure, b.Window, b.Usual = "partitions", ObjTopic, "", "now", false
		}, one, ""},
		{"partitions with two names", func(b *Block) {
			b.Form, b.Object, b.Measure, b.Window, b.Usual, b.Select = "partitions", ObjTopic, "", "now", false, names("a", "b")
		}, n(2), CodeSelection},
		{"partitions with a pattern", func(b *Block) {
			b.Form, b.Object, b.Measure, b.Window, b.Usual = "partitions", ObjTopic, "", "now", false
			b.Select = Selection{Mode: "pattern", Pattern: "t*"}
		}, one, CodeSelection},
		{"matrix on a top", func(b *Block) {
			b.Form, b.Measure, b.Window, b.Usual = "matrix", "", "now", false
			b.Select = Selection{Mode: "top", N: 5, By: "group_lag"}
		}, n(5), ""},
		{"matrix on names", func(b *Block) { b.Form, b.Measure, b.Window, b.Usual = "matrix", "", "now", false }, one, ""},
		{"matrix on all", func(b *Block) {
			b.Form, b.Measure, b.Window, b.Usual = "matrix", "", "now", false
			b.Select = Selection{Mode: "all"}
		}, one, CodeSelection},
		{"calendar on one name", func(b *Block) { b.Window, b.Usual = "7d", false }, one, ""},
		{"calendar on two names", func(b *Block) { b.Window, b.Usual, b.Select = "7d", false, names("a", "b") }, n(2), CodeSelection},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b, c := line(), okCheck()
			if tc.mod != nil {
				tc.mod(&b)
			}
			if tc.name[:8] == "calendar" {
				b.Form = "calendar"
			}
			if tc.c != nil {
				tc.c(&c)
			}
			_, err := c.Block(b, nil)
			if tc.code == "" {
				if err != nil {
					t.Errorf("refused: %v", err)
				}
				return
			}
			if err == nil || CodeOf(err).Code != tc.code {
				t.Errorf("got %v, want the code %s", err, tc.code)
			}
		})
	}
}

func TestUsualRoundTrip(t *testing.T) {
	in, _ := json.Marshal(Block{ID: "a", Usual: true})
	var out Block
	if err := json.Unmarshal(in, &out); err != nil || !out.Usual {
		t.Errorf("%s: %+v %v", in, out, err)
	}
	if off, _ := json.Marshal(Block{ID: "a"}); strings.Contains(string(off), "usual") {
		t.Errorf("usual written when false: %s", off)
	}
}

func TestQuadrantAxes(t *testing.T) {
	quad := func(f func(b *Block)) Block {
		b := Block{ID: "q", Form: "quadrant", Clusters: []string{"prod"}, Object: ObjTopic, Select: Selection{Mode: "top", N: 10, By: "topic_size"},
			Measure: "topic_size", MeasureY: "topic_rate", Window: "now"}
		f(&b)
		return b
	}
	for name, b := range map[string]Block{
		"two axes":  quad(func(b *Block) {}),
		"with size": quad(func(b *Block) { b.MeasureSize = "topic_readers" }),
	} {
		if _, err := okCheck().Block(b, nil); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, tc := range []struct {
		name string
		b    Block
		want string
	}{
		{"no vertical axis", quad(func(b *Block) { b.MeasureY = "" }), "needs measure_y"},
		{"same axes", quad(func(b *Block) { b.MeasureY = b.Measure }), "must differ"},
		{"size as an axis", quad(func(b *Block) { b.MeasureSize = "topic_rate" }), "third measure"},
		{"growth as an axis", quad(func(b *Block) { b.MeasureY = TopicGrowth }), "topic_growth"},
		{"axis of another object", quad(func(b *Block) { b.MeasureY = "group_lag" }), "belongs to group"},
		{"size of another object", quad(func(b *Block) { b.MeasureSize = "group_lag" }), "belongs to group"},
		{"axis on a bars", func() Block { b := okBars(); b.MeasureY = "topic_rate"; return b }(), "quadrant only"},
		{"size on a bars", func() Block { b := okBars(); b.MeasureSize = "topic_rate"; return b }(), "quadrant only"},
	} {
		_, err := okCheck().Block(tc.b, nil)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", tc.name, err, tc.want)
		}
	}
	if _, err := okCheck().Block(quad(func(b *Block) { b.MeasureY = "" }), nil); CodeOf(err).Code != CodeMeasure {
		t.Errorf("code: %v", err)
	}
}

func TestBalanceTakesAll(t *testing.T) {
	b := Block{ID: "b", Form: "balance", Clusters: []string{"prod"}, Object: ObjBroker, Select: Selection{Mode: "all"},
		Measure: "broker_in", Window: "now"}
	if _, err := okCheck().Block(b, nil); err != nil {
		t.Errorf("balance of all the brokers: %v", err)
	}
	b.Form, b.Measure = "bars", "broker_in"
	if _, err := okCheck().Block(b, nil); err == nil || !strings.Contains(err.Error(), "selection all") {
		t.Errorf("bars of all the brokers: want a refusal of the selection all, got %v", err)
	}
}

// parallelBlock is a block of parallel coordinates over topics that the server admits.
func parallelBlock() Block {
	return Block{ID: "p", Form: "parallel", Clusters: []string{"prod"}, Object: ObjTopic, Select: Selection{Mode: "top", N: 10, By: "topic_size"},
		Measure: "topic_size", Measures: []string{"topic_rate", "topic_bytes_in"}, Window: "now"}
}

func TestParallelMeasures(t *testing.T) {
	five := []string{"topic_rate", "topic_bytes_in", "topic_readers", "topic_readers_lag", "group_lag"}
	with := func(measures ...string) Block { b := parallelBlock(); b.Measures = measures; return b }
	for name, b := range map[string]Block{
		"two more": parallelBlock(),
		"five more": func() Block {
			b := with("broker_leaders", "broker_in", "broker_out", "broker_replicas", "broker_messages_in")
			b.Object, b.Measure, b.Select.By = ObjBroker, "broker_disk", "broker_disk"
			return b
		}(),
	} {
		if _, err := okCheck().Block(b, nil); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, tc := range []struct {
		name string
		b    Block
		want string
	}{
		{"none", with(), "2 to 5"},
		{"one", with("topic_rate"), "topic_bytes_in, topic_readers"},
		{"six", with(append(five, "topic_size")...), "2 to 5"},
		{"twice in measures", with("topic_rate", "topic_rate"), "named twice"},
		{"the first one again", with("topic_rate", "topic_size"), "named twice"},
		{"another object", with("topic_rate", "group_lag"), "belongs to group"},
		{"growth", with("topic_rate", TopicGrowth), "topic_growth"},
		{"an axis of a quadrant", func() Block { b := parallelBlock(); b.MeasureY = "topic_rate"; return b }(), "quadrant only"},
		{"measures on a bars", func() Block { b := okBars(); b.Measures = []string{"topic_rate"}; return b }(), "measures belongs to parallel only"},
		{"measures on a quadrant", func() Block {
			b := parallelBlock()
			b.Form, b.MeasureY = "quadrant", "topic_rate"
			return b
		}(), "measures belongs to parallel only"},
	} {
		_, err := okCheck().Block(tc.b, nil)
		if err == nil || CodeOf(err).Code != CodeMeasure || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", tc.name, err, tc.want)
		}
	}
	// The admitted measures are listed without those the form cannot place.
	if _, err := okCheck().Block(with(), nil); err == nil || strings.Contains(err.Error(), TopicGrowth) {
		t.Errorf("list of the measures: %v", err)
	}
}

func TestAgentOfEveryAxis(t *testing.T) {
	c := okCheck()
	c.AgentsOn = func(string) (bool, bool) { return false, false }
	broker := func(form string) Block {
		b := parallelBlock()
		b.Form, b.Object, b.Measure, b.Select.By = form, ObjBroker, "broker_disk", "broker_disk"
		return b
	}
	parallel := broker("parallel")
	parallel.Measures = []string{"broker_in", "broker_process_cpu"}
	vertical := broker("quadrant")
	vertical.Measures, vertical.MeasureY = nil, "broker_process_cpu"
	size := broker("quadrant")
	size.Measures, size.MeasureY, size.MeasureSize = nil, "broker_in", "broker_process_cpu"
	for name, b := range map[string]Block{"second axis of parallel": parallel, "measure_y": vertical, "measure_size": size} {
		if _, err := c.Block(b, nil); err == nil || CodeOf(err).Code != CodeAgent {
			t.Errorf("%s: got %v, want the code %s", name, err, CodeAgent)
		}
	}
	// A measure of another object is refused for the object, not for its agent.
	parallel.Measures = []string{"broker_in", "host_cpu_busy"}
	if _, err := c.Block(parallel, nil); err == nil || CodeOf(err).Code != CodeMeasure {
		t.Errorf("measure of another object: %v", err)
	}
}

func TestOneNameForms(t *testing.T) {
	for _, form := range []string{"cumulative", "candles", "ridges"} {
		b := Block{ID: "o", Form: form, Clusters: []string{"prod"}, Object: ObjGroup, Select: names("g"), Window: "7d"}
		if form != "cumulative" {
			b.Measure = "group_lag"
		}
		c := okCheck()
		c.Count = func(x Block) (int, bool, error) { return len(x.Select.Names), true, nil }
		if _, err := c.Block(b, nil); err != nil {
			t.Errorf("%s on one name: %v", form, err)
		}
		for _, s := range []Selection{names("g", "h"), {Mode: "pattern", Pattern: "g*"}, {Mode: "top", N: 1, By: "group_lag"}} {
			b.Select = s
			if _, err := c.Block(b, nil); err == nil || CodeOf(err).Code != CodeSelection {
				t.Errorf("%s with %+v: %v", form, s, err)
			}
		}
	}
}

func TestMeasuresRoundTrip(t *testing.T) {
	in, _ := json.Marshal(parallelBlock())
	var out Block
	if err := json.Unmarshal(in, &out); err != nil || !slices.Equal(out.Measures, parallelBlock().Measures) {
		t.Errorf("%s: %+v %v", in, out, err)
	}
	if off, _ := json.Marshal(Block{ID: "a"}); strings.Contains(string(off), "measures") {
		t.Errorf("measures written when empty: %s", off)
	}
}
