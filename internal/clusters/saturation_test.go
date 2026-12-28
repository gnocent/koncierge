package clusters

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math"
	"sync"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/hostmetrics"
	"koncierge/internal/series"
	"koncierge/internal/store"
)

// seedSeries writes the history of a series of five minutes in the store of the cluster, as if
// the collection had made it: f gives the value at each of the slots of [from, to].
func (r *rig) seedSeries(kind, key string, from, to time.Time, f func(t time.Time) float64) {
	r.t.Helper()
	const step = int64(collector.StepAgg)
	var blocks []store.SeriesBlock
	for day := series.DayStart(from.Unix()); day <= to.Unix(); day += 86400 {
		vals := make([]int64, 86400/step)
		for i := range vals {
			t := day + int64(i)*step
			vals[i] = series.Missing
			if t >= from.Unix() && t <= to.Unix() {
				vals[i] = int64(math.Round(f(time.Unix(t, 0)) * collector.MetricScale))
			}
		}
		blocks = append(blocks, store.SeriesBlock{Key: key, Start: day, Step: int32(step), Data: series.Encode(day, int32(step), vals)})
	}
	if err := r.c.hist.PutSeries(context.Background(), kind, blocks); err != nil {
		r.t.Fatal(err)
	}
}

// fillsStarted is the rigs whose clock has moved past the readings of the simulator.
var fillsStarted sync.Map

// fills seeds a disk that is at `level` at the date of the rig and has been filling at perDay
// a day for the last `back`.
func (r *rig) fills(kind, key string, back time.Duration, level, perDay float64) {
	r.t.Helper()
	// The last reading of a disk is its level, so the readings of the simulator (a disk at 0) must stay behind the
	// ones seeded here: the clock moves on once, before the first.
	if _, done := fillsStarted.LoadOrStore(r, true); !done {
		r.clk.Advance(time.Hour)
	}
	now := r.clk.Now()
	r.seedSeries(kind, key, now.Add(-back), now, func(t time.Time) float64 {
		return level - perDay*now.Sub(t).Hours()/24
	})
}

type saturationItem struct {
	Scope    string   `json:"scope"`
	Name     string   `json:"name"`
	Item     string   `json:"item"`
	Brokers  []int32  `json:"brokers"`
	Status   string   `json:"status"`
	DaysLeft *float64 `json:"days_left"`
	FullAt   int64    `json:"full_at"`
	PerDay   float64  `json:"per_day"`
}

type saturationReply struct {
	At    int64            `json:"at"`
	Days  int              `json:"days"`
	Items []saturationItem `json:"items"`
}

func (a saturationReply) item(scope, name string) *saturationItem {
	for i := range a.Items {
		if a.Items[i].Scope == scope && a.Items[i].Name == name {
			return &a.Items[i]
		}
	}
	return nil
}

// satIssue is a problem of saturation with its objects.
type satIssue struct {
	ID       string `json:"id"`
	Severity string `json:"severity"`
	Total    int    `json:"total"`
	Items    []struct {
		Name  string `json:"name"`
		Value int64  `json:"value"`
	} `json:"items"`
}

// satIssueOf reads the problem of that kind, now or at a date.
func (r *rig) satIssueOf(kind string, at int64) (satIssue, bool) {
	r.t.Helper()
	path := "/api/v1/clusters/demo/issues"
	if at != 0 {
		path += fmt.Sprintf("?at=%d", at)
	}
	var out struct {
		Items []satIssue `json:"items"`
	}
	if status := r.get(path, &out); status != 200 {
		r.t.Fatalf("GET %s: %d", path, status)
	}
	for _, it := range out.Items {
		if it.ID == kind {
			return it, true
		}
	}
	return satIssue{}, false
}

