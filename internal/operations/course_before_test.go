package operations

import (
	"testing"

	"koncierge/internal/store"
)

// What was under replicated before a window is read before it, never from the capture that already lacks the broker.
func TestCourseBefore(t *testing.T) {
	caps := []store.Capture{{TS: 5, UnderReplicated: 1}, {TS: 7, UnderReplicated: 9, Status: store.CaptureFailed}, {TS: 10, UnderReplicated: 15}}
	got := CourseOf(CourseInput{From: 10, To: 20, EveryMs: 5, Captures: caps, Gone: true})
	must(t, got.Before != nil && *got.Before == 1 && *got.Most == 15 && len(got.Points) == 1, "%+v", got)
	got = CourseOf(CourseInput{From: 10, To: 20, EveryMs: 5, Captures: caps[2:], Gone: true})
	must(t, got.Before == nil, "%+v", got)
}
