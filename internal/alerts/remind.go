package alerts

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"koncierge/internal/store"
)

const (
	// PhaseReminder is the message that repeats the alerts that nobody has taken.
	PhaseReminder = "reminder"
	// KindReminder is the kind and the id of a reminder, which is about no alert of its own.
	KindReminder = "reminder"
	// remindEvery is how often the reminders are looked at: a channel's interval is at least five minutes.
	remindEvery = time.Minute
)

// ReminderAlert is an alert that a reminder names.
type ReminderAlert struct {
	Episode  int64    `json:"episode"`
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Severity string   `json:"severity"`
	Subject  string   `json:"subject,omitempty"`
	Items    []string `json:"items,omitempty"`
	Total    int      `json:"total"`
	Since    int64    `json:"since"`
	// Reminders counts the ones that were sent before this one on this channel.
	Reminders int    `json:"reminders"`
	Link      string `json:"link,omitempty"`
	// Linked counts the alerts going on that coincide with this one and that the channel never heard of (held back).
	Linked int `json:"linked,omitempty"`
}

// Remind looks, for each cluster and each channel that has an interval, at whether a reminder is due: an
// alert that the channel received and that nobody has taken, whose last message on it is older than the
// interval. It then queues one message for the channel and the cluster, that lists them all, and none while
// the channel has one waiting. Called once a minute by Run; an alert taken, closed or under a silence is
// left out when the message is sent (Deliver), even if it was queued before.
func (e *Engine) Remind(ctx context.Context) {
	now := e.clk.Now().UnixMilli()
	clusters, err := e.st.ReminderClusters(ctx)
	if err != nil {
		e.log.Error("alerts: reminders", "err", err)
		return
	}
	for _, cluster := range clusters {
		silences, err := e.st.Silences(ctx, cluster, now)
		if err != nil {
			e.log.Error("alerts: reminders", "cluster", cluster, "err", err)
			continue
		}
		skip := func(a store.Alert) bool { return silenced(silences, a.Kind, a.Subject, a.Items, a.Total) }
		for _, ch := range e.Channels() {
			_, every := e.ChannelSetting(ch)
			if every <= 0 || e.sender(ch) == nil {
				continue
			}
			_, err := e.st.QueueReminder(ctx, cluster, ch, every, now, skip, func(list []store.ReminderCandidate) ([]byte, error) {
				return e.reminderJSON(ctx, cluster, ch, now, list)
			})
			if err != nil {
				e.log.Error("alerts: reminders", "cluster", cluster, "channel", ch, "err", err)
			}
		}
	}
}

// heldOn counts, by root, the linked alerts going on that are held back from a channel. An unreadable state counts none.
func (e *Engine) heldOn(ctx context.Context, cluster, channel string) map[string]int {
	out, _ := e.heldOnErr(ctx, cluster, channel)
	return out
}

// heldOnErr is heldOn that says when the state could not be read: a digest is then put off, not made without it.
func (e *Engine) heldOnErr(ctx context.Context, cluster, channel string) (map[string]int, error) {
	known, err := e.st.Alerts(ctx, cluster)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, a := range known {
		if a.Link.Root != "" && a.Gone == 0 && slices.Contains(a.Link.Held, channel) {
			out[a.Link.Root]++
		}
	}
	return out, nil
}

func (e *Engine) reminderJSON(ctx context.Context, cluster, channel string, now int64, list []store.ReminderCandidate) ([]byte, error) {
	return json.Marshal(e.reminder(cluster, now, list, e.heldOn(ctx, cluster, channel)))
}

