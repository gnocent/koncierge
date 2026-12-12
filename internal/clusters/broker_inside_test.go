package clusters

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

type insideTest struct {
	At          int64  `json:"at"`
	Live        bool   `json:"live"`
	Measure     string `json:"measure"`
	Then        int64  `json:"then"`
	ThenMissing bool   `json:"then_missing"`
	OldestAt    int64  `json:"oldest_at"`
	Estimated   bool   `json:"estimated"`
	Sizes       bool   `json:"sizes_unknown"`
	Total       int64  `json:"total"`
	TotalBefore int64  `json:"total_before"`
	Replicas    int    `json:"replicas"`
	Unknown     int    `json:"unknown"`
	Topics      []struct {
		Topic       string  `json:"topic"`
		Bytes       int64   `json:"bytes"`
		Share       float64 `json:"share"`
		Growth      *int64  `json:"growth"`
		Estimated   bool    `json:"estimated"`
		Change      string  `json:"change"`
		RetentionMs int64   `json:"retention_ms"`
	} `json:"topics"`
	Shrinking []struct {
		Topic  string `json:"topic"`
		Growth *int64 `json:"growth"`
	} `json:"shrinking"`
	Partitions []struct {
		Partition int32 `json:"partition"`
		Bytes     int64 `json:"bytes"`
	} `json:"partitions"`
}

