package clusters

import (
	"reflect"
	"testing"

	"koncierge/internal/store"
)

func TestAwayOfRequestOnlyForARemovalOfLeaders(t *testing.T) {
	away := []byte(`{"kind":"placement.leaders","away":[3,1]}`)
	if got := awayOfRequest(actLeaders, away); !reflect.DeepEqual(got, []int32{3, 1}) {
		t.Errorf("removal: %v", got)
	}
	for name, c := range map[string]struct {
		kind string
		req  []byte
	}{
		"election":   {actLeaders, []byte(`{"kind":"placement.leaders"}`)},
		"other kind": {actRebalance, away},
		"not json":   {actLeaders, []byte(`x`)},
		"none":       {actLeaders, nil},
	} {
		if got := awayOfRequest(c.kind, c.req); len(got) != 0 {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestEntriesAboutARemovalRequestNameTheBrokers(t *testing.T) {
	a := store.Approval{Kind: actLeaders, Request: []byte(`{"away":[2]}`)}
	if got := withAway(a, map[string]any{"id": 1})["away"]; !reflect.DeepEqual(got, []int32{2}) {
		t.Errorf("away = %v", got)
	}
	b := store.Approval{Kind: actLeaders, Request: []byte(`{}`)}
	if _, ok := withAway(b, map[string]any{"id": 1})["away"]; ok {
		t.Error("an election names no brokers")
	}
}
