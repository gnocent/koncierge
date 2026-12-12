package clusters

import (
	"encoding/json"
	"testing"

	"koncierge/internal/series"
	"koncierge/internal/streams"
)

func lagApp() *streams.Application {
	return &streams.Application{
		Subtopologies: []streams.Subtopology{{Index: 0}, {Index: 1, Reads: "a-r-repartition"}},
		Sources:       []streams.Source{{Topic: "in1"}, {Topic: "in2"}},
	}
}

func TestStreamsSubLagsRisingNeedsAThousandAndTheDoubleOfTheStart(t *testing.T) {
	h := int64(3600)
	lags := map[string]map[int64]int64{
		"in1":             {0: 100, h: 800, 2 * h: 1500},
		"in2":             {0: 100, h: 100, 2 * h: 100},
		"a-r-repartition": {0: 5000, h: 5100, 2 * h: 5200},
	}
	got := streamsSubLagsFrom(lagApp(), lags)
	if !got[0].Known || got[0].First != 200 || got[0].Now != 1600 || !got[0].Rising || len(got[0].Points) != 3 {
		t.Fatalf("sub-topology 0 (the sum of its two sources): %+v", got[0])
	}
	if got[1].Rising {
		t.Fatalf("5000 to 5200 is not double: %+v", got[1])
	}
	if streamsRising(0, 999) || !streamsRising(0, 1000) || streamsRising(600, 1100) {
		t.Fatal("the rule is: at least 1000 and at least double the start")
	}
}

func TestStreamsSubLagsAHoleIsNotZeroAndNoLagIsUnknown(t *testing.T) {
	lags := map[string]map[int64]int64{"in1": {0: 10, 3600: 20}, "in2": {0: 5}}
	got := streamsSubLagsFrom(lagApp(), lags)
	if len(got[0].Points) != 1 || got[0].Points[0].Lag != 15 || got[0].Rising {
		t.Fatalf("a date where one source has no lag is left out: %+v", got[0])
	}
	if got[1].Known || len(got[1].Points) != 0 {
		t.Fatalf("a sub-topology with no lag at all is unknown, never 0: %+v", got[1])
	}
}

func TestStreamsLagHourIsTheLastHourAtTheGrainCollected(t *testing.T) {
	now := int64(1_000_000)
	// 5-minute grain over two hours; in2 misses the date now-600; the date now-3600 is outside the hour.
	in1, in2 := map[int64]int64{}, map[int64]int64{}
	for k := int64(0); k <= 24; k++ {
		t := now - k*300
		in1[t] = k
		if t != now-600 {
			in2[t] = 100
		}
	}
	lags := map[string]map[int64]int64{"in1": in1, "in2": in2}
	got := streamsLagHourFrom(lagApp(), lags, now)
	// dates now-3300 .. now every 300 s, now-600 left out: 12 dates less 1
	if len(got) != 11 || got[0] != 11+100 || got[len(got)-1] != 100 {
		t.Fatalf("last hour at the grain collected, a hole left out: %v", got)
	}
	if streamsLagHourFrom(lagApp(), map[string]map[int64]int64{"in1": {now: 1}, "in2": {now: 1}}, now) != nil {
		t.Fatal("under two points: nil")
	}
	if streamsLagHourFrom(lagApp(), nil, now) != nil {
		t.Fatal("no lag: nil")
	}
}

func TestStreamsLagsAgedKnowsNothingOfTheNowOfAStaleCurve(t *testing.T) {
	const now = int64(10_000_000)
	mk := func(age int64) []streamsSubLag {
		return []streamsSubLag{{Known: true, Points: []streamsLagPoint{{At: now - age, Lag: 5000}}, First: 100, Now: 5000, Rising: true}}
	}
	fresh := mk(streamsLagStaleMs)
	streamsLagsAged(fresh, now)
	if !fresh[0].NowKnown || fresh[0].Now != 5000 || !fresh[0].Rising {
		t.Fatalf("two steps old is still now: %+v", fresh[0])
	}
	stale := mk(streamsLagStaleMs + 1)
	streamsLagsAged(stale, now)
	if stale[0].NowKnown || stale[0].Now != 0 || stale[0].Rising || !stale[0].Known || len(stale[0].Points) != 1 {
		t.Fatalf("older than two steps: now unknown, curve kept: %+v", stale[0])
	}
}

// The blocks of the lags are walked once for all the applications, and each goes to its own.
func TestStreamsLagsReadWalksTheBlocksOnceForAllTheApplications(t *testing.T) {
	apps := []streams.Application{{Name: "orders"}, {Name: "orders-enricher"}, {Name: "billing"}}
	walks := 0
	got := streamsLagsRead(func(f func(string, series.Block)) {
		walks++
		f("orders|in", series.Block{})
		f("orders-enricher|in2", series.Block{})
		f("other|in", series.Block{})
	}, apps, 0)
	if walks != 1 || len(got["orders"]) != 1 || got["orders"]["in"] == nil || got["orders-enricher"]["in2"] == nil || len(got["billing"]) != 0 || len(got) != 2 {
		t.Fatalf("%d walks: %v", walks, got)
	}
}

// Only the series of the topics the sub-topologies read are asked for, and none without application.
func TestStreamsLagKeysAreTheExactSeriesRead(t *testing.T) {
	apps := []streams.Application{{Name: "a", Subtopologies: []streams.Subtopology{{Index: 0}, {Index: 1, Reads: "a-rep"}}, Sources: []streams.Source{{Topic: "in"}, {Topic: "in2"}}}}
	got := streamsLagKeys(apps)
	if len(got) != 3 || got[0] != "a|in" || got[1] != "a|in2" || got[2] != "a|a-rep" {
		t.Fatalf("%v", got)
	}
	if len(streamsLagKeys(nil)) != 0 {
		t.Fatal("no application, no key")
	}
}

// W1/W2: each sub-topology is served with `rising` and `now_known`, and a curve not read now is never said rising: the
// screen takes the judgement of the server and does not make its own.
func TestStreamsEverySubLagIsServedRisingAndNowKnownAndNeverRisingUnlessKnownNow(t *testing.T) {
	const h = int64(3600)
	now := 10 * h * 1000
	lags := map[string]map[int64]int64{
		"in1":             {8 * h: 100, 9 * h: 800, 10 * h: 1500},
		"in2":             {8 * h: 0, 9 * h: 0, 10 * h: 0},
		"a-r-repartition": {0: 100, h: 900, 2 * h: 5000}, // rises, but the last point is 8 hours old
	}
	subs := streamsSubLagsFrom(lagApp(), lags)
	streamsLagsAged(subs, now)
	raw, err := json.Marshal(subs)
	if err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(raw, &got); err != nil || len(got) != 2 {
		t.Fatalf("%v %s", err, raw)
	}
	for i, s := range got {
		if _, ok := s["rising"].(bool); !ok {
			t.Errorf("sub-topology %d serves no rising: %v", i, s)
		}
		if _, ok := s["now_known"].(bool); !ok {
			t.Errorf("sub-topology %d serves no now_known: %v", i, s)
		}
		if s["now_known"] == false && s["rising"] == true {
			t.Errorf("sub-topology %d is said rising and not known now: %v", i, s)
		}
	}
	if got[0]["now_known"] != true || got[0]["rising"] != true {
		t.Errorf("the curve read now that rises: %v", got[0])
	}
	if got[1]["now_known"] != false || got[1]["rising"] != false {
		t.Errorf("the curve that stopped: %v", got[1])
	}
}