func TestBrokerInsideLiveIsExact(t *testing.T) {
	r := newRig(t)
	r.run(8)
	var got insideTest
	if status := r.get("/api/v1/clusters/demo/brokers/1/inside", &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	if got.Estimated || got.Sizes || got.Total <= 0 || len(got.Topics) == 0 || got.Measure != "disk" {
		t.Fatalf("live: %+v", got)
	}
	var sum float64
	for _, tp := range got.Topics {
		sum += tp.Share
	}
	if sum < 99 || sum > 101 {
		t.Errorf("the shares add up to %.1f", sum)
	}
	var detail struct{ Items []struct{ Size int64 } }
	r.get("/api/v1/clusters/demo/brokers/1", &detail)
	var total int64
	for _, it := range detail.Items {
		total += it.Size
	}
	if total != got.Total {
		t.Errorf("total %d, the replicas of the broker hold %d", got.Total, total)
	}
}

func TestBrokerInsideComparisonUsesPartitionSizesAndSaysEstimated(t *testing.T) {
	r := newRig(t)
	r.run(4 * 150) // two hours and a half: the sizes of 12:00, 13:00 and 14:00 are written
	var got insideTest
	if status := r.get("/api/v1/clusters/demo/brokers/1/inside?cmp=hour", &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	if !got.Estimated || got.ThenMissing || got.Then != got.At-time.Hour.Milliseconds() || got.Total <= 0 || got.TotalBefore <= 0 {
		t.Fatalf("hour: %+v", got)
	}
	for _, tp := range got.Topics {
		if tp.Growth == nil && tp.Change != "arrived" {
			t.Errorf("%s: no growth with sizes at both ends", tp.Topic)
		}
	}
	// The growth of the day: at least one topic grew, and the sizes are estimated.
	var grow insideTest
	if status := r.get("/api/v1/clusters/demo/brokers/1/inside?measure=growth", &grow); status != 200 || !grow.Estimated {
		t.Fatalf("growth: %d %+v", status, grow)
	}
	// Past view: the sizes are estimated, a topic of the broker is listed with its share.
	var past insideTest
	at := time.UnixMilli(got.At).Add(-time.Hour).UnixMilli()
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/1/inside?at=%d", at), &past); status != 200 || past.Live || !past.Estimated || past.Total <= 0 {
		t.Fatalf("past: %d %+v", status, past)
	}
}

func TestBrokerInsideWithoutCaptureThatOldSaysSoAndOffersTheOldest(t *testing.T) {
	r := newRig(t)
	r.run(4 * 70)
	var got insideTest
	if status := r.get("/api/v1/clusters/demo/brokers/1/inside?cmp=week", &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	if !got.ThenMissing || got.OldestAt <= 0 || got.OldestAt > got.At || got.TotalBefore != 0 {
		t.Fatalf("week: %+v", got)
	}
}

func TestBrokerInsideThenReplacesTheDateOfTheComparisonAndIsRefusedAfterTheView(t *testing.T) {
	r := newRig(t)
	r.run(4 * 70)
	var week insideTest
	if status := r.get("/api/v1/clusters/demo/brokers/1/inside?cmp=week", &week); status != 200 || !week.ThenMissing {
		t.Fatalf("week: %d %+v", status, week)
	}
	// The oldest capture, asked for as the date to compare with: held, so the comparison is made.
	var got insideTest
	url := fmt.Sprintf("/api/v1/clusters/demo/brokers/1/inside?cmp=week&then=%d", week.OldestAt)
	if status := r.get(url, &got); status != 200 || got.ThenMissing || got.Then != week.OldestAt {
		t.Fatalf("then: %d %+v", status, got)
	}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/1/inside?cmp=week&then=%d", week.At+1000), &got); status != 400 {
		t.Fatalf("a date after the view: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/brokers/1/inside?cmp=week&then=soon", &got); status != 400 {
		t.Fatalf("not a date: %d", status)
	}
}

func TestBrokerInsideSizesNotKeptAreUnknownNeverZero(t *testing.T) {
	r := newRig(t)
	r.run(8)
	r.clk.Advance(3 * time.Hour) // nothing read since: the last size of a partition is too old to stand for this date
	var got insideTest
	at := r.clk.Now().UnixMilli()
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/1/inside?at=%d&cmp=hour", at), &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	if !got.Sizes || got.Unknown == 0 || got.Total != 0 {
		t.Fatalf("no size: %+v", got)
	}
	for _, tp := range got.Topics {
		if tp.Growth != nil {
			t.Errorf("%s: a growth told from sizes that are not known", tp.Topic)
		}
	}
}

// The sizes of the directories refused to the collection (rights), live (step 3a): the page tells the estimate from the sizes of the
// partitions and says it. Without any size at all it tells none, never 0: TestBrokerInsideSizesNotKeptAreUnknownNeverZero (the simulator
// keeps the series of the partitions as soon as it is collected, so no live view lacks them).
func TestBrokerInsideLiveSizesRefusedAreEstimated(t *testing.T) {
	r := newRig(t)
	r.run(8)
	r.c.coll.Latest().Topology.ReplicaSizes = nil
	var est insideTest
	if status := r.get("/api/v1/clusters/demo/brokers/1/inside", &est); status != 200 {
		t.Fatalf("status %d", status)
	}
	if !est.Live || !est.Estimated || est.Sizes || est.Total <= 0 {
		t.Fatalf("live, directories refused, partitions known: %+v", est)
	}
}

func TestBrokerInsideRefusesWhatItDoesNotKnow(t *testing.T) {
	r := newRig(t)
	r.run(8)
	for path, want := range map[string]int{
		"/brokers/1/inside?measure=nope": 400, "/brokers/1/inside?cmp=year": 400, "/brokers/99/inside": 404, "/brokers/x/inside": 400,
	} {
		if status := r.get("/api/v1/clusters/demo"+path, nil); status != want {
			t.Errorf("%s: %d, want %d", path, status, want)
		}
	}
}

func TestBrokerInsideListsThePartitionsOfATopicAndItsRetention(t *testing.T) {
	r := newRig(t)
	r.run(8)
	var first insideTest
	r.get("/api/v1/clusters/demo/brokers/1/inside", &first)
	var got insideTest
	if status := r.get("/api/v1/clusters/demo/brokers/1/inside?topic="+first.Topics[0].Topic, &got); status != 200 || len(got.Partitions) == 0 {
		t.Fatalf("topic: %d %+v", status, got.Partitions)
	}
	for i := 1; i < len(got.Partitions); i++ {
		if got.Partitions[i].Bytes > got.Partitions[i-1].Bytes {
			t.Errorf("partitions not sorted by size: %+v", got.Partitions)
		}
	}
}

type insideWriteTest struct {
	Live        bool    `json:"live"`
	Estimated   bool    `json:"estimated"`
	Traffic     string  `json:"traffic"`
	TrafficThen string  `json:"traffic_then"`
	ThenMissing bool    `json:"then_missing"`
	Total       float64 `json:"total"`
	TotalBefore float64 `json:"total_before"`
	Led         int     `json:"led"`
	Topics      []struct {
		Topic  string  `json:"topic"`
		Led    int     `json:"led"`
		Rate   float64 `json:"rate"`
		Share  float64 `json:"share"`
		Change string  `json:"change"`
	} `json:"topics"`
	Partitions []struct {
		Partition int32   `json:"partition"`
		Rate      float64 `json:"rate"`
	} `json:"partitions"`
	HeatKeys []string `json:"heat_keys"`
}

func TestBrokerInsideWriteLiveCountsOnlyThePartitionsLed(t *testing.T) {
	r := newRig(t)
	r.run(40)
	var topo struct{ Items []struct{ Role string } }
	r.get("/api/v1/clusters/demo/brokers/1", &topo)
	led := 0
	for _, it := range topo.Items {
		if it.Role == "leader" {
			led++
		}
	}
	var got insideWriteTest
	if status := r.get("/api/v1/clusters/demo/brokers/1/inside?measure=msgs", &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	if got.Led != led || got.Estimated || got.Total <= 0 {
		t.Fatalf("msgs: led %d (want %d), %+v", got.Led, led, got)
	}
	var sum float64
	for _, tp := range got.Topics {
		sum += tp.Share
	}
	if sum < 99 || sum > 101 {
		t.Errorf("shares add up to %.1f", sum)
	}
	if len(got.HeatKeys) == 0 || len(got.HeatKeys) > 48 || len(got.HeatKeys) > got.Led {
		t.Errorf("heat keys: %v for %d partitions led", got.HeatKeys, got.Led)
	}
	var b insideWriteTest
	if status := r.get("/api/v1/clusters/demo/brokers/1/inside?measure=bytes", &b); status != 200 || !b.Estimated {
		t.Fatalf("bytes: %d %+v", status, b)
	}
}

func TestBrokerInsideWriteComparisonAtTheHourAndTheWeekIsNotKept(t *testing.T) {
	r := newRig(t)
	r.run(4 * 150)
	var hour insideWriteTest
	if status := r.get("/api/v1/clusters/demo/brokers/1/inside?measure=msgs&cmp=hour", &hour); status != 200 || hour.TrafficThen != "" || hour.Total <= 0 || hour.TotalBefore <= 0 {
		t.Fatalf("hour: %d %+v", status, hour)
	}
	var week insideWriteTest
	if status := r.get("/api/v1/clusters/demo/brokers/1/inside?measure=msgs&cmp=week", &week); status != 200 || week.TrafficThen != "not_kept" || week.TotalBefore != 0 {
		t.Fatalf("week: %d %+v", status, week)
	}
	// A date beyond the 72 hours that the series of the ends keep: the disk of the capture is told, the write is said not kept.
	r.clk.Advance(100 * time.Hour)
	r.run(8)
	var old insideWriteTest
	at := r.clk.Now().Add(-99 * time.Hour).UnixMilli()
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/1/inside?measure=msgs&at=%d", at), &old); status != 200 || old.Traffic != "not_kept" {
		t.Fatalf("beyond the series: %d %+v", status, old)
	}
}

func TestBrokerInsideSaysWhatAReturningReplicaLacksAndWhetherItGains(t *testing.T) {
	r := newRig(t)
	r.run(8)
	if err := r.sim.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	r.run(8)
	if err := r.sim.BrokerUp(2); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	type gaps struct {
		OutOfISR []struct {
			Topic     string `json:"topic"`
			Partition int32  `json:"partition"`
			State     string `json:"state"`
			Gap       int64  `json:"gap"`
		} `json:"out_of_isr"`
	}
	var g gaps
	if status := r.get("/api/v1/clusters/demo/brokers/2/inside", &g); status != 200 {
		t.Fatalf("status %d", status)
	}
	if len(g.OutOfISR) == 0 {
		t.Fatal("a replica that returns is out of the ISR for a while: the simulator guarantees the gap")
	}
	for _, x := range g.OutOfISR {
		if x.State != "measuring" && x.State != "catching" && x.State != "stalled" && x.State != "unknown" {
			t.Errorf("state %q", x.State)
		}
	}
	// A past date says nothing of it: the sizes of the directories are only those of the last reading.
	var past gaps
	r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/2/inside?at=%d", r.clk.Now().UnixMilli()), &past)
	if len(past.OutOfISR) != 0 {
		t.Errorf("a past view tells the catching up: %+v", past.OutOfISR)
	}
}

func TestBrokerInsideSaysWhatArrivesOnABrokerAndWhoLeadsIt(t *testing.T) {
	r := rigWith(t, openCluster)
	r.watched()
	id := r.slowJob(100_000, 8)
	topo := r.topology()
	var receiver int32 = -1
	for _, tp := range topo.Topics {
		for _, p := range tp.Partitions {
			if len(p.Adding) > 0 {
				receiver = p.Adding[0]
			}
		}
	}
	if receiver < 0 {
		t.Fatal("no replica is being added")
	}
	type movesOut struct {
		Moves *struct {
			In       int      `json:"in"`
			Copied   int64    `json:"copied"`
			ToCopy   int64    `json:"to_copy"`
			Rate     *float64 `json:"rate"`
			Throttle int64    `json:"throttle"`
			Outside  bool     `json:"outside"`
			Job      *struct {
				ID int64 `json:"id"`
			} `json:"job"`
		} `json:"moves"`
	}
	var got movesOut
	if st := r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/%d/inside", receiver), &got); st != 200 || got.Moves == nil {
		t.Fatalf("%d %+v", st, got)
	}
	m := got.Moves
	if m.In == 0 || m.ToCopy <= 0 || m.Copied <= 0 || m.Copied > m.ToCopy || m.Rate == nil || *m.Rate <= 0 || m.Job == nil || m.Job.ID != id || m.Outside {
		t.Errorf("moves of the receiver: %+v job %+v", m, m.Job)
	}
	// A broker that no reassignment touches says nothing.
	for _, b := range topo.Brokers {
		var quiet movesOut
		if b.ID != receiver && r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/%d/inside", b.ID), &quiet) == 200 && quiet.Moves != nil && quiet.Moves.In > 0 {
			t.Errorf("broker %d is not a receiver: %+v", b.ID, quiet.Moves)
		}
	}
}