func TestTheDisksOfTheBrokersAreProjectedAndTheSoonFullOnesAreProblems(t *testing.T) {
	r := newRig(t)
	r.run(2)
	d := 24 * time.Hour
	// Broker 1: 75 % now, 10 % more a day, full in 2.5 days (a warning). Broker 2: 90 %,
	// 15 % a day, full in 16 hours (severe). Broker 3: 56 %, 2 % a day, full in 22 days.
	// Broker 4 is steady, and broker 5 has half a day of readings.
	r.fills(collector.KindBrokerDiskRatio, "1", 3*d, 0.75, 0.10)
	r.fills(collector.KindBrokerDiskRatio, "2", 3*d, 0.90, 0.15)
	r.fills(collector.KindBrokerDiskRatio, "3", 7*d, 0.56, 0.02)
	r.fills(collector.KindBrokerDiskRatio, "4", 3*d, 0.40, 0)
	r.fills(collector.KindBrokerDiskRatio, "5", d/2, 0.60, 0.4)

	var a saturationReply
	if status := r.get("/api/v1/clusters/demo/saturation", &a); status != 200 {
		t.Fatalf("status %d", status)
	}
	if a.Days != 7 || a.At != r.clk.Now().UnixMilli() {
		t.Errorf("%+v", a)
	}
	for name, want := range map[string]float64{"1": 2.5, "2": 16.0 / 24, "3": 22} {
		it := a.item("broker", name)
		if it == nil || it.Status != "full_in" || it.DaysLeft == nil || math.Abs(*it.DaysLeft-want) > 0.1*want {
			t.Errorf("broker %s: %+v, expected %.2f days", name, it, want)
			continue
		}
		if it.FullAt <= a.At || it.PerDay <= 0 {
			t.Errorf("broker %s: %+v", name, it)
		}
	}
	if it := a.item("broker", "4"); it != nil {
		t.Errorf("a steady disk has no date: %+v", it)
	}
	if it := a.item("broker", "5"); it == nil || it.Status != "insufficient_history" || it.DaysLeft != nil || it.FullAt != 0 {
		t.Errorf("half a day of history: %+v", it)
	}

	// The problem lists the brokers that are full within a week, the soonest first, and
	// it is severe as one is full within two days.
	iss, ok := r.satIssueOf("disk_saturation", 0)
	if !ok {
		t.Fatal("no problem of saturation")
	}
	if iss.Severity != "severe" || iss.Total != 2 || len(iss.Items) != 2 || iss.Items[0].Name != "2" || iss.Items[1].Name != "1" {
		t.Errorf("%+v", iss)
	}
	if h := iss.Items[0].Value; h < 14 || h > 18 {
		t.Errorf("broker 2 is full in 16 hours: %d", h)
	}
	// At a date in the past there is no projection to read.
	if _, ok := r.satIssueOf("disk_saturation", t0.Add(20*time.Second).UnixMilli()); ok {
		t.Error("a problem of saturation at a past date")
	}
}

func TestTheProjectionIsRefreshedEveryFiveMinutesAtMost(t *testing.T) {
	r := newRig(t)
	r.run(2)
	d := 24 * time.Hour
	r.fills(collector.KindBrokerDiskRatio, "1", 7*d, 0.70, 0.01)
	var a saturationReply
	r.get("/api/v1/clusters/demo/saturation", &a)
	if it := a.item("broker", "1"); it == nil || *it.DaysLeft < 25 {
		t.Fatalf("%+v", it)
	}
	if _, ok := r.satIssueOf("disk_saturation", 0); ok {
		t.Error("full in 30 days, and a problem")
	}
	// The disk fills fast now; the answer does not move for four minutes...
	r.fills(collector.KindBrokerDiskRatio, "1", 7*d, 0.90, 0.10)
	r.clk.Advance(4 * time.Minute)
	r.get("/api/v1/clusters/demo/saturation", &a)
	if it := a.item("broker", "1"); it == nil || *it.DaysLeft < 25 {
		t.Errorf("read again before five minutes: %+v", it)
	}
	// ... and then it does.
	r.clk.Advance(2 * time.Minute)
	r.get("/api/v1/clusters/demo/saturation", &a)
	if it := a.item("broker", "1"); it == nil || *it.DaysLeft > 1.5 {
		t.Errorf("five minutes later: %+v", it)
	}
	if _, ok := r.satIssueOf("disk_saturation", 0); !ok {
		t.Error("the disk is full within a day, and not a problem")
	}
}

