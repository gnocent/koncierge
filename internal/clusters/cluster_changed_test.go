package clusters

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// idSim is a simulator that answers for the cluster id that the test says: a cluster replaced at its address.
type idSim struct {
	source.Source
	mu sync.Mutex
	id string
}

func (s *idSim) set(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.id = id
}

func (s *idSim) Topology(ctx context.Context) (*source.Topology, error) {
	t, err := s.Source.Topology(ctx)
	if t != nil {
		s.mu.Lock()
		t.ClusterID = s.id
		s.mu.Unlock()
	}
	return t, err
}

// ClusterID is the id of the same cluster, as the request that follows every reading asks it (B8): the collector
// compares it with the one the history keeps, and the simulator under it knows only its own.
func (s *idSim) ClusterID(context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.id, nil
}

// answeringFor makes the collection and the actions of a cluster read through one source that gives the id.
func answeringFor(c *Cluster, id string) *idSim {
	s := &idSim{Source: c.src, id: id}
	c.src = s
	c.coll.SetSource(s)
	return s
}

func wantChanged(t *testing.T, what string, status int, out []byte) {
	t.Helper()
	if status != 409 || !strings.Contains(string(out), "cluster_changed") {
		t.Errorf("%s: %d %s", what, status, out)
	}
}

// The address answers for another cluster: the problem served is cluster_changed alone, severe, with the ids and the
// date; every route that writes to the cluster answers 409 cluster_changed, the preview and the commands of the jobs
// included, and nothing is created. The first cluster back, everything goes through again.
func TestClusterChangedIsTheProblemAndRefusesTheActions(t *testing.T) {
	r := rigWith(t, openCluster)
	src := answeringFor(r.c, "first")
	r.run(4)
	body := actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1}
	if p := r.plan(body); len(p.Blockers) != 0 {
		t.Fatalf("before: %+v", p)
	}
	var before issuesOut
	r.get("/api/v1/clusters/demo/issues", &before)
	if issue(before, diag.KindClusterChanged) != nil {
		t.Fatalf("the problem before: %+v", before.Items)
	}

	src.set("second")
	r.run(2)
	var out issuesOut
	if status := r.get("/api/v1/clusters/demo/issues", &out); status != 200 {
		t.Fatalf("issues: %d", status)
	}
	is := issue(out, diag.KindClusterChanged)
	if is == nil || is.Severity != diag.Severe || is.Since == 0 || is.ClusterChange == nil || is.ClusterChange.Expected != "first" || is.ClusterChange.Received != "second" {
		t.Fatalf("the problem: %+v", out.Items)
	}
	if issue(out, diag.KindCollectionFailed) != nil {
		t.Errorf("a collection_failed beside it: %+v", out.Items)
	}
	// What the home screen and the alerts read says the same.
	if live, known, err := r.c.liveIssues(r.ctx); err != nil || !known || issue(issuesOut{Items: live}, diag.KindClusterChanged) == nil || issue(issuesOut{Items: live}, diag.KindCollectionFailed) != nil {
		t.Errorf("live issues: %v %v %+v", known, err, live)
	}
	// Without a first reading the same problem is told.
	un := r.c.unreadIssues()
	if len(un) != 1 || un[0].Kind != diag.KindClusterChanged || un[0].ClusterChange.Received != "second" {
		t.Errorf("unread: %+v", un)
	}

	status, answer := r.post("/api/v1/clusters/demo/actions/plan", body)
	wantChanged(t, "plan", status, answer)
	if !strings.Contains(string(answer), "YAML") || !strings.Contains(string(answer), "first") && strings.Contains(string(answer), "second") {
		t.Errorf("the message does not say what to do: %s", answer)
	}
	status, answer = r.execute(body, "whatever", "")
	wantChanged(t, "execute", status, answer)
	for _, path := range []string{"moves/1/pause", "moves/1/resume", "moves/1/cancel", "moves/1/rate", "moves/1/concurrency", "replays/1/pause", "replays/1/resume", "replays/1/cancel"} {
		status, answer = r.post("/api/v1/clusters/demo/"+path, map[string]int{"rate": 1 << 20})
		wantChanged(t, path, status, answer)
	}
	if topo, _ := r.sim.Topology(r.ctx); topo.Topic("fresh") != nil {
		t.Fatal("the topic was created")
	}

	src.set("first")
	r.run(2)
	r.get("/api/v1/clusters/demo/issues", &out)
	if issue(out, diag.KindClusterChanged) != nil {
		t.Errorf("the problem stays: %+v", out.Items)
	}
	r.apply(body)
	if topo, _ := r.sim.Topology(r.ctx); topo.Topic("fresh") == nil {
		t.Error("the topic was not created once the first cluster is back")
	}
}

