package clusters

import (
	"net/http"
	"strings"
	"testing"

	connectfake "koncierge/internal/connect/fake"
)

// A write that nobody answered is not a refusal: the code says that its result is not known, as the journal does.
func TestAWriteThatNobodyAnsweredHasACodeOfItsOwn(t *testing.T) {
	t.Run("connect", func(t *testing.T) {
		f := connectfake.Demo()
		r := connectActing(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.Method != http.MethodGet {
				conn, _, _ := w.(http.Hijacker).Hijack()
				conn.Close()
				return
			}
			f.ServeHTTP(w, req)
		}))
		body := connectBody(actConnectorPause, "orders-source")
		p := r.plan(body)
		status, out := r.execute(body, p.Fingerprint, "")
		if status != 502 || !strings.Contains(string(out), `"action_result_unknown"`) {
			t.Errorf("answer: %d %s", status, out)
		}
		if a := r.lastAudit(); !strings.Contains(string(a.Details), `"state":"unknown"`) {
			t.Errorf("audit: %s %s", a.Action, a.Details)
		}
	})
	t.Run("offsets", func(t *testing.T) {
		r := rigWith(t, openCluster)
		r.run(4)
		behind := map[int32]int64{}
		for p, o := range r.commitsOf("analytics")["orders"] {
			behind[p] = o / 2
		}
		if err := r.c.src.OffsetsCommit(r.ctx, "lost", map[string]map[int32]int64{"orders": behind}); err != nil {
			t.Fatal(err)
		}
		r.c.src = lostReply{r.c.src, "lost"}
		body := actionBody{Kind: actOffsetsAlign, Groups: []string{"lost"}, Source: "analytics", Topics: []string{"orders"}}
		p := r.plan(body)
		status, out := r.execute(body, p.Fingerprint, "")
		if status != 502 || !strings.Contains(string(out), `"action_result_unknown"`) {
			t.Errorf("answer: %d %s", status, out)
		}
		if a := r.lastAudit(); !strings.Contains(string(a.Details), `"state":"unknown"`) {
			t.Errorf("audit: %s %s", a.Action, a.Details)
		}
	})
}