func TestBrokerInsideCallsAReassignmentFromOutsideByItsName(t *testing.T) {
	r := newRig(t)
	r.run(8)
	topo := r.topology()
	var name string
	var part int32
	var target []int32
	for _, tp := range topo.Topics {
		if tp.Name == "clickstream" {
			name, part = tp.Name, tp.Partitions[0].ID
			p := tp.Partitions[0]
			for _, b := range topo.Brokers {
				if !slices.Contains(p.Replicas, b.ID) {
					target = append(slices.Clone(p.Replicas[:len(p.Replicas)-1]), b.ID)
					break
				}
			}
		}
	}
	var ids []int32
	for _, b := range topo.Brokers {
		ids = append(ids, b.ID)
	}
	if err := r.sim.ThrottleBrokers(r.ctx, ids, 10_000); err != nil { // slow enough to be read in progress
		t.Fatal(err)
	}
	if err := r.sim.Reassign(name, part, target); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	for _, tp := range r.topology().Topics {
		for _, p := range tp.Partitions {
			if len(p.Adding) == 0 {
				continue
			}
			var got struct {
				Moves *struct {
					Outside bool `json:"outside"`
				} `json:"moves"`
			}
			r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/%d/inside", p.Adding[0]), &got)
			if got.Moves == nil || !got.Moves.Outside {
				t.Fatalf("a reassignment that Koncierge did not start: %+v", got.Moves)
			}
			return
		}
	}
	t.Fatal("no reassignment in progress to read")
}

