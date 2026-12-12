//go:build bench

package recette

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"sync"
	"testing"
	"time"
)

// Item 9 of the v16 (C9.F), the case S13: how long after a broker is stopped is the notification of its loss received, with the
// settings that Koncierge has by default (alerts.min_duration 2 min, the alerts looking at the problems every 30 s, the collection
// at its own pace: topology every 30 s, offsets every 15 s). Played by recette/pass-alertdelay.sh on the bench of collect_bench_test.go
// (two brokers, node 1 broker and controller, node 2 broker only; no agent is read: the cluster has the brokers alone, so the loss of
// the node 2 is broker_lost). The receiver of the webhook is in the process of the test, and dates what it is sent.
//
// The test dates, from the instant the stop is asked: the node 2 gone from the metadata that the node 1 gives (Kafka's own part),
// the problem broker_lost in the API of Koncierge (seen, and its since), and the notification received by the webhook. Nothing is
// asserted about the delays but what the settings say (the notification is not sent before the problem has lasted min_duration);
// the figures are told as facts.

// alertDelayHook is a notification as the webhook receives it, with the instant of its reception.
type alertDelayHook struct {
	Cluster string `json:"cluster"`
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
	Phase   string `json:"phase"`
	Since   int64  `json:"since"`
	At      int64  `json:"at"`
	Sev     string `json:"severity"`
	got     time.Time
}

type alertDelayHooks struct {
	mu  sync.Mutex
	got []alertDelayHook
	srv *httptest.Server
}

func alertDelayWebhook(t *testing.T) *alertDelayHooks {
	h := &alertDelayHooks{}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now := time.Now()
		raw, _ := io.ReadAll(r.Body)
		var n alertDelayHook
		json.Unmarshal(raw, &n)
		n.got = now
		h.mu.Lock()
		h.got = append(h.got, n)
		h.mu.Unlock()
	}))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *alertDelayHooks) all() []alertDelayHook {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.got)
}

// find gives the first notification of a kind and a phase about a subject, when there is one.
func (h *alertDelayHooks) find(kind, phase, subject string) (alertDelayHook, bool) {
	for _, n := range h.all() {
		if n.Kind == kind && n.Phase == phase && n.Subject == subject {
			return n, true
		}
	}
	return alertDelayHook{}, false
}

const (
	// alertDelayMin is the minimal duration that Koncierge has when the file says none (internal/config, alerts.min_duration).
	alertDelayMin = 2 * time.Minute
	// alertDelayProblem and alertDelayNotice are how long, after the stop, the problem and then the notification are waited for.
	alertDelayProblem = 4 * time.Minute
	alertDelayNotice  = 8 * time.Minute
)

func rounded(d time.Duration) time.Duration { return d.Round(100 * time.Millisecond) }

