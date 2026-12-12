package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/assistant"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// webhook keeps what a channel receives.
type webhook struct {
	mu   sync.Mutex
	body []map[string]any
}

func (w *webhook) serve(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, q *http.Request) {
		b, _ := io.ReadAll(q.Body)
		var m map[string]any
		json.Unmarshal(b, &m)
		w.mu.Lock()
		w.body = append(w.body, m)
		w.mu.Unlock()
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (w *webhook) phase(id, p string) map[string]any {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, m := range w.body {
		if m["id"] == id && m["phase"] == p {
			return m
		}
	}
	return nil
}

var clusterLink = regexp.MustCompile(`"(/c/demo[^"]*)"`)

// fakeModel is an OpenAI-compatible endpoint that reads the cluster once, then
// comments with a link the tool gave it and one it invents.
func fakeModel(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		b, _ := io.ReadAll(q.Body)
		json.Unmarshal(b, &req)
		last := req.Messages[len(req.Messages)-1]
		w.Header().Set("Content-Type", "application/json")
		if last.Role == "tool" {
			link := "/c/demo"
			if m := clusterLink.FindStringSubmatch(last.Content); m != nil {
				link = m[1]
			}
			text := fmt.Sprintf("The host is down, so its brokers lost their replicas. Look at [the cluster](%s) and at [somewhere](/c/demo/t/invented).", link)
			json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": text}}}})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": "",
			"tool_calls": []any{map[string]any{"id": "c1", "type": "function", "function": map[string]any{"name": "cluster_status", "arguments": `{"cluster":"demo"}`}}}}}}})
	}))
	t.Cleanup(srv.Close)
	return srv
}

const lostMachine = "machine_lost:kafka-b"

// alertRig plays a lost machine on the simulator through an engine that has the
// assistant plugged in, with a webhook as its channel.
type alertRig struct {
	*rig
	eng  *alerts.Engine
	hook *webhook
}

