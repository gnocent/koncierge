package dashboard

import (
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
	tall := []Block{{ID: "x", W: 12, H: 8}, {ID: "y", W: 12, H: 8}}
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
		{"too high", nil, func(c *Check) { c.Count = func(Block) (int, bool, error) { return 1, true, nil } }, tall, "would be"},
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
