package alerts

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// PhaseDigest is the message that tells, at the end of the hour, what the cap of a channel kept for one cluster.
const PhaseDigest = "digest"

// digestNames is how many alerts a digest names; the others are counted.
const digestNames = 5

// DigestEntry is an alert (an episode of it) that a digest tells of.
type DigestEntry struct {
	Episode  int64    `json:"episode,omitempty"`
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Subject  string   `json:"subject,omitempty"`
	Severity string   `json:"severity"`
	Ended    bool     `json:"ended,omitempty"`
	Linked   int      `json:"linked,omitempty"` // the linked alerts that the channel does not know, for a root
	Items    []string `json:"items,omitempty"`  // the first objects, digestItems at most
	Total    int      `json:"total,omitempty"`  // how many there were, for the clear text only
	Scope    string   `json:"scope,omitempty"`  // the kind of object that a threshold counts, for the clear text only
	// Unmeasured, Of and UnmeasuredSince: how many of its Of objects are no longer measured when the digest leaves, and
	// the date (ms) of their last measure when all are and it is known. Absent for an alert that is over.
	Unmeasured      int   `json:"unmeasured,omitempty"`
	Of              int   `json:"of,omitempty"`
	UnmeasuredSince int64 `json:"unmeasured_since,omitempty"`
}

// digestItems is how many objects an entry keeps; the list stays bounded whatever the alerts say.
const digestItems = 3

// DigestType counts the alerts of a kind; DigestEvent the events of a rule.
type DigestType struct {
	Kind string `json:"kind"`
	N    int    `json:"n"`
}
type DigestEvent struct {
	Rule string `json:"rule"`
	N    int    `json:"n"`
}

// Digest is what a digest says. List holds every alert, for the engine only (it is never rendered): its size
// grows with the alerts, the rest of the message does not.
type Digest struct {
	List   []DigestEntry `json:"list,omitempty"`
	Events []DigestEvent `json:"events,omitempty"`
	Hour   int64         `json:"hour,omitempty"` // the start (ms) of the hour the lines were kept in
	Cap    int           `json:"cap,omitempty"`  // the cap of the channel, per hour
	// Told by summarize, from List:
	Types  []DigestType  `json:"types,omitempty"`
	Others int           `json:"others,omitempty"` // the alerts of the kinds that are not named
	Top    []DigestEntry `json:"top,omitempty"`    // the digestNames most severe
	More   int           `json:"more,omitempty"`
	Ended  int           `json:"ended,omitempty"`
	Linked int           `json:"linked,omitempty"`
}

// summarize derives from the list what the message tells: the count by kind, the most severe, those over.
func (d *Digest) summarize() {
	d.Types, d.Top, d.More, d.Ended, d.Linked, d.Others = nil, nil, 0, 0, 0, 0
	kinds := map[string]int{}
	for _, a := range d.List {
		kinds[a.Kind]++
		if a.Ended {
			d.Ended++
		} else {
			d.Linked += a.Linked
		}
	}
	for k, n := range kinds {
		d.Types = append(d.Types, DigestType{k, n})
	}
	sort.Slice(d.Types, func(i, j int) bool {
		if d.Types[i].N != d.Types[j].N {
			return d.Types[i].N > d.Types[j].N
		}
		return d.Types[i].Kind < d.Types[j].Kind
	})
	for _, t := range d.Types[min(3, len(d.Types)):] {
		d.Others += t.N
	}
	sorted := append([]DigestEntry(nil), d.List...)
	sort.SliceStable(sorted, func(i, j int) bool { return diag.Worse(sorted[i].Severity, sorted[j].Severity) })
	d.Top = sorted[:min(digestNames, len(sorted))]
	d.More = len(sorted) - len(d.Top)
}

