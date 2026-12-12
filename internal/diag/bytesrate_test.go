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
