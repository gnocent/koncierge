package sim

import (
	"context"
	"errors"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/collector"
	"koncierge/internal/kafkaclient"

	"github.com/twmb/franz-go/pkg/kerr"
)

var _ collector.NewestAsker = (*Cluster)(nil)

func TestNewestOf(t *testing.T) {
	now := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	c := NewSpec(Spec{Topics: []TopicSpec{
		{Name: "t", Partitions: 6, RF: 3, RateMsgsPerSec: 60, Age: time.Hour, Even: true, Newest: map[int]NewestShape{
			1: {Ahead: 4 * time.Hour}, 2: {Ahead: -48 * time.Hour}, 3: {Empty: true}, 4: {Denied: true}}},
		{Name: "vide", Partitions: 1, RF: 3},
	}}, clock.NewManual(now))
	ctx := context.Background()
	got, err := c.NewestOf(ctx, map[string][]int32{"t": {0, 1, 2, 3, 4, 5, 9}, "vide": {0}, "autre": {0}})
	if err != nil {
		t.Fatal(err)
	}
	if d := now.UnixMilli() - got["t"][0].At; d < 0 || d > 5000 || got["t"][0].Offset <= 0 {
		t.Errorf("last message: %+v", got["t"][0])
	}
	if got["t"][1].At != now.Add(4*time.Hour).UnixMilli() || got["t"][2].At != now.Add(-48*time.Hour).UnixMilli() {
		t.Errorf("future, old: %+v %+v", got["t"][1], got["t"][2])
	}
	if got["t"][3] != (kafkaclient.Newest{At: -1, Offset: -1}) || got["vide"][0].At != -1 {
		t.Errorf("empty: %+v %+v", got["t"][3], got["vide"][0])
	}
	if !got["t"][4].Denied {
		t.Error("denied partition not said denied")
	}
	if _, ok := got["t"][9]; ok || got["autre"] != nil {
		t.Error("unknown answered")
	}
	if !c.SetNewest("t", 5, NewestShape{Denied: true}) || c.SetNewest("t", 99, NewestShape{}) {
		t.Error("SetNewest")
	}
	got, _ = c.NewestOf(ctx, map[string][]int32{"t": {5}})
	if !got["t"][5].Denied {
		t.Error("denied by SetNewest not said denied")
	}
}

// The preset topics32 builds, and says what its plan says of the largest timestamps.
func TestTopics32Preset(t *testing.T) {
	now := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	c, err := New("topics32", clock.NewManual(now))
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.NewestOf(context.Background(), map[string][]int32{Topics32Future: {2, 3}, "capteurs.iot": {0, 7}, "essais.vide": {0}, Topics32Denied: {0, 1}, "journal.audit": {0}})
	if err != nil {
		t.Fatal(err)
	}
	if got[Topics32Future][3].At < now.Add(3*365*24*time.Hour).UnixMilli() || got[Topics32Future][2].At > now.UnixMilli() {
		t.Errorf("paiements: %+v", got[Topics32Future])
	}
	if got["capteurs.iot"][0].At != got["capteurs.iot"][7].At || got["essais.vide"][0].At != -1 || !got[Topics32Denied][0].Denied || !got[Topics32Denied][1].Denied || got["journal.audit"][0].At >= now.UnixMilli() {
		t.Errorf("others: %+v", got)
	}
}

// A topic that lost Describe is marked in the topology, with no partition, and Topic() answers as Kafka does.
func TestUndescribableTopic(t *testing.T) {
	c, err := New("topics32", clock.NewManual(time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	topo, err := c.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if tp := topo.Topic(Topics32Undescribable); tp == nil || !tp.Undescribable || tp.Err != "undescribable" || len(tp.Partitions) != 0 {
		t.Errorf("topology: %+v", tp)
	}
	if tp, err := c.Topic(context.Background(), Topics32Undescribable); tp != nil || !errors.Is(err, kerr.TopicAuthorizationFailed) {
		t.Errorf("Topic: %+v, %v", tp, err)
	}
	if tp, err := c.Topic(context.Background(), "archive-2023"); err != nil || tp == nil || tp.Undescribable {
		t.Errorf("another: %+v, %v", tp, err)
	}
}
