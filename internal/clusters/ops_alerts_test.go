package clusters

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/config"
	"koncierge/internal/operations"
)

const rollingCluster = "clusters:\n  - id: demo\n    name: Demo\n    sim: rolling\n    actions: {enabled: true}\n"

// The preset rolling, an operation declared, the alert engine, a channel: the alert of the replicas out of the ISR while the first
// machine catches up is on the page marked as expected by the operation, and nothing goes to the channel for it; the loss of the
// machine, which puts partitions under their minimum, is not expected and is sent as always.
func TestOperationExpectsTheCatchUpAndSendsNothingForIt(t *testing.T) {
	r := rigWith(t, rollingCluster)
	var mu sync.Mutex
	var sent []string
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		var n alerts.Notification
		body, _ := io.ReadAll(q.Body)
		_ = json.Unmarshal(body, &n)
		mu.Lock()
		sent = append(sent, n.ID)
		mu.Unlock()
	}))
	defer hook.Close()
	eng := alerts.New(config.Alerts{MinDuration: 20 * time.Second, Webhook: config.AlertWebhook{URL: hook.URL}}, r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.reg.SetAlerts(eng)
	r.run(2)
	if st, out := r.post("/api/v1/clusters/demo/operations", opBody("machine", 2, 0)); st != http.StatusCreated {
		t.Fatalf("declare: %d %s", st, out)
	}
	type item struct {
		ID       string `json:"id"`
		Expected *struct {
			Operation int64  `json:"operation"`
			Kind      string `json:"kind"`
		} `json:"expected"`
		Episode struct {
			Deliveries []json.RawMessage `json:"deliveries"`
		} `json:"episode"`
	}
	last := map[string]item{} // the alerts as the page lists them, the last time each was there
	for range 10 {            // the first machine stops at 30 s for 45 s, then its replicas catch up
		r.c.coll.CollectTopology(r.ctx)
		r.c.coll.CollectOffsets(r.ctx)
		r.clk.Advance(15 * time.Second)
		if err := r.c.ops.Step(r.ctx); err != nil {
			t.Fatal(err)
		}
		issues, known, err := r.c.liveIssues(r.ctx)
		if err != nil || !known {
			t.Fatalf("issues: %v %v", known, err)
		}
		if err := eng.Observe(r.ctx, "demo", issues, known); err != nil {
			t.Fatal(err)
		}
		eng.Deliver(r.ctx)
		var out struct {
			Items []item `json:"items"`
		}
		if st := r.get("/api/v1/alerts?cluster=demo", &out); st != 200 {
			t.Fatalf("alerts: %d", st)
		}
		for _, a := range out.Items {
			last[a.ID] = a
		}
	}
	const catchUp, lostID = "replicas_out_of_isr:machine:kafka-a1", "machine_lost:kafka-a1"
	c, ok := last[catchUp]
	if !ok || c.Expected == nil || c.Expected.Operation == 0 || c.Expected.Kind != "rolling_restart" || len(c.Episode.Deliveries) != 0 {
		t.Errorf("the catch-up: %v %+v", ok, c)
	}
	l, ok := last[lostID]
	if !ok || l.Expected != nil {
		t.Errorf("the loss of the machine, which goes under the minimum, is not expected: %v %+v", ok, l)
	}
	mu.Lock()
	defer mu.Unlock()
	if slices.Contains(sent, catchUp) || !slices.Contains(sent, lostID) {
		t.Fatalf("sent: %v", sent)
	}
}

// Broker 3 of the preset stuck stops and does not come back: once ten minutes have passed, its alert goes to the channel, once,
// and is no longer counted as held; until then the late unit says when.
func TestTheBrokerThatDoesNotComeBackRingsOnce(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: stuck\n    actions: {enabled: true}\n")
	var mu sync.Mutex
	sent := map[string]int{}
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		var n alerts.Notification
		body, _ := io.ReadAll(q.Body)
		_ = json.Unmarshal(body, &n)
		mu.Lock()
		sent[n.ID]++
		mu.Unlock()
	}))
	defer hook.Close()
	eng := alerts.New(config.Alerts{MinDuration: 20 * time.Second, Webhook: config.AlertWebhook{URL: hook.URL}}, r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.reg.SetAlerts(eng)
	r.run(2)
	if st, out := r.post("/api/v1/clusters/demo/operations", opBody("broker", 2, 0)); st != http.StatusCreated {
		t.Fatalf("declare: %d %s", st, out)
	}
	const lost = "broker_lost:3"
	announced, told := false, false
	for range 68 { // broker 3 stops at 335 s, broker 7 ten minutes later
		r.c.coll.CollectTopology(r.ctx)
		r.c.coll.CollectOffsets(r.ctx)
		r.clk.Advance(15 * time.Second)
		if err := r.c.ops.Step(r.ctx); err != nil {
			t.Fatal(err)
		}
		issues, known, err := r.c.liveIssues(r.ctx)
		if err != nil || !known {
			t.Fatalf("issues: %v %v", known, err)
		}
		if err := eng.Observe(r.ctx, "demo", issues, known); err != nil {
			t.Fatal(err)
		}
		eng.Deliver(r.ctx)
		var live struct {
			Forecast *struct {
				Late *operations.LateUnit `json:"late"`
			} `json:"forecast"`
		}
		if st := r.get("/api/v1/clusters/demo/operations/live", &live); st != 200 {
			t.Fatalf("live: %d", st)
		}
		if f := live.Forecast; f != nil && f.Late != nil && f.Late.AlertAt > 0 {
			announced = true
			if f.Late.AlertAt != f.Late.Since+600_000 {
				t.Errorf("alert_at: %+v", *f.Late)
			}
		}
		if f := live.Forecast; f != nil && f.Late != nil && f.Late.NotifiedAt > 0 {
			told = f.Late.AlertEpisode > 0
		}
	}
	if !told {
		t.Error("the sending of the alert was never said")
	}
	st, ok := r.c.ops.Current()
	if !ok || len(st.Overdue) != 1 {
		t.Fatalf("overdue: %v %v", ok, st.Overdue)
	}
	if slices.ContainsFunc(st.Held, func(x operations.ExpectedAlert) bool { return x.ID == lost }) {
		t.Errorf("still counted as held: %+v", st.Held)
	}
	if !announced {
		t.Error("the time of the alert was never said")
	}
	mu.Lock()
	defer mu.Unlock()
	if sent[lost] != 1 {
		t.Fatalf("sent: %v", sent)
	}
}