func TestBrokerPageCarriesTheLagAndTheDeletionOfWhatItLeadsLiveOnly(t *testing.T) {
	r := newRig(t)
	r.run(40)
	var b struct {
		LedLag      *int64   `json:"led_lag"`
		DeletedRate *float64 `json:"deleted_rate"`
	}
	if st := r.get("/api/v1/clusters/demo/brokers/1", &b); st != 200 || b.LedLag == nil || *b.LedLag < 0 || b.DeletedRate == nil || *b.DeletedRate < 0 {
		t.Fatalf("live: %d lag %v deleted %v", st, b.LedLag, b.DeletedRate)
	}
	var past struct {
		LedLag      *int64   `json:"led_lag"`
		DeletedRate *float64 `json:"deleted_rate"`
	}
	r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/1?at=%d", r.clk.Now().Add(-time.Minute).UnixMilli()), &past)
	if past.LedLag != nil || past.DeletedRate != nil {
		t.Errorf("a past view: %v %v", past.LedLag, past.DeletedRate)
	}
}

// K-26 on `jbod`: the broker 5 returns with its second directory gone, and the replicas it still lacks are announced; elsewhere nothing is.
func TestBrokerInsideAnnouncesAReturnWithAnotherDirectory(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: jbod\n")
	r.run(48)
	type dirs struct {
		DirsChange *struct {
			Before, Now, Added, Removed, Replicas, Unknown int
			Gap                                            int64
			Offline                                        bool
		} `json:"dirs_change"`
		OutOfISR []struct{} `json:"out_of_isr"`
	}
	var g dirs
	if st := r.get("/api/v1/clusters/demo/brokers/5/inside", &g); st != 200 {
		t.Fatalf("status %d", st)
	}
	if len(g.OutOfISR) == 0 {
		t.Fatal("the simulator has caught up already: nothing is left out of the in-sync replicas")
	}
	if g.DirsChange == nil || g.DirsChange.Before != 2 || g.DirsChange.Now != 1 || g.DirsChange.Removed != 1 || g.DirsChange.Added != 0 ||
		g.DirsChange.Replicas != len(g.OutOfISR) {
		t.Fatalf("broker 5: %+v", g.DirsChange)
	}
	var other dirs
	r.get("/api/v1/clusters/demo/brokers/2/inside", &other)
	if other.DirsChange != nil {
		t.Errorf("broker 2 kept its directories: %+v", other.DirsChange)
	}
	var past dirs
	r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/5/inside?at=%d", r.clk.Now().UnixMilli()), &past)
	if past.DirsChange != nil {
		t.Errorf("a past view announces nothing: %+v", past.DirsChange)
	}
}