func TestWithoutSaturationDaysThereIsNothingOfTheProjection(t *testing.T) {
	r := newRig(t)
	r.reg.SetSaturation(0)
	r.run(2)
	r.fills(collector.KindBrokerDiskRatio, "1", 72*time.Hour, 0.90, 0.20)
	if status := r.get("/api/v1/clusters/demo/saturation", nil); status != 404 {
		t.Errorf("the route of a function that is off: %d", status)
	}
	if _, ok := r.satIssueOf("disk_saturation", 0); ok {
		t.Error("a problem with the function off")
	}
	// A delay of two days leaves out a disk that is full in three.
	r2 := newRig(t)
	r2.reg.SetSaturation(2)
	r2.run(2)
	r2.fills(collector.KindBrokerDiskRatio, "1", 72*time.Hour, 0.70, 0.10)
	if _, ok := r2.satIssueOf("disk_saturation", 0); ok {
		t.Error("full in three days, over a delay of two")
	}
	var a saturationReply
	if status := r2.get("/api/v1/clusters/demo/saturation", &a); status != 200 || a.Days != 2 || a.item("broker", "1") == nil {
		t.Errorf("%d %+v", status, a)
	}
}

func TestTheFileSystemsOfTheHostsAreProjectedToo(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(3)
	// The data file system of kafka-b: 92 % now, 10 % more a day, full in 19 hours.
	key := collector.HostSeriesKey("kafka-b", hostmetrics.Key{Metric: collector.HostFSUsed, Item: "/data/broker-5"})
	r.fills(collector.KindHostMetric, key, 72*time.Hour, 0.92, 0.10)
	// The root file system holds no Kafka: it stays the problem of the machine.
	root := collector.HostSeriesKey("kafka-b", hostmetrics.Key{Metric: collector.HostFSUsed, Item: "/"})
	r.fills(collector.KindHostMetric, root, 72*time.Hour, 0.92, 0.10)
	var a saturationReply
	if status := r.get("/api/v1/clusters/demo/saturation", &a); status != 200 {
		t.Fatalf("status %d", status)
	}
	var found *saturationItem
	for i := range a.Items {
		if a.Items[i].Scope == "host" && a.Items[i].Name == "kafka-b" && a.Items[i].Item == "/data/broker-5" {
			found = &a.Items[i]
		}
	}
	if found == nil || found.Status != "full_in" || found.DaysLeft == nil || math.Abs(*found.DaysLeft-0.8) > 0.08 || len(found.Brokers) == 0 {
		t.Fatalf("%+v", a.Items)
	}
	// /data/broker-5 is the disk of broker 5, which says its size: the problem of the broker tells it, the machine does not
	// (Total 1). The root file system holds no Kafka: it stays the problem of the machine.
	iss, ok := r.satIssueOf("host_disk_saturation", 0)
	if !ok {
		t.Fatal("no problem of saturation")
	}
	if iss.Severity != "severe" || iss.Total != 1 || iss.Items[0].Name != "kafka-b /" || iss.Items[0].Value < 17 || iss.Items[0].Value > 21 {
		t.Errorf("%+v", iss)
	}
	r.reg.SetSaturation(0)
	if _, ok := r.satIssueOf("host_disk_saturation", 0); ok {
		t.Error("the function is off")
	}
}

