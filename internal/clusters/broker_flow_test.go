package clusters

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"koncierge/internal/api"
	"koncierge/internal/diag"
)

type flowTest struct {
	At             int64                 `json:"at"`
	Live           bool                  `json:"live"`
	Racks          []string              `json:"racks"`
	SizesEstimated bool                  `json:"sizes_estimated"`
	Produced       *brokerFlowRate       `json:"produced"`
	Read           *brokerFlowRate       `json:"read"`
	Disks          []diag.BrokerFlowDisk `json:"disks"`
	DiskLimits     diag.DiskLimits       `json:"disk_limits"`
	Coordinates    *int                  `json:"coordinates"`
	GroupsPartial  bool                  `json:"groups_partial"`
	RatesAt        int64                 `json:"rates_at"`
	Rates          string                `json:"rates"`
	RatesKeptMs    int64                 `json:"rates_kept_ms"`
	diag.BrokerFlow
}

// The write and the read of a broker are those of the lot, whatever the date.
func TestBrokerFlowTotals(t *testing.T) {
	r := newRig(t)
	r.run(4 * 30)
	at := r.clk.Now().UnixMilli() - 60_000
	for _, q := range []string{"", fmt.Sprintf("?at=%d", at)} {
		var lot struct {
			Brokers []struct {
				ID    int32
				Cells map[string]struct {
					Value              float64
					Estimated, Partial bool
				}
			}
		}
		var got flowTest
		if status := r.get("/api/v1/clusters/demo/brokers/lot"+q, &lot); status != 200 {
			t.Fatalf("lot%s: %d", q, status)
		}
		if status := r.get("/api/v1/clusters/demo/brokers/1/flow"+q, &got); status != 200 {
			t.Fatalf("flow%s: %d", q, status)
		}
		for name, rate := range map[string]*brokerFlowRate{"bytes_in": got.Produced, "bytes_out": got.Read} {
			cell, ok := lot.Brokers[0].Cells[name]
			if !ok || rate == nil || rate.Bytes != cell.Value || rate.Estimated != cell.Estimated || rate.Partial != cell.Partial {
				t.Errorf("%s%s: %+v against %+v", name, q, rate, cell)
			}
		}
		if len(got.Disks) == 0 || got.DiskLimits != (diag.DiskLimits{Warn: 85, Bad: 95}) {
			t.Errorf("disks%s: %+v %+v", q, got.Disks, got.DiskLimits)
		}
	}
}

func TestBrokerFlowRoute(t *testing.T) {
	r := newRig(t)
	r.run(8)
	var got flowTest
	if status := r.get("/api/v1/clusters/demo/brokers/1/flow", &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	var detail struct {
		Leaders, Replicas int
		Items             []struct{ Size int64 }
	}
	r.get("/api/v1/clusters/demo/brokers/1", &detail)
	var want, size int64
	for _, it := range detail.Items {
		want += it.Size
	}
	leads, copies := 0, 0
	for _, row := range got.Rows {
		leads, copies, size = leads+row.Leads, copies+row.Copies, size+*row.Size
	}
	if o := got.Others; o != nil {
		leads, copies, size = leads+o.Leads, copies+o.Copies, size+*o.Size
	}
	if leads != detail.Leaders || leads+copies != detail.Replicas || size != want || got.SizesEstimated {
		t.Errorf("leads %d, copies %d, size %d against %d, %d, %d", leads, copies, size, detail.Leaders, detail.Replicas, want)
	}
	var m struct{ Racks []struct{ Name string } }
	r.get("/api/v1/clusters/demo/map", &m)
	var racks []string
	for _, x := range m.Racks {
		racks = append(racks, x.Name)
	}
	if !got.Live || got.At == 0 || !slices.Equal(got.Racks, racks) || got.Messages == nil || *got.Messages <= 0 || len(got.CopiedOut) == 0 {
		t.Errorf("answer: %+v", got)
	}
	var past flowTest
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/1/flow?at=%d", got.At-30_000), &past); status != 200 || past.Live || !past.SizesEstimated {
		t.Errorf("past: %d %+v", status, past)
	}
	if status := r.get("/api/v1/clusters/demo/brokers/99/flow", nil); status != 404 {
		t.Errorf("unknown broker: %d", status)
	}
}

