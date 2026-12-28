package streams

import (
	"slices"
	"testing"
)

func TestForeignKeyJoinTopicsAreInternalToAKnownApplicationOnly(t *testing.T) {
	const reg = "orders-KTABLE-FK-JOIN-SUBSCRIPTION-REGISTRATION-0000000006-topic"
	const resp = "orders-KTABLE-FK-JOIN-SUBSCRIPTION-RESPONSE-0000000012-topic"
	const foreign = "ghost-KTABLE-FK-JOIN-SUBSCRIPTION-RESPONSE-0000000012-topic"
	in := Input{
		Topics:    topics(3, "in", reg, resp, foreign),
		Groups:    []Group{{Name: "orders", ProtocolType: "consumer", Protocol: "stream", Reads: []string{"in", reg, resp}}},
		LagsKnown: true,
	}
	app := find(t, Deduce(in), "orders")
	var sources, reps []string
	for _, s := range app.Sources {
		sources = append(sources, s.Topic)
	}
	for _, r := range app.Repartitions {
		reps = append(reps, r.Topic)
	}
	if !slices.Equal(sources, []string{"in"}) || !slices.Equal(reps, []string{reg, resp}) {
		t.Fatalf("sources %v, repartitions %v", sources, reps)
	}
	if loose := Unattached(in); len(loose) != 0 {
		t.Fatalf("an unknown prefix is no application: %+v", loose)
	}
	if s := shareOf(map[string][]int32{reg: {0}}, nil); s.Rep != 1 || s.Read != 0 {
		t.Fatalf("share %+v", s)
	}
}
