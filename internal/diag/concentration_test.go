package diag

import "testing"

// grid builds partitions 0..n-1 of one topic; set adjusts each one.
func concGrid(n int, set func(i int, p *ConcentrationPart)) []ConcentrationPart {
	out := make([]ConcentrationPart, n)
	for i := range out {
		out[i] = ConcentrationPart{Topic: "t", Partition: i, Produced: 10, Read: 10, Broker: 1 + i%3, BrokerRack: "rb"}
		set(i, &out[i])
	}
	return out
}

func concAxis(c Concentration, name string) ConcentrationAxis {
	for _, a := range c.Axes {
		if a.Axis == name {
			return a
		}
	}
	return ConcentrationAxis{}
}

func TestConcentrate(t *testing.T) {
	hosts := []string{"10.0.0.1", "10.0.1.1"}
	// 4 members on 2 hosts, each host carrying two client racks.
	member := func(i int, p *ConcentrationPart) {
		p.Member = "m" + string(rune('0'+i))
		p.Host = hosts[i%2]
		p.ClientRack = "r" + string(rune('A'+i/2))
		p.Broker = []int{1, 2, 2, 1}[i]
	}
	cases := []struct {
		name       string
		parts      []ConcentrationPart
		known      bool
		conclusion string
		axis       string // conclusion axis
		def        string
		mode, base string
	}{
		{"spread", concGrid(4, func(i int, p *ConcentrationPart) { member(i, p); p.Lag = 10_000 }), true, ConcSpread, "", AxisHost, ConcModeLag, ConcBaseProduced},
		{"slow host", concGrid(4, func(i int, p *ConcentrationPart) {
			member(i, p)
			if i%2 == 0 {
				p.Lag = 10_000
			}
		}), true, ConcOneValue, AxisHost, AxisHost, ConcModeLag, ConcBaseProduced},
		{"all on one host", concGrid(4, func(i int, p *ConcentrationPart) {
			member(i, p)
			p.Host = "10.0.0.1"
			p.Lag = int64(i * 10_000)
		}), true, ConcAllOnOne, AxisHost, AxisHost, ConcModeLag, ConcBaseProduced},
		{"no address known: not all on one host", concGrid(4, func(i int, p *ConcentrationPart) {
			member(i, p)
			p.Host = ""
			p.Lag = 10_000
		}), true, ConcSpread, "", AxisHost, ConcModeLag, ConcBaseProduced},
		{"no lag, one broker reads twice its share", concGrid(4, func(i int, p *ConcentrationPart) {
			member(i, p)
			p.Broker = i / 2 // brokers 0 and 1, two partitions each
			p.Read = 10
			if p.Broker == 0 {
				p.Read = 20
			}
			p.ClientRack = "r"
		}), true, ConcUnbalance, AxisBroker, AxisBroker, ConcModeRead, ConcBasePartitions},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := Concentrate(c.parts, c.known)
			if r.Conclusion != c.conclusion || r.ConclusionAxis != c.axis || r.DefaultAxis != c.def || r.Mode != c.mode || r.Base != c.base {
				t.Fatalf("got %q %q default %q %q/%q", r.Conclusion, r.ConclusionAxis, r.DefaultAxis, r.Mode, r.Base)
			}
			if len(r.Axes) != 7 {
				t.Fatalf("%d axes", len(r.Axes))
			}
		})
	}

	t.Run("slow host beats the client rack", func(t *testing.T) {
		r := Concentrate(concGrid(4, func(i int, p *ConcentrationPart) {
			member(i, p)
			if i%2 == 0 {
				p.Lag = 10_000
			}
		}), true)
		h, k := concAxis(r, AxisHost), concAxis(r, AxisClientRack)
		if !(k.Excess < h.Excess-0.1) || h.Top != "10.0.0.1" {
			t.Fatalf("host %.2f (%s) rack %.2f", h.Excess, h.Top, k.Excess)
		}
		// The common axes come first (topic and broker rack have one value), then the best ranked: the machine.
		if !r.Axes[0].Common || !r.Axes[1].Common || r.Axes[2].Axis != AxisHost || !concAxis(r, AxisTopic).Common {
			t.Fatalf("ranking %+v", r.Axes)
		}
		if got := concAxis(r, AxisSubnet).Values[0].Key; got != "10.0.0.0/24" {
			t.Fatalf("subnet %q", got)
		}
	})

	t.Run("a lag under a minute of the flow is noise", func(t *testing.T) {
		// 4 partitions at 10 msg/s: 40 msg/s, so up to 2 400 messages are the noise of the commits, wherever they sit.
		r := Concentrate(concGrid(4, func(i int, p *ConcentrationPart) {
			member(i, p)
			if i == 0 {
				p.Lag = 2_000
			}
		}), true)
		if r.Mode != ConcModeRead || r.Conclusion == ConcOneValue {
			t.Fatalf("mode %q conclusion %q", r.Mode, r.Conclusion)
		}
		r = Concentrate(concGrid(4, func(i int, p *ConcentrationPart) {
			member(i, p)
			if i == 0 {
				p.Lag = 3_000
			}
		}), true)
		if r.Mode != ConcModeLag {
			t.Fatalf("mode %q", r.Mode)
		}
	})

	t.Run("past view: a few messages of lag, no rate, is noise", func(t *testing.T) {
		// 6 messages on 1 partition of 4, nothing produced nor read: the commits' noise, not a lag on one value.
		r := Concentrate(concGrid(4, func(i int, p *ConcentrationPart) {
			member(i, p)
			p.Produced, p.Read = 0, 0
			if i == 0 {
				p.Lag = 6
			}
		}), false)
		if r.Mode != ConcModeRead || r.Conclusion == ConcOneValue {
			t.Fatalf("mode %q conclusion %q", r.Mode, r.Conclusion)
		}
		r = Concentrate(concGrid(4, func(i int, p *ConcentrationPart) {
			member(i, p)
			p.Produced, p.Read = 0, 0
			if i == 0 {
				p.Lag = 5_000
			}
		}), false)
		if r.Mode != ConcModeLag {
			t.Fatalf("mode %q", r.Mode)
		}
	})

	t.Run("production unknown", func(t *testing.T) {
		parts := concGrid(4, func(i int, p *ConcentrationPart) {
			member(i, p)
			p.Lag = 10_000
			p.Produced = float64(1 + 100*(i/3)) // very uneven, ignored
		})
		r := Concentrate(parts, false)
		if r.Base != ConcBasePartitions {
			t.Fatalf("base %q", r.Base)
		}
		for _, v := range concAxis(r, AxisMember).Values {
			if v.Load != 0.25 {
				t.Fatalf("load %v", v.Load)
			}
		}
	})

	t.Run("empty", func(t *testing.T) {
		r := Concentrate(nil, true)
		if len(r.Axes) != 0 || r.Conclusion != "" || r.DefaultAxis != "" {
			t.Fatalf("%+v", r)
		}
	})
}

