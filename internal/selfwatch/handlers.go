package selfwatch

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/auth"
)

// HealthRoute is the route of the health of Koncierge.
const HealthRoute = "/api/v1/koncierge/health"

// Health is the answer of the route: whether Koncierge manages to watch, never whether a cluster is well.
type Health struct {
	// At is the date of the sampling that is read (ms), StartedAt the date the memory began: the errors and the curves are
	// "since the start".
	At        int64           `json:"at"`
	StartedAt int64           `json:"started_at"`
	Verdict   Verdict         `json:"verdict"`
	Clusters  []ClusterHealth `json:"clusters"`
	Resources Resources       `json:"resources"`
	Errors    []ErrorGroup    `json:"errors"`
}

// Register adds the routes of the health of Koncierge. The health lists only the clusters where the caller has a role, and
// its verdict is computed over those and the resources.
func Register(s *api.Server, w *Watcher) {
	s.Handle("GET "+HealthRoute, api.Reader, func(rw http.ResponseWriter, r *http.Request) {
		api.WriteJSON(rw, http.StatusOK, w.HealthFor(s.User(r)))
	})
	s.Handle("GET "+HealthRoute+"/curve", api.Reader, func(rw http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		cv, ok := w.CurveFor(q.Get("cluster"), Source(q.Get("source")), visibleTo(s.User(r)))
		if !ok {
			// The same answer for a cluster that does not exist and one that the caller has no role on.
			api.WriteError(rw, http.StatusNotFound, "not_found", "unknown cluster or source")
			return
		}
		api.WriteJSON(rw, http.StatusOK, cv)
	})
	RegisterRights(s, w)
}

// Curve is the answer of the route of the curve of the age of a source: the last hour, held in memory only.
type Curve struct {
	Cluster string `json:"cluster"`
	Source  Source `json:"source"`
	// StartedAt is the date the memory began (ms): before it, nothing is known ("since the start").
	StartedAt int64 `json:"started_at"`
	// WarnAfterMs and BadAfterMs are the two limits of the age of the source (0 when it has no rhythm).
	WarnAfterMs int64   `json:"warn_after_ms"`
	BadAfterMs  int64   `json:"bad_after_ms"`
	Points      []Point `json:"points"`
}

// CurveFor builds the curve of a source of a cluster; false when the cluster or the source is not known.
func (w *Watcher) CurveFor(cluster string, source Source, visible func(id string) bool) (Curve, bool) {
	for _, cl := range w.Clusters(visible) {
		if cl.ID != cluster {
			continue
		}
		for _, c := range cl.Cells {
			if c.Source != source {
				continue
			}
			cv := Curve{Cluster: cluster, Source: source, StartedAt: w.StartedAt(), Points: w.Curve(cluster, source)}
			if c.EveryMs > 0 {
				cv.WarnAfterMs, cv.BadAfterMs = WarnAfter(c.EveryMs, c.PacedMs), BadAfter(c.EveryMs)
			}
			if cv.Points == nil {
				cv.Points = []Point{}
			}
			return cv, true
		}
	}
	return Curve{}, false
}

// visibleTo keeps the clusters where the caller has a role.
func visibleTo(u auth.User) func(id string) bool {
	return func(id string) bool { return u.RoleOn(id) != auth.RoleNone }
}

// HealthFor builds the answer for the clusters where u has a role.
func (w *Watcher) HealthFor(u auth.User) Health {
	visible := visibleTo(u)
	clusters := w.Clusters(visible)
	res := w.Resources(visible)
	// A role by default is not enough: an exception may hide a cluster from it.
	res.Scope = "yours"
	if u.Role != auth.RoleNone && len(w.Clusters(nil)) == len(clusters) {
		res.Scope = "all"
		res.OwnBytes += res.MetaBytes
	} else {
		// meta.db grows with the accounts and the journal of every cluster.
		res.MetaBytes = 0
	}
	level := LevelOK
	if res.At != 0 {
		level = res.Level
	}
	h := Health{At: w.Sampled(), StartedAt: w.StartedAt(), Verdict: Judge(clusters, level), Clusters: clusters, Resources: res, Errors: w.Errors(visible)}
	if h.Clusters == nil {
		h.Clusters = []ClusterHealth{}
	}
	if h.Errors == nil {
		h.Errors = []ErrorGroup{}
	}
	return h
}

// DiagnosticRoute is the route of the diagnostic bundle, for the super administrators (the configuration is in it).
const DiagnosticRoute = "/api/v1/koncierge/diagnostic"

// DiagnosticSource gives what the bundle holds that the watcher does not: the version, the configuration reduced by its list of
// authorizations, the facts of the clusters. It is called at each request, so that the bundle says the state of the moment.
type DiagnosticSource struct {
	Static func() BundleInput
}

// Diagnostic builds the bundle from the memory of the watcher and from its source.
type Diagnostic struct {
	w   *Watcher
	src DiagnosticSource
	now func() time.Time

	mu   sync.Mutex
	kept map[string]keptBundle
}

// keptBundle is a bundle that a preview showed: the file that is downloaded afterwards is this one, byte for byte.
type keptBundle struct {
	bundle *Bundle
	zipped []byte
	at     time.Time
}

const (
	// keptFor is how long a previewed bundle waits for its download, keptMax how many wait at once.
	keptFor = 10 * time.Minute
	keptMax = 8
)

