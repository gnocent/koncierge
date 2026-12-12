package clusters

import (
	"fmt"
	"testing"
	"time"
)

type impactTest struct {
	At            int64    `json:"at"`
	State         string   `json:"state"`
	Modes         []string `json:"modes"`
	Auto          bool     `json:"auto"`
	Mode          string   `json:"mode"`
	Since         int64    `json:"since"`
	Before        int64    `json:"before"`
	BeforeMissing bool     `json:"before_missing"`
	Offline       int      `json:"offline"`
	UnderMinISR   int      `json:"under_min_isr"`
	UnderRepl     int      `json:"under_replicated"`
	LeadersMoved  int      `json:"leaders_moved"`
	Coordinated   []struct {
		Group string `json:"group"`
		Now   int32  `json:"now"`
		Moved bool   `json:"moved"`
	} `json:"coordinated"`
	Returned *struct {
		LeftAt   int64 `json:"left_at"`
		JoinedAt int64 `json:"joined_at"`
		OutOfISR int   `json:"out_of_isr"`
	} `json:"returned"`
}

// A broker in service: the potential impact is the exposure that the page already gives, and only that mode is offered.
func TestBrokerImpactOfABrokerInServiceIsItsExposure(t *testing.T) {
	r := newRig(t)
	r.run(8)
	var got impactTest
	if st := r.get("/api/v1/clusters/demo/brokers/1/impact", &got); st != 200 || got.Mode != "potential" || got.State != "up" || len(got.Modes) != 1 || got.Auto {
		t.Fatalf("%d %+v", st, got)
	}
	var exp struct {
		Offline         int `json:"offline"`
		UnderMinISR     int `json:"under_min_isr"`
		UnderReplicated int `json:"under_replicated"`
		LeadersMoved    int `json:"leaders_moved"`
	}
	r.get("/api/v1/clusters/demo/exposure?scope=broker&name=1", &exp)
	if got.Offline != exp.Offline || got.UnderMinISR != exp.UnderMinISR || got.UnderRepl != exp.UnderReplicated || got.LeadersMoved != exp.LeadersMoved || got.LeadersMoved == 0 {
		t.Errorf("impact %+v, exposure %+v", got, exp)
	}
	// The real mode of a broker that has not left (a page whose date moved): the potential answers, not an error.
	var asked struct {
		Mode string `json:"mode"`
	}
	if st := r.get("/api/v1/clusters/demo/brokers/1/impact?mode=real", &asked); st != 200 || asked.Mode != "potential" {
		t.Errorf("real mode of a broker that has not left: %d %+v", st, asked)
	}
	if st := r.get("/api/v1/clusters/demo/brokers/99/impact", nil); st != 404 {
		t.Errorf("unknown broker: %d", st)
	}
	if st := r.get("/api/v1/clusters/demo/brokers/1/impact?mode=x", nil); st != 400 {
		t.Errorf("unknown mode: %d", st)
	}
}

// A broker that is lost is read in the real mode at once, against the cluster as it was before its departure; one that came back is
// offered both, and says what is not back.
func TestBrokerImpactOfALostBrokerAndOfOneThatCameBack(t *testing.T) {
	r := newRig(t)
	r.run(8)
	if err := r.sim.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Minute)
	r.run(4)
	var lost impactTest
	if st := r.get("/api/v1/clusters/demo/brokers/2/impact", &lost); st != 200 {
		t.Fatalf("status %d", st)
	}
	if lost.State != "lost" || lost.Mode != "real" || !lost.Auto || len(lost.Modes) != 2 || lost.Since == 0 || lost.Before != lost.Since-1 || lost.BeforeMissing {
		t.Fatalf("lost: %+v", lost)
	}
	if lost.LeadersMoved == 0 {
		t.Errorf("the broker led partitions and no leader moved: %+v", lost)
	}
	if err := r.sim.BrokerUp(2); err != nil {
		t.Fatal(err)
	}
	r.run(4)
	var back impactTest
	if st := r.get("/api/v1/clusters/demo/brokers/2/impact", &back); st != 200 {
		t.Fatalf("status %d", st)
	}
	if back.State != "returned" || back.Mode != "potential" || back.Auto || len(back.Modes) != 2 {
		t.Fatalf("returned, asked without a mode: %+v", back)
	}
	if st := r.get("/api/v1/clusters/demo/brokers/2/impact?mode=real", &back); st != 200 || back.Returned == nil || back.Returned.LeftAt == 0 || back.Returned.JoinedAt < back.Returned.LeftAt {
		t.Fatalf("returned, real: %d %+v", st, back)
	}
}

// A broker that says nothing: its silence is the departure, the cluster before it is the one of the instant before.
func TestBrokerImpactOfAMuteBroker(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: mute\n")
	r.run(8)
	for i := 0; i < 8; i++ {
		r.clk.Advance(30 * time.Second)
		r.run(2)
	}
	var got impactTest
	if st := r.get("/api/v1/clusters/demo/brokers/7/impact", &got); st != 200 {
		t.Fatalf("status %d", st)
	}
	if got.State != "mute" || got.Mode != "real" || !got.Auto || got.Since == 0 || got.Before != got.Since-1 {
		t.Fatalf("mute: %+v", got)
	}
}

// At a date in the past, the broker is read as it was then: lost at that date, not as it is now.
func TestBrokerImpactAtADateWhenTheBrokerWasLost(t *testing.T) {
	r := newRig(t)
	r.run(8)
	if err := r.sim.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Minute)
	r.run(4)
	lostAt := r.clk.Now().Add(-time.Second).UnixMilli() // before the capture that will see it back
	if err := r.sim.BrokerUp(2); err != nil {
		t.Fatal(err)
	}
	r.run(20)
	var past impactTest
	if st := r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/2/impact?at=%d", lostAt), &past); st != 200 || past.State != "lost" || past.Mode != "real" {
		t.Fatalf("past: %d %+v", st, past)
	}
}

// An isolated broker (still answering, out of the metadata): read in the real mode, from the instant before it was not listed.
func TestBrokerImpactOfAnIsolatedBroker(t *testing.T) {
	r := newRig(t)
	r.run(8)
	down := int32(12)
	if err := r.sim.BrokerDown(down); err != nil {
		t.Fatal(err)
	}
	r.c.coll.SetSource(&isolating{Source: r.c.src, ids: []int32{down}})
	r.clk.Advance(time.Minute)
	r.c.coll.CollectTopology(r.ctx)
	var got impactTest
	if st := r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/%d/impact", down), &got); st != 200 {
		t.Fatalf("status %d", st)
	}
	fenced := r.c.coll.Latest().Topology.Fenced
	if got.State != "isolated" || got.Mode != "real" || !got.Auto || len(fenced) != 1 || got.Since != fenced[0].Since || got.Before != got.Since-1 {
		t.Fatalf("isolated: %+v, fenced %+v", got, fenced)
	}
}
