package clusters

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/api"
	"koncierge/internal/store"
)

// What left by the channels, alerts and composed messages together. Every figure is counted on what the caller reads
// (outgoingReader): a hidden line is neither counted nor said.

const (
	outgoingDefaultSpan = 7 * 24 * time.Hour
	outgoingMaxSpan     = 31 * 24 * time.Hour // 30 days of the screen, and a change of hour
	// outgoingKept is how long the sent messages are counted: that of the episodes, with which they are purged.
	outgoingKept = 365 * 24 * time.Hour
	// outgoingTrials is how far back a channel says its last try.
	outgoingTrials = 30 * 24 * time.Hour
	dayMS          = int64(24 * 3600_000)
)

func registerComposeOutgoing(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/messages/outgoing", api.Reader, h.msgOutgoing)
}

type outgoingChannel struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // webhook or mail
	Team string `json:"team,omitempty"`
	// Addresses is how many addresses a mail channel writes to, never which.
	Addresses int   `json:"addresses,omitempty"`
	Gone      bool  `json:"gone,omitempty"`
	Sent      int   `json:"sent"`
	Last      int64 `json:"last,omitempty"`
	// Waiting counts the lines queued behind a failed send; Held those the cap keeps, which is no failure.
	Waiting int    `json:"waiting"`
	Held    int    `json:"held"`
	State   string `json:"state"`
	// Days are [start of the day of the viewer (ms), sent], the oldest first; a day with nothing sent is absent.
	Days [][2]int64 `json:"days"`

	Failing *outgoingFailing `json:"failing,omitempty"`

	// Alerts and Undelivered count every alert of the period, those that the list of the answer cuts included.
	Alerts      outgoingSeverities  `json:"alerts"`
	Undelivered outgoingUndelivered `json:"undelivered"`
	// Refused and Unsure count composed messages: State says nothing of them while an alert fails.
	Refused int `json:"refused"`
	Unsure  int `json:"unsure"`
	// Lost counts the messages given up that are no alert (approvals, events): Undelivered counts alerts only.
	Lost int `json:"lost"`
	// LastTitle is the title of the last alert that the channel sent in the period, whatever the list cuts.
	LastTitle string `json:"last_title,omitempty"`
	// LastTrial is absent when none is kept, and for who operates nothing.
	LastTrial *store.Trial `json:"last_trial,omitempty"`

	days    map[int64]int
	sending bool
	// refusals are the messages the relay did not take, the last first: a refused recipient and a message changed before
	// it left are not its failures.
	refusals []mailRefusal
}

type mailRefusal struct {
	reason string
	at     int64
}

type outgoingAnswer struct {
	Channels        []*outgoingChannel `json:"channels"`
	Alerts          []outgoingAlert    `json:"alerts"`
	Partial         bool               `json:"partial,omitempty"`
	Relay           *outgoingRelay     `json:"relay,omitempty"`
	Total           outgoingTotal      `json:"total"`
	Messages        []outgoingMessage  `json:"messages"`
	MessagesPartial bool               `json:"messages_partial,omitempty"`
	Mails           []sentOut          `json:"mails"`
	MailsPartial    bool               `json:"mails_partial,omitempty"`
	Reserved        bool               `json:"reserved"`
	CountedSince    int64              `json:"counted_since"`
	Rung            outgoingRungs      `json:"rung"`
	Scope           outgoingScope      `json:"scope"`
}

// channelParts reads the name of a channel: "webhook", "mail", or "team:<team>:<kind>".
func channelParts(ch string) (kind, team string) {
	if rest, ok := strings.CutPrefix(ch, "team:"); ok {
		if i := strings.LastIndex(rest, ":"); i > 0 {
			return rest[i+1:], rest[:i]
		}
	}
	return ch, ""
}

