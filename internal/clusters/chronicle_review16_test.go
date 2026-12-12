package clusters

import (
	"context"
	"testing"

	"koncierge/internal/chronicle"
	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

type homonymEpisodes struct{ fakeOthers }

func (homonymEpisodes) EpisodesBetween(context.Context, []string, int64, int64) ([]store.Episode, error) {
	return []store.Episode{
		{ID: 1, Kind: diag.KindGroupStuck, Items: []string{"orders"}}, // the group orders
		{ID: 2, Kind: diag.KindNoReader, Items: []string{"orders"}},   // the topic orders
		{ID: 3, Kind: diag.KindConnectorFailed, Subject: "orders"},    // a connector named orders is no topic
		{ID: 4, Kind: diag.KindBrokerLost, Subject: "orders"},         // nor a broker
	}, nil
}

// Review 16: an episode is told on the object of its kind, never on a namesake of another kind. The items of a group alert are
// groups, those of a topic alert are topics.
func TestChronicleAnEpisodeGoesToTheObjectOfItsKind(t *testing.T) {
	topo := &source.Topology{Topics: []source.Topic{{Name: "orders"}}, Groups: []source.Group{{Name: "orders"}}}
	d := chronicleDeps{Others: homonymEpisodes{}, Topo: topo, Cluster: "c1"}
	seen := func(self chronicle.Object) map[int64]bool {
		ans, err := buildChronicle(context.Background(), d, self, false, 0, 100, false)
		if err != nil {
			t.Fatal(err)
		}
		out := map[int64]bool{}
		for _, it := range ans.Items {
			if it.Source == "episode" {
				out[it.Ref] = true
			}
		}
		return out
	}
	if got := seen(chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}); !got[2] || got[1] || got[3] || got[4] {
		t.Errorf("topic orders: %v, want only 2", got)
	}
	if got := seen(chronicle.Object{Kind: chronicle.KindGroup, Name: "orders"}); !got[1] || got[2] || got[3] || got[4] {
		t.Errorf("group orders: %v, want only 1", got)
	}
}
