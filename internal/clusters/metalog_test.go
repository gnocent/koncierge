package clusters

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/metalog"
	"koncierge/internal/metalog/metalogtest"
)

// metaRig is a rig whose cluster declares a fake controller as the controllers of the cluster, and whose collector
// reads their log with short delays (the reader waits in real time: a minute between two tries is too long here).
func metaRig(t *testing.T) (*rig, *metalogtest.Controller) {
	t.Helper()
	ctl := metalogtest.New(t, metalogtest.Config{User: "reader", Password: "secret"})
	if err := ctl.Log().LoadCapture("../metalog/testdata/3.9.2/topic_create.batches"); err != nil {
		t.Fatal(err)
	}
	r := rigWith(t, fmt.Sprintf(`clusters:
  - id: demo
    name: Demo
    sim: small
    controller:
      addresses: ["%s"]
      sasl: {mechanism: PLAIN, username: reader, password: secret}
`, ctl.Addr()))
	r.c.coll = collector.New(r.c.Cfg, r.c.src, r.c.hist, collector.Options{Clock: r.clk, MetaLog: metalog.Options{
		Step: 400 * time.Millisecond, MaxWait: 40 * time.Millisecond, ErrorRetry: 40 * time.Millisecond, DeniedRetry: 100 * time.Millisecond}})
	ctx, cancel := context.WithCancel(r.ctx)
	t.Cleanup(cancel)
	r.c.coll.StartMetaLog(ctx)
	r.c.coll.CollectTopology(r.ctx)
	r.c.coll.CollectOffsets(r.ctx)
	return r, ctl
}

// untilMetaLog waits for the reader to be in a state, for a long time: the cores of the VM are slow.
func (r *rig) untilMetaLog(state string) *collector.MetaLogHealth {
	r.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		if h := r.c.coll.Health().MetaLog; h != nil && h.State == state {
			return h
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("waited for the state %s: %+v", state, r.c.coll.Health().MetaLog)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (r *rig) metaLogProblem() *diag.Issue {
	r.t.Helper()
	issues, _, err := r.c.liveIssues(r.ctx)
	if err != nil {
		r.t.Fatal(err)
	}
	return issue(issuesOut{Items: issues}, diag.KindMetadataLogUnreadable)
}

// A log of the metadata that cannot be read is a problem (a warning: Koncierge goes on with the captures), told by
// webhook once it lasts as long as the alerts want, naming the right that is missing; it ends when the reader reads
// again, and the end is told once it has been gone as long as the alerts want.
func TestAnUnreadableMetadataLogIsAProblemAndAnAlertThatEnds(t *testing.T) {
	r, ctl := metaRig(t)
	eng, hook := r.alerting()
	told := func() []alerts.Notification {
		hook.mu.Lock()
		defer hook.mu.Unlock()
		var out []alerts.Notification
		for _, n := range hook.got {
			if n.Kind == diag.KindMetadataLogUnreadable {
				out = append(out, n)
			}
		}
		return out
	}

	// Readable: nothing is wrong, and the state of the collection says where the reader stands.
	live := r.untilMetaLog("live")
	if live.Offset != ctl.Log().HighWatermark() || live.HighWatermark != ctl.Log().HighWatermark() {
		t.Errorf("health: %+v", live)
	}
	if iss := r.metaLogProblem(); iss != nil {
		t.Fatalf("a problem on a log that is read: %+v", iss)
	}
	r.observe(eng)

	// The right is withdrawn: the problem says the right that Fetch wants.
	ctl.Refuse(true, false)
	r.untilMetaLog("denied")
	iss := r.metaLogProblem()
	if iss == nil || iss.ID != "metadata_log_unreadable" || iss.Severity != diag.Warn || iss.Subject != metalog.RightFetch || !strings.Contains(iss.Detail, "CLUSTER_AUTHORIZATION_FAILED") {
		t.Fatalf("the problem: %+v", iss)
	}
	r.observe(eng)
	if got := told(); len(got) != 0 {
		t.Fatalf("told before the alerts want it: %+v", got)
	}
	r.clk.Advance(11 * time.Minute)
	r.observe(eng)
	got := told()
	if len(got) != 1 || got[0].ID != "metadata_log_unreadable" || got[0].Phase != alerts.PhaseStart || got[0].Severity != diag.Warn || got[0].Subject != metalog.RightFetch || got[0].Cluster != "demo" {
		t.Fatalf("the webhook: %+v", got)
	}

	// The right is given: the problem is gone at once, the end is told later.
	ctl.Refuse(false, false)
	r.untilMetaLog("live")
	if iss := r.metaLogProblem(); iss != nil {
		t.Fatalf("a problem on a log that is read again: %+v", iss)
	}
	r.observe(eng)
	if got := told(); len(got) != 1 {
		t.Fatalf("over too soon: %+v", got)
	}
	r.clk.Advance(11 * time.Minute)
	r.observe(eng)
	got = told()
	if len(got) != 2 || got[1].ID != "metadata_log_unreadable" || got[1].Phase != alerts.PhaseEnd {
		t.Fatalf("the webhook: %+v", got)
	}
}

// A controller that falls silent is a problem too, without a right to name; and a reader that has not answered yet is
// not one.
func TestAMuteControllerIsAProblemOnlyOnceItFails(t *testing.T) {
	r, ctl := metaRig(t)
	r.untilMetaLog("live")
	ctl.Mute(true)
	r.untilMetaLog("failing")
	iss := r.metaLogProblem()
	if iss == nil || iss.Severity != diag.Warn || iss.Subject != "" || iss.Detail == "" {
		t.Fatalf("the problem: %+v", iss)
	}
	ctl.Mute(false)
	r.untilMetaLog("live")
	if iss := r.metaLogProblem(); iss != nil {
		t.Fatalf("a problem on a log that is read again: %+v", iss)
	}
}

// Without the section, no reader, no problem, and the state of the collection does not name the log.
func TestWithoutAControllerSectionTheMetadataLogIsNotThere(t *testing.T) {
	r := newRig(t)
	r.run(4)
	if iss := r.metaLogProblem(); iss != nil {
		t.Errorf("a problem without a section: %+v", iss)
	}
	if h := r.c.coll.Health(); h.MetaLog != nil {
		t.Errorf("health: %+v", h.MetaLog)
	}
	if status, body := r.raw("/api/v1/clusters/demo/summary"); status != 200 || strings.Contains(body, "metadata_log") {
		t.Errorf("summary: %d %s", status, body)
	}
}
