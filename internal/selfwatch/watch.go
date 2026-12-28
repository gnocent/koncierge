package selfwatch

import (
	"context"
	"sort"
	"sync"
	"time"

	"koncierge/internal/clock"
)

const (
	// SampleEvery is the period of the sampling.
	SampleEvery = 5 * time.Second
	// CurveSpan is how far back the curve of the age of a source goes, held in memory only.
	CurveSpan = time.Hour
	// MaxErrors is how many kinds of errors are kept.
	MaxErrors = 200
)

// Point is a point of the curve of the age of a source: the age of its last reading that came (ms, -1 when none) at a date (ms).
type Point struct {
	At    int64 `json:"at"`
	AgeMs int64 `json:"age_ms"`
}

// ErrorGroup is one kind of error of the collection: the text is scrubbed of every URL (see Scrub).
type ErrorGroup struct {
	Cluster string `json:"cluster"`
	Source  Source `json:"source"`
	Motif   string `json:"motif"`
	// Sample is the last text of the kind, Count how many times it came since the start, FirstAt and LastAt (ms) when.
	Sample  string `json:"sample"`
	Count   int64  `json:"count"`
	FirstAt int64  `json:"first_at"`
	LastAt  int64  `json:"last_at"`
	// seen is the date of the attempt that was last counted: the same attempt, seen again at the next sampling, counts once.
	seen int64
}

type curveKey struct {
	cluster string
	source  Source
}

// Watcher samples the state of the collection of every cluster, keeps what the pages of the health read, and does nothing
// else: no call to a cluster. All of it is lost at a restart.
type Watcher struct {
	clk       clock.Clock
	read      func() []ClusterInput
	startedAt int64

	mu        sync.RWMutex
	sampled   int64
	health    []ClusterHealth
	curves    map[curveKey][]Point
	errors    map[string]*ErrorGroup
	storage   *StorageSource
	resources Resources
	rights    rightsState
}

// New builds a watcher over what read gives of the clusters.
func New(clk clock.Clock, read func() []ClusterInput) *Watcher {
	return &Watcher{clk: clk, read: read, startedAt: clk.Now().UnixMilli(), curves: map[curveKey][]Point{}, errors: map[string]*ErrorGroup{}}
}

// resourcesEvery is the period of the measure of the resources: the memory statistics stop the world for a moment, and the
// volume does not change by the second.
const resourcesEvery = 30 * time.Second

// SetStorage tells where the data lives and how to read the storage of the clusters: without it, no resource is measured.
func (w *Watcher) SetStorage(src StorageSource) {
	w.mu.Lock()
	w.storage = &src
	w.mu.Unlock()
}

// StartedAt is the date the memory began (ms): what the page says it holds "since the start".
func (w *Watcher) StartedAt() int64 { return w.startedAt }

// Run samples until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	w.Sample()
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.clk.After(SampleEvery):
			w.Sample()
		}
	}
}

// Sample reads the state of every cluster once, judges it and keeps the curves and the errors.
func (w *Watcher) Sample() {
	now := w.clk.Now().UnixMilli()
	inputs := w.read()
	health := make([]ClusterHealth, 0, len(inputs))
	for _, in := range inputs {
		health = append(health, Evaluate(now, in))
	}
	// What reads the disk, or takes the lock of a history, is read before the lock of the watcher is taken: the pages that read the
	// watcher never wait behind a disk.
	var res *Resources
	w.mu.RLock()
	src, last := w.storage, w.resources.At
	w.mu.RUnlock()
	if src != nil && now-last >= resourcesEvery.Milliseconds() {
		r := ReadResources(now, *src)
		res = &r
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sampled, w.health = now, health
	if res != nil {
		w.resources = *res
	}
	horizon := now - CurveSpan.Milliseconds()
	live := map[curveKey]bool{}
	for _, h := range health {
		for _, c := range h.Cells {
			k := curveKey{h.ID, c.Source}
			live[k] = true
			if c.Level != LevelNone || c.AgeMs >= 0 {
				pts := append(w.curves[k], Point{At: now, AgeMs: c.AgeMs})
				i := 0
				for i < len(pts)-1 && pts[i].At < horizon {
					i++
				}
				w.curves[k] = append([]Point(nil), pts[i:]...)
			}
			if c.Err != "" {
				w.record(h.ID, c, now)
			}
		}
	}
	for k := range w.curves { // a cluster that left the configuration leaves its curves
		if !live[k] {
			delete(w.curves, k)
		}
	}
}

// record counts an error of a cell: once per attempt, whatever the number of samplings that see it.
func (w *Watcher) record(cluster string, c Cell, now int64) {
	text := Scrub(c.Err)
	motif := motifOf(text)
	key := cluster + "\x00" + string(c.Source) + "\x00" + motif
	g := w.errors[key]
	if g == nil {
		if len(w.errors) >= MaxErrors {
			w.evictOldest()
		}
		g = &ErrorGroup{Cluster: cluster, Source: c.Source, Motif: motif, FirstAt: now}
		w.errors[key] = g
	}
	g.Sample, g.LastAt = text, now
	if g.Count == 0 || c.LastAtMs != g.seen {
		g.Count++
		g.seen = c.LastAtMs
	}
}

func (w *Watcher) evictOldest() {
	var oldest string
	var at int64 = -1
	for k, g := range w.errors {
		if at < 0 || g.LastAt < at {
			oldest, at = k, g.LastAt
		}
	}
	delete(w.errors, oldest)
}

// Sampled is the date of the last sampling (ms), 0 before the first.
func (w *Watcher) Sampled() int64 {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.sampled
}

// Clusters gives the judged state of the clusters that visible keeps (nil keeps all), in the order they were read.
func (w *Watcher) Clusters(visible func(id string) bool) []ClusterHealth {
	w.mu.RLock()
	defer w.mu.RUnlock()
	var out []ClusterHealth
	for _, h := range w.health {
		if visible == nil || visible(h.ID) {
			h.Cells = append([]Cell(nil), h.Cells...)
			out = append(out, h)
		}
	}
	return out
}

// Curve gives the last hour of the age of a source of a cluster, oldest first.
func (w *Watcher) Curve(cluster string, s Source) []Point {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return append([]Point(nil), w.curves[curveKey{cluster, s}]...)
}

// Errors gives the kinds of errors of the clusters that visible keeps, the latest first.
func (w *Watcher) Errors(visible func(id string) bool) []ErrorGroup {
	w.mu.RLock()
	defer w.mu.RUnlock()
	var out []ErrorGroup
	for _, g := range w.errors {
		if visible == nil || visible(g.Cluster) {
			out = append(out, *g)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LastAt != out[j].LastAt {
			return out[i].LastAt > out[j].LastAt
		}
		return out[i].Motif < out[j].Motif
	})
	return out
}

// Resources gives the resources as last measured, with the storage of the clusters that visible keeps (nil keeps all);
// the zero value, At 0, before the first measure or without a storage.
func (w *Watcher) Resources(visible func(id string) bool) Resources {
	w.mu.RLock()
	defer w.mu.RUnlock()
	r := w.resources
	r.Clusters = nil
	for _, c := range w.resources.Clusters {
		if visible == nil || visible(c.ID) {
			r.Clusters = append(r.Clusters, c)
		}
	}
	// The sums are added up again, and the colour is judged again over the clusters kept: a history that refuses writes in a cluster the caller has no
	// role on is not what the caller's verdict says, and must not be told to it.
	if visible != nil {
		r.total()
		r.Level, r.Reasons = JudgeResources(r)
	} else {
		r.Reasons = append([]string(nil), w.resources.Reasons...)
	}
	return r
}
