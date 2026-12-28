package clusters

import (
	"errors"
	"fmt"
	"testing"

	"koncierge/internal/connect"
	connectfake "koncierge/internal/connect/fake"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

func TestConnectWorkersLoad(t *testing.T) {
	list := []connect.Connector{
		{Name: "a", Worker: "w2:8083", Tasks: []connect.Task{{ID: 0, State: connect.Running, Worker: "w2:8083"}, {ID: 1, State: connect.Failed, Worker: "w1:8083"}}},
		{Name: "b", Worker: "w1:8083", Tasks: []connect.Task{{ID: 0, State: connect.Unassigned, Worker: "w1:8083"}, {ID: 1, State: connect.Unassigned}}},
	}
	got := workersLoad(list)
	if len(got) != 2 || got[0].ID != "w1:8083" || got[0].Tasks[connect.Failed] != 1 || got[0].Connectors != 1 || got[1].Tasks[connect.Running] != 1 {
		t.Errorf("load: %+v", got)
	}
	if got[0].Tasks[connect.Unassigned] != 0 {
		t.Errorf("an unassigned task belongs to no worker: %+v", got[0])
	}
	if n := unassignedTasks(list); n != 2 {
		t.Errorf("unassigned: %d", n)
	}
}

func TestConnectWorkersHeldNames(t *testing.T) {
	var list []connect.Connector
	for i := range maxHeldNames + 3 {
		list = append(list, connect.Connector{Name: fmt.Sprintf("c%02d", i), Worker: "w1:8083", Tasks: []connect.Task{{ID: 0, State: connect.Running, Worker: "w1:8083"}, {ID: 1, State: connect.Failed, Worker: "w2:8083"}}})
	}
	w := workersLoad(list)[0]
	if w.Connectors != maxHeldNames+3 || len(w.Held) != maxHeldNames || w.HeldMore != 3 || w.Held[0].Name != "c00" || w.Held[0].Tasks[connect.Running] != 1 || len(w.Held[0].Tasks) != 1 {
		t.Errorf("held: %d more %d first %+v", len(w.Held), w.HeldMore, w.Held[0])
	}
}

func workerMember(id, url, leader string, delay int32, errCode int16) source.Member {
	return source.Member{ID: id, Worker: &kafkaclient.ConnectWorker{URL: url, Assigned: true, Leader: leader, AssignError: errCode, DelayMs: delay, DelayRead: true}}
}

func TestConnectGroupOf(t *testing.T) {
	ids := []string{"10.0.0.1:8083", "10.0.0.2:8083"}
	mine := source.Group{Name: "connect-main", ProtocolType: protocolTypeConnect, Members: []source.Member{
		workerMember("m1", "http://10.0.0.1:8083/", "m1", 20000, 0),
		workerMember("m2", "http://10.0.0.2:8083/", "m1", 20000, 5),
	}}
	g, amb := connectGroupOf([]source.Group{{Name: "orders", ProtocolType: "consumer"}, mine}, ids)
	if amb || g == nil || g.Name != "connect-main" || g.Leader != "10.0.0.1:8083" || g.AssignError != 5 || g.DelayMs != 20000 || !g.DelayRead {
		t.Errorf("group: %+v ambiguous=%v", g, amb)
	}
	// Two groups with a worker of the cluster: none is chosen.
	other := mine
	other.Name = "connect-other"
	if g, amb := connectGroupOf([]source.Group{mine, other}, ids); g != nil || !amb {
		t.Errorf("two groups: %+v %v", g, amb)
	}
	// A group on other addresses (a load balancer), a group not described, an assignment not read: nothing is invented.
	if g, amb := connectGroupOf([]source.Group{mine}, []string{"lb:8083"}); g != nil || amb {
		t.Errorf("another address: %+v %v", g, amb)
	}
	undescribed := mine
	undescribed.Undescribed = true
	if g, _ := connectGroupOf([]source.Group{undescribed}, ids); g != nil {
		t.Errorf("undescribed: %+v", g)
	}
	bare := source.Group{Name: "connect-main", ProtocolType: protocolTypeConnect, Members: []source.Member{{ID: "m1", Worker: &kafkaclient.ConnectWorker{URL: "http://10.0.0.1:8083"}}}}
	if g, _ := connectGroupOf([]source.Group{bare}, ids); g == nil || g.Leader != "" || g.DelayRead {
		t.Errorf("assignment not read: %+v", g)
	}
}

// The route reads what the background read: three calls, zero request to Connect; the workers come from the connectors, and the group
// is tied only when a group of the collection announces one of their addresses.
func TestConnectHealthRoute(t *testing.T) {
	h := newPathCounter(connectfake.Demo())
	r := connectOn(t, h)
	r.c.ReadConnectNow(r.ctx)
	before := h.count("/connectors")
	var out connectHealthOut
	for i := 0; i < 3; i++ {
		if st := r.get("/api/v1/clusters/demo/connect-health", &out); st != 200 {
			t.Fatalf("status %d", st)
		}
	}
	if n := h.count("/connectors"); n != before {
		t.Errorf("the route asked Connect %d times", n-before)
	}
	if len(out.Clusters) != 1 || out.Clusters[0].Name != "main" || !out.Clusters[0].Reachable || len(out.Clusters[0].Workers) == 0 || out.Clusters[0].Group != nil {
		t.Errorf("health: %+v", out)
	}
	if cl := out.Clusters[0]; cl.State != "ok" || cl.At == 0 {
		t.Errorf("a reading that succeeded says its date: %q %d", cl.State, cl.At)
	}
	if !out.RisksJudged {
		t.Errorf("the topology is read here: the risks are judged")
	}
	if st := r.get("/api/v1/clusters/nope/connect-health", &out); st != 404 {
		t.Errorf("unknown cluster: %d", st)
	}
}

// /health is asked apart from the readings, and folded by the readings that succeed: the same state in a row counts its readings, a
// Connect that does not answer folds nothing.
func TestConnectHealthIsFoldedByTheReadings(t *testing.T) {
	f := connectfake.Demo()
	h := newPathCounter(f)
	r := connectOn(t, h)
	cc := r.c.connects[0]
	step := func() map[string]addrHealth {
		r.c.ReadConnectNow(r.ctx)
		cc.hr.wg.Wait()
		return cc.snapshot().health
	}
	step() // the first round is asked, nobody has folded it yet
	got := step()
	if len(got) != 1 {
		t.Fatalf("addresses: %+v", got)
	}
	var addr string
	for a, v := range got {
		addr = a
		if v.State != connect.HealthHealthy {
			t.Errorf("healthy: %+v", v)
		}
	}
	f.SetHealth(500, `{"status":"unhealthy","message":"flushing"}`)
	// The round that a reading folds is the one asked at its start or the one before: the state is seen within two readings, then
	// the readings add to the count.
	var v addrHealth
	for i := 0; i < 3 && v.State != connect.HealthUnhealthy; i++ {
		v = step()[addr]
	}
	if v.State != connect.HealthUnhealthy || v.Status != 500 || v.Message != "flushing" || v.Reads < 1 || v.Reads > 2 {
		t.Fatalf("seen: %+v", v)
	}
	// On a loaded machine a reading may be done before its own round answers, right after one that folded at once: it adds nothing,
	// the next one does.
	next := v
	for i := 0; i < 2 && next.Reads == v.Reads; i++ {
		next = step()[addr]
	}
	if next.Reads != v.Reads+1 || next.Since != v.Since {
		t.Errorf("twice: %+v after %+v", next, v)
	}
	// A reading that fails folds nothing and drops the round: Connect silent, the state stays as the last good reading left it.
	f.SetHealth(0, "")
	if n := h.count("/health"); n < 4 {
		t.Errorf("/health asked %d times", n)
	}
}

// The route says what the readings kept; without the stream of __consumer_offsets the rebalances are "not read", never "none".
func TestConnectHealthSaysWhatTheReadingsKept(t *testing.T) {
	r := connectOn(t, newPathCounter(connectfake.Demo()))
	r.c.ReadConnectNow(r.ctx)
	rd := r.c.connects[0].snapshot()
	rd.suspects = map[string]suspect{"w1:8083": {Reason: "unhealthy", Since: 0}}
	rd.okAt = 6 * minute
	rd.health = map[string]addrHealth{"http://w1:8083": {State: connect.HealthUnhealthy, At: 5}}
	it := connectHealthCluster{Workers: []workerLoad{{ID: "w1:8083"}, {ID: "w2:8083"}}, Group: &workerGroup{Name: "connect-main", Leader: "w2:8083", DelayMs: 20000, DelayRead: true}}
	r.c.fillWorkers(r.ctx, &it, rd)
	if w := it.Workers[0]; w.Health != connect.HealthUnhealthy || w.Suspect == nil || w.Suspect.Reason != "unhealthy" || w.Leader {
		t.Errorf("w1: %+v", w)
	}
	if w := it.Workers[1]; !w.Leader || w.Suspect != nil || w.Health != "" {
		t.Errorf("w2: %+v", w)
	}
	if it.DelayMs != 20000 || it.Blocked || len(it.Addresses) != 1 {
		t.Errorf("wait: %+v", it)
	}
	if it.Rebalances == nil || it.Rebalances.Read || it.Rebalances.N24h != 0 {
		t.Errorf("no stream must say not read: %+v", it.Rebalances)
	}
}

// A worker of the group that runs nothing is a worker: it is listed, and it can be suspect (arbitrage 3).
func TestConnectWorkersWithoutTaskAreTheMembersOfTheGroup(t *testing.T) {
	list := []connect.Connector{{Name: "a", Worker: "w1:8083", Tasks: []connect.Task{{ID: 0, State: connect.Running, Worker: "w1:8083"}}}}
	grp := source.Group{Name: "connect-main", ProtocolType: protocolTypeConnect, Members: []source.Member{
		workerMember("m1", "http://w1:8083/", "m1", 0, 0),
		workerMember("m2", "http://w0:8083/", "m1", 0, 7),
	}}
	g, _ := connectGroupOf([]source.Group{grp}, []string{"w1:8083"})
	got := withMembers(workersLoad(list), g)
	if len(got) != 2 || got[0].ID != "w0:8083" || got[0].Connectors != 0 || len(got[0].Tasks) != 0 || got[1].ID != "w1:8083" || got[1].Tasks[connect.Running] != 1 {
		t.Fatalf("workers: %+v", got)
	}
	if s := suspectsOf(connectReading{list: list}, g, 0); s["w0:8083"].Reason != "config_behind" {
		t.Errorf("a worker with no task can be suspect: %+v", s)
	}
}

// A worker lists every connector that has a task on it, not only those whose instance it holds (the click on a bar of the panel).
func TestConnectWorkersHeldIncludesTheTasksOfOthers(t *testing.T) {
	list := []connect.Connector{
		{Name: "a", Worker: "w1:8083", Tasks: []connect.Task{{ID: 0, State: connect.Running, Worker: "w1:8083"}, {ID: 1, State: connect.Failed, Worker: "w2:8083"}}},
		{Name: "b", Worker: "w2:8083", Tasks: []connect.Task{{ID: 0, State: connect.Running, Worker: "w2:8083"}}},
	}
	got := workersLoad(list)
	w2 := got[1]
	if w2.ID != "w2:8083" || w2.Connectors != 1 || len(w2.Held) != 2 || w2.Held[0].Name != "a" || w2.Held[0].Instance || w2.Held[0].Tasks[connect.Failed] != 1 || w2.Held[1].Name != "b" || !w2.Held[1].Instance {
		t.Errorf("w2: %+v", w2)
	}
	if w1 := got[0]; len(w1.Held) != 1 || !w1.Held[0].Instance || w1.Connectors != 1 {
		t.Errorf("w1: %+v", w1)
	}
}

// Never read, mute and read are three states; the failure of a return has a code, the English text stays beside it.
func TestConnectHealthStatesAndFailureCodes(t *testing.T) {
	boom := errors.New("boom")
	for _, c := range []struct {
		rd   connectReading
		want string
	}{
		{connectReading{}, "reading"},
		{connectReading{tried: true, ok: true, okAt: 5}, "ok"},
		{connectReading{tried: true, err: boom}, "never_read"},
		{connectReading{tried: true, err: boom, okAt: 5}, "mute"},
	} {
		if got := readingState(c.rd); got != c.want {
			t.Errorf("%+v: %s, want %s", c.rd, got, c.want)
		}
	}
	for _, c := range []struct{ state, err, want string }{
		{store.ConnectLogFailed, errTimeOver, "time_over"},
		{store.ConnectLogFailed, waitMute + ": boom", "mute"},
		{store.ConnectLogFailed, errChildrenUnreadable + "x", "children_unreadable"},
		{store.ConnectLogFailed, "a: HTTP 500", "refused"},
		{store.ConnectLogAbandoned, errClusterGone, "cluster_gone"},
		{store.ConnectLogAbandoned, "HTTP 404", "refused"},
		{store.ConnectLogDone, "", ""},
		{store.ConnectLogRunning, "a: HTTP 500", ""},
	} {
		if got := failureCode(store.ConnectLog{State: c.state, Error: c.err}); got != c.want {
			t.Errorf("%s %q: %q, want %q", c.state, c.err, got, c.want)
		}
	}
}