// buildDigestErr makes the digest of the lines of a channel for a cluster, in the order of the queue: an alert is one
// entry whatever it said (its start and its end are one alert, over); a comment is dropped with the start it
// followed, a reminder is dropped (the next one repeats itself); events are counted by rule. It says when the state
// it needs could not be read.
func (e *Engine) buildDigestErr(ctx context.Context, channel, cluster string, lines []store.Outgoing, now int64) (Notification, error) {
	out := Notification{Cluster: cluster, ID: "digest", Kind: "digest", Phase: PhaseDigest, At: now}
	d := &Digest{}
	at := map[string]int{}
	events := map[string]int{}
	var order []string
	var heldHour, atHour int64
	roots, err := e.heldOnErr(ctx, cluster, channel)
	if err != nil {
		return out, err
	}
	for _, o := range lines {
		var n Notification
		if json.Unmarshal(o.Payload, &n) != nil {
			continue
		}
		switch n.Phase {
		case PhaseEvent:
			if _, seen := events[n.Subject]; !seen {
				order = append(order, n.Subject)
			}
			events[n.Subject] += max(n.Total, 1)
		case PhaseStart, PhaseEnd:
			key := n.ID + "/" + strconv.FormatInt(n.Episode, 10)
			i, ok := at[key]
			if !ok {
				i = len(d.List)
				at[key] = i
				d.List = append(d.List, DigestEntry{Episode: n.Episode, ID: n.ID, Kind: n.Kind, Subject: n.Subject, Linked: roots[n.ID]})
			}
			a := &d.List[i]
			if !ok || n.Phase == PhaseStart { // an alert that grew is told again, with the objects it has now
				a.Items, a.Total, a.Scope = n.Items[:min(digestItems, len(n.Items))], n.Total, n.Scope
			}
			a.Severity = worstOf(a.Severity, n.Severity)
			a.Ended = a.Ended || n.Phase == PhaseEnd
		default:
			continue
		}
		out.Severity = worstOf(out.Severity, n.Severity)
		if o.Held && o.NextAt != 0 && (heldHour == 0 || o.NextAt-time.Hour.Milliseconds() < heldHour) {
			heldHour = o.NextAt - time.Hour.Milliseconds() // a kept line leaves at the end of the hour in which the cap held it
		}
		if n.At != 0 && (atHour == 0 || store.HourStart(n.At) < atHour) {
			atHour = store.HourStart(n.At)
		}
		if n.Since != 0 && (out.Since == 0 || n.Since < out.Since) {
			out.Since = n.Since
		}
	}
	for _, r := range order {
		if r != "" || events[r] > 0 {
			d.Events = append(d.Events, DigestEvent{Rule: r, N: events[r]})
		}
	}
	d.Hour = heldHour
	if d.Hour == 0 {
		d.Hour = atHour
	}
	d.summarize()
	_, _, d.Cap = e.ChannelKind(channel)
	out.Total, out.Digest = len(d.List), d
	out.Link = e.linkOf(out)
	return out, nil
}

// takeDigest makes the digest of a channel and a cluster from the lines that the cap kept, due now, in one
// transaction: the digest enters the queue, due now, and the lines it takes leave it.
func (e *Engine) takeDigest(ctx context.Context, channel, cluster string, now time.Time) error {
	_, err := e.st.TakeCapped(ctx, channel, cluster, now.UnixMilli(), func(lines []store.Outgoing) ([]byte, error) {
		n, err := e.buildDigestErr(ctx, channel, cluster, lines, now.UnixMilli())
		if err != nil {
			return nil, err
		}
		return json.Marshal(n)
	})
	return err
}

// takeDigests makes the digests of what the caps kept until the end of their hour. A channel that left the
// configuration makes none: its lines are dropped as any line of it. It says the channel and cluster couples whose
// digest could not be made: their lines stay in the queue for the round, the kept ones are not sent alone.
func (e *Engine) takeDigests(ctx context.Context, now time.Time) map[[2]string]bool {
	failed := map[[2]string]bool{}
	due, err := e.st.CappedDue(ctx, now.UnixMilli())
	if err != nil {
		e.log.Error("alerts: digest", "err", err)
		return failed
	}
	for _, p := range due {
		if e.sender(p[0]) == nil {
			continue
		}
		if err := e.takeDigest(ctx, p[0], p[1], now); err != nil {
			e.log.Error("alerts: digest", "channel", p[0], "err", err)
			failed[p] = true
		}
	}
	return failed
}

// refreshDigest gives a queued digest what is true when it leaves: an alert that is over since it was made is told
// over, never going on (its end leaves on its own), and the linked alerts that the channel does not know are those
// of now, as a reminder says them. Nothing is removed from it. An error says that the state
// could not be read: the digest is tried again later, never sent as it was.
func (e *Engine) refreshDigest(ctx context.Context, n Notification, channel string) (Notification, error) {
	var ids []int64
	for _, a := range n.Digest.List {
		if !a.Ended && a.Episode != 0 {
			ids = append(ids, a.Episode)
		}
	}
	closed, err := e.st.ClosedEpisodes(ctx, ids)
	if err != nil {
		return n, err
	}
	d := *n.Digest
	d.List = append([]DigestEntry(nil), d.List...)
	roots, byID, err := e.stateOf(ctx, n.Cluster, channel)
	if err != nil {
		return n, err
	}
	for i := range d.List {
		d.List[i].Ended = d.List[i].Ended || closed[d.List[i].Episode]
		d.List[i].Linked = roots[d.List[i].ID]
		d.List[i].Unmeasured, d.List[i].Of, d.List[i].UnmeasuredSince = 0, 0, 0
		if !d.List[i].Ended {
			a, ok := byID[d.List[i].ID]
			if d.List[i].Unmeasured, d.List[i].UnmeasuredSince = unmeasuredNow(a, ok); d.List[i].Unmeasured > 0 {
				d.List[i].Of = a.Total
			}
		}
	}
	d.summarize()
	n.Digest = &d
	return n, nil
}