// The fields of the Go types, the embedded ones included, are exactly the properties of the OpenAPI.
func TestBrokerFlowRouteContract(t *testing.T) {
	var doc schemaNode
	if err := yaml.Unmarshal(api.OpenAPI, &doc); err != nil {
		t.Fatal(err)
	}
	for name, typ := range map[string]any{"BrokerFlow": brokerFlowOut{}, "BrokerFlowRow": diag.BrokerFlowRow{}, "BrokerFlowOthers": diag.BrokerFlowOthers{},
		"BrokerFlowPart": diag.BrokerFlowPart{}, "BrokerFlowHot": diag.BrokerFlowHot{}, "BrokerFlowRack": diag.BrokerFlowRack{},
		"BrokerFlowRate": brokerFlowRate{}, "BrokerFlowDisk": diag.BrokerFlowDisk{}, "BrokerFlowDiskLimits": diag.DiskLimits{},
		"BrokerFlowGroup": diag.BrokerFlowGroup{}, "BrokerFlowFrom": diag.BrokerFlowFrom{}, "BrokerFlowGroupsOthers": diag.BrokerFlowGroupsOthers{}} {
		var fields []string
		for _, f := range reflect.VisibleFields(reflect.TypeOf(typ)) {
			if tag, _, _ := strings.Cut(f.Tag.Get("json"), ","); tag != "" {
				fields = append(fields, tag)
			}
		}
		slices.Sort(fields)
		props := contractResolve(t, doc, schemaNode{"$ref": "#/components/schemas/" + name})["properties"].(schemaNode)
		if documented := slices.Sorted(maps.Keys(props)); !slices.Equal(fields, documented) {
			t.Errorf("%s: %v in Go, %v in the OpenAPI", name, fields, documented)
		}
	}
}

// The consumer groups are those of the board filtered on the broker, with their state there.
func TestBrokerFlowGroups(t *testing.T) {
	r := boardRig(t, "verdicts")
	seen := 0
	for _, b := range r.c.coll.Latest().Topology.Brokers {
		board := r.board(t, fmt.Sprintf("?broker=%d", b.ID))
		var got flowTest
		if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/%d/flow", b.ID), &got); status != 200 {
			t.Fatalf("status %d", status)
		}
		var want, have []string
		late := 0
		for _, row := range board.Rows {
			want = append(want, row.Name)
			if row.late() {
				late++
			}
		}
		for _, g := range got.Groups {
			have = append(have, g.Name)
			i := slices.IndexFunc(board.Rows, func(row boardRow) bool { return row.Name == g.Name })
			if i < 0 || g.Verdict != board.Rows[i].Verdict || g.LastAdvance != board.Rows[i].LastAdvance || g.Late != board.Rows[i].late() {
				t.Errorf("broker %d, %s: %+v", b.ID, g.Name, g)
			}
			if g.Bytes != nil && *g.Bytes > 0 {
				seen++
			}
		}
		slices.Sort(want)
		slices.Sort(have)
		if got.GroupsOthers != nil || !slices.Equal(want, have) || got.GroupsTotal != len(want) || got.GroupsLate != late {
			t.Errorf("broker %d: %v (%d, %d late), the board %v (%d late)", b.ID, have, got.GroupsTotal, got.GroupsLate, want, late)
		}
		coordinated := 0
		for _, g := range r.c.coll.Latest().Topology.Groups {
			if g.Coordinator == b.ID {
				coordinated++
			}
		}
		if got.Coordinates == nil || *got.Coordinates != coordinated {
			t.Errorf("broker %d coordinates %v, want %d", b.ID, got.Coordinates, coordinated)
		}
	}
	if seen == 0 {
		t.Error("no group reads a byte anywhere")
	}
}

// A coordinator that does not answer leaves its consumer groups out: the answer says that the list is not whole.
func TestBrokerFlowGroupsPartial(t *testing.T) {
	r := newRig(t)
	r.run(8)
	var got flowTest
	if status := r.get("/api/v1/clusters/demo/brokers/1/flow", &got); status != 200 || got.GroupsPartial {
		t.Fatalf("whole: %d %v", status, got.GroupsPartial)
	}
	down := r.c.coll.Latest().Topology.Groups[0].Coordinator
	if err := r.sim.BrokerDown(down); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(15 * time.Second)
	r.c.coll.CollectTopology(r.ctx)
	got = flowTest{}
	asked := down%3 + 1
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/%d/flow", asked), &got); status != 200 || !got.GroupsPartial || got.Coordinates != nil {
		t.Errorf("partial: %d %v %v", status, got.GroupsPartial, got.Coordinates)
	}
}
