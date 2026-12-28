package diag

import (
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
)

// volumeInput is flowInput with the mean size of a message of two topics: refunds has none (a compacted topic, or
// a size not known yet), audit-log has none and nothing is written to it.
func volumeInput() Input {
	in := flowInput()
	in.Means = map[string]int64{"clicks.web.raw": 100, "orders.eu.events": 1000}
	return in
}

func bytesOf(t *testing.T, what string, p *float64, want float64) {
	t.Helper()
	if p == nil || *p != want {
		var got any = "none"
		if p != nil {
			got = *p
		}
		t.Errorf("%s: bytes/s %v, want %v", what, got, want)
	}
}

// A family adds up the messages per second times the mean size of its topics; one that has a rate and no mean
// size is not counted, and the sum says so.
func TestAFamilyAddsUpItsBytesRate(t *testing.T) {
	got := map[string]FamilyView{}
	for _, f := range BuildFamilies(volumeInput(), model.NewFamilies(config.Families{})) {
		got[f.Name] = f
	}
	bytesOf(t, "clicks.web", got["clicks.web"].BytesRate, 6000)
	if got["clicks.web"].BytesPartial {
		t.Error("clicks.web: every topic has a mean size")
	}
	bytesOf(t, "orders.eu", got["orders.eu"].BytesRate, 10000)
	if !got["orders.eu"].BytesPartial {
		t.Error("orders.eu: refunds has a rate and no mean size, the sum is a floor")
	}
	// Nothing is written to audit-log: 0 bytes/s whatever its size, and exact.
	bytesOf(t, "audit-log", got["audit-log"].BytesRate, 0)
	if got["audit-log"].BytesPartial {
		t.Error("audit-log: nothing is missing from zero")
	}
	// Without a mean size read (a date in the past), no family has bytes.
	for _, f := range BuildFamilies(flowInput(), model.NewFamilies(config.Families{})) {
		if f.BytesRate != nil {
			t.Errorf("%s: bytes/s without any mean size", f.Name)
		}
	}
}

// A ribbon carries the bytes of what goes through it, topic by topic, whatever is folded at its ends.
func TestTheLinksOfTheFlowCarryTheirBytesRate(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	link := func(fl Flow, source, target string) FlowLink {
		t.Helper()
		for _, l := range fl.Links {
			if l.Source == source && l.Target == target {
				return l
			}
		}
		t.Fatalf("no link %s -> %s in %+v", source, target, fl.Links)
		return FlowLink{}
	}
	fl := BuildFlow(volumeInput(), f, FlowQuery{})
	// billing reads events at 10 (1000 bytes a message) and refunds at 1, which has no mean size: a floor.
	l := link(fl, "f:orders.eu", "gf:billing")
	bytesOf(t, "orders.eu to billing", l.BytesRate, 10000)
	if !l.BytesPartial {
		t.Error("orders.eu to billing: partial")
	}
	l = link(fl, "f:clicks.web", "gf:agg")
	bytesOf(t, "clicks.web to agg", l.BytesRate, 3000)
	if l.BytesPartial {
		t.Error("clicks.web to agg: every topic has a mean size")
	}
	// By broker, what the leaders receive of a topic adds up to what is written to it.
	sum := 0.0
	for _, l := range BuildFlow(volumeInput(), f, FlowQuery{View: ViewPhysical}).Links {
		if l.Kind == LinkLeader && l.Source == "f:clicks.web" {
			if l.BytesRate == nil {
				t.Fatalf("no bytes on %+v", l)
			}
			sum += *l.BytesRate
		}
	}
	bytesOf(t, "clicks.web to its leaders", &sum, 6000)
	// No mean size read (a date in the past): no bytes.
	for _, l := range BuildFlow(flowInput(), f, FlowQuery{}).Links {
		if l.BytesRate != nil {
			t.Errorf("%s -> %s: bytes/s without any mean size", l.Source, l.Target)
		}
	}
}

