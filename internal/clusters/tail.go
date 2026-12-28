package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/source"
)

// Bounds of a live tail: it ends by itself, and a topic that writes faster
// than a screen reads is counted rather than shown.
const tailShown = 20 // messages a second

// tailFor is how long a tail lasts; a variable for the tests.
var tailFor = 10 * time.Minute

// A server holds this many live tails, and one person this many: each one holds a reader on the cluster for ten
// minutes. Variables for the tests.
var (
	tailMax     = 32
	tailPerUser = 4
)

// tailRecheck is how often an open tail looks again at the session of its caller and at their right to read; a
// variable for the tests.
var tailRecheck = 30 * time.Second

// tailSlots counts the open tails of each registry of handlers, in all and by person.
var tailSlots = struct {
	sync.Mutex
	all  map[*handlers]int
	user map[tailSlot]int
}{all: map[*handlers]int{}, user: map[tailSlot]int{}}

type tailSlot struct {
	h    *handlers
	name string
}

// takeTail reserves a place for a tail of the person; the function it gives back frees it. False when the server
// or the person has all its places.
func takeTail(h *handlers, name string) (func(), bool) {
	k := tailSlot{h, name}
	tailSlots.Lock()
	defer tailSlots.Unlock()
	if tailSlots.all[h] >= tailMax || tailSlots.user[k] >= tailPerUser {
		return nil, false
	}
	tailSlots.all[h]++
	tailSlots.user[k]++
	return func() {
		tailSlots.Lock()
		defer tailSlots.Unlock()
		tailSlots.all[h]--
		if tailSlots.user[k]--; tailSlots.user[k] <= 0 {
			delete(tailSlots.user, k)
		}
		if tailSlots.all[h] <= 0 {
			delete(tailSlots.all, h)
		}
	}, true
}

// tailed is a message of the topic on its way to the screen; out is its look when
// a filter had to make it, nil otherwise.
type tailed struct {
	rec source.Record
	out *messageOut
}