// TestAlertDelayBrokerStopped is S13: the node 2 is stopped (docker stop, a clean shutdown), and the delays are dated.
func TestAlertDelayBrokerStopped(t *testing.T) {
	b := colUp(t)
	b.startTraffic()
	t.Logf("fact: image %s; the node 1 is a broker and a controller, the node 2 a broker only; a traffic of 2,000 messages a second on kc-load (replication factor 2)", b.image)

	hooks := alertDelayWebhook(t)
	// The settings by default: no alerts.min_duration, no collect block, no agent.
	top := fmt.Sprintf("auth:\n  mode: none\nalerts:\n  webhook: {url: %s}\n", hooks.srv.URL)
	const cluster = "delay"
	clusters := fmt.Sprintf("  - id: %s\n    name: %s\n    bootstrap: [localhost:%d, localhost:%d]\n", cluster, cluster, colPorts[1].ext, colPorts[2].ext)
	s := start(t, top, clusters)
	c := s.client()
	c.http.Timeout = 2 * time.Minute
	r := &colRun{t: t, b: b, s: s, c: c}

	// ---- before the stop: both brokers read, the collection at its pace, one look of the alerts at the least.
	waitFor(t, "the two brokers read, with a good topology cycle and a good offsets cycle", 150*time.Second, func() bool {
		var sum struct{}
		if c.get("/api/v1/clusters/"+cluster+"/summary", &sum) != 200 { // 503 until the first reading
			return false
		}
		v := r.muteView(cluster)
		return len(v.brokers) == 2 && v.sum.LastTopologyOK && v.sum.LastOffsetsOK && v.sum.LastTopologyAt != 0 && v.sum.LastOffsetsAt != 0
	})
	time.Sleep(40 * time.Second)
	base := r.muteView(cluster)
	if len(base.brokers) != 2 || base.issue("broker_lost", 2) != nil || base.issue("broker_mute", 2) != nil {
		t.Fatalf("before the stop the brokers are %+v, the problems %+v", base.brokers, base.issues)
	}
	var kinds []string
	for _, is := range base.issues {
		kinds = append(kinds, is.Kind+":"+is.Subject)
	}
	t.Logf("fact: before the stop the problems of the cluster are %v and the webhook has received %d notifications", kinds, len(hooks.all()))
	beforeN := len(hooks.all())

	// ---- the stop. The command runs aside so that what happens while it runs is dated too.
	t.Cleanup(func() { exec.Command("docker", "start", colName(2)).Run() })
	t0 := time.Now()
	stopped := make(chan time.Time, 1)
	var stopErr error
	go func() {
		out, err := exec.Command("docker", "stop", "-t", "60", colName(2)).CombinedOutput()
		if err != nil {
			stopErr = fmt.Errorf("%v: %s", err, out)
		}
		stopped <- time.Now()
	}()
	t.Logf("--- the node 2 is stopped at %s (docker stop, SIGTERM and a clean shutdown)", t0.Format("15:04:05.000"))

	var (
		goneAt, problemAt, noticeAt time.Time
		problem                     colMuteIssue
		notice                      alertDelayHook
		returned                    time.Time
	)
	for time.Since(t0) < alertDelayNotice {
		if returned.IsZero() {
			select {
			case returned = <-stopped:
				if stopErr != nil {
					t.Fatalf("stop the node 2: %v", stopErr)
				}
			default:
			}
		}
		if goneAt.IsZero() {
			if ids, err := b.aliveAsSeenBy1(); err == nil && !slices.Contains(ids, 2) {
				goneAt = time.Now()
			}
		}
		if problemAt.IsZero() {
			if is := r.muteView(cluster).issue("broker_lost", 2); is != nil {
				problemAt, problem = time.Now(), *is
			}
		}
		if n, ok := hooks.find("broker_lost", "start", "2"); ok {
			noticeAt, notice = n.got, n
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if returned.IsZero() {
		select {
		case returned = <-stopped:
		case <-time.After(90 * time.Second):
		}
	}

	if !returned.IsZero() {
		t.Logf("fact: [%s] docker stop returned %v after the command", b.image, rounded(returned.Sub(t0)))
	}
	if goneAt.IsZero() {
		t.Logf("fact: [%s] the node 2 was never seen out of the metadata of the node 1 (checked every second until the end of the watch)", b.image)
	} else {
		t.Logf("fact: [%s] the node 2 is out of the metadata that the node 1 gives %v after the stop command (Kafka's own part of the delay)", b.image, rounded(goneAt.Sub(t0)))
	}
	if problemAt.IsZero() {
		t.Errorf("no problem broker_lost for the broker 2 in the API %v after the stop", alertDelayNotice)
	} else {
		t.Logf("fact: [%s] delay of the problem: broker_lost (%s) of the broker 2 is in the API %v after the stop command; its since is %v after it (%s)", b.image, problem.Severity,
			rounded(problemAt.Sub(t0)), rounded(time.UnixMilli(problem.Since).Sub(t0)), time.UnixMilli(problem.Since).Format("15:04:05.000"))
		if problemAt.Sub(t0) > alertDelayProblem {
			t.Errorf("the problem broker_lost took %v to be in the API, for a topology cycle of 30 s", rounded(problemAt.Sub(t0)))
		}
	}
	if noticeAt.IsZero() {
		t.Errorf("no notification of the start of broker_lost for the broker 2 at the webhook %v after the stop", alertDelayNotice)
	} else {
		held := time.UnixMilli(notice.At).Sub(time.UnixMilli(notice.Since))
		t.Logf("fact: [%s] delay of the notification: the webhook receives the start of broker_lost (%s) of the broker 2 %v after the stop command; the notification says since %s and at %s (%v apart; alerts.min_duration is %v by default, the alerts look at the problems every 30 s)",
			b.image, notice.Sev, rounded(noticeAt.Sub(t0)), time.UnixMilli(notice.Since).Format("15:04:05.000"), time.UnixMilli(notice.At).Format("15:04:05.000"), held.Round(time.Second), alertDelayMin)
		if !problemAt.IsZero() {
			t.Logf("fact: [%s] the notification is received %v after the problem was in the API", b.image, rounded(noticeAt.Sub(problemAt)))
		}
		if held < alertDelayMin-time.Second {
			t.Errorf("the notification says since %d and at %d, %v apart: it was sent before the problem lasted alerts.min_duration (%v)", notice.Since, notice.At, held, alertDelayMin)
		}
	}
	// What else the webhook received while the node was going, with its delay: a problem that rings is part of what the operator is told.
	for _, n := range hooks.all()[beforeN:] {
		t.Logf("fact: [%s] the webhook received %s %s %s (%s) %v after the stop command", b.image, n.Phase, n.Kind, n.Subject, n.Sev, rounded(n.got.Sub(t0)))
	}
}