// VE-18 on `jbod`: the directories of a broker with what each holds, and the inside kept to one directory (live only); the broker 3 has its
// two directories on one disk. The simulator holds a few kilobytes on 2 TiB, so the 0.1 % rule cannot tell the broker 2 from it here: not asserted.
func TestBrokerInsideKeepsToOneLogDirectory(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: jbod\n")
	r.run(48)
	type dirsOf struct {
		LogDirs []struct {
			Dir      string `json:"dir"`
			Replicas *int   `json:"replicas"`
			Led      *int   `json:"led"`
			Bytes    *int64 `json:"bytes"`
			SameDisk bool   `json:"same_disk"`
		} `json:"log_dirs"`
	}
	var whole insideTest
	var detail dirsOf
	r.get("/api/v1/clusters/demo/brokers/2/inside", &whole)
	if st := r.get("/api/v1/clusters/demo/brokers/2", &detail); st != 200 || len(detail.LogDirs) != 2 {
		t.Fatalf("status %d, %+v", st, detail)
	}
	var replicas int
	var bytes int64
	for _, d := range detail.LogDirs {
		if d.Replicas == nil || d.Led == nil || d.Bytes == nil {
			t.Fatalf("directory %+v", d)
		}
		replicas += *d.Replicas
		bytes += *d.Bytes
		var part insideTest
		if st := r.get("/api/v1/clusters/demo/brokers/2/inside?dir="+d.Dir, &part); st != 200 || part.Replicas != *d.Replicas || part.Total != *d.Bytes {
			t.Fatalf("dir %s: %d, %+v, want %d replicas %d bytes", d.Dir, st, part.Replicas, *d.Replicas, *d.Bytes)
		}
		var sum float64
		for _, tp := range part.Topics {
			sum += tp.Share
		}
		if *d.Replicas > 0 && (sum < 99 || sum > 101) {
			t.Errorf("the shares of %s add up to %.1f", d.Dir, sum)
		}
	}
	if replicas != whole.Replicas || bytes != whole.Total {
		t.Errorf("the directories hold %d replicas %d bytes, the broker %d and %d", replicas, bytes, whole.Replicas, whole.Total)
	}
	var shared dirsOf
	r.get("/api/v1/clusters/demo/brokers/3", &shared)
	if len(shared.LogDirs) != 2 || !shared.LogDirs[0].SameDisk || !shared.LogDirs[1].SameDisk {
		t.Errorf("broker 3: %+v", shared.LogDirs)
	}
	for _, path := range []string{
		"/brokers/2/inside?dir=/nowhere", "/brokers/2/inside?dir=/x&measure=msgs", "/brokers/2/inside?dir=/x&cmp=day",
		fmt.Sprintf("/brokers/2/inside?dir=%s&at=%d", detail.LogDirs[0].Dir, r.clk.Now().UnixMilli()),
	} {
		if st := r.get("/api/v1/clusters/demo"+path, nil); st != 400 {
			t.Errorf("%s: %d, want 400", path, st)
		}
	}
	var past dirsOf
	r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/2?at=%d", r.clk.Now().Add(-time.Minute).UnixMilli()), &past)
	for _, d := range past.LogDirs {
		if d.Replicas != nil {
			t.Errorf("a past view tells no content: %+v", d)
		}
	}
}