// Each value says how many of its partitions are late, from the age of the oldest message not read; a partition without an age
// counts in neither, and a value none of whose partitions has one says nothing (not 0).
func TestConcentrateCountsTheLatePartitionsOfEachValue(t *testing.T) {
	ms := func(n int64) *int64 { return &n }
	ages := []*int64{ms(0), ms(59_999), ms(60_000), ms(300_000), nil, nil}
	parts := concGrid(6, func(i int, p *ConcentrationPart) {
		p.Host = "10.0.0.1"
		if i >= 4 {
			p.Host = "10.0.0.2"
		}
		p.Behind = ages[i]
	})
	c := Concentrate(parts, true)
	for _, v := range concAxis(c, AxisHost).Values {
		switch v.Key {
		case "10.0.0.1":
			if v.Late == nil || *v.Late != 2 || v.Beyond == nil || *v.Beyond != 1 || v.Behind == nil || *v.Behind != 300_000 {
				t.Errorf("dated: %+v", v)
			}
		default:
			if v.Late != nil || v.Beyond != nil || v.Behind != nil {
				t.Errorf("not dated: late, beyond and behind are left out: %+v", v)
			}
		}
	}
	// Up to date and dated: 0, which is not absent.
	up := Concentrate(concGrid(2, func(_ int, p *ConcentrationPart) { p.Behind = ms(0) }), true)
	if v := concAxis(up, AxisTopic).Values[0]; v.Late == nil || *v.Late != 0 || v.Beyond == nil || *v.Beyond != 0 || v.Behind == nil || *v.Behind != 0 {
		t.Errorf("up to date: %+v", v)
	}
}

// The partitions read from another rack are counted over those whose two racks are known.
func TestConcentrateCountsThePartitionsReadFromAnotherRack(t *testing.T) {
	racks := [][2]string{{"rA", "rA"}, {"rA", "rB"}, {"rB", "rA"}, {"", "rA"}, {"rA", ""}}
	c := Concentrate(concGrid(len(racks), func(i int, p *ConcentrationPart) { p.ClientRack, p.BrokerRack = racks[i][0], racks[i][1] }), true)
	if x := c.CrossRack; x == nil || x.Count != 2 || x.Known != 3 {
		t.Errorf("cross rack: %+v", x)
	}
	if x := Concentrate(concGrid(2, func(_ int, p *ConcentrationPart) { p.BrokerRack = "rA" }), true).CrossRack; x != nil {
		t.Errorf("no rack of a member known: %+v", x)
	}
}