// The nodes of the flow carry the bytes of their own rate: what a topic or a family is written, what a group reads.
func TestTheNodesOfTheFlowCarryTheirBytesRate(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	fl := BuildFlow(volumeInput(), f, FlowQuery{})
	bytesOf(t, "family orders.eu", node(fl.Topics, "f:orders.eu").BytesRate, 10000)
	if !node(fl.Topics, "f:orders.eu").BytesPartial {
		t.Error("family orders.eu: partial")
	}
	// billing reads events at 10 and refunds at 1, which has no mean size.
	billing := node(fl.Groups, "gf:billing")
	bytesOf(t, "group family billing", billing.BytesRate, 10000)
	if !billing.BytesPartial {
		t.Error("billing: partial")
	}
	bytesOf(t, "group family agg", node(fl.Groups, "gf:agg").BytesRate, 3000)
	bytesOf(t, "analytics reads nothing", node(fl.Groups, "gf:analytics").BytesRate, 0)

	// A topic and a group, at the level of the zoom.
	z := BuildFlow(volumeInput(), f, FlowQuery{Topic: "orders.eu.events"})
	bytesOf(t, "topic", node(z.Topics, "t:orders.eu.events").BytesRate, 10000)
	if node(z.Topics, "t:orders.eu.events").BytesPartial {
		t.Error("topic: it has a mean size")
	}
	for _, n := range BuildFlow(flowInput(), f, FlowQuery{}).Groups {
		if n.BytesRate != nil {
			t.Errorf("%s: bytes/s without any mean size", n.ID)
		}
	}
}

// A rate that was not measured yet (the collector has fewer than two readings, or the topic was created again inside
// its window) is a 0 in Rates that means nothing: the bytes per second of the topic are not known, and a family or a
// node that adds it up says a floor (or nothing when no other topic is known).
func TestAnUnmeasuredRateGivesNoBytesRate(t *testing.T) {
	in := volumeInput()
	in.RateUnknown = map[string]bool{"orders.eu.events": true}
	got := map[string]FamilyView{}
	for _, f := range BuildFamilies(in, model.NewFamilies(config.Families{})) {
		got[f.Name] = f
	}
	// orders.eu: events is not measured, refunds has no mean size: nothing to say.
	if p := got["orders.eu"].BytesRate; p != nil {
		t.Errorf("orders.eu: %v bytes/s from a rate that was not measured", *p)
	}
	// clicks.web is measured: its bytes stay.
	bytesOf(t, "clicks.web", got["clicks.web"].BytesRate, 6000)

	fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{Topic: "orders.eu.events"})
	if p := node(fl.Topics, "t:orders.eu.events").BytesRate; p != nil {
		t.Errorf("the node of the topic: %v bytes/s from a rate that was not measured", *p)
	}
	// With one topic measured among others that are not, the sum is a floor.
	two := volumeInput()
	two.RateUnknown = map[string]bool{"clicks.web.raw": true}
	for _, f := range BuildFamilies(two, model.NewFamilies(config.Families{})) {
		if f.Name == "clicks.web" && f.BytesRate != nil && !f.BytesPartial {
			t.Errorf("clicks.web: %v bytes/s said exact with a topic not measured", *f.BytesRate)
		}
	}
}

// What a family is read at, in bytes: the speed of each consumer group on a topic times its mean size; a topic with no mean size, or a pair
// not measured, is not counted and the sum says so.
func TestAFamilyAddsUpWhatItIsReadInBytes(t *testing.T) {
	got := map[string]FamilyView{}
	for _, f := range BuildFamilies(volumeInput(), model.NewFamilies(config.Families{})) {
		got[f.Name] = f
	}
	// billing reads events at 10 (1000 bytes each) and refunds at 1, which has no mean size.
	bytesOf(t, "orders.eu read", got["orders.eu"].ReadBytesRate, 10000)
	if !got["orders.eu"].ReadBytesPartial {
		t.Error("orders.eu read: refunds has no mean size, the sum is a floor")
	}
	for _, f := range BuildFamilies(flowInput(), model.NewFamilies(config.Families{})) {
		if f.ReadBytesRate != nil {
			t.Errorf("%s: read bytes/s without any mean size", f.Name)
		}
	}
}