// The preview and the execution read the topology afresh and compare its id with the one the history keeps, without
// waiting for the cycle of the collector: the cluster is replaced between two cycles. An id that Kafka does not give
// refuses nothing.
func TestAnActionComparesTheIdItReadsWithTheOneKept(t *testing.T) {
	r := rigWith(t, openCluster)
	src := answeringFor(r.c, "first")
	r.run(4)
	body := actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1}
	p := r.plan(body)

	r.c.src.(*idSim).set("second") // the collector has not read it: its state is empty
	if r.c.coll.ClusterChange() != nil {
		t.Fatal("the collector already knows")
	}
	status, out := r.post("/api/v1/clusters/demo/actions/plan", body)
	wantChanged(t, "plan", status, out)
	status, out = r.execute(body, p.Fingerprint, "")
	wantChanged(t, "execute", status, out)
	if topo, _ := r.sim.Topology(r.ctx); topo.Topic("fresh") != nil {
		t.Fatal("the topic was created")
	}

	src.set("")
	if status, out := r.execute(body, r.plan(body).Fingerprint, ""); status != 200 {
		t.Errorf("an id that Kafka does not give: %d %s", status, out)
	}
}

// A request waits for a second operator: the approval is refused while the address answers for another cluster, the
// request stays pending, and its preview of now says why.
func TestApprovingIsRefusedWhileTheClusterIsChanged(t *testing.T) {
	r := newApprovalRig(t)
	c, _ := r.reg.Get("b")
	topo, err := c.src.Topology(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	src := answeringFor(c, topo.ClusterID) // the id the history of the cluster already keeps
	c.coll.CollectTopology(t.Context())
	req := r.accepted(r.alice, "b", actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1}, "")

	src.set("second")
	c.coll.CollectTopology(t.Context())
	if c.coll.ClusterChange() == nil {
		t.Fatal("the state is not held")
	}
	if d := r.detail(r.carol, "b", req.ID); d.PreviewNow == nil || d.PreviewNow.Error == nil || d.PreviewNow.Error.Code != "cluster_changed" || d.CanApprove {
		t.Errorf("preview of now: %+v", d.PreviewNow)
	}
	status, out := r.approveWith(r.carol, "b", req.ID, "x", "")
	wantChanged(t, "approve", status, []byte(out))
	if r.topicExists("b", "fresh") {
		t.Error("the topic was created")
	}
	if a := r.state("b", req.ID); a.State != "pending" {
		t.Errorf("the request: %s", a.State)
	}
	// A refusal and a withdrawal write nothing to the cluster: they go through.
	if status, out := r.alice.do("POST", approvalPath("b", req.ID, "withdraw"), struct{}{}); status != 200 {
		t.Errorf("withdraw: %d %s", status, out)
	}
}

// Another Kafka at the same address, on the real client: the second kfake takes the port of the first, with another
// cluster id. Before the collector has read it, then after, nothing is written to it: no topic, no message.
func TestNothingIsWrittenToAnotherKafkaAtTheSameAddress(t *testing.T) {
	r, first := replayRig(t, "", kfake.ClusterID("first-cluster"))
	addr := first.ListenAddrs()[0]
	var port int
	if _, err := fmt.Sscanf(addr[strings.LastIndex(addr, ":"):], ":%d", &port); err != nil {
		t.Fatal(err)
	}
	r.run(4)
	if kept, _ := r.c.hist.KafkaID(r.ctx); kept != "first-cluster" {
		t.Fatalf("the id kept: %q", kept)
	}
	body := actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1}
	p := r.plan(body)
	first.Close()
	second, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.Ports(port), kfake.ClusterID("second-cluster"), kfake.SeedTopics(2, "other"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(second.Close)

	asked := func(when string) {
		t.Helper()
		var status int
		var out []byte
		deadline := time.Now().Add(30 * time.Second)
		for { // the client of the first cluster reconnects to the address
			status, out = r.post("/api/v1/clusters/demo/actions/plan", body)
			if status == 409 || time.Now().After(deadline) {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		wantChanged(t, when+": plan", status, out)
		status, out = r.execute(body, p.Fingerprint, "")
		wantChanged(t, when+": execute", status, out)
	}
	asked("before the cycle") // the collector has not read the other cluster yet
	if r.c.coll.ClusterChange() != nil {
		t.Fatal("the collector already knows")
	}
	r.run(2)
	if ch := r.c.coll.ClusterChange(); ch == nil || ch.Received != "second-cluster" {
		t.Fatalf("the state: %+v", ch)
	}
	asked("after the cycle")

	topo, err := r.c.src.Topology(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if topo.ClusterID != "second-cluster" || topo.Topic("fresh") != nil || topo.Topic("other") == nil || len(topo.Topics) != 1 {
		t.Errorf("what the second cluster holds: %q %d topics", topo.ClusterID, len(topo.Topics))
	}
}