// NewDiagnostic builds the bundle maker.
func NewDiagnostic(w *Watcher, src DiagnosticSource, now func() time.Time) *Diagnostic {
	return &Diagnostic{w: w, src: src, now: now, kept: map[string]keptBundle{}}
}

// keep holds a bundle under a new identifier, forgetting the ones that are too old or beyond the limit.
func (d *Diagnostic) keep(b *Bundle, zipped []byte) string {
	buf := make([]byte, 12)
	_, _ = rand.Read(buf)
	id := hex.EncodeToString(buf)
	now := d.now()
	d.mu.Lock()
	defer d.mu.Unlock()
	for k, v := range d.kept {
		if now.Sub(v.at) > keptFor {
			delete(d.kept, k)
		}
	}
	for len(d.kept) >= keptMax {
		oldest, at := "", now
		for k, v := range d.kept {
			if oldest == "" || v.at.Before(at) {
				oldest, at = k, v.at
			}
		}
		delete(d.kept, oldest)
	}
	d.kept[id] = keptBundle{bundle: b, zipped: zipped, at: now}
	return id
}

// keptBy gives the bundle held under id.
func (d *Diagnostic) keptBy(id string) (keptBundle, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	k, ok := d.kept[id]
	if ok && d.now().Sub(k.at) > keptFor {
		delete(d.kept, id)
		return keptBundle{}, false
	}
	return k, ok
}

// Bundle makes the bundle, without the files in left.
func (d *Diagnostic) Bundle(left []string) (*Bundle, error) {
	in := d.src.Static()
	in.Now, in.StartedAt = d.now(), d.w.StartedAt()
	in.Clusters, in.Errors, in.Base = d.w.Clusters(nil), d.w.Errors(nil), d.w.Resources(nil)
	in.Rights = d.w.RightsFor(nil)
	in.Left = left
	return BuildBundle(in)
}

// DiagnosticFile is a file of the preview: what it holds, said and shown (cut at 64 KiB).
type DiagnosticFile struct {
	Name      string `json:"name"`
	Summary   string `json:"summary"`
	Size      int    `json:"size"`
	Content   string `json:"content"`
	Truncated bool   `json:"truncated,omitempty"`
}

// DiagnosticPreview is the preview of the bundle, before it is produced.
type DiagnosticPreview struct {
	// ID names the bundle that the preview shows: the download with this id is that bundle, not another one built a moment later.
	ID    string           `json:"id"`
	Name  string           `json:"name"`
	Clear string           `json:"clear"`
	Files []DiagnosticFile `json:"files"`
	Left  []string         `json:"left"`
	// Size is the size of the files together, Zipped the size of the zip that would be produced.
	Size   int `json:"size"`
	Zipped int `json:"zipped"`
}

const previewCut = 64 << 10

// RegisterDiagnostic adds the route of the diagnostic bundle: the preview by default, the zip with download=1 (journaled as the export
// of the settings is). left= names the files that are unchecked.
func RegisterDiagnostic(s *api.Server, d *Diagnostic) {
	s.Handle("GET "+DiagnosticRoute, api.Super, d.handler(s))
}

func (d *Diagnostic) handler(s *api.Server) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("download") == "1" && q.Get("id") != "" {
			// The file of a preview: the very bundle that was shown.
			k, ok := d.keptBy(q.Get("id"))
			if !ok {
				api.WriteError(w, http.StatusNotFound, "not_found", "this bundle is no longer kept: preview it again")
				return
			}
			d.serve(s, w, r, k.bundle, k.zipped)
			return
		}
		var left []string
		for _, name := range strings.Split(q.Get("left"), ",") {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			if name == "LISEZ-MOI.txt" || !slices.Contains(BundleFiles, name) {
				s.Fail(w, r, api.BadRequest("left: "+name+" is not a file of the bundle that can be unchecked"))
				return
			}
			left = append(left, name)
		}
		b, err := d.Bundle(left)
		if err != nil {
			s.Fail(w, r, err)
			return
		}
		zipped, err := b.Zip(d.now())
		if err != nil {
			s.Fail(w, r, err)
			return
		}
		if q.Get("download") == "1" {
			d.serve(s, w, r, b, zipped)
			return
		}
		p := DiagnosticPreview{ID: d.keep(b, zipped), Name: b.Name, Clear: ClearText, Left: b.Left, Zipped: len(zipped)}
		if p.Left == nil {
			p.Left = []string{}
		}
		for _, f := range b.Files {
			df := DiagnosticFile{Name: f.Name, Summary: f.Summary, Size: f.Size, Content: string(f.Content)}
			if len(f.Content) > previewCut {
				df.Content, df.Truncated = strings.ToValidUTF8(string(f.Content[:previewCut]), ""), true
			}
			p.Files = append(p.Files, df)
			p.Size += f.Size
		}
		api.WriteJSON(w, http.StatusOK, p)
	}
}

// serve sends the zip of a bundle, journaled as the export of the settings is.
func (d *Diagnostic) serve(s *api.Server, w http.ResponseWriter, r *http.Request, b *Bundle, zipped []byte) {
	s.Audit(r, "koncierge.diagnostic", "koncierge-diagnostic", map[string]any{"name": b.Name, "files": len(b.Files), "left": b.Left, "bytes": len(zipped)})
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", `attachment; filename="`+b.Name+`"`)
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(zipped)
}
