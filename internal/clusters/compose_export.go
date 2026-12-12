package clusters

import (
	"net/http"
	"strconv"
	"strings"

	"koncierge/internal/alerts"
	"koncierge/internal/api"
)

// The export of the sheet (a file the author keeps, entered in the journal) and the mail channels a draft may be addressed to: an
// operator reads the addresses, a reader the names only.

func registerComposeExport(s *api.Server, h *handlers) {
	s.Handle("POST /api/v1/messages/drafts/{draft}/export", api.Reader, h.msgExport)
	s.Handle("GET /api/v1/messages/recipients", api.Reader, h.msgRecipients)
}

// msgExport gives the sheet as a page of its own, no script, no address of a recipient. The entry of the journal is written first.
func (h *handlers) msgExport(w http.ResponseWriter, r *http.Request) {
	d, ok := h.msgDraftOf(w, r)
	if !ok {
		return
	}
	sh, err := h.sheetOf(r, d)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	h.s.Audit(r, auditExport, "", map[string]any{"draft": d.ID, "clusters": sh.clusters, "pieces": sh.pieces, "excluded": sh.excluded})
	hd := w.Header()
	hd.Set("Content-Type", "text/html; charset=utf-8")
	hd.Set("Content-Disposition", `attachment; filename="message-`+strconv.FormatInt(d.ID, 10)+`.html"`)
	hd.Set("Cache-Control", "private, no-store")
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src data: cid:; style-src 'unsafe-inline'")
	w.Write([]byte(sh.view))
}

type recipientOut struct {
	Channel   string   `json:"channel"`
	Team      string   `json:"team,omitempty"` // the readable name of the team of a team channel
	Kind      string   `json:"kind,omitempty"` // the type alerts.notify sets for the channel, when the organization sets one
	Addresses []string `json:"addresses,omitempty"`
}

// msgRecipients lists the mail channels now configured: the global one and those of the teams.
func (h *handlers) msgRecipients(w http.ResponseWriter, r *http.Request) {
	items := []recipientOut{}
	if e := h.reg.alerts; e != nil {
		operator := h.s.User(r).Operates()
		for _, ch := range e.Channels() {
			if ch != alerts.ChannelMail && !(strings.HasPrefix(ch, "team:") && strings.HasSuffix(ch, ":"+alerts.ChannelMail)) {
				continue
			}
			it := recipientOut{Channel: ch}
			if ch != alerts.ChannelMail {
				it.Team = strings.TrimSuffix(strings.TrimPrefix(ch, "team:"), ":"+alerts.ChannelMail)
			}
			if kind, ok := e.ChannelType(ch); ok {
				it.Kind = kind
			}
			if _, to, err := e.MailRecipients([]string{ch}); err != nil {
				continue
			} else if operator {
				it.Addresses = to
			}
			items = append(items, it)
		}
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}
