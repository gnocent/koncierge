package clusters

import (
	"context"
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/streams"
)

func whyTopo() *source.Topology {
	t := factsTopo()
	t.Topics[0].Partitions = []source.Partition{{ID: 0, Leader: 1, Replicas: []int32{1}}, {ID: 1, Leader: 2, Replicas: []int32{2}}}
	t.ReplicaSizes = []source.ReplicaSize{{Topic: "app-store-changelog", Partition: 0, Broker: 1, Size: 100}}
	return t
}

// The collection says why the members of a group are unknown only when it knows: a group refused with the right of
// Describe missing, a coordinator that did not answer, a description that failed; a group it never saw is "unknown".
func TestStreamsWhyTheMembersAreUnknown(t *testing.T) {
	groups := []string{"app", "refused", "gone"}
	f := streamsFactsOf(factsTopo(), groups, nil, true)
	if f.MembersWhy["refused"] != WhyDescribeDenied || f.MembersWhy["app"] != "" {
		t.Fatalf("no right: %v", f.MembersWhy)
	}
	if f = streamsFactsOf(factsTopo(), groups, nil, false); f.MembersWhy["refused"] != WhyDescribeFailed {
		t.Fatalf("right there: %v", f.MembersWhy)
	}
	topo := factsTopo()
	topo.GroupsIncomplete = true
	if f = streamsFactsOf(topo, groups, nil, true); f.MembersWhy["refused"] != WhyCoordinatorSilent || f.MembersWhy["app"] != WhyCoordinatorSilent {
		t.Fatalf("coordinator silent comes first: %v", f.MembersWhy)
	}
	c := &Cluster{}
	f = streamsFactsOf(factsTopo(), groups, nil, true)
	for app, want := range map[string]string{"refused": WhyDescribeDenied, "gone": WhyUnknown, "app": ""} {
		if got := c.streamsMembers(context.Background(), app, 1, nil, f).Why; got != want {
			t.Errorf("%s: why %q, want %q", app, got, want)
		}
	}
	v := streamMembersViewOf(streamsMembersOut{Why: WhyDescribeDenied})
	if v.Known || v.Why != WhyDescribeDenied || v.Items != nil {
		t.Errorf("view: %+v", v)
	}
	if streamMembersViewOf(streamsMembersOut{Known: true, Why: "x"}).Why != "" {
		t.Error("a known list says no reason")
	}
}

// A size that is unknown says why: the leader is on a broker whose sizes are kept from before its silence, the right
// of Describe is missing, or the collection does not know; the page and the list serve the strongest cause.
func TestStreamsWhyASizeIsUnknown(t *testing.T) {
	app := &streams.Application{Stores: []streams.Store{{Name: "s", Changelog: "app-store-changelog"}}}
	for name, tc := range map[string]struct {
		kept       []int32
		noDescribe bool
		want       string
	}{
		"kept":    {[]int32{2}, true, WhyBrokerSilent},
		"denied":  {nil, true, WhyDescribeDenied},
		"unknown": {nil, false, WhyUnknown},
	} {
		topo := whyTopo()
		topo.LogDirsKept = tc.kept
		f := streamsFactsOf(topo, nil, []string{"app-store-changelog"}, tc.noDescribe)
		storeWhy, total := streamsSizeWhy(app, f)
		if total != tc.want || storeWhy["app-store-changelog"] != tc.want {
			t.Errorf("%s: %v %q", name, storeWhy, total)
		}
		st := streams.StateOf(*app, f.Sizes, nil)
		v := streamStateViewOf(&st, total, storeWhy)
		if v.Total != nil || v.Why != tc.want || v.Stores[0].Bytes != nil || v.Stores[0].Why != tc.want {
			t.Errorf("%s: view %+v", name, v)
		}
	}
	topo := whyTopo()
	topo.ReplicaSizes = append(topo.ReplicaSizes, source.ReplicaSize{Topic: "app-store-changelog", Partition: 1, Broker: 2, Size: 5})
	f := streamsFactsOf(topo, nil, []string{"app-store-changelog"}, true)
	storeWhy, total := streamsSizeWhy(app, f)
	st := streams.StateOf(*app, f.Sizes, nil)
	if v := streamStateViewOf(&st, total, storeWhy); total != "" || v.Total == nil || v.Why != "" || v.Stores[0].Why != "" {
		t.Errorf("a known size says no reason: %+v", v)
	}
}
