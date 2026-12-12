package source

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/twmb/franz-go/pkg/kversion"
)

// What Forget gives back is what the constructor makes (one function, resetCaches, does both): every field of the
// source that is not its wiring is compared with a source just made, after readings and asks that have filled them.
func TestForgetPutsEveryCacheBackAsTheConstructorMadeIt(t *testing.T) {
	fc, k := featuresKafka(t, kversion.V4_4_0())
	topics, brokers := configsAsked(fc)
	ctx := context.Background()
	if _, err := k.Features(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	k.AskConfig("events")
	k.forget("a-topic-asked-after-a-change")
	k.RefreshConfigs()
	k.shareGroups = map[string]bool{"a-share-group": true} // what a reading of the groups keeps when there is one
	k.quorum.last, k.quorum.cycles = &Quorum{LeaderID: 1}, 3
	k.watch.seen = map[int32]Broker{7: {ID: 7}}

	wiring := map[string]bool{"cl": true, "opts": true, "reading": true, "mu": true, "reach": true, "probeFor": true}
	state := func(src *Kafka) map[string]string {
		v := reflect.ValueOf(src).Elem()
		out := map[string]string{}
		for i := range v.NumField() {
			if name := v.Type().Field(i).Name; !wiring[name] {
				out[name] = fmt.Sprintf("%+v", v.Field(i))
			}
		}
		return out
	}
	fresh := state(NewKafka(k.cl, k.opts))
	dirty := state(k)
	for _, name := range []string{"listed", "topicCfgAt", "topicCfg", "changedAt", "brokerCfgAt", "brokerCfg", "brokerReadAt", "logDirs", "shareGroups", "features", "quorum", "watch"} {
		if fresh[name] == dirty[name] { // a field that the readings above left alone proves nothing
			t.Fatalf("%s was not filled by the readings of the test: %s", name, fresh[name])
		}
	}

	k.Forget()
	for name, want := range fresh {
		if got := state(k)[name]; got != want {
			t.Errorf("%s after Forget: %s, a source just made has %s", name, got, want)
		}
	}

	// And the readings that follow ask again what the caches spared: every configuration of the topics and the brokers.
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	t0, b0 := topics.Load(), brokers.Load()
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	if topics.Load() != t0 || brokers.Load() != b0 {
		t.Fatalf("a reading right after another asked the configurations again")
	}
	k.Forget()
	topo, err := k.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if topics.Load() == t0 || brokers.Load() == b0 {
		t.Errorf("the reading after Forget did not ask the configurations again: topics %d, brokers %d", topics.Load()-t0, brokers.Load()-b0)
	}
	if topo.Features != nil {
		t.Errorf("the features survive Forget: %+v", topo.Features)
	}
}
