package clusters

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// getTail opens the tail of a topic as who and gives the response, whatever its status.
func (m *maskRig) getTail(p *person, topic string) *http.Response {
	m.t.Helper()
	resp, err := p.http.Get(m.srv.URL + "/api/v1/clusters/demo/topics/" + topic + "/tail")
	if err != nil {
		m.t.Fatal(err)
	}
	m.t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// A person holds four live tails at most: the fifth is refused with a 429, the others are not concerned, and a tail
// that is closed gives its place back.
func TestAPersonHoldsFourLiveTailsAtMost(t *testing.T) {
	m := newMaskRig(t)
	m.c.src = ticking{m.c.src}
	var open []*http.Response
	for i := 0; i < tailPerUser; i++ {
		resp := m.getTail(m.alice, "clickstream")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("tail %d: %d", i+1, resp.StatusCode)
		}
		open = append(open, resp)
	}
	if resp := m.getTail(m.alice, "clickstream"); resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("the fifth tail of the same person: %d", resp.StatusCode)
	}
	if resp := m.getTail(m.carol, "clickstream"); resp.StatusCode != http.StatusOK {
		t.Errorf("a tail of somebody else: %d", resp.StatusCode)
	}

	open[0].Body.Close()
	deadline := time.After(10 * time.Second)
	for {
		resp := m.getTail(m.alice, "clickstream")
		if resp.StatusCode == http.StatusOK {
			break
		}
		resp.Body.Close()
		select {
		case <-deadline:
			t.Fatal("the place of the closed tail is not given back")
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// The server holds a number of live tails in all, whoever opens them.
func TestTheServerHoldsALimitedNumberOfLiveTails(t *testing.T) {
	was := tailMax
	tailMax = 2
	t.Cleanup(func() { tailMax = was })
	m := newMaskRig(t)
	m.c.src = ticking{m.c.src}
	for _, p := range []*person{m.alice, m.carol} {
		if resp := m.getTail(p, "clickstream"); resp.StatusCode != http.StatusOK {
			t.Fatalf("tail: %d", resp.StatusCode)
		}
	}
	if resp := m.getTail(m.alice, "clickstream"); resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("a third tail: %d", resp.StatusCode)
	}
}

// A tail that is open looks again at the session of its caller: a session that is over ends it, with an end that
// says why.
func TestATailEndsWhenTheSessionIsOver(t *testing.T) {
	was := tailRecheck
	tailRecheck = 20 * time.Millisecond
	t.Cleanup(func() { tailRecheck = was })
	m := newMaskRig(t)
	m.c.src = ticking{m.c.src}
	events := m.openTail(m.alice, "clickstream")
	nextMessage(t, events)
	req, _ := http.NewRequest("POST", m.srv.URL+"/api/v1/logout", nil)
	req.Header.Set("X-Requested-With", "koncierge")
	req.Header.Set("X-CSRF-Token", m.alice.csrf)
	if resp, err := m.alice.http.Do(req); err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout: %v %v", resp, err)
	}
	var last tailEvent
	timeout := time.After(10 * time.Second)
wait:
	for {
		select {
		case e, ok := <-events:
			if !ok {
				break wait
			}
			last = e
		case <-timeout:
			t.Fatal("the tail is not over")
		}
	}
	if last.name != "end" || !strings.Contains(last.data, "session_ended") {
		t.Errorf("the tail ends with %+v", last)
	}
}

// A tail whose caller loses every role on the cluster ends with the end of a withdrawn right, even when the
// messages are open to the readers of the cluster: no role at all is no reading.
func TestATailEndsWhenTheRoleIsWithdrawn(t *testing.T) {
	was := tailRecheck
	tailRecheck = 20 * time.Millisecond
	t.Cleanup(func() { tailRecheck = was })
	m := newMaskRigYAML(t, strings.Replace(maskYAML, "sim: small,", "sim: small, messages: {readers: true},", 1))
	m.c.src = ticking{m.c.src}
	events := m.openTail(m.rita, "clickstream")
	nextMessage(t, events)
	if err := m.st.UpdateUserRoles(context.Background(), "rita", "none", map[string]string{}); err != nil {
		t.Fatal(err)
	}
	var last tailEvent
	timeout := time.After(10 * time.Second)
wait:
	for {
		select {
		case e, ok := <-events:
			if !ok {
				break wait
			}
			last = e
		case <-timeout:
			t.Fatal("the tail is not over")
		}
	}
	if last.name != "end" || !strings.Contains(last.data, "session_ended") {
		t.Errorf("the tail ends with %+v", last)
	}
}
