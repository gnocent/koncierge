package clusters

import (
	"context"
	"net/http/httptest"
	"testing"

	"koncierge/internal/api"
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