// The problem of saturation goes the usual way of the alerts, like the others.
func TestADiskThatFillsSoonBecomesAnAlert(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.fills(collector.KindBrokerDiskRatio, "2", 72*time.Hour, 0.90, 0.15)
	eng := alerts.New(config.Alerts{MinDuration: time.Minute}, r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	issues, known, err := r.c.liveIssues(r.ctx)
	if err != nil || !known {
		t.Fatalf("issues: %v %v", known, err)
	}
	if err := eng.Observe(r.ctx, "demo", issues, known); err != nil {
		t.Fatal(err)
	}
	var out alertsOut
	if status := r.get("/api/v1/alerts?cluster=demo", &out); status != 200 {
		t.Fatalf("alerts: %d", status)
	}
	for _, a := range out.Items {
		if a.ID == "disk_saturation" && a.Kind == "disk_saturation" && a.Severity == "severe" {
			return
		}
	}
	t.Errorf("no alert on the disk: %+v", out.Items)
}

// The disks that fill (broker 5 and /data/broker-5 of kafka-b of the cluster `saturation` of the
// end-to-end tests) stay in the projection at every reading, as the collection goes on writing its
// own readings beside the history: a reading never leaves the page of a disk without its date.
func TestTheDisksThatFillStayThroughEveryRereadWhileTheCollectionGoesOn(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(2)
	mount := collector.HostSeriesKey("kafka-b", hostmetrics.Key{Metric: collector.HostFSUsed, Item: "/data/broker-5"})
	r.fills(collector.KindHostMetric, mount, 72*time.Hour, 0.92, 0.02)
	r.fills(collector.KindBrokerDiskRatio, "5", 72*time.Hour, 0.92, 0.02)
	var reads []int64
	for i := 0; i < 10; i++ {
		var a saturationReply
		if status := r.get("/api/v1/clusters/demo/saturation", &a); status != 200 {
			t.Fatalf("status %d", status)
		}
		if len(reads) == 0 || reads[len(reads)-1] != a.At {
			reads = append(reads, a.At)
		}
		broker := a.item("broker", "5")
		var host *saturationItem
		for j := range a.Items {
			if a.Items[j].Scope == "host" && a.Items[j].Name == "kafka-b" && a.Items[j].Item == "/data/broker-5" {
				host = &a.Items[j]
			}
		}
		for name, it := range map[string]*saturationItem{"broker 5": broker, "kafka-b /data/broker-5": host} {
			if it == nil || it.Status != "full_in" || it.DaysLeft == nil || *it.DaysLeft < 3 || *it.DaysLeft > 5 {
				t.Fatalf("reading %d (%d distinct), %s: %+v", i, len(reads), name, it)
			}
		}
		r.runAgents(3)
	}
	if len(reads) < 3 {
		t.Errorf("the projection was read %d times in 30 minutes, five minutes apart at most: %v", len(reads), reads)
	}
}

// The stable disks come with all=true only, and each disk says what its last day says.
func TestTheSaturationSaysThePaceAndTheStableDisksOnDemand(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(2)
	d := 24 * time.Hour
	r.clk.Advance(8 * d) // the readings of the rig itself are out of the week read
	r.fills(collector.KindBrokerDiskRatio, "1", 3*d, 0.75, 0.10)
	r.fills(collector.KindBrokerDiskRatio, "4", 3*d, 0.92, 0)
	mount := collector.HostSeriesKey("kafka-b", hostmetrics.Key{Metric: collector.HostFSUsed, Item: "/data/broker-5"})
	r.fills(collector.KindHostMetric, mount, 3*d, 0.85, 0)

	type item struct {
		saturationItem
		Used       *float64 `json:"used"`
		UsedAt     int64    `json:"used_at"`
		TakenDay   *float64 `json:"taken_day"`
		FullAtDay  int64    `json:"full_at_day"`
		OverSince  int64    `json:"over_since"`
		OverBefore bool     `json:"over_before"`
	}
	read := func(query string) map[string]item {
		var a struct {
			Items []item `json:"items"`
		}
		if status := r.get("/api/v1/clusters/demo/saturation"+query, &a); status != 200 {
			t.Fatalf("%q: status %d", query, status)
		}
		out := map[string]item{}
		for _, it := range a.Items {
			out[it.Name+" "+it.Item] = it
			if it.Scope == "broker" {
				out[it.Name] = it
			}
		}
		return out
	}
	moving, all := read(""), read("?all=true")
	if _, ok := moving["4"]; ok {
		t.Errorf("a stable disk without all: %+v", moving["4"])
	}
	for name, it := range moving {
		if it.Status == statusStable || all[name].Status != it.Status {
			t.Errorf("%s: %+v then %+v", name, it, all[name])
		}
	}
	one := moving["1"]
	if one.Used == nil || math.Abs(*one.Used-0.75) > 0.01 || one.UsedAt == 0 || one.TakenDay == nil || math.Abs(*one.TakenDay-0.10) > 0.01 || one.FullAtDay <= one.UsedAt || one.Item == "" {
		t.Errorf("broker 1: %+v", one)
	}
	four := all["4"]
	if four.Status != statusStable || !four.OverBefore || four.OverSince != 0 || four.FullAtDay != 0 || four.DaysLeft != nil {
		t.Errorf("broker 4: %+v", four)
	}
	// A file system at 85 % is not over.
	fs, ok := all["kafka-b /data/broker-5"]
	if !ok || fs.OverBefore || fs.OverSince != 0 {
		t.Errorf("file system at 85 %%: %+v", fs)
	}
	if status := r.get("/api/v1/clusters/demo/saturation?all=1", nil); status != 400 {
		t.Errorf("all=1: status %d", status)
	}
}
