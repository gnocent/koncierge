package source

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/kafkaclient"
)

// A broker set aside in a reading keeps what the last reading knew of its disks: its log
// directories and the size of its replicas are shown as they were, not replaced by the error
// that says it was not asked. A broker never read has only that error to show.
func TestAMuteBrokerKeepsItsLastLogDirs(t *testing.T) {
	old := []LogDir{{Broker: 1, Dir: "/d1", Total: 100, Usable: 40}, {Broker: 2, Dir: "/d2", Total: 100, Usable: 30}, {Broker: 2, Dir: "/d3", Total: 50, Usable: 5}}
	oldSizes := []ReplicaSize{{Topic: "a", Partition: 0, Broker: 1, Size: 10}, {Topic: "a", Partition: 0, Broker: 2, Size: 11}, {Topic: "b", Partition: 1, Broker: 2, Size: 12}}
	now := []LogDir{{Broker: 1, Dir: "/d1", Total: 100, Usable: 39}, {Broker: 2, Err: "silent in this cycle, set aside"}, {Broker: 3, Err: "silent in this cycle, set aside"}}
	nowSizes := []ReplicaSize{{Topic: "a", Partition: 0, Broker: 1, Size: 13}}

	dirs, sizes := keepMuted([]int32{2, 3}, old, now, oldSizes, nowSizes)
	wantDirs := []LogDir{{Broker: 1, Dir: "/d1", Total: 100, Usable: 39}, {Broker: 3, Err: "silent in this cycle, set aside"},
		{Broker: 2, Dir: "/d2", Total: 100, Usable: 30}, {Broker: 2, Dir: "/d3", Total: 50, Usable: 5}}
	if !sameSet(dirs, wantDirs) {
		t.Errorf("log dirs %+v, want %+v", dirs, wantDirs)
	}
	wantSizes := []ReplicaSize{{Topic: "a", Partition: 0, Broker: 1, Size: 13}, {Topic: "a", Partition: 0, Broker: 2, Size: 11}, {Topic: "b", Partition: 1, Broker: 2, Size: 12}}
	if !sameSet(sizes, wantSizes) {
		t.Errorf("sizes %+v, want %+v", sizes, wantSizes)
	}

	// Nobody is set aside: what was read is what is kept.
	dirs, sizes = keepMuted(nil, old, now, oldSizes, nowSizes)
	if !reflect.DeepEqual(dirs, now) || !reflect.DeepEqual(sizes, nowSizes) {
		t.Errorf("nobody set aside: %+v %+v", dirs, sizes)
	}
}

func sameSet[T any](got, want []T) bool {
	if len(got) != len(want) {
		return false
	}
	for _, w := range want {
		found := false
		for _, g := range got {
			found = found || reflect.DeepEqual(g, w)
		}
		if !found {
			return false
		}
	}
	return true
}

// The same through a whole reading: a broker that stops answering DescribeLogDirs after a
// reading that had its disks shows the same disks in the next one, and the absence is said.
func TestAMuteBrokerShowsItsLastLogDirsInTheNextReading(t *testing.T) {
	slowTest(t)
	fc, k := onFake(t, KafkaOptions{}, kfake.NumBrokers(3), kfake.SeedTopics(3, "a", "b"))
	first, err := k.Topology(kafkaclient.Cycle(context.Background())) // a cycle, as the collector opens
	if err != nil {
		t.Fatal(err)
	}
	of := func(t *Topology) (dirs []LogDir, sizes []ReplicaSize) {
		for _, d := range t.LogDirs {
			if d.Broker == muteNode {
				dirs = append(dirs, d)
			}
		}
		for _, s := range t.ReplicaSizes {
			if s.Broker == muteNode {
				sizes = append(sizes, s)
			}
		}
		return dirs, sizes
	}
	dirs, sizes := of(first)
	if len(dirs) == 0 || dirs[0].Err != "" || len(sizes) == 0 {
		t.Fatalf("before the silence: %+v %+v", dirs, sizes)
	}
	mute(t, fc, kmsg.DescribeLogDirs, always)
	k.mu.Lock()
	k.logDirsAt = time.Time{} // the log dirs are due again
	k.mu.Unlock()
	topo, err := k.Topology(kafkaclient.Cycle(context.Background()))
	if err != nil {
		t.Fatal(err)
	}
	gotDirs, gotSizes := of(topo)
	if !reflect.DeepEqual(gotDirs, dirs) || !reflect.DeepEqual(gotSizes, sizes) {
		t.Errorf("the silent broker shows %+v %+v, it last said %+v %+v", gotDirs, gotSizes, dirs, sizes)
	}
	if joined := strings.Join(topo.Errors, "|"); !strings.Contains(joined, fmt.Sprintf("log dirs of broker %d", muteNode)) {
		t.Errorf("the absence is not said: %v", topo.Errors)
	}
}