// rendered is the notification as a channel receives it: a digest without its list (the list is for the engine,
// and grows with the alerts), and without what only the clear text says (Plain, Scope, and the total of an entry).
func (n Notification) rendered() Notification {
	n.Plain, n.Scope = nil, "" // the clear text only
	n.Alerts = slices.Clone(n.Alerts)
	for i := range n.Alerts {
		n.Alerts[i].Scope = ""
	}
	if n.Approval != nil && n.Approval.Gesture != "" {
		a := *n.Approval
		a.Gesture = ""
		n.Approval = &a
	}
	if n.Digest != nil {
		d := *n.Digest
		d.List, d.Top = nil, slices.Clone(d.Top)
		for i := range d.Top {
			d.Top[i].Total, d.Top[i].Scope = 0, ""
		}
		n.Digest = &d
	}
	return n
}

func (n Notification) digestHeadline() string {
	sev := n.Severity
	if sev == "" {
		sev = diag.Info
	}
	what, count := "alert", n.Total
	if n.Total == 0 && n.Digest != nil {
		what, count = "event", 0
		for _, ev := range n.Digest.Events {
			count += ev.N
		}
	}
	if count != 1 {
		what += "s"
	}
	s := fmt.Sprintf("[%s] %s: %d %s kept by the cap", sev, n.Cluster, count, what)
	if d := n.Digest; d != nil && d.Hour != 0 {
		s += " in the hour of " + time.UnixMilli(d.Hour).UTC().Format("15:04 UTC")
		if d.Cap > 0 {
			s += fmt.Sprintf(", cap %d per hour", d.Cap)
		}
	}
	return s
}

// digestBody tells the digest in a few lines whatever the number of alerts: the kinds (three first), the most
// severe by name, those over, the events by rule and the linked alerts.
func (n Notification) digestBody() string {
	d := n.Digest
	if d == nil {
		return ""
	}
	var b strings.Builder
	if len(d.Types) > 0 {
		var parts []string
		for _, t := range d.Types[:min(3, len(d.Types))] {
			parts = append(parts, fmt.Sprintf("%s %d", t.Kind, t.N))
		}
		b.WriteString("\nBy kind: " + strings.Join(parts, ", "))
		if len(d.Types) > 3 {
			noun := "alerts"
			if d.Others == 1 {
				noun = "alert"
			}
			fmt.Fprintf(&b, " and %d more kinds (%d %s)", len(d.Types)-3, d.Others, noun)
		}
	}
	if len(d.Top) > 0 {
		var parts []string
		for _, a := range d.Top {
			p := fmt.Sprintf("[%s] %s", a.Severity, strings.TrimSpace(a.Kind+" "+a.Subject))
			if a.Ended {
				p += " (over)"
			}
			if len(a.Items) > 0 {
				p += " (" + strings.Join(a.Items, ", ") + ")"
			}
			p += unmeasuredText(a.Unmeasured, a.Of, a.UnmeasuredSince)
			parts = append(parts, p)
		}
		b.WriteString("\nMost severe: " + strings.Join(parts, "; "))
		if d.More > 0 {
			fmt.Fprintf(&b, " and %d more", d.More)
		}
	}
	if d.Ended > 0 {
		fmt.Fprintf(&b, "\nOver: %d", d.Ended)
	}
	if len(d.Events) > 0 {
		var parts []string
		for _, ev := range d.Events {
			parts = append(parts, fmt.Sprintf("%s %d", ev.Rule, ev.N))
		}
		b.WriteString("\nEvents: " + strings.Join(parts, ", "))
	}
	if d.Linked == 1 {
		b.WriteString("\nand 1 linked alert")
	} else if d.Linked > 1 {
		fmt.Fprintf(&b, "\nand %d linked alerts", d.Linked)
	}
	return b.String()
}
