package clusters

import (
	"context"
	"slices"
	"sync"

	"koncierge/internal/operations"
	"koncierge/internal/store"
)

// courseWindows bounds the windows kept: the one running and a few finished ones being looked at.
const courseWindows = 4

// courseBefore is how far before a window the state before it is looked for, ms.
const courseBefore = 3_600_000

type captureReader func(ctx context.Context, from, to int64, limit int) ([]store.Capture, error)

// courseMemory keeps the captures of the windows whose course was asked, so that a capture is read once however many screens
// are open.
type courseMemory struct {
	mu      sync.Mutex
	windows []*courseWindow // the latest asked first
}

type courseWindow struct {
	from int64
	upto int64 // everything up to it has been read
	caps []store.Capture
}

// captures gives the captures of the window that starts at from, reading only those after the ones kept. A window still running
// is read up to its latest capture, a finished one (running false) up to its end, once.
func (m *courseMemory) captures(ctx context.Context, read captureReader, from, to int64, running bool) ([]store.Capture, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.windows, func(w *courseWindow) bool { return w.from == from })
	var w *courseWindow
	if i >= 0 {
		w = m.windows[i]
		m.windows = slices.Delete(m.windows, i, i+1)
	} else {
		w = &courseWindow{from: from, upto: from - 1}
	}
	m.windows = slices.Insert(m.windows, 0, w)[:min(len(m.windows)+1, courseWindows)]
	if to > w.upto {
		caps, err := read(ctx, w.upto+1, to, 0)
		if err != nil {
			return nil, err
		}
		w.caps = append(w.caps, caps...)
		if !running {
			w.upto = to
		} else if len(caps) > 0 {
			w.upto = caps[len(caps)-1].TS
		}
	}
	return w.caps, nil // appended to only: what was given out stays as it was
}

// courseOf makes the course of a window of the cluster (nil: no capture in it); in.Captures and in.EveryMs are filled here.
func (c *Cluster) courseOf(ctx context.Context, in operations.CourseInput, running bool) (*operations.Course, error) {
	caps, err := c.courses.captures(ctx, c.hist.Captures, in.From-courseBefore, in.To, running)
	if err != nil {
		return nil, err
	}
	in.Captures, in.EveryMs = caps, c.seenEvery()
	return operations.CourseOf(in), nil
}
