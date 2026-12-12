package store

import "errors"

// ErrSuspended is what a write of the history says while it is suspended (Suspend): nothing was written, and no
// file was opened or touched. It is no failure of the storage: whoever writes keeps what it holds, says nothing
// of an error, and writes again once the history is resumed.
var ErrSuspended = errors.New("the history is suspended")

// Suspend stops every write of the history: from its return on, each method that writes says ErrSuspended
// without opening or touching a file, and no write is still running. It waits for those that were under way,
// a compaction included; the reads go on as they were. Suspending a suspended history changes nothing.
func (h *History) Suspend() {
	h.susp.Lock()
	h.suspended.Store(true)
	h.susp.Unlock()
}

// Resume lets the history write again.
func (h *History) Resume() { h.suspended.Store(false) }

// Suspended says whether the writes are stopped.
func (h *History) Suspended() bool { return h.suspended.Load() }

// writing opens a write: it says ErrSuspended while the history is suspended, and otherwise holds Suspend back
// until done is called. Every exported method that writes begins with it, and none calls another one that does
// (a second hold would wait for a Suspend that waits for the first). The control stands at the head of each
// method and not in a lower function: the writes do not share one (the series, the marks, the retention and the
// compaction go to the files without a transaction of the ingestion), and one function called first by each of
// them is the only place a new write has to think of; a test lists the exported methods, so that a new one
// cannot forget it.
func (h *History) writing() (done func(), err error) {
	h.susp.RLock()
	if h.suspended.Load() {
		h.susp.RUnlock()
		return nil, ErrSuspended
	}
	return h.susp.RUnlock, nil
}
