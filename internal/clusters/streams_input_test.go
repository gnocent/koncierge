package clusters

import (
	"context"
	"errors"
	"testing"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

func factsTopo() *source.Topology {
	return &source.Topology{
		Topics: []source.Topic{
			{Name: "app-store-changelog", ID: "id1", CleanupPolicy: "compact", Partitions: []source.Partition{
				{ID: 0, Leader: 1, Replicas: []int32{1, 2, 3}}, {ID: 1, Leader: 2, Replicas: []int32{2}}}},
			{Name: "other", Partitions: []source.Partition{{ID: 0, Leader: 1}}},
		},
		Groups: []source.Group{
			{Name: "app", Members: []source.Member{{ID: "m1", ClientID: "app-ab-StreamThread-1-consumer", ClientHost: "/10.0.0.1",
				Assigned: map[string][]int32{"app-store-changelog": {0}}}}},
			{Name: "refused", Undescribed: true},
		},
		ReplicaSizes: []source.ReplicaSize{
			{Topic: "app-store-changelog", Partition: 0, Broker: 1, Size: 100},
			{Topic: "app-store-changelog", Partition: 0, Broker: 2, Size: 90}, // a follower, not the leader
			{Topic: "other", Partition: 0, Broker: 1, Size: 5},
		},
	}
}

func TestStreamsInputFacts(t *testing.T) {
	f := streamsFactsOf(factsTopo(), []string{"app", "refused", "gone"}, []string{"app-store-changelog"}, true)
	if got := f.Sizes["app-store-changelog"]; len(got) != 2 || got[0] != 100 || got[1] != -1 {
		t.Fatalf("sizes: leader only, -1 for a size not read: %v", got)
	}
	if _, ok := f.Sizes["other"]; ok {
		t.Fatal("a topic not asked for is not read")
	}
	if len(f.Members["app"]) != 1 || f.Members["app"][0].Host != "/10.0.0.1" {
		t.Fatalf("members of a described group: %+v", f.Members)
	}
	if _, ok := f.Members["refused"]; ok || !f.Undescribed["refused"] {
		t.Fatal("a refused group has no members: they are unknown, not none")
	}
	if _, ok := f.Members["gone"]; ok || f.Undescribed["gone"] || f.Unread["gone"] {
		t.Fatal("a group absent from the reading is neither refused nor unread")
	}
	tf := f.Topics["app-store-changelog"]
	if tf.Replicas != 1 || tf.CleanupPolicy != "compact" || f.IDs["app-store-changelog"] != "id1" || !f.NoDescribe {
		t.Fatalf("topic facts: %+v %v", tf, f.IDs)
	}
}

func TestStreamsInputUnreadGroups(t *testing.T) {
	topo := factsTopo()
	topo.GroupsIncomplete = true
	f := streamsFactsOf(topo, []string{"app"}, nil, false)
	if _, ok := f.Members["app"]; ok || !f.Unread["app"] || !f.Incomplete {
		t.Fatalf("an incomplete reading leaves the groups unread: %+v", f)
	}
}

func TestStreamsInputBrokersOfTheOnlyCopy(t *testing.T) {
	f := streamsFactsOf(factsTopo(), nil, []string{"app-store-changelog"}, false)
	if got := f.Topics["app-store-changelog"].Brokers; len(got) != 1 || got[0] != 2 {
		t.Fatalf("the broker of the partition held once: %v", got)
	}
}

// describeRuling is a source that answers the rights question of the cluster alone, and counts the heavy question.
type describeRuling struct {
	source.Source
	ops          []string
	known        bool
	err          error
	heavy, light int
}

func (r *describeRuling) ClusterAuthorizedOperations(context.Context) ([]string, bool, error) {
	r.light++
	return r.ops, r.known, r.err
}

func (r *describeRuling) AuthorizedOperations(context.Context, []string) (*kafkaclient.AuthorizedOps, error) {
	r.heavy++
	return nil, nil
}

// Orphans are judged only when DescribeCluster says Describe (arbitration 9); an unknown right or a failure is not
// judged; the Metadata of every topic is never asked for it.
func TestStreamsNoDescribeAsksDescribeClusterOnly(t *testing.T) {
	for name, tc := range map[string]struct {
		r    *describeRuling
		want bool
	}{
		"described": {&describeRuling{ops: []string{"Describe"}, known: true}, false},
		"missing":   {&describeRuling{ops: []string{"DescribeConfigs"}, known: true}, true},
		"unknown":   {&describeRuling{}, true},
		"failed":    {&describeRuling{err: errors.New("timeout")}, true},
	} {
		c := &Cluster{src: tc.r}
		if got := c.noDescribeOnCluster(context.Background()); got != tc.want || tc.r.heavy != 0 || tc.r.light != 1 {
			t.Errorf("%s: %v, heavy %d light %d", name, got, tc.r.heavy, tc.r.light)
		}
	}
}

// A right not told or a failed reading is not judged, but it is not a denial: describe_denied is said only for rights known without Describe.
func TestStreamsDescribeDeniedOnlyWhenTheRightsAreKnown(t *testing.T) {
	for name, tc := range map[string]struct {
		r                 *describeRuling
		notJudged, denied bool
	}{
		"described": {&describeRuling{ops: []string{"Describe"}, known: true}, false, false},
		"missing":   {&describeRuling{ops: []string{"DescribeConfigs"}, known: true}, true, true},
		"unknown":   {&describeRuling{}, true, false},
		"failed":    {&describeRuling{err: errors.New("timeout")}, true, false},
	} {
		nj, d := (&Cluster{src: tc.r}).describeRights(context.Background())
		if nj != tc.notJudged || d != tc.denied {
			t.Errorf("%s: notJudged %v denied %v", name, nj, d)
		}
	}
}

// A journal that could not be read holds every repartition back: nothing is judged "not purged" on what was not seen.
func TestStreamsRegrownAnUnreadJournalJudgesNothing(t *testing.T) {
	if !streamsRegrown(nil, false, "a-repartition") {
		t.Error("an unread journal holds the topic back")
	}
	if streamsRegrown(map[string]bool{}, true, "a-repartition") || !streamsRegrown(map[string]bool{"a-repartition": true}, true, "a-repartition") {
		t.Error("a journal read holds back only the topics whose replicas changed")
	}
}
