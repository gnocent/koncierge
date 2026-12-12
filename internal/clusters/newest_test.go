package clusters

import (
	"fmt"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

func newestRig(t *testing.T) *rig {
	t.Helper()
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: topics32\n")
	r.run(2)
	r.c.coll.CollectNewest(r.ctx)
	return r
}

type newestRow struct {
	Name         string       `json:"name"`
	LastWrite    *int64       `json:"last_write"`
	NeverWritten bool         `json:"never_written"`
	Newest       *topicNewest `json:"newest"`
	Future       *topicFuture `json:"future"`
}

// The topic list carries the latest date of the messages where the last write is open or unknown, never for a topic that was not
// written, names the partitions dated in the future (and keeps that date out of newest), and a past date carries none of it.
func TestTopicListCarriesTheNewestAndTheFuture(t *testing.T) {
	r := newestRig(t)
	var out struct {
		Items []newestRow `json:"items"`
	}
	if st := r.get("/api/v1/clusters/demo/topics?limit=500", &out); st != 200 {
		t.Fatalf("status %d", st)
	}
	rows := map[string]newestRow{}
	for _, o := range out.Items {
		rows[o.Name] = o
	}
	pay := rows[sim.Topics32Future]
	if pay.Future == nil || len(pay.Future.Partitions) != 1 || pay.Future.Partitions[0] != 3 {
		t.Errorf("future of %s: %+v", pay.Name, pay.Future)
	}
	if pay.Future != nil && pay.Future.Until == nil {
		t.Errorf("until not said though the retention is read: %+v", pay.Future)
	}
	if n := pay.Newest; pay.LastWrite != nil && !pay.NeverWritten && n != nil {
		t.Errorf("newest said with a last write that is known: %+v", n)
	}
	if rows["capteurs.iot"].Future == nil || len(rows["capteurs.iot"].Future.Partitions) != 2 {
		t.Errorf("capteurs.iot: %+v", rows["capteurs.iot"].Future)
	}
	if rows["archive-2023"].Future != nil {
		t.Errorf("a past date is future: %+v", rows["archive-2023"].Future)
	}
	if n := rows["essais.vide"].Newest; n != nil {
		t.Errorf("newest on a topic never written: %+v", n)
	}
	if n := rows["journal.audit"].Newest; n != nil && n.Clock != "LogAppendTime" {
		t.Errorf("clock: %+v", n)
	}
}

// The detail gives the stamp of each partition, the future one flagged, and the tour while the first reading is not done.
func TestTopicDetailCarriesTheNewestOfItsPartitions(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: topics32\n")
	r.run(2)
	var d struct {
		Partitions []struct {
			ID     int32       `json:"id"`
			Newest *partNewest `json:"newest"`
		} `json:"partitions"`
		Tour *tourOut `json:"tour"`
	}
	if st := r.get("/api/v1/clusters/demo/topics/paiements.transactions", &d); st != 200 {
		t.Fatalf("status %d", st)
	}
	if d.Tour == nil || d.Tour.Read != 0 || d.Tour.Total == 0 {
		t.Errorf("tour before the first reading: %+v", d.Tour)
	}
	r.c.coll.CollectNewest(r.ctx)
	d.Partitions, d.Tour = nil, nil
	r.get("/api/v1/clusters/demo/topics/paiements.transactions", &d)
	if d.Tour != nil && d.Tour.Read != d.Tour.Total {
		t.Logf("tour: %+v", d.Tour)
	}
	for _, p := range d.Partitions {
		if p.Newest == nil {
			t.Errorf("partition %d has no stamp", p.ID)
			continue
		}
		if p.Newest.Future != (p.ID == 3) {
			t.Errorf("partition %d: future %v", p.ID, p.Newest.Future)
		}
	}
}

// A message in the future holds the purge back only where the topic deletes by age with a limit that was read, in its own logs.
func TestRetainsByAge(t *testing.T) {
	day := int64(24 * time.Hour / time.Millisecond)
	ok := source.Topic{CleanupPolicy: "delete", RetentionRead: true, RetentionMs: 7 * day}
	for name, c := range map[string]struct {
		mod    func(*source.Topic)
		retain bool
	}{
		"delete with a limit":    {func(*source.Topic) {}, true},
		"limit of 0":             {func(tp *source.Topic) { tp.RetentionMs = 0 }, true},
		"compacted only":         {func(tp *source.Topic) { tp.CleanupPolicy = "compact" }, false},
		"compact and delete":     {func(tp *source.Topic) { tp.CleanupPolicy = "compact,delete" }, true},
		"no limit":               {func(tp *source.Topic) { tp.RetentionMs = -1 }, false},
		"configuration not read": {func(tp *source.Topic) { tp.RetentionRead = false }, false},
		"policy not read":        {func(tp *source.Topic) { tp.CleanupPolicy = "" }, false},
		"policy set on the topic": {func(tp *source.Topic) {
			tp.CleanupPolicy, tp.Config = "", map[string]string{"cleanup.policy": "delete"}
		}, true},
		"remote storage": {func(tp *source.Topic) { tp.RemoteStorage = true }, false},
	} {
		tp := ok
		c.mod(&tp)
		if got, _ := retainsByAge(&tp); got != c.retain {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// The sort on last_write puts the older of the last write and the latest date of the messages where the write is open.
func TestLastWriteSortKeyUsesTheOlderWhereOpen(t *testing.T) {
	a, b := int64(100), int64(40)
	open := &topicOut{LastWrite: &a, LastWriteOpen: true, Newest: &topicNewest{At: &b}}
	if k := newestSortKey(open); k != 40 {
		t.Errorf("open: %d", k)
	}
	if k := newestSortKey(&topicOut{LastWrite: &a, Newest: &topicNewest{At: &b}}); k != 100 {
		t.Errorf("closed: %d", k)
	}
	if k := newestSortKey(&topicOut{Newest: &topicNewest{At: &b}}); k != 40 {
		t.Errorf("unknown: %d", k)
	}
	if k := newestSortKey(&topicOut{}); k != 0 {
		t.Errorf("none: %d", k)
	}
}

// The advance posed on the registry is the one the partitions are judged with (the default while none is posed).
func TestFutureAheadFollowsTheSettingPosed(t *testing.T) {
	c := &Cluster{}
	if c.futureAhead() != config.DefaultFutureAhead {
		t.Errorf("default: %s", c.futureAhead())
	}
	a := 5 * time.Minute
	c.futureCfg.Store(&a)
	if c.futureAhead() != a {
		t.Errorf("posed: %s", c.futureAhead())
	}
}

// The diagnosis gets the stamps of the collector with the threshold in force, and signals only what keeps its data by age: the
// simulator reads retention.ms of the topics that hold a newest stamp (v32 C3b step 17c), so the topics of topics32 are signalled.
func TestFutureStampsFeedTheDiagnosis(t *testing.T) {
	r := newestRig(t)
	stamps := r.c.futureStamps(r.c.coll.Latest().Topology)
	future := map[string]bool{}
	for _, s := range stamps {
		if s.At > s.ReadAt+r.c.futureAhead().Milliseconds() {
			future[s.Topic] = true
		}
	}
	if !future[sim.Topics32Future] || !future["capteurs.iot"] {
		t.Fatalf("stamps: %v", future)
	}
	var issues struct {
		Items []diag.Issue `json:"items"`
	}
	r.get("/api/v1/clusters/demo/issues", &issues)
	signalled := false
	for _, iss := range issues.Items {
		if iss.Kind == diag.KindFutureTimestamp {
			signalled = true
		}
	}
	if !signalled {
		t.Errorf("not signalled though the retention is read: %+v", issues.Items)
	}
}

// The list at a past date says nothing of the newest or the future of today: they are read from the cluster now.
func TestTopicListAtAPastDateCarriesNoFuture(t *testing.T) {
	r := newestRig(t)
	var out struct {
		Items []newestRow `json:"items"`
	}
	r.run(6)
	at := r.clk.Now().Add(-45 * time.Second).UnixMilli()
	if st := r.get(fmt.Sprintf("/api/v1/clusters/demo/topics?limit=500&at=%d", at), &out); st != 200 {
		t.Fatalf("status %d", st)
	}
	for _, o := range out.Items {
		if o.Future != nil || o.Newest != nil {
			t.Fatalf("%s: newest %+v future %+v at a past date", o.Name, o.Newest, o.Future)
		}
	}
}
