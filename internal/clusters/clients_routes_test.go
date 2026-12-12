package clusters

import (
	"fmt"
	"net/url"
	"slices"
	"testing"
	"time"

	"koncierge/internal/sim"
)

// play makes hours pass with a reading of the topology every 10 minutes (a longer silence is time not observed for the follow).
func (r *rig) play(hours int) {
	for i := 0; i < hours*6; i++ {
		r.c.coll.CollectTopology(r.ctx)
		r.clk.Advance(10 * time.Minute)
	}
	r.c.coll.CollectTopology(r.ctx)
}

type clientsOutT struct {
	New       []string `json:"new"`
	NewTotal  int      `json:"new_total"`
	Gone      []string `json:"gone"`
	GoneTotal int      `json:"gone_total"`
	Churning  bool     `json:"churning"`
	Unread    bool     `json:"unread"`
	SinceMs   int64    `json:"since_ms"`
	ReadyMs   int64    `json:"ready_ms"`
}

type clientsPage struct {
	Clients *clientsOutT `json:"clients"`
}

func (r *rig) clientsOf(group, query string) (int, *clientsOutT) {
	var p clientsPage
	s := r.get("/api/v1/clusters/demo/groups/"+group+query, &p)
	return s, p.Clients
}

// Ten days of the preset: the names new (24 h) and gone (24 h) of the groups, the true date of the address gone, nothing for a
// past date, 404 for a group that does not exist, the names that change are not listed.
func TestClientsRoutes(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    sim: clients\n")
	r.play(238) // two hours after sim.ClientsGrow, the 10th day: the new names of checkout-api and the gone names of report-builder are told
	if s, c := r.clientsOf("checkout-api", ""); s != 200 || c == nil || c.Unread || c.ReadyMs != 0 || !slices.Equal(c.New, []string{"checkout-api-4", "checkout-api-5"}) || c.NewTotal != 2 {
		t.Fatalf("checkout-api: %d %+v", s, c)
	}
	if s, c := r.clientsOf("report-builder", ""); s != 200 || c == nil || c.GoneTotal != 2 || len(c.Gone) != 2 || c.NewTotal != 0 {
		t.Fatalf("report-builder: %d %+v", s, c)
	}
	if s, c := r.clientsOf("event-fanout", ""); s != 200 || c == nil || !c.Churning || len(c.New) != 0 {
		t.Errorf("event-fanout: %d %+v", s, c)
	}
	var topo struct {
		SinceMs   int64 `json:"since_ms"`
		GoneHosts []struct {
			Host   string `json:"host"`
			LastMs int64  `json:"last_ms"`
			SpanMs int64  `json:"span_ms"`
		} `json:"gone_hosts"`
	}
	if s := r.get("/api/v1/clusters/demo/consumers/topology", &topo); s != 200 || len(topo.GoneHosts) == 0 {
		t.Fatalf("topology: %d %+v", s, topo)
	}
	now := r.clk.Now().UnixMilli()
	for _, h := range topo.GoneHosts { // the true last sight, not the date of the judgement
		if h.LastMs <= 0 || h.LastMs >= now-2*3600_000 || h.SpanMs < 7*24*3600_000 {
			t.Errorf("address gone: %+v at %d", h, now)
		}
	}
	if s, c := r.clientsOf("nope", ""); s != 404 || c != nil {
		t.Errorf("a group that does not exist: %d %+v", s, c)
	}
	if s, c := r.clientsOf("checkout-api", fmt.Sprintf("?at=%d", now-48*3600_000)); s != 200 || c != nil {
		t.Errorf("a past date has no clients: %d %+v", s, c)
	}
	r.play(24) // a day later the names new and gone are no longer shown
	if _, c := r.clientsOf("report-builder", ""); c == nil || c.GoneTotal != 0 || c.Gone != nil {
		t.Errorf("gone after 24 h: %+v", c)
	}
	if _, c := r.clientsOf("checkout-api", ""); c == nil || c.NewTotal != 0 {
		t.Errorf("new after 24 h: %+v", c)
	}
}

// Under 24 h of follow, nothing is told new and the page says when it will be.
func TestClientsRoutesBeforeTheFirstDay(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    sim: clients\n")
	r.play(3)
	if s, c := r.clientsOf("checkout-api", ""); s != 200 || c == nil || c.NewTotal != 0 || c.ReadyMs <= r.clk.Now().UnixMilli() {
		t.Fatalf("%d %+v", s, c)
	}
}

