package clusters

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"koncierge/internal/api"
	"koncierge/internal/store"
)

// A replay that cannot be read is not let through the check of the roles on its target: it is an
// error, whatever the reason of the failure.
func TestAResumeOfAReplayThatCannotBeReadIsNotLetThrough(t *testing.T) {
	r := newCrossRig(t, crossOpts{})
	fill(t, r.fa, "t", 3, 10)
	id := r.started(r.olga, "a", replayBody("t-in", "b"))
	h := &handlers{s: api.New(api.Options{Store: r.st}), reg: r.reg}

	if why, err := h.resumeBlock(httptest.NewRequest("POST", "/", nil), r.a, id); err != nil {
		t.Fatalf("a replay that is there: %q %v", why, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	why, err := h.resumeBlock(httptest.NewRequest("POST", "/", nil).WithContext(ctx), r.a, id)
	if err == nil {
		t.Errorf("the reading failed and the resume goes through: %q", why)
	}
}

const crossMasking = `masking:
  rules:
    - {name: pii-email, topics: [t, "covered-*"], fields: [value.customer.email], method: email, category: pii}`

// replayJobOf records a job without a runner, to ask what its resume would be.
func (r *crossRig) replayJobOf(to string, masked bool, target string) int64 {
	r.t.Helper()
	id, err := r.st.CreateReplayJob(r.ctx, store.ReplayJob{Cluster: "a", Actor: "olga", Source: "t", Target: target, TargetCluster: to, State: store.ReplayPaused,
		Spec: store.ReplaySpec{Masked: masked, Keep: true}}, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	// One job at a time is active on a cluster: this one is over.
	if err := r.st.SetReplayState(r.ctx, id, store.ReplayDone, ""); err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *crossRig) jobOf(id int64) store.ReplayJob {
	r.t.Helper()
	j, err := r.st.ReplayJobByID(r.ctx, "a", id)
	if err != nil {
		r.t.Fatal(err)
	}
	return j
}

func operatesAll(string) bool { return true }

// The resume of a replay toward another cluster asks for the door of message.produce on it, as starting it did.
func TestAResumeTowardAClusterClosedToProducingIsBlocked(t *testing.T) {
	r := newCrossRig(t, crossOpts{bNoProduce: true})
	id := r.replayJobOf("b", false, "t-in")
	h := &handlers{s: api.New(api.Options{Store: r.st}), reg: r.reg}
	if why := h.resumeWhy("a", r.jobOf(id), operatesAll); !strings.Contains(why, "closed to producing") {
		t.Errorf("why %q", why)
	}
	if _, err := r.reg.openProducing("b"); err == nil {
		t.Error("a lot is written to a cluster closed to producing")
	}
	if _, err := r.reg.openProducing("a"); err != nil {
		t.Errorf("a cluster open to producing: %v", err)
	}
}

// The resume of a masked job checks again that the target masks what the source masks.
func TestAResumeOfAMaskedJobIsBlockedTowardATargetThatIsNotCovered(t *testing.T) {
	r := newCrossRig(t, crossOpts{masking: crossMasking})
	h := &handlers{s: api.New(api.Options{Store: r.st}), reg: r.reg}
	for name, c := range map[string]struct {
		to, target string
		masked     bool
		blocked    bool
	}{
		"masked, uncovered":     {"b", "t-in", true, true},
		"masked, same cluster":  {"", "t-in", true, true},
		"masked, covered":       {"b", "covered-1", true, false},
		"not masked, uncovered": {"b", "t-in", false, false},
	} {
		id := r.replayJobOf(c.to, c.masked, c.target)
		if why := h.resumeWhy("a", r.jobOf(id), operatesAll); (why != "") != c.blocked {
			t.Errorf("%s: why %q", name, why)
		}
	}
}
