package clusters

import (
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
	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// The send of a composed message goes once. The token of the preview is bound to the draft, to its author and to the print of what was
// shown; the send recomposes, compares the print (the teams change while Koncierge runs), checks the role of the author on every cluster
// the message names, and consumes the token in the write that enters the intent in the journal, BEFORE the relay is called. A second
// call with the token gets what the first recorded and never sends again. No send is tried twice.

func registerComposeSend(s *api.Server, h *handlers) {
	s.Handle("POST /api/v1/messages/drafts/{draft}/send", api.OperatorAnywhere, h.msgSend)
}

// RecoverSends is called when Koncierge starts, BEFORE it listens (a send made earlier would be turned unknown, and its true end lost): a
// line still sending was cut between the journal and the answer of the relay, so nobody knows whether the message went. It becomes
// unknown, and its entry of the journal is completed; nothing is sent again.
func (r *Registry) RecoverSends(ctx context.Context) {
	if r.msgStore == nil {
		return
	}
	// A line whose token says the relay refused (the end of the line could not be written, the token could) is failed, not unknown: nothing went.
	if sending, err := r.msgStore.MessageSendingLines(ctx); err == nil {
		for _, l := range sending {
			r.settleFromToken(ctx, l.ID, l.Audit, l.Recipients)
		}
	}
	lines, err := r.msgStore.MessageSendsUnknownLines(ctx, "restart")
	if err != nil {
		if r.log != nil {
			r.log.Error("messages sent: the lines still sending were not read", "err", err)
		}
		return
	}
	for _, l := range lines {
		if err := r.msgStore.AuditFinish(ctx, l.Audit, auditSend, map[string]any{"state": "unknown", "result": "unknown", "reason": "restart", "recipients": json.RawMessage(l.Recipients)}); err != nil && r.log != nil {
			r.log.Error("messages sent: the entry of the journal was not completed", "entry", l.Audit, "err", err)
		}
	}
	if r.log != nil && len(lines) > 0 {
		r.log.Warn("messages sent: lines were still sending at the start, now unknown", "count", len(lines))
	}
}

// settleFromToken ends a line still sending by what its token says, when the token says: done (the relay took it) is sent, failed
// (the relay refused) is failed. A token still started is not touched: the send may be in hand. It reports whether the line was ended.
// The token is written after the end of the line was tried, so a token that has ended means the handler of the send is done with the line:
// this is as safe beside a send in hand as at the start.
func (r *Registry) settleFromToken(ctx context.Context, line, audit int64, recipients string) bool {
	tok, err := r.msgStore.ExecTokenOfAudit(ctx, audit)
	if err != nil {
		return false
	}
	switch tok.State {
	case store.ExecDone:
		if r.msgStore.FinishMessageSent(ctx, line, store.MessageDelivered, "", "", "", 0) != nil {
			return false
		}
		r.msgStore.AuditFinish(ctx, audit, auditSend, map[string]any{"state": alerts.MailSent, "result": "sent", "recipients": json.RawMessage(recipients)})
		return true
	case store.ExecFailed:
		reason, rest, _ := strings.Cut(tok.Result, "|")
		refused, code := rest, 0
		if i := strings.LastIndex(rest, "|"); i >= 0 {
			if n, err := strconv.Atoi(rest[i+1:]); err == nil {
				refused, code = rest[:i], n
			}
		}
		if r.msgStore.FinishMessageSent(ctx, line, store.MessageFailed, reason, "", refused, code) != nil {
			return false
		}
		r.msgStore.AuditFinish(ctx, audit, auditSend, map[string]any{"state": "failed", "result": sendResult(alerts.MailFailed, refused), "reason": reason, "recipients": json.RawMessage(recipients)})
		return true
	}
	return false
}

// auditSend is the action of the entry of a send in the journal (the family of the platform, a gesture); its details say the result:
// sent, refused (a recipient the relay refused), failed or unknown. auditExport is that of the export of a sheet.
const (
	auditSend   = "alert.message"
	auditExport = "alert.message_export"
)

func sendResult(state, refused string) string {
	switch {
	case state == alerts.MailSent:
		return "sent"
	case state == alerts.MailFailed && refused != "":
		return "refused"
	case state == alerts.MailFailed:
		return "failed"
	}
	return "unknown"
}

type msgSendAnswer struct {
	ID         int64  `json:"id"`
	State      string `json:"state"`
	Reason     string `json:"reason,omitempty"`
	Audit      int64  `json:"audit_id"`
	Recipients int    `json:"recipients"`
	// LogIncomplete says that the line of the log of the sent could not be written to its end (it will read unknown): the state above is the true one.
	LogIncomplete bool `json:"log_incomplete,omitempty"`
}

// logGap is said to the author when the end of the line of the log was not written.
const logGap = "; the line of the log of the sent could not be completed and will read unknown, but this is what happened"

// msgReplay answers a call whose token was consumed: what the first call recorded.
func msgReplay(w http.ResponseWriter, rec store.ExecToken) {
	switch rec.State {
	case store.ExecDone:
		var answer map[string]json.RawMessage
		if json.Unmarshal([]byte(rec.Result), &answer) != nil {
			msgUnknown(w, http.StatusConflict, rec.AuditID, true, false)
			return
		}
		answer["replayed"] = json.RawMessage("true")
		answer["plan_finished"] = json.RawMessage("true")
		api.WriteJSON(w, http.StatusOK, answer)
	case store.ExecFailed:
		reason, rest, _ := strings.Cut(rec.Result, "|")
		refused, code := rest, 0
		if i := strings.LastIndex(rest, "|"); i >= 0 {
			if n, err := strconv.Atoi(rest[i+1:]); err == nil {
				refused, code = rest[:i], n
			}
		}
		sendFailed(w, failedText(reason, refused), rec.AuditID, true, refusedOf(refused, code))
	default:
		msgUnknown(w, http.StatusConflict, rec.AuditID, true, false)
	}
}

// failedText says what the relay refused; the address is told to the author (an operator, who reads the addresses).
func failedText(reason, refused string) string {
	s := "the relay did not take the message (" + reason + "): nothing was sent"
	if refused != "" {
		s += "; it refused the recipient " + refused
	}
	return s
}

// refusedOut is the recipient the relay refused: its SMTP code and its address. It is told to the author of the send (an operator, who reads
// the addresses) and in the journal, to those who read the addresses of the line.
type refusedOut struct {
	Code    int    `json:"code"`
	Address string `json:"address"`
}

func refusedOf(addr string, code int) *refusedOut {
	if addr == "" {
		return nil
	}
	return &refusedOut{Code: code, Address: addr}
}

// sendFailedAnswer is the answer of a send the relay did not take: the answer of every consumed call, and the refusal when there was one.
type sendFailedAnswer struct {
	consumedAnswer
	Refused *refusedOut `json:"refused,omitempty"`
}

func sendFailed(w http.ResponseWriter, msg string, entry int64, replayed bool, refused *refusedOut) {
	api.WriteJSON(w, http.StatusBadGateway, sendFailedAnswer{consumedAnswer{msg, "send_failed", entry, true, replayed}, refused})
}

func msgUnknown(w http.ResponseWriter, status int, entry int64, replayed, logGapToo bool) {
	msg := "it is not known whether the message went: it may have. Ask the recipients before writing again; the entry " +
		strconv.FormatInt(entry, 10) + " of the journal says what Koncierge saw"
	if logGapToo {
		msg += logGap
	}
	consumedError(w, status, "message_result_unknown", msg, entry, replayed)
}

// forbiddenAnswer is the refusal of a send for want of the operator role: Missing are the clusters the author sees and does not operate.
type forbiddenAnswer struct {
	Error   string   `json:"error"`
	Code    string   `json:"code"`
	Missing []string `json:"missing"`
}

var errAlreadySent = api.Error(http.StatusConflict, "already_sent", "this draft was sent, or may have been: it is not sent twice; start another message")

func (h *handlers) msgSend(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Token string `json:"token"`
	}
	if err := api.DecodeJSON(r, &b); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	ctx, me := r.Context(), h.s.User(r)
	id := tokenID(b.Token)
	// A token consumed already answers with what it recorded, whatever the draft has become since (erased included), when it is the token
	// of this very draft and of its caller; any other is refused.
	if b.Token != "" {
		if rec, err := h.s.Store().ExecTokenOf(ctx, id); err == nil {
			switch {
			case rec.Actor != me.Name:
				h.s.Fail(w, r, api.NotFound("unknown draft"))
			case rec.Cluster != "message:"+r.PathValue("draft"):
				h.s.Fail(w, r, api.Error(http.StatusConflict, "preview_stale", "this token is not the one of this draft: read the preview again"))
			default:
				msgReplay(w, rec)
			}
			return
		}
	}
	d, ok := h.msgDraftOf(w, r)
	if !ok {
		return
	}
	if b.Token == "" {
		h.s.Fail(w, r, api.Error(http.StatusBadRequest, "execution_token_required", "a message goes once: preview it, and send the token of the preview"))
		return
	}
	if d.SeenToken == "" || d.SeenToken != id || d.SeenRev != d.Rev {
		h.s.Fail(w, r, api.Error(http.StatusConflict, "preview_stale", "the draft was changed, or previewed again, since this token: read the preview again"))
		return
	}
	// A draft that went, or may have gone (sending, sent, unknown), is sent once: a new reading does not make a second mail. One whose send
	// failed (the log says so) is sent again.
	if d.SentState != "" {
		h.s.Fail(w, r, errAlreadySent)
		return
	}
	tok, err := h.openToken(ctx, b.Token, draftToken(d), d.Author, d.SeenPrint)
	switch {
	case err != nil:
		h.s.Fail(w, r, errTokenInvalid)
		return
	case h.s.Now().After(tok.expires):
		h.s.Fail(w, r, errTokenExpired)
		return
	}
	c, err := h.composeOf(r, d)
	if err == nil {
		err = c.refusal()
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// The role of the author on every cluster the message names, now: a free message (no cluster) needs an operator somewhere, which the route has checked.
	// The answer names the clusters the author sees and does not operate, never a hidden one.
	if missing, blocked := h.roleGaps(r, c.clusters); blocked {
		for _, cl := range c.clusters {
			if !h.visible(r, cl) || me.RoleOn(cl) != auth.RoleOperator {
				h.s.DeniedOn(r, cl, "operator")
				break
			}
		}
		api.WriteJSON(w, http.StatusForbidden, forbiddenAnswer{"operator role required on every cluster the message names", "forbidden", missing})
		return
	}
	if c.print != d.SeenPrint {
		h.s.Fail(w, r, api.Error(http.StatusConflict, "changed", "the message or its recipients changed since the preview: read it again"))
		return
	}
	// The intent is in the journal, and the token consumed, before the network.
	// The line of the log goes in sending in that very write, the draft being seen to have none that did not fail: no gap for a second send.
	pieces, _ := json.Marshal(c.titles)
	chans, _ := json.Marshal(c.channels)
	to, _ := json.Marshal(c.to)
	cls, _ := json.Marshal(c.clusters)
	line := store.MessageSent{Draft: d.ID, Author: me.Name, Subject: d.Subject, Text: c.text, Pieces: string(pieces), Channels: string(chans),
		Recipients: string(to), Clusters: string(cls), About: d.About, Template: d.Template}
	entry, err := h.s.AuditBeginOnceDraft(r, auditSend, "", map[string]any{"draft": d.ID, "pieces": c.pieces, "clusters": c.clusters, "recipients": c.to, "state": "started"},
		id, draftToken(d), d.ID, id, &line)
	if errors.Is(err, store.ErrAlreadySent) {
		h.s.Fail(w, r, errAlreadySent)
		return
	} else if errors.Is(err, store.ErrStale) {
		h.s.Fail(w, r, api.Error(http.StatusConflict, "preview_stale", "the draft was previewed again, or sent, since this token: read the preview again"))
		return
	} else if errors.Is(err, store.ErrTokenUsed) {
		if rec, err := h.s.Store().ExecTokenOf(ctx, id); err == nil {
			msgReplay(w, rec)
			return
		}
		h.s.Fail(w, r, api.Error(http.StatusConflict, "message_sending", "this message is being sent"))
		return
	} else if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	bg := context.WithoutCancel(ctx)
	res, err := h.reg.alerts.SendMail(bg, c.channels, func(from string, now []string) ([]byte, error) {
		if from != c.from || !slices.Equal(now, c.to) {
			return nil, errors.New("the recipients changed")
		}
		return composeBuild(h, c, from, now)
	})
	if err != nil {
		res = alerts.MailResult{State: alerts.MailFailed, Reason: "changed", Detail: err.Error(), To: c.to}
	}
	ans := h.finishSend(r, bg, tok, entry, line.ID, res.State, res.Reason, res.Detail, res.Refused, res.RefusedCode, c.to)
	switch res.State {
	case alerts.MailSent:
		api.WriteJSON(w, http.StatusOK, ans)
	case alerts.MailFailed:
		msg := failedText(res.Reason, res.Refused)
		if ans.LogIncomplete {
			msg += logGap
		}
		sendFailed(w, msg, entry, false, refusedOf(res.Refused, res.RefusedCode))
	default:
		msgUnknown(w, http.StatusBadGateway, entry, false, ans.LogIncomplete)
	}
}

// finishSend records how the send ended: the line of the log, the token, the entry of the journal.
func (h *handlers) finishSend(r *http.Request, ctx context.Context, tok *execToken, entry, line int64, state, reason, detail, refused string, refusedCode int, to []string) msgSendAnswer {
	ans := msgSendAnswer{ID: line, State: state, Reason: reason, Audit: entry, Recipients: len(to)}
	if line != 0 {
		// The mail went, or did not, whatever the log says: the end is tried again, and told when it still fails.
		var err error
		for try := 1; try <= finishTries; try++ {
			if err = h.s.Store().FinishMessageSent(ctx, line, state, reason, detail, refused, refusedCode); err == nil || errors.Is(err, store.ErrStale) {
				break
			}
			if try < finishTries {
				h.reg.pauseFinish(try)
			}
		}
		if err != nil {
			h.reg.log.Error("messages sent: the end was not written", "err", err)
			ans.LogIncomplete = true
		}
	}
	switch state {
	case alerts.MailSent:
		raw, _ := json.Marshal(ans)
		h.finishToken(ctx, tok, store.ExecDone, string(raw))
	case alerts.MailFailed:
		h.finishToken(ctx, tok, store.ExecFailed, reasonRefused(reason, refused, refusedCode))
	default:
		h.finishToken(ctx, tok, store.ExecUnknown, reason)
	}
	h.s.AuditFinish(r, entry, auditSend, map[string]any{"state": state, "result": sendResult(state, refused), "reason": reason, "detail": detail, "recipients": to})
	return ans
}

// finishTries is how many times the end of a line of the log is written before it is given up (a pause between two tries).
const finishTries = 4

// pauseFinish waits between two tries to write the end of a line: a base that is busy or locked for a moment is given the time.
func (r *Registry) pauseFinish(try int) {
	if r.finishPause != nil {
		r.finishPause(try)
		return
	}
	time.Sleep(time.Duration(try) * 300 * time.Millisecond)
}

// reasonRefused is what the token keeps of a failed send: the reason, and the refused address with its code when there was one.
func reasonRefused(reason, refused string, code int) string {
	if refused == "" {
		return reason
	}
	return reason + "|" + refused + "|" + strconv.Itoa(code)
}
