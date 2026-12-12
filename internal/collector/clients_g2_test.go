package collector

import (
	"testing"

	"koncierge/internal/store"
)

type diskRows map[[3]string]store.ClientSeen

// flush writes what Dirty gives, as the flush does, and keeps it as the disk.
func (d diskRows) flush(tr *ClientTracker) {
	rows := tr.Dirty()
	for _, r := range rows {
		d[[3]string{r.Kind, r.Grp, r.Name}] = r
	}
	tr.Written(rows)
}

func (d diskRows) all() []store.ClientSeen {
	var out []store.ClientSeen
	for _, r := range d {
		out = append(out, r)
	}
	return out
}

// G2: a group refused for 30 h (a flush every hour) is written with its judged date moved on: after a restart it is not primed.
func TestClientsRefusedTimeIsWrittenInTheSinceRow(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0 - 30*dMs)
	disk := diskRows{}
	tr.Observe(t0, read("g", "a-1", "b-1"))
	tr.Observe(t0+hMs/2, read("g", "a-1", "b-1"))
	disk.flush(tr)
	for h := int64(1); h <= 30; h++ {
		tr.Observe(t0+h*hMs, []GroupSeen{{Name: "g", Read: false}})
		disk.flush(tr)
	}
	since := disk[[3]string{store.ClientKindSince, "g", ""}]
	if since.JudgedMs != t0+30*hMs-hMs/2 {
		t.Fatalf("since row written with judged %d ms after t0, want 29.5 h", since.JudgedMs-t0)
	}
	tr2 := NewClientTracker(t0 + 30*hMs)
	tr2.Load(disk.all())
	tr2.Resume(t0 + 30*hMs)
	if _, primed, ok := tr2.Since("g", t0+30*hMs); !ok || primed {
		t.Errorf("after the restart: primed %v ok %v, the group was observed 30 min", primed, ok)
	}
}
