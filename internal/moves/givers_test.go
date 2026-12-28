package moves

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

func TestDiskAfter(t *testing.T) {
	item := func(p int32, state string, before, after []int32) store.MoveItem {
		return store.MoveItem{Topic: "t", Partition: p, Before: before, After: after, Bytes: 100, State: state}
	}
	size := func(p, broker int32, n int64) source.ReplicaSize {
		return source.ReplicaSize{Topic: "t", Partition: p, Broker: broker, Size: n}
	}
	topo := &source.Topology{
		Brokers: []source.Broker{{ID: 1, Host: "a", Rack: "r1"}, {ID: 2, Host: "b", Rack: "r2"}, {ID: 3, Host: "c"}},
		LogDirs: []source.LogDir{{Broker: 1, Total: 1000, Usable: 600}, {Broker: 2, Total: 500, Usable: 400},
			{Broker: 2, Total: 500, Usable: 500}, {Broker: 3, Total: 500, Usable: 500}, {Broker: 3, Err: "x"}},
		ReplicaSizes: []source.ReplicaSize{size(0, 1, 100), size(0, 2, 30), size(1, 1, 100), size(3, 1, 100)},
		Topics:       []source.Topic{{Name: "t", Partitions: []source.Partition{{ID: 0, Leader: 1}}}},
	}
	in := ReceiversInput{Items: []store.MoveItem{
		item(0, store.ItemMoving, []int32{1}, []int32{2}),  // 30 of 100 arrived
		item(1, store.ItemPending, []int32{1}, []int32{2}), // nothing yet
		item(2, store.ItemDone, []int32{1}, []int32{2}),    // gone from the sizes of 1
		item(3, store.ItemFailed, []int32{1}, []int32{3}),
	}, Topo: topo}
	got := GiversOf(in)
	if len(got) != 1 {
		t.Fatalf("givers: %+v", got)
	}
	g := got[0]
	if g.Partitions != 4 || g.Done != 1 || g.Bytes != 300 || g.ServeBytes != 70 || g.Rack != "r1" || *g.Disk != (Disk{Used: 400, Total: 1000, After: 200}) {
		t.Errorf("giver: %+v, disk %+v", g, g.Disk)
	}
	for _, r := range ReceiversOf(in) {
		switch {
		case r.Broker == 2 && (r.Disk == nil || *r.Disk != (Disk{Used: 100, Total: 1000, After: 270})):
			t.Errorf("receiver 2: %+v", r.Disk)
		case r.Broker == 3 && r.Disk != nil:
			t.Errorf("an unread directory: %+v", r.Disk)
		}
	}
}

func TestSlowHost(t *testing.T) {
	r := func(id int32, host, pace string, rate float64) Receiver {
		return Receiver{Broker: id, Host: host, Pace: pace, Rate: rate}
	}
	got := SlowHostOf([]Receiver{r(1, "a", PaceSlow, 2), r(2, "a", PaceSlow, 4), r(3, "b", PaceCapped, 10)})
	if got == nil || got.Host != "a" || len(got.Brokers) != 2 || got.Rate != 3 {
		t.Errorf("slow host: %+v", got)
	}
	for name, rs := range map[string][]Receiver{
		"two machines":   {r(1, "a", PaceSlow, 2), r(2, "b", PaceSlow, 2), r(3, "c", PaceCapped, 10)},
		"none capped":    {r(1, "a", PaceSlow, 2), r(3, "b", PaceFree, 7)},
		"capped on same": {r(1, "a", PaceSlow, 2), r(2, "a", PaceCapped, 10)},
		"none slow":      {r(3, "b", PaceCapped, 10)},
	} {
		if got := SlowHostOf(rs); got != nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestFasterIsTheNextNotch(t *testing.T) {
	const mib = int64(1 << 20)
	now := time.UnixMilli(1_000_000)
	job := store.MoveJob{State: store.MoveRunning, Rate: 20 * mib}
	rs := []Receiver{
		{Broker: 1, Moving: 1, TotalBytes: 5000 * mib, Rate: float64(20 * mib), Pace: PaceCapped, EndMs: now.UnixMilli() + 250_000},
		{Broker: 2, Moving: 1, TotalBytes: 100 * mib, Rate: float64(10 * mib), Pace: PaceSlow, EndMs: now.UnixMilli() + 10_000},
	}
	got := FasterOf(rs, job, 500, now)
	if got == nil || *got != (Faster{Rate: 25 * mib, Broker: 1, EndMs: now.UnixMilli() + 200_000}) {
		t.Errorf("faster: %+v", got)
	}
	if got := FasterOf(rs, job, 22, now); got == nil || got.Rate != 22*mib {
		t.Errorf("up to the guardrail: %+v", got)
	}
	if got := FasterOf(rs, job, 20, now); got != nil {
		t.Errorf("guardrail reached: %+v", got)
	}
	paused := job
	paused.State = store.MovePaused
	if got := FasterOf(rs, paused, 500, now); got != nil {
		t.Errorf("paused: %+v", got)
	}
	rs[1].EndMs = now.UnixMilli() + 900_000
	if got := FasterOf(rs, job, 500, now); got != nil {
		t.Errorf("the last one is not held by the throttle: %+v", got)
	}
}

func TestNotchesAreThoseOfTheScreen(t *testing.T) {
	src, err := os.ReadFile("../../web/src/lib/actions.ts")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`const THROTTLES = \[([^\]]*)\]`).FindSubmatch(src)
	if m == nil {
		t.Fatal("THROTTLES not found")
	}
	var got []string
	for _, n := range throttleNotches {
		got = append(got, strconv.FormatFloat(n, 'f', -1, 64))
	}
	if want := string(m[1]); want != strings.Join(got, ", ") {
		t.Errorf("throttles of the screen %s, here %s", want, strings.Join(got, ", "))
	}
}
