package assistant

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// The tools of the composed message tell what exists (the drafts of the person, the journal of what was sent) and give the link that
// opens a new one. None of them gives a free text: no subject, no line of a photo, no note, no address of a recipient. None writes.

const composeLinkBound = 100

func composeTools() []*Tool {
	return []*Tool{{
		Name: "message_drafts",
		Description: "The mail drafts of the person (their own only): for each its template, the cluster and object of its first photo, the date it was last changed, its state (draft), " +
			"how many photos and channels it has, and the link that opens it in Koncierge. It gives no subject, no text and no address: the person reads those on the page.",
		Params: object(nil, map[string]any{}),
		run:    composeDraftsRun,
		// Private to a person: a platform access, which only reads for the whole platform, is not offered it.
		prepares: true,
	}, {
		Name: "message_sends",
		Description: "The journal of the mail sent from Koncierge, the last first, with the same rights as the screen (the operators of every cluster a message names): for each its state " +
			"(sent to the relay, failed, unknown), the clusters, the date, its template, the draft it was made from (0 once gone), how many photos and recipients it had, and its link. " +
			"channels: what left by each notification channel, alerts and mails together, its state, what waits and why it fails; relay: the reason two mail channels at least fail for; messages: the approval requests and watched events given up (no alert keeps their failure; an approval names its request: id, state, kind, target, and unknown when Kafka did not answer), with lost, how many each channel gave up; both over the last 7 days, or since since when given (31 days at most). " +
			"It gives no subject, no text and no address. since: RFC 3339 with its offset or a duration before now such as -24h.",
		Params: object(nil, map[string]any{
			"since": prop("string", "Only the messages after this date, RFC 3339 with its offset or a duration before now such as -24h; every message kept when left out."),
			"limit": prop("number", "How many at most (50 by default)."),
		}),
		run: composeSendsRun,
	}, {
		Name: "message_prepare",
		Description: "The link that proposes to the person to start a mail: a template (incident, dossier or free), a cluster, an object or an alert episode, and a date. The link carries no text; " +
			"nothing is created until the person clicks \"Commencer ce courrier\" on the page, and nothing is sent without their preview and their click.",
		Params: object([]string{"template"}, map[string]any{
			"template": enum("The template: incident (an alert, its objects), dossier (for a support), free.", "incident", "dossier", "free"),
			"cluster":  prop("string", "Id of the cluster (list_clusters)."),
			"object":   prop("string", "The consumer group, topic or broker the mail is about."),
			"episode":  prop("string", "The id of the alert episode (alerts)."),
			"at":       prop("string", "The date of the incident, RFC 3339 with its offset or a duration before now such as -2h."),
		}),
		run:      composeLinkRun,
		prepares: true,
	}}
}

func composeDraftsRun(x *exec, a args) (any, error) {
	var list struct {
		Items []struct {
			ID       int64    `json:"id"`
			Template string   `json:"template"`
			Channels []string `json:"channels"`
			Updated  int64    `json:"updated"`
		} `json:"items"`
	}
	if err := x.get("/messages/drafts", nil, &list); err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(list.Items))
	for _, d := range list.Items {
		var one struct {
			SentState string `json:"sent_state"`
			Pieces    []struct {
				Kind     string   `json:"kind"`
				Clusters []string `json:"clusters"`
				Object   string   `json:"object"`
			} `json:"pieces"`
		}
		if err := x.get("/messages/drafts/"+strconv.FormatInt(d.ID, 10), nil, &one); err != nil {
			return nil, err
		}
		state := "draft"
		if one.SentState != "" {
			state = one.SentState // sending, sent or unknown: it went, or may have
		}
		it := map[string]any{"id": d.ID, "template": d.Template, "state": state, "updated_ms": d.Updated, "updated": x.date(d.Updated), "photos": len(one.Pieces),
			"channels": len(d.Channels), "link": x.link("/courriers", url.Values{"draft": {strconv.FormatInt(d.ID, 10)}})}
		if len(one.Pieces) > 0 {
			it["kind"], it["cluster"], it["object"] = one.Pieces[0].Kind, strings.Join(one.Pieces[0].Clusters, ","), one.Pieces[0].Object
		}
		items = append(items, it)
	}
	return map[string]any{"items": items}, nil
}