// reminder is the message that lists the alerts of a cluster that nobody has taken; held says, by root, the linked alerts
// that the channel does not know.
func (e *Engine) reminder(cluster string, now int64, list []store.ReminderCandidate, held map[string]int) Notification {
	n := Notification{Cluster: cluster, ID: KindReminder, Kind: KindReminder, Phase: PhaseReminder, At: now, Total: len(list), Lang: e.lang}
	for _, c := range list {
		a := ReminderAlert{Episode: c.Episode, ID: c.Alert.ID, Kind: c.Alert.Kind, Severity: c.Alert.Severity, Subject: c.Alert.Subject,
			Items: c.Alert.Items, Total: c.Alert.Total, Since: c.Opened, Reminders: c.Reminders,
			Link: e.linkOf(Notification{Cluster: cluster, Episode: c.Episode, Phase: PhaseStart}), Linked: held[c.Alert.ID]}
		if len(a.Items) > eventItems {
			a.Items = a.Items[:eventItems]
		}
		n.Alerts = append(n.Alerts, a)
		n.Severity = worstOf(n.Severity, a.Severity)
		if n.Since == 0 || a.Since < n.Since {
			n.Since = a.Since
		}
	}
	n.Link = e.linkOf(n)
	return n
}

// refreshReminder gives a queued reminder what it can still say when it is sent: the alerts that are still
// going on, observed, not taken and not under a silence. It says false when none is left: nothing is sent. An
// error says that the state could not be read: the reminder is tried again later, never sent on what was true
// when it was queued.
func (e *Engine) refreshReminder(ctx context.Context, n Notification, channel string, now int64) (Notification, bool, error) {
	ids := make([]int64, len(n.Alerts))
	for i, a := range n.Alerts {
		ids[i] = a.Episode
	}
	still, err := e.st.StillReminded(ctx, channel, ids)
	if err != nil {
		return n, false, err
	}
	silences, err := e.st.Silences(ctx, n.Cluster, now)
	if err != nil {
		return n, false, err
	}
	list := still[:0]
	for _, c := range still {
		if !silenced(silences, c.Alert.Kind, c.Alert.Subject, c.Alert.Items, c.Alert.Total) {
			list = append(list, c)
		}
	}
	if len(list) == 0 {
		return n, false, nil
	}
	return e.reminder(n.Cluster, n.At, list, e.heldOn(ctx, n.Cluster, channel)), true, nil
}

// NextReminder says when the channel will next repeat an alert that nobody has taken, given what it
// received of it (ms); 0 when the channel sends no reminder or did not receive the alert.
func (e *Engine) NextReminder(d store.Delivery) int64 {
	_, every := e.ChannelSetting(d.Channel)
	if every <= 0 || d.First == 0 || e.sender(d.Channel) == nil {
		return 0
	}
	return d.Last + every.Milliseconds()
}

// reminderHeadline is the line of a reminder.
func (n Notification) reminderHeadline() string {
	noun := "alerts have"
	if len(n.Alerts) == 1 {
		noun = "alert has"
	}
	return fmt.Sprintf("[%s] %s: %d %s not been taken", n.Severity, n.Cluster, len(n.Alerts), noun)
}

// reminderBody is one line per alert that a reminder names.
func (n Notification) reminderBody() string {
	var b strings.Builder
	for _, a := range n.Alerts {
		fmt.Fprintf(&b, "\n- [%s] %s", a.Severity, a.Kind)
		if a.Subject != "" {
			b.WriteString(" " + a.Subject)
		}
		if len(a.Items) > 0 {
			fmt.Fprintf(&b, " (%s", strings.Join(a.Items, ", "))
			if a.Total > len(a.Items) {
				fmt.Fprintf(&b, " and %d more", a.Total-len(a.Items))
			}
			b.WriteString(")")
		}
		fmt.Fprintf(&b, ", since %s", time.UnixMilli(a.Since).UTC().Format(time.RFC3339))
		if a.Linked == 1 {
			b.WriteString(" and 1 linked alert")
		} else if a.Linked > 1 {
			fmt.Fprintf(&b, " and %d linked alerts", a.Linked)
		}
		if a.Link != "" {
			b.WriteString(": " + a.Link)
		}
	}
	return b.String()
}
