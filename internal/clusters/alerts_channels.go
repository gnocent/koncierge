package clusters

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/api"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// channelTest sends a message marked "trial" to a channel, now, so that it is tried before the incident.
// An operator of at least one cluster may; the answer says whether it went, how long it took and why it
// did not, as a class (never the text of an error nor an address). The try is written to the audit trail.
func (h *handlers) channelTest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Channel string `json:"channel"`
	}
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if h.reg.alerts == nil {
		h.s.Fail(w, r, api.NotFound("unknown channel"))
		return
	}
	res, err := h.reg.alerts.Try(r.Context(), body.Channel)
	if errors.Is(err, alerts.ErrUnknownChannel) {
		h.s.Fail(w, r, api.NotFound("unknown channel"))
		return
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	h.s.Audit(r, "alert.test", body.Channel, map[string]any{"ok": res.OK, "reason": res.Reason, "duration_ms": res.DurationMs})
	api.WriteJSON(w, http.StatusOK, res)
}

// channelSetting is a channel as the page shows it: where it goes (with no secret), what it is set to and,
// when it fails for an alert going on, since when, why (a class) and how many alerts did not reach it.
type channelSetting struct {
	Channel     string `json:"channel"`
	Kind        string `json:"kind"` // webhook or mail
	Team        string `json:"team,omitempty"`
	Destination string `json:"destination"`
	MinSeverity string `json:"min_severity"`
	ReminderMs  int64  `json:"reminder_ms"`
	Type        string `json:"type"`
	MaxPerHour  int    `json:"max_per_hour"`
	// HeaderNames are the headers that the channel sends (never their values). HeaderFiles (their paths) and
	// Template are for super administrators only.
	HeaderNames []string          `json:"header_names"`
	HeaderFiles map[string]string `json:"header_files,omitempty"`
	Template    string            `json:"template,omitempty"`
	// Capped is what the cap of the channel keeps for the end of the hour (absent: nothing).
	Capped *struct {
		N     int   `json:"n"`
		Until int64 `json:"until"`
	} `json:"capped,omitempty"`
	Failing *struct {
		Since      int64  `json:"since"`
		Reason     string `json:"reason"`
		NotReached int    `json:"not_reached"`
	} `json:"failing,omitempty"`
	// FailingClosed counts the alerts closed in the last 24 hours whose last send on the channel failed (absent: none).
	FailingClosed *store.ClosedFailure `json:"failing_closed,omitempty"`
	// Days are the 7 days that end now, the oldest first: the alerts the channel notified each day, and whether a
	// failure in progress covers it (always 7 entries).
	Days []store.DeliveryDay `json:"days"`
}

// channelSettings lists the channels of the engine with their settings, in force now. Their failures count
// the alerts of the clusters only (those that the caller asked for and may see).
func (h *handlers) channelSettings(ctx context.Context, eng *alerts.Engine, clusters []string, super bool) ([]channelSetting, error) {
	states, err := h.s.Store().ChannelStates(ctx, clusters)
	if err != nil {
		return nil, err
	}
	closed, err := h.s.Store().ClosedFailures(ctx, clusters, h.reg.clk.Now().Add(-24*time.Hour).UnixMilli())
	if err != nil {
		return nil, err
	}
	days, err := h.s.Store().DeliveryDays(ctx, h.reg.clk.Now().UnixMilli(), clusters)
	if err != nil {
		return nil, err
	}
	out := []channelSetting{}
	for _, ch := range eng.Channels() {
		min, every := eng.ChannelSetting(ch)
		c := channelSetting{Channel: ch, Destination: eng.Destination(ch), MinSeverity: min, ReminderMs: every.Milliseconds(), Kind: ch, Days: days[ch]}
		if c.Days == nil {
			c.Days = make([]store.DeliveryDay, store.DeliveryDayCount)
		}
		kind, tpl, perHour := eng.ChannelKind(ch)
		c.Type, c.MaxPerHour = kind, perHour
		files := eng.HeaderFiles(ch)
		c.HeaderNames = slices.Sorted(maps.Keys(files))
		if super {
			c.HeaderFiles, c.Template = files, tpl
		}
		if k, team := channelParts(ch); team != "" {
			c.Team, c.Kind = team, k
		}
		n, until, err := h.s.Store().CappedIn(ctx, ch, clusters)
		if err != nil {
			return nil, err
		}
		if n > 0 {
			c.Capped = &struct {
				N     int   `json:"n"`
				Until int64 `json:"until"`
			}{n, until}
		}
		if st, ok := states[ch]; ok {
			c.Failing = &struct {
				Since      int64  `json:"since"`
				Reason     string `json:"reason"`
				NotReached int    `json:"not_reached"`
			}{st.FailingSince, st.Reason, st.NotReached}
		}
		if f, ok := closed[ch]; ok {
			c.FailingClosed = &f
		}
		out = append(out, c)
	}
	return out, nil
}

// channelPreview renders the example message of a type of channel (and of a template, for the type
// template), without sending anything. The template may hold a token that its author typed: super
// administrators only. The answer is the body, or what is wrong with the template and where.
func (h *handlers) channelPreview(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Channel  string `json:"channel"`
		Type     string `json:"type"`
		Template string `json:"template"`
	}
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if h.reg.alerts == nil {
		h.s.Fail(w, r, api.NotFound("unknown channel"))
		return
	}
	out, err := h.reg.alerts.Preview(body.Type, body.Template)
	var bad *config.TemplateError
	switch {
	case errors.As(err, &bad):
		api.WriteJSON(w, http.StatusOK, map[string]any{"field": "template", "line": bad.Line, "code": bad.Code, "variable": bad.Variable, "known": bad.Known})
	case errors.Is(err, alerts.ErrUnknownKind):
		h.s.Fail(w, r, api.BadRequest("unknown channel type"))
	case err != nil:
		h.s.Fail(w, r, err)
	default:
		title, lines := h.reg.alerts.PreviewText(body.Type, out)
		api.WriteJSON(w, http.StatusOK, map[string]any{"body": out, "text": map[string]any{"title": title, "lines": lines}})
	}
}