func composeSendsRun(x *exec, a args) (any, error) {
	q := url.Values{"limit": {strconv.Itoa(a.limit(50, 200))}}
	ms, err := x.when(a, "since")
	if err != nil {
		return nil, err
	}
	if ms > 0 {
		q.Set("since", strconv.FormatInt(ms, 10))
	}
	var list struct {
		Items []struct {
			ID         int64             `json:"id"`
			State      string            `json:"state"`
			Reason     string            `json:"reason"`
			At         int64             `json:"at"`
			Pieces     []json.RawMessage `json:"pieces"`
			Recipients []string          `json:"recipients"`
			Clusters   []string          `json:"clusters"`
			Draft      int64             `json:"draft"`
			Template   string            `json:"template"`
		} `json:"items"`
	}
	if err := x.get("/messages/sent", q, &list); err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(list.Items))
	for _, m := range list.Items {
		it := map[string]any{"id": m.ID, "state": m.State, "at_ms": m.At, "at": x.date(m.At), "clusters": m.Clusters, "photos": len(m.Pieces), "recipients": len(m.Recipients),
			"draft": m.Draft, "template": m.Template,
			"link": x.link("/courriers", url.Values{"tab": {"sent"}, "id": {strconv.FormatInt(m.ID, 10)}})}
		if m.Reason != "" {
			it["reason"] = m.Reason
		}
		items = append(items, it)
	}
	// The text that waits to leave is not read here: the fields below have none, and no address.
	var out struct {
		Channels []struct {
			ID        string `json:"id"`
			Kind      string `json:"kind"`
			Team      string `json:"team,omitempty"`
			Addresses int    `json:"addresses,omitempty"`
			Gone      bool   `json:"gone,omitempty"`
			Sent      int    `json:"sent"`
			Last      int64  `json:"last,omitempty"`
			Waiting   int    `json:"waiting"`
			Held      int    `json:"held"`
			State     string `json:"state"`
			// Passed as the API gives them: absent stays absent.
			Alerts      json.RawMessage `json:"alerts,omitempty"`
			Undelivered json.RawMessage `json:"undelivered,omitempty"`
			Refused     int             `json:"refused"`
			Unsure      int             `json:"unsure"`
			Lost        int             `json:"lost"`
			LastTrial   json.RawMessage `json:"last_trial,omitempty"`
			LastTitle   string          `json:"last_title,omitempty"`
			Failing     *struct {
				Since  int64  `json:"since"`
				Reason string `json:"reason"`
				Tries  int    `json:"tries,omitempty"`
				Max    int    `json:"max"`
				Next   int64  `json:"next,omitempty"`
				Alert  *struct {
					Cluster string `json:"cluster"`
					ID      int64  `json:"id"`
					Title   string `json:"title"`
				} `json:"alert,omitempty"`
				// The message given up that speaks for a channel with no other failure (an approval, an event).
				Message *struct {
					Cluster string `json:"cluster"`
					Kind    string `json:"kind"`
					Title   string `json:"title"`
					// The request of an approval message, absent for an event.
					Approval json.RawMessage `json:"approval,omitempty"`
				} `json:"message,omitempty"`
			} `json:"failing,omitempty"`
		} `json:"channels"`
		Relay *struct {
			Reason   string   `json:"reason"`
			Since    int64    `json:"since"`
			Channels []string `json:"channels"`
		} `json:"relay,omitempty"`
		Total struct {
			AlertsWaiting int `json:"alerts_waiting"`
		} `json:"total"`
		Messages        json.RawMessage `json:"messages"`
		MessagesPartial bool            `json:"messages_partial,omitempty"`
		CountedSince    int64           `json:"counted_since"`
		Rung            json.RawMessage `json:"rung"`
		Scope           json.RawMessage `json:"scope"`
	}
	period := url.Values{}
	if ms > 0 {
		period.Set("from", strconv.FormatInt(max(ms, x.env.Now.Add(-31*24*time.Hour).UnixMilli()), 10))
	}
	if err := x.get("/messages/outgoing", period, &out); err != nil {
		return nil, err
	}
	res := map[string]any{"items": items, "channels": out.Channels, "rung": out.Rung, "scope": out.Scope, "alerts_waiting": out.Total.AlertsWaiting}
	// The sends are counted since then: when that falls inside the period, the counts are not those of the whole period.
	start := ms
	if start <= 0 {
		start = x.env.Now.Add(-7 * 24 * time.Hour).UnixMilli()
	}
	if out.CountedSince > start {
		res["counted_since"] = x.date(out.CountedSince)
	}
	if len(out.Messages) > 0 && string(out.Messages) != "[]" {
		res["messages"] = out.Messages
		if out.MessagesPartial {
			res["messages_partial"] = true
		}
	}
	if out.Relay != nil {
		res["relay"] = out.Relay
	}
	return res, nil
}

func composeLinkRun(x *exec, a args) (any, error) {
	tpl := a.str("template")
	if tpl != "incident" && tpl != "dossier" && tpl != "free" {
		return nil, fmt.Errorf("template is incident, dossier or free")
	}
	q := url.Values{"tpl": {tpl}}
	for _, k := range []string{"cluster", "object", "episode"} {
		if v := strings.TrimSpace(a.str(k)); v != "" {
			if utf8.RuneCountInString(v) > composeLinkBound {
				return nil, fmt.Errorf("%s is %d characters at most", k, composeLinkBound)
			}
			q.Set(k, v)
		}
	}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	return map[string]any{"link": x.link("/courriers", q), "note": "Nothing was created or sent: the link proposes to start the mail, and the person decides on the page."}, nil
}
