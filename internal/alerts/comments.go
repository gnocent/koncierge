package alerts

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"koncierge/internal/store"
)

// The comment of the assistant on an alert that was just confirmed. It comes
// after the diagnosis, on its own time: a job in a bounded queue, written by one
// worker, so that neither the engine nor a model that thinks for minutes waits
// for the other. Beyond its cap per hour there is none. It is a text kept with
// the alert and sent as a follow-up; it triggers nothing.

// Commenter writes the comment on an alert whose diagnosis is known. The engine
// does not know how; the assistant does, and is plugged in at the start.
type Commenter interface {
	// Model names the model that writes, as people read it.
	Model() string
	Comment(ctx context.Context, a store.Alert) (Comment, error)
}

// commentQueue is the least number of comments that may wait for the worker. The queue holds as many as the cap of
// the hour allows (an alert takes a place of the cap before it takes one of the queue): a fleet that confirms more
// alerts than 50 at once, under a higher cap, would otherwise lose the comments of the ones that come last.
const commentQueue = 50

var errNoComment = errors.New("the assistant wrote nothing")

// commenting holds the writer of the comments, their queue and their cap.
type commenting struct {
	who   Commenter
	limit int // per rolling hour
	jobs  chan store.Alert

	mu      sync.Mutex
	stamps  []time.Time // when each comment of the last hour was asked
	skipped int         // alerts left without, for the cap or a full queue
	logged  time.Time   // the last time that was said
}

// SetCommenter has the alerts that are confirmed commented, at most perHour in a
// rolling hour; none when perHour is 0 or there is no commenter. It must be
// called before Run.
func (e *Engine) SetCommenter(c Commenter, perHour int) {
	if c == nil || perHour <= 0 {
		e.comments = nil
		return
	}
	e.comments = &commenting{who: c, limit: perHour, jobs: make(chan store.Alert, max(commentQueue, perHour))}
}

// CommentsSkipped counts the confirmed alerts that got no comment because the
// cap of the hour was reached or the queue was full.
func (e *Engine) CommentsSkipped() int {
	if e.comments == nil {
		return 0
	}
	e.comments.mu.Lock()
	defer e.comments.mu.Unlock()
	return e.comments.skipped
}

// take counts a comment in the hour, false when the cap is reached. What is
// refused is counted, and said once an hour.
func (e *Engine) takeComment() bool {
	cm := e.comments
	now := e.clk.Now()
	cm.mu.Lock()
	defer cm.mu.Unlock()
	n := 0
	for n < len(cm.stamps) && !cm.stamps[n].After(now.Add(-time.Hour)) {
		n++
	}
	cm.stamps = cm.stamps[n:]
	if len(cm.stamps) >= cm.limit {
		e.skipComment(now)
		return false
	}
	cm.stamps = append(cm.stamps, now)
	return true
}

// skipComment counts an alert left without comment. cm.mu is held.
func (e *Engine) skipComment(now time.Time) {
	cm := e.comments
	cm.skipped++
	if cm.logged.IsZero() || now.Sub(cm.logged) >= time.Hour {
		cm.logged = now
		e.log.Warn("alerts: no comment, the cap of comments per hour is reached or their queue is full", "per_hour", cm.limit, "skipped", cm.skipped)
	}
}

// refundComment gives back the place of a comment that was not asked, and counts
// the alert as left without one when it was for want of room.
func (e *Engine) refundComment(full bool) {
	cm := e.comments
	cm.mu.Lock()
	defer cm.mu.Unlock()
	if n := len(cm.stamps); n > 0 {
		cm.stamps = cm.stamps[:n-1]
	}
	if full {
		e.skipComment(e.clk.Now())
	}
}

