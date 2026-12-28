package clusters

import (
	"fmt"
	"testing"
)

type receiversPage struct {
	Progress *MoveProgress `json:"progress"`
}

func TestMoveProgressReceivers(t *testing.T) {
	r := rigWith(t, openCluster)
	r.watched()
	id := r.slowJob(100_000, 8)
	var page receiversPage
	if st := r.get("/api/v1/clusters/demo/moves/"+fmt.Sprint(id), &page); st != 200 || page.Progress == nil {
		t.Fatalf("%d %+v", st, page)
	}
	p := page.Progress
	if len(p.Receivers) == 0 || len(p.Givers) != 1 || p.ETA == nil {
		t.Fatalf("receivers %+v, givers %+v", p.Receivers, p.Givers)
	}
	for _, rc := range p.Receivers {
		if rc.Rate <= 0 || rc.Rate > 110_000 || rc.EndMs > p.ETA.EndMs || rc.Disk == nil || rc.Disk.After <= rc.Disk.Used {
			t.Errorf("receiver: %+v, disk %+v", rc, rc.Disk)
		}
	}
	if g := p.Givers[0]; g.Bytes <= 0 || g.ServeBytes <= 0 || g.Disk == nil {
		t.Errorf("giver: %+v", g)
	}
}

func TestSeriesOnlyWhenAsked(t *testing.T) {
	r := rigWith(t, openCluster)
	r.watched()
	id := r.slowJob(100_000, 8)
	var page receiversPage
	if st := r.get("/api/v1/clusters/demo/moves/"+fmt.Sprint(id), &page); st != 200 || page.Progress.Series != nil {
		t.Fatalf("%d %+v", st, page.Progress.Series)
	}
	if st := r.get("/api/v1/clusters/demo/moves/"+fmt.Sprint(id)+"?series=1", &page); st != 200 || page.Progress.Series == nil {
		t.Fatalf("%d, no series", st)
	}
	s := page.Progress.Series
	if len(s.At) != len(page.Progress.Samples) || len(s.Brokers) != len(page.Progress.Receivers) {
		t.Fatalf("series: %+v", s)
	}
	for id, list := range s.Brokers {
		if len(list) != len(s.At) || list[len(list)-1] <= list[0] {
			t.Errorf("broker %d: %v", id, list)
		}
	}
}
