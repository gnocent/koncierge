package clusters

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/collector"
)

type blocksOut struct {
	Blocks []struct {
		ID    string
		Lines []struct{ Kind, Class string }
		Band  []struct{ Status string }
		// Summary is the same as the item of the list.
		Summary struct{ Racks int }
	}
}

func (rr *rolesRig) blocks(who, ids string) (int, blocksOut) {
	rr.t.Helper()
	status, body := rr.must(who, localPassword).do("GET", "/api/v1/fleet/blocks?ids="+ids, nil)
	var out blocksOut
	if status == 200 {
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			rr.t.Fatalf("%v: %s", err, body)
		}
	}
	return status, out
}

// A block carries the problems and risks of its cluster, not its operations, and the band of its health.
func TestFleetBlockBody(t *testing.T) {
	rr := fleetRig(t)
	status, out := rr.blocks("root", "prod-b,prod-a")
	if status != 200 || len(out.Blocks) != 2 || out.Blocks[0].ID != "prod-b" || out.Blocks[1].ID != "prod-a" {
		t.Fatalf("%d %+v", status, out)
	}
	b := out.Blocks[0]
	if len(b.Lines) == 0 || b.Band == nil || b.Summary.Racks == 0 {
		t.Errorf("%+v", b)
	}
	for _, l := range b.Lines {
		if l.Class != ClassProblem && l.Class != ClassRisk {
			t.Errorf("line %+v is neither a problem nor a risk", l)
		}
	}
	// a cluster that is being read has an empty body, never null
	_, w := rr.blocks("root", "waiting")
	if len(w.Blocks) != 1 || w.Blocks[0].Lines == nil || len(w.Blocks[0].Lines) != 0 {
		t.Errorf("waiting: %+v", w)
	}
}

// The role is checked on each identifier; the answer does not tell what exists.
func TestFleetBlocksCheckTheRoleOfEachIdentifier(t *testing.T) {
	rr := fleetRig(t)
	rr.addLocal("lena", auth.RoleNone, map[string]auth.Role{"prod-a": auth.RoleReader})
	status, out := rr.blocks("lena", "prod-b,nope,prod-a,prod-a,gone")
	if status != 200 || len(out.Blocks) != 1 || out.Blocks[0].ID != "prod-a" {
		t.Errorf("%d %+v", status, out)
	}
	if status, _ := rr.blocks("lena", ""); status != 400 {
		t.Errorf("no id: %d", status)
	}
	var many []string
	for i := 0; i < 61; i++ {
		many = append(many, fmt.Sprintf("c%d", i))
	}
	if status, _ := rr.blocks("lena", strings.Join(many, ",")); status != 400 {
		t.Errorf("61 ids: %d", status)
	}
}

// The band is read from the history once a minute at most.
func TestFleetBandIsKeptForAMinute(t *testing.T) {
	rr := fleetRig(t)
	c, _ := rr.reg.Get("prod-a")
	c.band(rr.t.Context())
	first := c.bands.at
	if first == 0 {
		t.Fatal("no band kept")
	}
	rr.clk.Advance(30 * time.Second)
	c.band(rr.t.Context())
	if c.bands.at != first {
		t.Error("read again before a minute")
	}
	rr.clk.Advance(40 * time.Second)
	c.band(rr.t.Context())
	if c.bands.at == first {
		t.Error("not read again after a minute")
	}
}

// The body of a lost cluster dates the summary it keeps; that of a cluster read now has no date.
func TestTheFleetBlockOfALostClusterDatesItsSummary(t *testing.T) {
	r := newRig(t)
	r.run(2)
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	read := r.clk.Now().UnixMilli()
	if b := r.c.blockOf(r.ctx, true); b.SummaryAt != 0 {
		t.Errorf("ok: %d", b.SummaryAt)
	}
	r.clk.Advance(time.Minute)
	r.c.health = func() collector.Health {
		return collector.Health{LastTopologyAt: r.clk.Now().UnixMilli(), TopologyError: "dial tcp: refused", LastOffsetsAt: 1}
	}
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	if b := r.c.blockOf(r.ctx, true); b.SummaryAt != read || b.Summary.Produce == nil {
		t.Errorf("lost: %d %+v", b.SummaryAt, b.Summary)
	}
	r.c.SettleRates()
}