// askComment queues the comment on an alert that has just been confirmed and
// shows it as being written. It never waits: with no diagnosis to comment on,
// no commenter, the cap reached or the queue full, the alert goes without.
func (e *Engine) askComment(ctx context.Context, a *store.Alert) {
	cm := e.comments
	if cm == nil || a.Diagnosis == nil || a.Diagnosis.Unavailable || !e.takeComment() {
		return
	}
	pending := Comment{Model: cm.who.Model(), Pending: true}
	if ok, err := e.st.SetComment(ctx, a.Cluster, a.ID, a.Since, &pending); err != nil || !ok {
		if err != nil {
			e.log.Warn("alerts: comment", "cluster", a.Cluster, "alert", a.ID, "err", err)
		}
		e.refundComment(false)
		return
	}
	job := *a
	job.Comment = nil
	select {
	case cm.jobs <- job:
	default:
		e.st.SetComment(ctx, a.Cluster, a.ID, a.Since, nil)
		e.refundComment(true)
	}
}

// writeComments is the worker: it writes the comments one after the other until
// ctx ends.
func (e *Engine) writeComments(ctx context.Context) {
	cm := e.comments
	if cm == nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case a := <-cm.jobs:
			e.writeComment(ctx, cm, a)
		}
	}
}

// writeComment has the commenter write on an alert, keeps the comment with it
// and sends it as a follow-up. An alert that ended meanwhile (or began again)
// takes no comment, and a failure leaves the alert as it was.
func (e *Engine) writeComment(ctx context.Context, cm *commenting, a store.Alert) {
	c, err := cm.who.Comment(ctx, a)
	c.Text = strings.TrimSpace(c.Text)
	if err == nil && c.Text == "" {
		err = errNoComment
	}
	if err != nil {
		if ctx.Err() == nil {
			e.log.Warn("alerts: no comment", "cluster", a.Cluster, "alert", a.ID, "err", err)
			e.st.SetComment(ctx, a.Cluster, a.ID, a.Since, nil)
		}
		return
	}
	c.Pending = false
	if c.Model == "" {
		c.Model = cm.who.Model()
	}
	now := e.clk.Now().UnixMilli()
	if c.At == 0 {
		c.At = now
	}
	ok, err := e.st.SetComment(ctx, a.Cluster, a.ID, a.Since, &c)
	if err != nil {
		e.log.Error("alerts: comment", "cluster", a.Cluster, "alert", a.ID, "err", err)
		return
	}
	if !ok {
		return // the alert is over: the comment is dropped
	}
	// A silence stops the follow-up as it stops the start; the screen still has it.
	silences, err := e.st.Silences(ctx, a.Cluster, now)
	if err != nil {
		e.log.Error("alerts: comment", "cluster", a.Cluster, "alert", a.ID, "err", err)
		return
	}
	if silenced(silences, a.Kind, a.Subject, a.Items, a.Total) {
		return
	}
	n := Notification{Cluster: a.Cluster, ID: a.ID, Kind: a.Kind, Severity: a.Severity, Subject: a.Subject, Phase: PhaseComment, Since: a.Since, At: now, Total: a.Total, Items: a.Items, Comment: &c, gate: a.Told.Severity}
	if a.Kind == "rule_crossed" {
		n.Scope = scopeOf(a.Diagnosis) // the number of objects of a threshold
	}
	n.Episode, _ = e.st.EpisodeOf(ctx, a.Cluster, a.ID)
	// The channels that heard no start of the alert (held back from its root's) hear no comment either; a start sent
	// since the comment was asked has freed its channel.
	cur := e.storedAlert(ctx, a)
	n.gate = cmp.Or(cur.Told.Severity, cur.Severity) // as stored now: the alert may have escalated since it was read
	channels, payload, err := e.outbox(n, cur.Told.Teams)
	if err == nil {
		err = e.st.Notify(ctx, n.Cluster, withoutHeld(channels, cur.Link.Held), payload, n.At)
	}
	if err != nil {
		e.log.Error("alerts: comment", "cluster", a.Cluster, "alert", a.ID, "err", err)
	}
}

// storedAlert gives the alert as stored now: its starts since the comment was asked may have reached other teams and
// channels than the first one did. The alert as given when it is not found.
func (e *Engine) storedAlert(ctx context.Context, a store.Alert) store.Alert {
	known, err := e.st.Alerts(ctx, a.Cluster)
	if err != nil {
		return a
	}
	if i := slices.IndexFunc(known, func(k store.Alert) bool { return k.ID == a.ID && k.Since == a.Since }); i >= 0 {
		return known[i]
	}
	return a
}