// The readers of a family carry their own bytes: two groups on two topics of different mean sizes, one topic compacted.
func TestTheReadersOfAFamilyCarryTheirBytesRate(t *testing.T) {
	small, big := 100.0, 1000.0
	pair := func(group string, rate float64) TopicPair {
		return TopicPair{GroupLag: GroupLag{Group: group, Rate: rate}, Live: true, Positioned: true}
	}
	list := []FamilyTopic{
		{MeansKnown: true, Mean: &small, Pairs: []TopicPair{pair("a", 10), pair("b", 5)}},
		{MeansKnown: true, Mean: &big, Pairs: []TopicPair{pair("a", 2)}},
		{MeansKnown: true, Pairs: []TopicPair{pair("b", 3)}}, // compacted: no mean size
	}
	by := map[string]FamilyReader{}
	for _, r := range FamilyFactsOf(list, false).Readers {
		by[r.Group] = r
	}
	bytesOf(t, "a", by["a"].BytesRate, 3000)
	if by["a"].BytesPartial {
		t.Error("a: every topic it reads has a mean size")
	}
	bytesOf(t, "b", by["b"].BytesRate, 500)
	if !by["b"].BytesPartial {
		t.Error("b: the compacted topic is not counted")
	}
	// No mean size known at all: nothing, not 0.
	if r := FamilyFactsOf([]FamilyTopic{{Pairs: []TopicPair{pair("c", 4)}}}, false).Readers[0]; r.BytesRate != nil {
		t.Errorf("c: %v bytes/s with no mean size", *r.BytesRate)
	}
}

// What a broker leads, has read and copies, and what goes along each chain, carry the bytes of their own topics.
func TestTheBrokersAndTheChainsCarryTheirBytesRate(t *testing.T) {
	f := model.NewFamilies(config.Families{})
	in, _ := simInput(t, "small")
	// clickstream is written and read all the time; payments is given a rate, and has no mean size.
	in.Rates["payments"] = 12
	past := BuildFlow(in, f, FlowQuery{View: ViewPhysical, Paths: true})
	in.Means = map[string]int64{"clickstream": 512, "orders": 900}
	fl := BuildFlow(in, f, FlowQuery{View: ViewPhysical, Paths: true, Members: true})
	if len(fl.BrokerLoad) == 0 || len(fl.Paths) == 0 {
		t.Fatalf("%d brokers, %d chains", len(fl.BrokerLoad), len(fl.Paths))
	}
	leaders, reads := 0.0, 0.0
	for _, l := range fl.Links {
		switch {
		case l.Kind == LinkLeader && l.BytesRate != nil:
			leaders += *l.BytesRate
		case l.Kind == LinkRead && l.BytesRate != nil:
			reads += *l.BytesRate
		}
	}
	led, read, copied, partial := 0.0, 0.0, 0.0, 0
	for _, b := range fl.BrokerLoad {
		if (b.Rate > 0) != (b.BytesRate != nil && *b.BytesRate > 0) && !b.BytesPartial {
			t.Errorf("broker %d: %v msg/s, bytes %v, not said to be a floor", b.ID, b.Rate, b.BytesRate)
		}
		led, read, copied = led+*cmpOr(b.BytesRate), read+*cmpOr(b.ReadBytesRate), copied+*cmpOr(b.ReplicationBytesRate)
		if b.BytesPartial {
			partial++
		}
		// One lacking part makes a floor of its own sum only: payments-svc reads payments, and the followers copy it.
		if b.BytesPartial && !b.ReadBytesPartial && b.ReadBytesRate == nil {
			t.Errorf("broker %d: %+v", b.ID, b)
		}
	}
	if !near(led, leaders) || !near(read, reads) || copied == 0 {
		t.Errorf("the brokers: %v led (links %v), %v read (links %v), %v copied", led, leaders, read, reads, copied)
	}
	// The brokers that lead a partition of payments give a floor of what is produced, the others do not.
	leads := map[int32]bool{}
	for _, tp := range in.Topology.Topics {
		for _, p := range tp.Partitions {
			if tp.Name == "payments" {
				leads[p.Leader] = true
			}
		}
	}
	if partial != len(leads) || partial == len(fl.BrokerLoad) {
		t.Errorf("%d brokers of %d give a floor of what is produced, %d lead payments", partial, len(fl.BrokerLoad), len(leads))
	}
	chains := 0.0
	for _, p := range fl.Paths {
		chains += *cmpOr(p.BytesRate)
	}
	if !near(chains, reads) {
		t.Errorf("the chains: %v bytes/s, the readings of the brokers %v", chains, reads)
	}
	// No mean size read (a date in the past): no bytes.
	for _, b := range past.BrokerLoad {
		if b.BytesRate != nil || b.ReadBytesRate != nil || b.ReplicationBytesRate != nil || b.BytesPartial {
			t.Errorf("broker %d: bytes/s without any mean size", b.ID)
		}
	}
	for _, p := range past.Paths {
		if p.BytesRate != nil || p.BytesPartial {
			t.Errorf("%s to %s: bytes/s without any mean size", p.Topic, p.Group)
		}
	}
}

func cmpOr(p *float64) *float64 {
	if p == nil {
		return new(float64)
	}
	return p
}
