package clusters

import (
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
)

// A cluster that has never been read still says what is wrong with it: the collection that fails and
// the certificate that has ended, which is often why there is no reading. reading=false says that the
// rest is not known; the map keeps its 503.
func TestIssuesWithoutAFirstReading(t *testing.T) {
	r := newRig(t)
	r.c.coll.SetSource(failing{r.sim})
	r.run(2)
	r.c.coll.NoteServiceCert(collector.CertRegistry, "registry", "sr:8081", certEnding(r.clk.Now().Add(-48*time.Hour)))

	var out struct {
		issuesOut
		Reading *bool `json:"reading"`
	}
	if status := r.get("/api/v1/clusters/demo/issues", &out); status != 200 {
		t.Fatalf("issues without a reading: %d", status)
	}
	if out.Reading == nil || *out.Reading || !out.Live {
		t.Errorf("reading: %v live: %v", out.Reading, out.Live)
	}
	if c := issue(out.issuesOut, diag.KindCollectionFailed); c == nil || c.Severity != diag.Warn {
		t.Errorf("collection: %+v", out.Items)
	}
	if c := issue(out.issuesOut, diag.KindCertExpiring); c == nil || c.Severity != diag.Severe {
		t.Errorf("certificate: %+v", out.Items)
	}
	if status := r.get("/api/v1/clusters/demo/map", nil); status != 503 {
		t.Errorf("map without a reading: %d", status)
	}

	// The alerts watch the same problems: unknown what is not listed, but what is listed is there.
	issues, known, err := r.c.liveIssues(r.ctx)
	if err != nil || known || issue(issuesOut{Items: issues}, diag.KindCertExpiring) == nil || issue(issuesOut{Items: issues}, diag.KindCollectionFailed) == nil {
		t.Errorf("alerts: known=%v err=%v %+v", known, err, issues)
	}
}

// With a reading, the answer is that of before: no reading field.
func TestIssuesWithAReadingHaveNoReadingField(t *testing.T) {
	r := newRig(t)
	r.run(2)
	var out struct {
		Reading *bool `json:"reading"`
	}
	if status := r.get("/api/v1/clusters/demo/issues", &out); status != 200 || out.Reading != nil {
		t.Errorf("%d %v", status, out.Reading)
	}
}

// A cluster never read is to watch; one that the history has read, with no topology in memory, is in trouble.
func TestACollectionThatNeverReadIsToWatch(t *testing.T) {
	for _, tc := range []struct {
		read bool
		want string
	}{{false, diag.Warn}, {true, diag.Severe}} {
		r := newRig(t)
		if tc.read {
			r.run(2)
		}
		r.c.coll.SetSource(failing{r.sim})
		r.run(2)
		if c := issue(issuesOut{Items: r.c.unreadIssues()}, diag.KindCollectionFailed); c == nil || c.Severity != tc.want {
			t.Errorf("read %v: %+v, want %s", tc.read, c, tc.want)
		}
	}
}
