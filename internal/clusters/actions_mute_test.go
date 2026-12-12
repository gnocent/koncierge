package clusters

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	connectfake "koncierge/internal/connect/fake"
	"koncierge/internal/security"
	"koncierge/internal/source"
)

// mute is a Kafka that answers no reading of its topology: the registry and Connect are
// servers of their own, and their actions have nothing to ask it.
type mute struct{ source.Source }

func (mute) Topology(context.Context) (*source.Topology, error) {
	return nil, errors.New("no broker answers")
}

// topologyCounter counts the readings of the topology.
type topologyCounter struct {
	source.Source
	topologies *atomic.Int32
}

func (c topologyCounter) Topology(ctx context.Context) (*source.Topology, error) {
	c.topologies.Add(1)
	return c.Source.Topology(ctx)
}

// A level of compatibility is changed at the registry through a preview and an execution, with
// the brokers not answering: nothing of it is read from them.
func TestAPlanOfTheRegistryNeedsNoKafka(t *testing.T) {
	r := compatRig(t)
	r.c.src = mute{r.c.src}
	body := actionBody{Kind: actSchemaCompat, Subject: "orders-value", Level: "FULL"}
	status, out := r.post("/api/v1/clusters/demo/actions/plan", body)
	if status != 200 {
		t.Fatalf("plan: %d %s", status, out)
	}
	p := r.plan(body)
	if len(p.Blockers) != 0 || p.Fingerprint == "" {
		t.Fatalf("plan: %+v", p)
	}
	if status, out := r.execute(body, p.Fingerprint, ""); status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	if st := r.stateOf("orders-value"); st.Own != "FULL" {
		t.Errorf("registry: %+v", st)
	}
	if a := r.lastAudit(); a.Action != "action.schema.compat" || a.Target != "demo/orders-value" {
		t.Errorf("audit: %+v", a)
	}
}

// The same for a connector: paused with the brokers not answering.
func TestAPlanOfConnectNeedsNoKafka(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, f)
	r.c.src = mute{r.c.src}
	body := connectBody(actConnectorPause, "orders-source")
	status, out := r.post("/api/v1/clusters/demo/actions/plan", body)
	if status != 200 {
		t.Fatalf("plan: %d %s", status, out)
	}
	p := r.plan(body)
	if len(p.Blockers) != 0 {
		t.Fatalf("plan: %+v", p)
	}
	if status, out := r.execute(body, p.Fingerprint, ""); status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	if got := states(t, f, "orders-source"); got != "PAUSED PAUSED,PAUSED" {
		t.Errorf("connector: %s", got)
	}
	if a := r.lastAudit(); !strings.HasPrefix(a.Action, "action.connector.") {
		t.Errorf("audit: %+v", a)
	}
}

// What changes a topic still reads the cluster first, and says so when it cannot.
func TestAPlanOnATopicStillNeedsKafka(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	r.c.src = mute{r.c.src}
	status, out := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1})
	if status != 502 || !strings.Contains(string(out), `"cluster_unreachable"`) {
		t.Errorf("%d %s", status, out)
	}
}

// The plans of the accounts and the quotas read what they change, not the topology of the
// cluster: one request less, and one failure less.
func TestAPlanOfAnAccountOrAQuotaReadsNoTopology(t *testing.T) {
	r, _ := secureRig(t, "root")
	var n atomic.Int32
	r.c.src = topologyCounter{r.c.src, &n}
	for _, body := range []actionBody{
		{Kind: actSCRAMUpsert, User: "p", Mechanism: "SCRAM-SHA-256", Iterations: 4096},
		{Kind: actQuotaSet, Entity: []security.QuotaEntity{{Type: "user", Name: "p"}}, Limits: map[string]float64{"producer_byte_rate": 1048576}},
	} {
		if p := r.plan(body); len(p.Blockers) != 0 {
			t.Errorf("%s: %+v", body.Kind, p.Blockers)
		}
	}
	if got := n.Load(); got != 0 {
		t.Errorf("%d readings of the topology", got)
	}
	r.plan(actionBody{Kind: actTopicCreate, Topic: "fresh", Partitions: 1, Replication: 1})
	if got := n.Load(); got != 1 {
		t.Errorf("a plan on a topic reads the topology once: %d", got)
	}
}
