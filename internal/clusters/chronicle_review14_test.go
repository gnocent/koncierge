package clusters

import (
	"context"
	"testing"

	"koncierge/internal/chronicle"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

type connectEpisodes struct{ fakeOthers }

func (connectEpisodes) EpisodesBetween(context.Context, []string, int64, int64) ([]store.Episode, error) {
	return []store.Episode{{ID: 1, Subject: "a"}, {ID: 2, Subject: "connect-sink"}, {ID: 3, Subject: "main/sink"}}, nil
}

// Review 14 (arbitrage 5): a connector is tied to the topics it reads or writes and to its consumer group; a group to the
// connector it is the consumer group of. What is told on them is told with their relation.
func TestChronicleNeighboursOfAConnectorAndAGroup(t *testing.T) {
	topo := &source.Topology{
		Topics: []source.Topic{{Name: "a"}, {Name: "b"}},
		Groups: []source.Group{{Name: "connect-sink"}, {Name: "other"}},
	}
	d := chronicleDeps{Others: connectEpisodes{}, Topo: topo, Cluster: "c1", Connectors: map[string][]string{"main/sink": {"a", "b"}, "main/else": {"b"}}}
	rel := func(self chronicle.Object, ref int64) chronicle.Near {
		ans, err := buildChronicle(context.Background(), d, self, true, 0, 100, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range ans.Items {
			if it.Source == "episode" && it.Ref == ref {
				return chronicle.Near{Object: it.Object, Relation: it.Relation}
			}
		}
		return chronicle.Near{}
	}
	conn := chronicle.Object{Kind: chronicle.KindConnector, Name: "main/sink"}
	if got, want := rel(conn, 1), (chronicle.Near{Object: chronicle.Object{Kind: chronicle.KindTopic, Name: "a"}, Relation: relTiedTo}); got != want {
		t.Errorf("a topic of the connector: %+v, want %+v", got, want)
	}
	if got, want := rel(conn, 2), (chronicle.Near{Object: chronicle.Object{Kind: chronicle.KindGroup, Name: "connect-sink"}, Relation: relTiedTo}); got != want {
		t.Errorf("the group of the connector: %+v, want %+v", got, want)
	}
	grp := chronicle.Object{Kind: chronicle.KindGroup, Name: "connect-sink"}
	if got, want := rel(grp, 3), (chronicle.Near{Object: conn, Relation: relTiedTo}); got != want {
		t.Errorf("the connector of the group: %+v, want %+v", got, want)
	}
	if got := rel(chronicle.Object{Kind: chronicle.KindGroup, Name: "other"}, 3); got.Kind != "" {
		t.Errorf("a group that no connector consumes with has no connector: %+v", got)
	}
}

// Review 10 (D4a): a connector whose configuration sets consumer.override.group.id is tied to that group, not to connect-<name>.
func TestConnectLinksHonourTheGroupOfTheConfiguration(t *testing.T) {
	topo := &source.Topology{Groups: []source.Group{{Name: "connect-sink"}, {Name: "mine"}}}
	conns := map[string][]string{"main/sink": {"a"}}
	groups := map[string]string{"main/sink": "mine"}
	conn := chronicle.Object{Kind: chronicle.KindConnector, Name: "main/sink"}
	var got []string
	for _, n := range connectLinks(topo, conn, conns, groups) {
		if n.Kind == chronicle.KindGroup {
			got = append(got, n.Name)
		}
	}
	if len(got) != 1 || got[0] != "mine" {
		t.Errorf("groups of the connector: %v", got)
	}
	if n := connectLinks(topo, chronicle.Object{Kind: chronicle.KindGroup, Name: "connect-sink"}, conns, groups); len(n) != 0 {
		t.Errorf("the default group is not the connector's: %+v", n)
	}
	if n := connectLinks(topo, chronicle.Object{Kind: chronicle.KindGroup, Name: "mine"}, conns, groups); len(n) != 1 || n[0].Name != "main/sink" {
		t.Errorf("the group of the configuration: %+v", n)
	}
}
