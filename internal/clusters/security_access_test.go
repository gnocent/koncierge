package clusters

import (
	"errors"
	"net/url"
	"testing"
	"time"

	"koncierge/internal/security"
)

type touchesBody struct {
	Principal *security.PrincipalReport `json:"principal"`
	Touches   *struct {
		Topics, Groups security.Touched
		From, To, Last int64
	} `json:"touches"`
	TouchesAbsent string `json:"touches_absent"`
}

func accessOf(r *rig, principal string) touchesBody {
	r.t.Helper()
	var b touchesBody
	if code := r.get("/api/v1/clusters/demo/security/access?principal="+url.QueryEscape(principal), &b); code != 200 {
		r.t.Fatalf("%s: %d", principal, code)
	}
	return b
}

// The touches of a principal join its ACLs and the activity of the last 24
// hours; they are absent, with the reason, when either is missing.
func TestAccessGivesTheTouchesOfAPrincipal(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(140)
	got := accessOf(r, "User:contractor")
	if got.Touches == nil || got.TouchesAbsent != "" {
		t.Fatalf("touches: %+v (%q)", got.Touches, got.TouchesAbsent)
	}
	now := r.clk.Now()
	if got.Touches.To != now.UnixMilli() || got.Touches.From != now.Add(-24*time.Hour).UnixMilli() || got.Touches.Last == 0 || got.Touches.Last > got.Touches.To {
		t.Errorf("period: %+v", got.Touches)
	}
	// What the function gives on the same ACLs and the same table.
	acls := r.c.readACLs(r.ctx)
	tab, err := r.c.touchTable(r.ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	want := acls.val.TouchesOf("User:contractor", r.c.names(), tab.Written, tab.Active)
	if got.Touches.Topics != want.Topics || got.Touches.Groups != want.Groups {
		t.Errorf("touches %+v, expected %+v", got.Touches, want)
	}
	if got.Touches.Topics.Covered == 0 || got.Touches.Topics.Used > got.Touches.Topics.Covered {
		t.Errorf("topics: %+v", got.Touches.Topics)
	}

	// A resource has none.
	var res touchesBody
	r.get("/api/v1/clusters/demo/security/access?resource=topic:orders", &res)
	if res.Touches != nil || res.TouchesAbsent != "" {
		t.Errorf("resource: %+v", res)
	}
}

func TestAccessWithoutCollectionOrACLsSaysWhy(t *testing.T) {
	r := rigWith(t, securitySim) // nothing collected yet
	if got := accessOf(r, "User:contractor"); got.Principal == nil || got.Touches != nil || got.TouchesAbsent != touchesNoCollection {
		t.Errorf("no measure: %+v (%q)", got.Touches, got.TouchesAbsent)
	}

	r = rigWith(t, securitySim)
	r.run(140)
	r.c.src = &refusingRead{Source: r.c.src, err: errors.New("the broker went away")}
	if got := accessOf(r, "User:contractor"); got.Principal != nil || got.Touches != nil || got.TouchesAbsent != touchesNoACLs {
		t.Errorf("ACLs unreadable: %+v (%q)", got.Touches, got.TouchesAbsent)
	}
}

func TestAccessWithoutTouches(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	var got touchesBody
	path := "/api/v1/clusters/demo/security/access?touches=0&principal=" + url.QueryEscape("User:contractor")
	if code := r.get(path, &got); code != 200 || got.Principal == nil || got.Touches != nil || got.TouchesAbsent != touchesNotAsked {
		t.Fatalf("%d: %+v (%q)", code, got.Touches, got.TouchesAbsent)
	}
}
