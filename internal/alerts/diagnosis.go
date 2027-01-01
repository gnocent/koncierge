package alerts

import (
	"context"
	"fmt"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// Diagnosis, Fact and Link are what the store keeps with an alert.
type (
	Diagnosis = store.Diagnosis
	Fact      = store.Fact
	Link      = store.Link
	Comment   = store.Comment
)

// Diagnoser says, for a problem that has just been confirmed, what is known of
// it without a model: the figures and the probable cause. The engine does not
// know how; the assistant's diagnostic tools do, and are plugged in at the start.
type Diagnoser interface {
	Diagnose(ctx context.Context, cluster string, iss diag.Issue) (Diagnosis, error)
}

// What a diagnosis may take. Observe waits for it, so that it is bounded: for one
// alert, and for all those that one reading of a cluster confirms.
var (
	diagnoseTimeout = 10 * time.Second
	diagnoseRound   = 30 * time.Second
)

// What a diagnosis may hold, whoever wrote it.
const (
	maxFacts     = 8
	maxLinks     = 8
	maxSummary   = 300
	maxFactValue = 300
)

// SetDiagnoser has every alert that is confirmed carry its diagnosis. It must be
// called before Run.
func (e *Engine) SetDiagnoser(d Diagnoser) { e.diagnoser = d }

// diagnose asks the diagnoser, within its time. It gives nil when there is no
// diagnoser, and a diagnosis marked unavailable when the answer did not come: the
// alert is notified without it. A diagnoser that does not heed its context cannot
// hold the reading either: the answer is not waited for.
func (e *Engine) diagnose(ctx context.Context, cluster string, iss *diag.Issue) *Diagnosis {
	if e.diagnoser == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, diagnoseTimeout)
	defer cancel()
	type result struct {
		d   Diagnosis
		err error
	}
	done := make(chan result, 1)
	issue := *iss
	go func() {
		defer func() {
			if p := recover(); p != nil {
				done <- result{err: fmt.Errorf("it broke: %v", p)}
			}
		}()
		d, err := e.diagnoser.Diagnose(ctx, cluster, issue)
		done <- result{d, err}
	}()
	select {
	case r := <-done:
		if r.err == nil {
			d := bound(r.d)
			return &d
		}
		e.log.Warn("alerts: no diagnosis", "cluster", cluster, "alert", iss.ID, "err", r.err)
	case <-ctx.Done():
		e.log.Warn("alerts: the diagnosis did not finish", "cluster", cluster, "alert", iss.ID, "err", ctx.Err())
	}
	return &Diagnosis{Unavailable: true}
}

// bound keeps a diagnosis to what a notification and a screen can hold.
func bound(d Diagnosis) Diagnosis {
	d.Summary = cut(d.Summary, maxSummary)
	d.Unavailable = false
	if len(d.Facts) > maxFacts {
		d.Facts = d.Facts[:maxFacts]
	}
	for i := range d.Facts {
		d.Facts[i].Value = cut(d.Facts[i].Value, maxFactValue)
	}
	if len(d.Links) > maxLinks {
		d.Links = d.Links[:maxLinks]
	}
	if p := d.Plain; p != nil {
		q := store.Plain{Summary: cut(p.Summary, maxSummary), Facts: append([]Fact(nil), p.Facts[:min(len(p.Facts), maxFacts)]...)}
		for i := range q.Facts {
			q.Facts[i].Value = cut(q.Facts[i].Value, maxFactValue)
		}
		d.Plain = &q
	}
	return d
}

// cut keeps the first n characters of s.
func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
