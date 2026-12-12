package alerts

import (
	"slices"
	"sync"
	"sync/atomic"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// Expectation says which operation expects an alert (v31, F2): an operation declared on the cluster, such as a rolling restart,
// whose rule says that this problem is what it causes. The engine keeps the alert, its episode and its line on the page, and
// sends nothing for it.
type Expectation struct {
	Operation int64  `json:"operation"`
	Kind      string `json:"kind,omitempty"` // the kind of that operation (rolling_restart, system_patches, version_upgrade)
}

// ExpectedFunc says whether an operation expects a problem of a cluster. The engine asks it at one place only: where it decides
// to send the start of an alert that nobody has heard of. It must not read the cluster.
type ExpectedFunc func(cluster string, iss *diag.Issue) (Expectation, bool)

// ExpectedLinkedFunc says whether an operation expects a problem linked to a root that it expects itself: the root is the
// problem of the same reading that the link names. The engine only asks.
type ExpectedLinkedFunc func(cluster string, root, iss *diag.Issue) (Expectation, bool)

// ExpectedEventFunc says whether an operation expects an event of the journal, judged at the date of the event.
type ExpectedEventFunc func(cluster string, ev store.Event) (Expectation, bool)

type expectedHolder struct {
	problem atomic.Pointer[ExpectedFunc]
	event   atomic.Pointer[ExpectedEventFunc]
	linked  atomic.Pointer[ExpectedLinkedFunc]
	mu      sync.Mutex
	by      map[string]Expectation // cluster + "/" + alert id
}

// SetExpected gives the engine what says which problems an operation expects. Without it, none is.
func (e *Engine) SetExpected(f ExpectedFunc) { e.expectedHolder.problem.Store(&f) }

// SetExpectedLinked gives the engine what says which problems linked to an expected root an operation expects. Without it, none is.
func (e *Engine) SetExpectedLinked(f ExpectedLinkedFunc) { e.expectedHolder.linked.Store(&f) }

// SetExpectedEvents gives the engine what says which events an operation expects. Without it, none is.
func (e *Engine) SetExpectedEvents(f ExpectedEventFunc) { e.expectedHolder.event.Store(&f) }

// ExpectedBy says which operation expects an alert of a cluster, as of the last cycle.
func (e *Engine) ExpectedBy(cluster, alert string) (Expectation, bool) {
	h := &e.expectedHolder
	h.mu.Lock()
	defer h.mu.Unlock()
	x, ok := h.by[cluster+"/"+alert]
	return x, ok
}

// rootExpected says whether the engine holds the root as expected by an operation, as of this cycle.
func (e *Engine) rootExpected(cluster, root string) bool {
	_, ok := e.ExpectedBy(cluster, root)
	return ok
}

// expects asks the hook about a problem and keeps the answer for the page; a problem that is no more expected is forgotten.
func (e *Engine) expects(cluster string, iss *diag.Issue, issues []diag.Issue) bool {
	h := &e.expectedHolder
	var x Expectation
	var ok bool
	if f := h.problem.Load(); f != nil && *f != nil {
		x, ok = (*f)(cluster, iss)
	}
	// A problem linked to a root that the operation expects is asked only when the reading still shows that root and when the engine
	// itself holds that root as expected: a root announced before the operation is not (it is never asked, see Observe).
	if f := h.linked.Load(); !ok && f != nil && *f != nil && iss.Link != nil && diag.ClassOf(iss.Kind) == diag.LinkHeld && e.rootExpected(cluster, iss.Link.Root) {
		if i := slices.IndexFunc(issues, func(r diag.Issue) bool { return r.ID == iss.Link.Root }); i >= 0 {
			x, ok = (*f)(cluster, &issues[i], iss)
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	key := cluster + "/" + iss.ID
	if !ok {
		delete(h.by, key)
		return false
	}
	if h.by == nil {
		h.by = map[string]Expectation{}
	}
	h.by[key] = x
	return true
}

// expectsEvent asks the hook about an event.
func (e *Engine) expectsEvent(cluster string, ev store.Event) bool {
	if f := e.expectedHolder.event.Load(); f != nil && *f != nil {
		_, ok := (*f)(cluster, ev)
		return ok
	}
	return false
}

// forgetExpected drops what is kept for the alerts of a cluster that no problem makes any more.
func (e *Engine) forgetExpected(cluster string, seen map[string]bool) {
	h := &e.expectedHolder
	h.mu.Lock()
	defer h.mu.Unlock()
	for key := range h.by {
		if len(key) > len(cluster) && key[:len(cluster)+1] == cluster+"/" && !seen[key[len(cluster)+1:]] {
			delete(h.by, key)
		}
	}
}
