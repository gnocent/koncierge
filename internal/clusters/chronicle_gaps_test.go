package clusters

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/chronicle"
	"koncierge/internal/store"
)

func TestChronicleGapsAreReadWhateverTheObject(t *testing.T) {
	h := &wholeHistory{events: []store.Event{
		{ID: 1, TsLo: 10, TsHi: 50, Type: store.EvCollectionGap},
		{ID: 2, TsLo: 60, TsHi: 60, Type: store.EvCaptureFailed},
		{ID: 3, TsLo: 70, TsHi: 80, Type: store.EvMetadataLogGap, Subject: store.MetaLogSubject},
		{ID: 4, TsLo: 90, TsHi: 90, Type: store.EvConnectGap, Subject: "main"},
		{ID: 5, TsLo: 90, TsHi: 90, Type: store.EvTopicConfigChanged, Subject: "orders"},
		{ID: 6, TsLo: 900, TsHi: 900, Type: store.EvCollectionGap}, // out of the window
	}}
	res, err := readChronicleGaps(context.Background(), h, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 4 || res.Partial || res.Items[0].ID != 4 || res.Items[3].ID != 1 || res.Items[0].Relation != RelGap {
		t.Errorf("gaps: %+v", res)
	}
}

func TestChronicleGapsSayWhenThereAreMoreThanKept(t *testing.T) {
	h := &wholeHistory{}
	for i := 0; i < chronicleEventsMax+3; i++ {
		h.events = append(h.events, store.Event{ID: int64(i), TsLo: 1, TsHi: 1, Type: store.EvCaptureFailed})
	}
	res, _ := readChronicleGaps(context.Background(), h, 0, 10)
	if !res.Partial || len(res.Items) != chronicleEventsMax {
		t.Errorf("partial=%v n=%d", res.Partial, len(res.Items))
	}
}

// Review 11: a hole that began in the window and ended after it is read (by overlap), and what was seen at its end, which began
// in the window, is told with it; a hole that began after the window is not.
func TestChronicleGapThatCoversTheEndOfTheWindowIsReadWithWhatItHides(t *testing.T) {
	h := &wholeHistory{events: []store.Event{
		{ID: 1, TsLo: 1000, TsHi: 1100, Type: store.EvCollectionGap},
		{ID: 2, TsLo: 1000, TsHi: 1100, Type: store.EvTopicConfigChanged, Subject: "orders"}, // seen when the collection came back
		{ID: 3, TsLo: 1200, TsHi: 1300, Type: store.EvCollectionGap},                         // after the window
	}}
	res, err := readChronicleGaps(context.Background(), h, 0, 1030)
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != 1 {
		t.Fatalf("gaps: %+v %v", res, err)
	}
	d := chronicleDeps{Hist: h, Others: fakeOthers{}, Cluster: "c1", Interval: time.Millisecond, SeenUntil: 5000}
	ans, err := buildChronicle(context.Background(), d, chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}, false, 0, 1030, false)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range ans.Items {
		if it.Source == "event" || it.Source == "gap" {
			got = append(got, refKey(it.Ref))
		}
	}
	if len(got) != 2 {
		t.Errorf("the hole and the change that it hides: %v", got)
	}
}