func newAlertRig(t *testing.T, comments bool) *alertRig {
	t.Helper()
	r := newRig(t)
	r.run(8)
	hook := &webhook{}
	cfg := config.Alerts{MinDuration: time.Minute, Exclude: []string{"no_reader"}, Webhook: config.AlertWebhook{URL: hook.serve(t).URL}}
	eng := alerts.New(cfg, r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	cat := assistant.New(r.server)
	eng.SetDiagnoser(cat.AlertDiagnoser(r.clk.Now))
	if comments {
		llm := fakeModel(t)
		eng.SetCommenter(cat.AlertCommenter(config.Assistant{URL: llm.URL, Model: "fake", Label: "Fake B"}, r.clk.Now, r.server.Store().Audit), 20)
		ctx, cancel := context.WithCancel(r.ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			eng.Run(ctx)
		}()
		t.Cleanup(func() {
			cancel()
			<-done
		})
	}
	if err := r.sim.MachineDown("kafka-b"); err != nil {
		t.Fatal(err)
	}
	r.run(8)
	return &alertRig{rig: r, eng: eng, hook: hook}
}

// confirm observes the problems now, and again after the minimal duration.
func (r *alertRig) confirm() {
	r.t.Helper()
	for i := 0; i < 2; i++ {
		issues, known, err := r.c.liveIssues(r.ctx)
		if err != nil || !known {
			r.t.Fatalf("issues: %v %v", known, err)
		}
		if err := r.eng.Observe(r.ctx, "demo", issues, known); err != nil {
			r.t.Fatal(err)
		}
		r.clk.Advance(2 * time.Minute)
	}
	r.eng.Deliver(r.ctx)
}

func (r *alertRig) alert(id string) store.Alert {
	r.t.Helper()
	var out alertsOut
	if status := r.get("/api/v1/alerts?cluster=demo", &out); status != 200 {
		r.t.Fatalf("alerts: %d", status)
	}
	for _, a := range out.Items {
		if a.ID == id {
			return a
		}
	}
	r.t.Fatalf("no alert %q among %+v", id, out.Items)
	return store.Alert{}
}

// The lost machine of the simulator, confirmed: its diagnosis says what the API
// says, in the alert, in the webhook, in the journal the export reads; and no
// assistant needed.
func TestAlertCarriesItsDiagnosis(t *testing.T) {
	r := newAlertRig(t, false)
	r.confirm()
	a := r.alert(lostMachine)
	if a.Diagnosis == nil || a.Diagnosis.Unavailable {
		t.Fatalf("alert: %+v", a)
	}
	var is struct {
		Items []struct {
			ID     string `json:"id"`
			Counts struct {
				Brokers    int `json:"brokers"`
				Partitions int `json:"partitions"`
			} `json:"counts"`
		} `json:"items"`
	}
	r.get("/api/v1/clusters/demo/issues", &is)
	var counts struct{ Brokers, Partitions int }
	for _, iss := range is.Items {
		if iss.ID == "machine_lost:kafka-b" {
			counts.Brokers, counts.Partitions = iss.Counts.Brokers, iss.Counts.Partitions
		}
	}
	if counts.Partitions == 0 || counts.Brokers == 0 {
		t.Fatalf("the scenario has changed: %+v", is.Items)
	}
	if want := fmt.Sprintf("Host kafka-b is lost; partitions affected: %d. ", counts.Partitions); !strings.HasPrefix(a.Diagnosis.Summary, want) {
		t.Errorf("summary %q, want it to start with %q", a.Diagnosis.Summary, want)
	}
	got := map[string]string{}
	for _, f := range a.Diagnosis.Facts {
		got[f.Label] = f.Value
	}
	if want := fmt.Sprintf("kafka-b, all %d brokers lost (", counts.Brokers); !strings.HasPrefix(got["Host"], want) {
		t.Errorf("facts %v, the API says %+v", got, counts)
	}
	if a.Comment != nil {
		t.Errorf("a comment without an assistant: %+v", a.Comment)
	}

	// The webhook has it, as JSON and in its text.
	start := r.hook.phase(lostMachine, "start")
	diagnosis, _ := start["diagnosis"].(map[string]any)
	if diagnosis == nil || diagnosis["summary"] != a.Diagnosis.Summary || !strings.Contains(start["text"].(string), "\n"+a.Diagnosis.Summary+"\n- Host: ") {
		t.Errorf("webhook: %+v", start)
	}

	// The journal, and the export event made of it.
	rows := r.journal(lostMachine)
	if len(rows) != 1 {
		t.Fatalf("journal: %+v", rows)
	}
	e := alertEvent(rows[0])
	if e.Type != "alert.start" || e.Fields["diagnosis.summary"] != a.Diagnosis.Summary || e.Fields["diagnosis.facts.host"] != got["Host"] ||
		!strings.Contains(e.Message, a.Diagnosis.Summary) || e.Fields["comment.text"] != "" {
		t.Errorf("event: %+v", e)
	}
}

// With an assistant, the comment follows: pending first, then kept with the alert,
// sent as a follow-up and journaled; its tool calls are audited; it links only to
// what it was given; and nothing was started.
func TestAlertGetsItsComment(t *testing.T) {
	r := newAlertRig(t, true)
	r.confirm()
	var a store.Alert
	for i := 0; i < 2000; i++ {
		if a = r.alert(lostMachine); a.Comment != nil && !a.Comment.Pending {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if a.Diagnosis == nil || a.Comment == nil || a.Comment.Pending {
		t.Fatalf("alert: %+v %+v", a.Diagnosis, a.Comment)
	}
	c := a.Comment
	if c.Model != "Fake B" || !strings.Contains(c.Text, "[the cluster](/c/demo") || strings.Contains(c.Text, "invented") || !strings.Contains(c.Text, "somewhere") || len(c.Links) != 1 {
		t.Errorf("comment: %+v", c)
	}
	// The comment is stored with the alert before its follow-up is queued: wait for
	// the follow-up, as the channel does.
	var follow map[string]any
	for i := 0; i < 2000 && follow == nil; i++ {
		r.eng.Deliver(r.ctx)
		if follow = r.hook.phase(lostMachine, "comment"); follow == nil {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if follow == nil || follow["comment"].(map[string]any)["text"] != c.Text || !strings.Contains(follow["text"].(string), "\nAssistant · Fake B: ") {
		t.Errorf("follow-up: %+v", follow)
	}
	rows := r.journal(lostMachine)
	if len(rows) != 2 {
		t.Fatalf("journal: %+v", rows)
	}
	e := alertEvent(rows[1])
	if e.Type != "alert.comment" || e.Fields["comment.text"] != c.Text || e.Fields["comment.model"] != "Fake B" || e.Severity != store.SevInfo {
		t.Errorf("event: %+v", e)
	}
	entries, _ := r.server.Store().Audits(r.ctx, 20, 0)
	audited := false
	for _, en := range entries {
		audited = audited || (en.Action == "assistant.tool" && en.Actor == "koncierge" && en.Target == "demo/cluster_status" && strings.Contains(string(en.Details), `"via":"alert"`))
	}
	if !audited {
		t.Errorf("the call of the tool is not in the audit trail: %+v", entries)
	}
	// Nothing was started.
	var moves struct {
		Items []json.RawMessage `json:"items"`
	}
	r.get("/api/v1/clusters/demo/moves", &moves)
	if jobs, err := r.server.Store().MoveJobs(r.ctx, "demo", 10); len(moves.Items) != 0 || len(jobs) != 0 || err != nil {
		t.Errorf("moves %v, jobs %+v %v", moves.Items, jobs, err)
	}
}

// journal lists the rows of the journal the export reads that are about an alert.
func (r *alertRig) journal(id string) []store.AlertEvent {
	r.t.Helper()
	rows, err := r.server.Store().AlertEventsAfter(r.ctx, 0, 100)
	if err != nil {
		r.t.Fatal(err)
	}
	var out []store.AlertEvent
	for _, row := range rows {
		var n struct{ ID string }
		if json.Unmarshal(row.Payload, &n) == nil && n.ID == id {
			out = append(out, row)
		}
	}
	return out
}
