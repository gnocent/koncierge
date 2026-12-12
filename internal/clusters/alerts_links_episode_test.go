package clusters

import (
	"testing"

	"koncierge/internal/store"
)

// A linked alert of the first episode of a root is not shown under the root that came back in another episode: its root is over.
func TestLinkedOfAnotherEpisodeOfTheRootSaysItEnded(t *testing.T) {
	root := alertView{Alert: store.Alert{Cluster: "c", ID: "rack_lost:dc-b", Kind: "rack_lost"}, Episode: &alertEpisodeOut{ID: 8}}
	old := alertView{Alert: store.Alert{Cluster: "c", ID: "growing_lag", Kind: "growing_lag", Link: store.AlertLink{Root: "rack_lost:dc-b", Episode: 5}}}
	same := alertView{Alert: store.Alert{Cluster: "c", ID: "lag2", Kind: "growing_lag", Link: store.AlertLink{Root: "rack_lost:dc-b", Episode: 8}}}
	out := []alertView{root, old, same}
	withLinks(out)
	if out[1].LinkOut == nil || !out[1].LinkOut.Ended {
		t.Errorf("the first episode is over: %+v", out[1].LinkOut)
	}
	if out[2].LinkOut == nil || out[2].LinkOut.Ended {
		t.Errorf("same episode: %+v", out[2].LinkOut)
	}
	if len(out[0].Linked) != 1 || out[0].Linked[0].Alert != "lag2" {
		t.Errorf("linked: %+v", out[0].Linked)
	}
}