// tail streams what is written on a topic, as server-sent events: a message
// per event, then each second what was read and what was left out. It is a
// reading like the others: same rights, one line in the journal when it opens.
func (h *handlers) tail(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	if !c.Cfg.MessagesEnabled() {
		h.s.Fail(w, r, api.Error(http.StatusForbidden, "messages_disabled", "reading messages is disabled on this cluster"))
		return
	}
	if !h.canRead(r, c) {
		h.s.Fail(w, r, api.Error(http.StatusForbidden, "forbidden", "reading messages needs the operator role"))
		return
	}
	topic := r.PathValue("name")
	if !h.knownTopic(w, r, c, topic) {
		return
	}
	rc := http.NewResponseController(w)
	// The server writes for ten minutes at most: this one may need all of it.
	if err := rc.SetWriteDeadline(time.Now().Add(tailFor + time.Minute)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		h.s.Fail(w, r, err)
		return
	}
	q := r.URL.Query()
	want, err := readFilters(q)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if h.refuseForcedValue(w, r, want, h.maskView(r, topic), topic) {
		return
	}
	// One partition, or none for every one.
	only := int32(-1)
	if p := q.Get("partition"); p != "" {
		id, err := strconv.ParseInt(p, 10, 32)
		if err != nil || id < 0 {
			h.s.Fail(w, r, api.BadRequest("partition is a number"))
			return
		}
		if topo := c.coll.Latest().Topology; topo != nil {
			if tp := topo.Topic(topic); tp != nil && !tpHas(tp, int32(id)) {
				h.s.Fail(w, r, api.NotFound("unknown partition"))
				return
			}
		}
		only = int32(id)
	}
	free, ok := takeTail(h, h.s.User(r).Name)
	if !ok {
		h.s.DeniedWhy(r, "throttled")
		h.s.Fail(w, r, api.Error(http.StatusTooManyRequests, "throttled", "too many live tails open: close one, or wait for one to end"))
		return
	}
	// Taken before the masking: a change of the masking ends this tail (see MaskingWatch).
	gone := h.reg.MaskingWatch()
	mv := h.maskView(r, topic)
	raw := rawShownFor(mv, want)
	details := h.readDetails(q, 0, nil, want, mv)
	delete(details, "from") // a tail has no start
	target := c.Cfg.ID + "/" + topic
	if only >= 0 {
		details["partition"] = only
		target += "/" + strconv.Itoa(int(only))
	}
	h.s.Audit(r, "messages.tail", target, details)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	rc.Flush()

	// A stop of the server ends it, rather than waiting for the grace period.
	flow, end := h.s.Stream(r)
	defer end()
	ctx, cancel := context.WithTimeout(flow, tailFor)
	defer cancel()
	records := make(chan tailed, tailShown)
	failed := make(chan error, 1)
	var read, passed, dropped atomic.Int64
	follow := func(fn func(source.Record) bool) error {
		switch pt, ok := c.src.(source.PartitionTailer); {
		case only < 0:
			return c.src.Tail(ctx, topic, fn)
		case ok:
			return pt.TailPartition(ctx, topic, only, fn)
		}
		// A source that cannot follow one partition follows the topic: the others are not counted.
		return c.src.Tail(ctx, topic, func(rec source.Record) bool {
			if rec.Partition != only {
				return ctx.Err() == nil
			}
			return fn(rec)
		})
	}
	reading := make(chan struct{})
	// The place is given back once the reading is over, not before: a tail that ends is not yet gone.
	defer func() {
		cancel()
		<-reading
		free()
	}()
	go func() {
		defer close(reading)
		failed <- follow(func(rec source.Record) bool {
			read.Add(1)
			// Here and not at the screen: a filter narrows a topic too fast to show. It
			// looks at the decoded text, so what it keeps is decoded already.
			item := tailed{rec: rec}
			if want.any() {
				key, value, ok, _ := c.passes(ctx, topic, rec, want, mv)
				if !ok {
					return ctx.Err() == nil
				}
				m := message(rec, key, value, nil)
				m.drawCells(value)
				if raw {
					m.Raw = rawOf(rec)
				}
				item.out = &m
			}
			passed.Add(1)
			select {
			case records <- item:
			default: // the screen is behind: it is told how much it missed
				dropped.Add(1)
			}
			return ctx.Err() == nil
		})
	}()

	send := func(event string, v any) bool {
		b, err := json.Marshal(v)
		if err != nil {
			return false
		}
		if event != "" {
			fmt.Fprintf(w, "event: %s\n", event)
		}
		_, err = fmt.Fprintf(w, "data: %s\n\n", b)
		return err == nil && rc.Flush() == nil
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	look := time.NewTicker(tailRecheck)
	defer look.Stop()
	shown, skipped := 0, int64(0)
	for {
		select {
		case item := <-records:
			if maskingChanged(gone) {
				send("end", maskingEnd)
				return
			}
			if shown >= tailShown {
				skipped++
				continue
			}
			shown++
			m := item.out
			if m == nil { // no filter: only what is shown is decoded
				key, value, _, _ := c.passes(ctx, topic, item.rec, want, mv)
				out := message(item.rec, key, value, nil)
				out.drawCells(value)
				if raw {
					out.Raw = rawOf(item.rec)
				}
				m = &out
			}
			if !send("", m) {
				return
			}
		case <-tick.C:
			shown = 0
			if !send("stats", struct {
				Read int64 `json:"read"`
				// Passed is the messages of Read that pass the filters (all of them with none).
				Passed  int64 `json:"passed"`
				Skipped int64 `json:"skipped"`
				// RawMasked says why the messages carry no RAW view (see rawShown).
				RawMasked bool `json:"raw_masked,omitempty"`
			}{read.Load(), passed.Load(), skipped + dropped.Load(), !raw}) {
				return
			}
		case <-look.C:
			// A session that ended, an account that lost its role: nothing goes on to be read for them.
			if u, err := h.s.Recheck(r); err != nil || !canReadAs(u, c) {
				send("end", sessionEnd)
				return
			}
		case <-gone:
			send("end", maskingEnd)
			return
		case err := <-failed:
			out := struct {
				Reason string `json:"reason"`
				Error  string `json:"error,omitempty"`
			}{Reason: "time"}
			if err != nil && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
				out.Reason, out.Error = "failed", err.Error()
			}
			send("end", out)
			return
		}
	}
}

// maskingChanged says whether the masking was changed since the channel of MaskingWatch was taken.
func maskingChanged(gone <-chan struct{}) bool {
	select {
	case <-gone:
		return true
	default:
		return false
	}
}

// maskingMessage says why a tail or an export that a change of the masking cut was cut.
const maskingMessage = "the masking changed: start again"

// maskingEnd is the end of a tail that a change of the masking cut: what it showed was masked by the
// rules of before, and nothing goes on under the rules of after.
var maskingEnd = struct {
	Reason string `json:"reason"`
	Error  string `json:"error"`
}{Reason: "masking_changed", Error: maskingMessage}

// sessionEnd is the end of a tail whose caller is no longer let in: the session is over, or the right to read is gone.
var sessionEnd = struct {
	Reason string `json:"reason"`
	Error  string `json:"error"`
}{Reason: "session_ended", Error: "the session ended or the right to read was withdrawn"}