// A broker whose disks were kept for want of an answer shows them as they were only while it
// stays silent: at the first reading in which it answers again, its log dirs are read at once,
// without waiting for the interval, and only its own; while it is silent, and once it has been
// read, no reading asks any broker for its log dirs before the interval.
func TestTheLogDirsOfABrokerThatAnswersAgainAreReadAtOnce(t *testing.T) {
	slowTest(t)
	fc, k := onFake(t, KafkaOptions{LogDirInterval: time.Hour}, kfake.NumBrokers(3), kfake.SeedTopics(3, "a", "b"))
	var silent atomic.Bool
	var asked [3]atomic.Int32                 // DescribeLogDirs received, by broker
	var release atomic.Pointer[chan struct{}] // closed when the silence ends
	hold := func() {
		ch := make(chan struct{})
		release.Store(&ch)
		silent.Store(true)
	}
	free := func() {
		silent.Store(false)
		close(*release.Load())
	}
	fc.ControlKey(int16(kmsg.DescribeLogDirs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		node := fc.CurrentNode()
		asked[node].Add(1)
		if node == muteNode && silent.Load() {
			ch := *release.Load()
			fc.SleepControl(func() { <-ch })
			return nil, fmt.Errorf("muted"), true
		}
		return nil, nil, false
	})
	t.Cleanup(func() {
		if silent.Load() {
			free()
		}
	})
	cycle := func() *Topology {
		t.Helper()
		topo, err := k.Topology(kafkaclient.Cycle(context.Background()))
		if err != nil {
			t.Fatal(err)
		}
		return topo
	}
	sizeOf := func(topo *Topology) (total int64) {
		for _, s := range topo.ReplicaSizes {
			if s.Broker == muteNode {
				total += s.Size
			}
		}
		return total
	}
	before := sizeOf(cycle())

	// The disks change while the broker is silent: its figures are those of before.
	cl, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...))
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	for p := range 3 {
		if err := cl.ProduceSync(context.Background(), &kgo.Record{Topic: "a", Partition: int32(p), Value: []byte(strings.Repeat("x", 1000))}).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	hold()
	k.mu.Lock()
	k.logDirsAt = time.Time{}
	k.mu.Unlock()
	if kept := sizeOf(cycle()); kept != before {
		t.Fatalf("the silent broker shows %d bytes, it last said %d", kept, before)
	}

	// It answers again: the next reading, not due, reads its log dirs and nobody else's.
	free()
	n0, n2 := asked[0].Load(), asked[2].Load()
	topo := cycle()
	if got := sizeOf(topo); got <= before {
		t.Errorf("after its return the broker shows %d bytes, as it did before the silence (%d)", got, before)
	}
	for _, d := range topo.LogDirs {
		if d.Broker == muteNode && d.Err != "" {
			t.Errorf("a log dir of the broker still carries an error: %+v", d)
		}
	}
	if joined := strings.Join(topo.Errors, "|"); strings.Contains(joined, fmt.Sprintf("log dirs of broker %d", muteNode)) {
		t.Errorf("the absence is still said: %v", topo.Errors)
	}
	if asked[0].Load() != n0 || asked[2].Load() != n2 {
		t.Errorf("the other brokers were asked for their log dirs again (%d, %d)", asked[0].Load()-n0, asked[2].Load()-n2)
	}

	// Read once, it is not read again before the interval.
	n := [3]int32{asked[0].Load(), asked[1].Load(), asked[2].Load()}
	cycle()
	if got := [3]int32{asked[0].Load(), asked[1].Load(), asked[2].Load()}; got != n {
		t.Errorf("log dirs asked in a reading that is not due: %v then %v", n, got)
	}
}

// While a broker stays silent, the readings that are not due do not ask for log dirs at all.
func TestASilentBrokerCostsNoLogDirsReadBeforeTheInterval(t *testing.T) {
	slowTest(t)
	fc, k := onFake(t, KafkaOptions{LogDirInterval: time.Hour}, kfake.NumBrokers(3), kfake.SeedTopics(3, "a", "b"))
	var silent atomic.Bool
	var asked atomic.Int32
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	// A silent broker says nothing to anything: the groups step finds it so before the log dirs.
	for _, key := range []kmsg.Key{kmsg.DescribeLogDirs, kmsg.ListGroups} {
		fc.ControlKey(int16(key), func(req kmsg.Request) (kmsg.Response, error, bool) {
			fc.KeepControl()
			if key == kmsg.DescribeLogDirs {
				asked.Add(1)
			}
			if fc.CurrentNode() == muteNode && silent.Load() {
				fc.SleepControl(func() { <-release })
				return nil, fmt.Errorf("muted"), true
			}
			return nil, nil, false
		})
	}
	cycle := func() {
		t.Helper()
		if _, err := k.Topology(kafkaclient.Cycle(context.Background())); err != nil {
			t.Fatal(err)
		}
	}
	cycle()
	silent.Store(true)
	k.mu.Lock()
	k.logDirsAt = time.Time{}
	k.mu.Unlock()
	cycle() // due: the broker is found silent, its disks are kept
	n := asked.Load()
	cycle() // not due, the broker still silent
	if got := asked.Load(); got != n {
		t.Errorf("%d DescribeLogDirs asked in a reading that is not due, with a broker silent", got-n)
	}
}