type holdersOutT struct {
	Holders []struct {
		Topic     string `json:"topic"`
		Partition int32  `json:"partition"`
		Member    string `json:"member"`
		Since     int64  `json:"since"`
	} `json:"holders"`
	Unread bool `json:"unread"`
}

func (r *rig) holdersOf(group, query string) (int, holdersOutT) {
	var h holdersOutT
	s := r.get("/api/v1/clusters/demo/groups/"+url.PathEscape(group)+"/holders"+query, &h)
	return s, h
}

// A group the account may not describe: the page says nothing of its clients (none described) and the route has no holder, never a
// guess from an older reading.
func TestClientsRoutesRightMissing(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    sim: split31\n")
	r.play(2)
	if s, c := r.clientsOf("fraude-refuse", ""); s != 200 || (c != nil && (len(c.New) != 0 || len(c.Gone) != 0 || c.NewTotal != 0 || c.GoneTotal != 0)) {
		t.Errorf("clients of a group not described: %d %+v", s, c)
	}
	if s, h := r.holdersOf("fraude-refuse", ""); s != 200 || h.Holders == nil || len(h.Holders) != 0 || !h.Unread {
		t.Errorf("holders of a group not described: %d %+v", s, h)
	}
}

// A share group has several readers on a partition: the page and the route answer, the route names a holder per partition and member.
func TestClientsRoutesShareGroup(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    sim: kafka4\n")
	r.play(2)
	if s, c := r.clientsOf("notifications-mail-dispatch", ""); s != 200 || c == nil || c.Unread || c.NewTotal != 0 || c.GoneTotal != 0 {
		t.Errorf("clients of a share group: %d %+v", s, c)
	}
	if s, h := r.holdersOf("notifications-mail-dispatch", ""); s != 200 || h.Holders == nil {
		t.Errorf("holders of a share group: %d %+v", s, h)
	}
}

// A group whose coordinator is lost is not listed: the page and the route answer 404 (the group is not described, so the follow
// keeps its dates and tells no new, no gone). "Unread" is only seen for a group listed, read once and refused since, which the
// presets cannot do: the collector tests play it.
func TestClientsRoutesUnread(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    sim: suite\n")
	r.play(2)
	name := sim.SuiteLostNames()[0]
	if s, c := r.clientsOf(name, ""); s != 200 || c == nil || c.Unread {
		t.Fatalf("before the loss: %d %+v", s, c)
	}
	if err := r.sim.BrokerDown(sim.SuiteLostBroker); err != nil {
		t.Fatal(err)
	}
	r.play(1)
	if s, c := r.clientsOf(name, ""); s != 404 || c != nil {
		t.Errorf("a group not listed: %d %+v", s, c)
	}
	if s, _ := r.holdersOf(name, ""); s != 404 {
		t.Errorf("holders of a group not listed: %d", s)
	}
}

// The holders at a past date, for a group the history does not know at that date, and for a group that does not exist.
func TestHoldersRoute(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    sim: clients\n")
	r.play(30)
	if s, h := r.holdersOf("checkout-api", ""); s != 200 || len(h.Holders) == 0 {
		t.Errorf("holders now: %d %+v", s, h)
	}
	now := r.clk.Now().UnixMilli()
	if s, h := r.holdersOf("checkout-api", fmt.Sprintf("?at=%d", now-3600_000)); s != 200 || h.Holders == nil {
		t.Errorf("holders in the past: %d %+v", s, h)
	}
	if s, _ := r.holdersOf("nope", ""); s != 404 {
		t.Errorf("a group that does not exist: %d", s)
	}
}

// A group whose coordinator is lost is not listed, but the page of the group knows it (live): the holders say "not read", as the
// page does, not "unknown group".
func TestHoldersRouteOfAGroupWithLostCoordinatorIsUnread(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    sim: suite\n")
	r.play(2)
	name := sim.SuiteLostNames()[0]
	if err := r.sim.BrokerDown(sim.SuiteLostBroker); err != nil {
		t.Fatal(err)
	}
	r.play(3) // lost "for two readings in a row"
	r.c.coll.CollectOffsets(r.ctx)
	if s, h := r.holdersOf(name, ""); s != 200 || !h.Unread || h.Holders == nil || len(h.Holders) != 0 {
		t.Errorf("holders of a group whose coordinator is lost: %d %+v", s, h)
	}
}