// eachSentHead gives the heads of the messages sent since since (ms), the last first, until f says to stop. It
// reports whether it stopped at the bound of what one call looks at.
func (h *handlers) eachSentHead(ctx context.Context, since int64, f func(store.MessageSent) bool) (bool, error) {
	var curMs, curID int64
	for looked := 0; looked < sentMaxLook; looked += sentBatch {
		heads, err := h.s.Store().MessageSentHeads(ctx, since, curMs, curID, sentBatch)
		if err != nil {
			return false, err
		}
		for _, m := range heads {
			if !f(m) {
				return false, nil
			}
		}
		if len(heads) < sentBatch {
			return false, nil
		}
		curMs, curID = heads[len(heads)-1].At, heads[len(heads)-1].ID
	}
	return true, nil
}

func (h *handlers) msgOutgoing(w http.ResponseWriter, r *http.Request) {
	tz, err := api.IntParam(r, "tz", 0, -14*60, 14*60)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	now := h.s.Now()
	from, to := int64(0), now.UnixMilli()+1
	for name, p := range map[string]*int64{"from": &from, "to": &to} {
		if v := r.URL.Query().Get(name); v != "" {
			if *p, err = strconv.ParseInt(v, 10, 64); err != nil || *p <= 0 {
				h.s.Fail(w, r, api.BadRequest("from and to are dates in milliseconds"))
				return
			}
		}
	}
	if from == 0 {
		from = to - outgoingDefaultSpan.Milliseconds()
	}
	if from >= to || to-from > outgoingMaxSpan.Milliseconds() {
		h.s.Fail(w, r, api.BadRequest("from is before to, by 31 days at most"))
		return
	}
	// A zone by its name gives each day its own offset; it is refused when unknown, as `Habits.In` does.
	var loc *time.Location
	if zone := r.URL.Query().Get("zone"); zone != "" {
		if loc, err = time.LoadLocation(zone); err != nil || zone == "Local" {
			h.s.Fail(w, r, api.BadRequest("zone is not a name of the IANA base of zones"))
			return
		}
	}
	out, err := h.outgoing(r, from, to, int64(tz)*60_000, loc)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

func (h *handlers) outgoing(r *http.Request, from, to, offset int64, loc *time.Location) (outgoingAnswer, error) {
	ctx, st := r.Context(), h.s.Store()
	reader := h.outgoingReader(r)
	out := outgoingAnswer{Channels: []*outgoingChannel{}, Alerts: []outgoingAlert{}, Messages: []outgoingMessage{}, Mails: []sentOut{}, Reserved: reader.reserved, Scope: reader.scope}
	// The cluster of the screen only marks its share: one the caller does not operate is not measured.
	here := r.URL.Query().Get("cluster")
	if here == noCluster || !slices.Contains(reader.operated, here) {
		here = ""
	}

	since, err := st.SentSince(ctx)
	if err != nil {
		return out, err
	}
	out.CountedSince = max(since, h.s.Now().Add(-outgoingKept).UnixMilli())

	chans := map[string]*outgoingChannel{}
	channel := func(id string) *outgoingChannel {
		c := chans[id]
		if c == nil {
			c = &outgoingChannel{ID: id, Gone: true, days: map[int64]int{}}
			c.Kind, c.Team = channelParts(id)
			chans[id] = c
		}
		return c
	}
	count := func(id string, at int64, n int) {
		c := channel(id)
		c.Sent += n
		c.Last = max(c.Last, at)
		if loc != nil {
			y, m, d := time.UnixMilli(at).In(loc).Date()
			c.days[store.DayStart(loc, y, m, d)] += n
			return
		}
		local := at + offset
		c.days[local-local%dayMS-offset] += n
	}
	// Whoever operates something is shown the channels set, silent or not; whoever does not, only those of a message they read.
	var configured []string
	eng := h.reg.alerts
	if eng != nil {
		configured = eng.Channels()
	}
	if reader.operated[0] != noCluster {
		for _, id := range configured {
			channel(id)
		}
	}

	hours, err := st.SentHours(ctx, reader.operated, store.HourStart(from), to)
	if err != nil {
		return out, err
	}
	for _, x := range hours {
		count(x.Channel, x.Hour, x.Sent)
	}
	// The counter keeps the hour; the delivery of an alert keeps the date of the last send.
	lasts, err := st.LastSends(ctx, reader.operated, from, to)
	if err != nil {
		return out, err
	}
	for id, at := range lasts {
		if c := chans[id]; c != nil {
			c.Last = max(c.Last, at)
		}
	}

	var listed []int64
	cut, err := h.eachSentHead(ctx, from, func(m store.MessageSent) bool {
		if m.At >= to || !reader.mail(m) {
			return true
		}
		out.Reserved = false
		switch m.State {
		case store.MessageFailed:
			out.Total.Failed++
		case store.MessageUnknown:
			out.Total.Unsure++
		}
		var named []string
		json.Unmarshal([]byte(m.Channels), &named)
		for _, id := range named {
			c := channel(id)
			switch m.State {
			case store.MessageDelivered:
				count(id, m.At, 1)
			case store.MessageFailed:
				c.Refused++
				if m.RefusedCode == 0 && m.Reason != "changed" { // the heads come the last first
					c.refusals = append(c.refusals, mailRefusal{m.Reason, m.At})
				}
			case store.MessageUnknown:
				c.Unsure++
			case store.MessageSending:
				c.sending = true
			}
		}
		if len(listed) < sentDefaultLimit {
			listed = append(listed, m.ID)
		} else {
			out.MailsPartial = true
		}
		return true
	})
	if err != nil {
		return out, err
	}
	out.MailsPartial = out.MailsPartial || cut
	// A message older than the period still opens the page to its reader.
	if out.Reserved {
		if _, err := h.eachSentHead(ctx, 0, func(m store.MessageSent) bool {
			out.Reserved = !reader.mail(m)
			return out.Reserved
		}); err != nil {
			return out, err
		}
	}
	for _, id := range listed {
		m, err := st.MessageSent(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			continue // pruned since
		} else if err != nil {
			return out, err
		}
		line, err := h.sentLineOut(ctx, m)
		if err != nil {
			return out, err
		}
		line.Text = ""
		out.Mails = append(out.Mails, line)
	}

	if err := h.outgoingAlerts(ctx, &out, reader.operated, here, from, to, channel); err != nil {
		return out, err
	}

	if err := h.outgoingLost(ctx, &out, reader.operated, from, to, channel); err != nil {
		return out, err
	}

	var trials map[string]store.Trial
	if reader.scope.Clusters > 0 {
		if trials, err = st.LastTrials(ctx, h.s.Now().Add(-outgoingTrials).UnixMilli()); err != nil {
			return out, err
		}
	}
	for id, c := range chans {
		if t, ok := trials[id]; ok {
			c.LastTrial = &t
		}
		c.State = c.state()
		if slices.Contains(configured, id) {
			c.Gone = false
			if c.Kind == alerts.ChannelMail {
				if d := eng.Destination(id); d != "" {
					c.Addresses = len(strings.Split(d, ", "))
				}
			}
		}
		if c.Held, _, err = st.CappedIn(ctx, id, reader.operated); err != nil {
			return out, err
		}
		c.Days = [][2]int64{}
		for day, n := range c.days {
			if n > 0 {
				c.Days = append(c.Days, [2]int64{day, int64(n)})
			}
		}
		slices.SortFunc(c.Days, func(a, b [2]int64) int { return cmp.Compare(a[0], b[0]) })
		out.Total.Sent += c.Sent
		out.Total.Waiting += c.Waiting
		out.Channels = append(out.Channels, c)
	}
	out.Relay = relayOf(out.Channels)
	slices.SortFunc(out.Channels, func(a, b *outgoingChannel) int {
		return cmp.Or(cmp.Compare(slices.Index(outgoingStates, a.State), slices.Index(outgoingStates, b.State)),
			cmp.Compare(b.Sent, a.Sent), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}
