package alerts

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"koncierge/internal/netsafe"
	"net"
	"net/http"
	"net/smtp"
	"net/textproto"
	"net/url"
	"strings"
	"time"
)

// sendTimeout bounds one try on a channel: a target that hangs waits for its
// next turn, and must not hold the others.
const sendTimeout = 15 * time.Second

// RelayTimeout is the time one try on the relay may take: a stop of Koncierge waits at least that long for a send in progress.
const RelayTimeout = sendTimeout

// errPermanent marks a failure that no new try can mend: the notification is
// dropped, and the journal says why.
var errPermanent = errors.New("not sent, and not tried again")

// permanentFailure says that no new try can mend a failure: an explicit one, or an answer 4xx of a webhook that is not
// "request timeout" or "too many requests" (the request itself is wrong: a new try gets the same answer).
func permanentFailure(err error) bool {
	var status *statusError
	if errors.As(err, &status) && status.Code >= 400 && status.Code < 500 {
		return status.Code != http.StatusRequestTimeout && status.Code != http.StatusTooManyRequests
	}
	return errors.Is(err, errPermanent)
}

// localhost says whether net/smtp takes a password in clear text for host.
func localhost(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func (e *Engine) webhook(ctx context.Context, n Notification) error {
	return e.postTyped(ctx, ChannelWebhook, e.cfg.Webhook.URL, e.cfg.Webhook.Headers, n)
}

// postTyped posts a notification to a webhook channel in the form that the channel is set to, read at
// each send so that a change of type is in force at once.
func (e *Engine) postTyped(ctx context.Context, channel, target string, headers map[string]string, n Notification) error {
	kind, tpl, _ := e.ChannelKind(channel)
	body, err := webhookBodyOf(kind, tpl, n)
	if err != nil {
		return err
	}
	return postBody(ctx, target, headers, body)
}

// withoutAddress takes the address out of an error of the net/url package: it names it whole, where a
// webhook keeps its secret, and the error goes to the log and to the audit.
func withoutAddress(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// webhookTransport dials through netsafe.Control: no webhook reaches a link-local or metadata address.
var webhookTransport = netsafe.Transport()

// noFollow is the client of a webhook that carries headers read from files: a secret never follows a
// redirection (Go would keep it for a same-domain target), the 3xx is a failure of status.
var noFollow = &http.Client{Transport: webhookTransport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// sameOrigin is the client of a webhook without headers: it follows a redirection to the same origin only.
var sameOrigin = &http.Client{Transport: webhookTransport, CheckRedirect: netsafe.SameOrigin}

// postWebhook posts a notification as JSON to a webhook: the global one, or that of a team, with the
// headers read from its header_files (none: the client that follows a redirection to the same origin only).
func postWebhook(ctx context.Context, target string, headers map[string]string, n Notification) error {
	body, err := genericBody(n)
	if err != nil {
		return err
	}
	return postBody(ctx, target, headers, body)
}

// postBody posts a body of JSON to a webhook.
func postBody(ctx context.Context, target string, headers map[string]string, body []byte) error {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return withoutAddress(err)
	}
	if err := netsafe.CheckURL(req.URL); err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := sameOrigin
	if len(headers) > 0 {
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		client = noFollow
	}
	resp, err := client.Do(req)
	if err != nil {
		return withoutAddress(err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &statusError{Code: resp.StatusCode, Status: resp.Status}
	}
	return nil
}

// mail writes to the recipients of alerts.mail.
func (e *Engine) mail(ctx context.Context, n Notification) error {
	return e.sendMail(ctx, e.cfg.Mail.To, n)
}

// sendMail writes the mail of a notification through the relay. The recipients are those of alerts.mail, or of a team.
func (e *Engine) sendMail(ctx context.Context, recipients []string, n Notification) error {
	return e.relay(ctx, recipients, message(e.cfg.Mail.From, recipients, n))
}

// lostAnswer marks the failure that leaves the outcome unknown: the content went, and the answer of the relay to its end did not come.
// afterAccept marks the failure of the goodbye once the relay has taken the mail. Both keep the text of the error they hold.
type lostAnswer struct{ error }

func (e lostAnswer) Unwrap() error { return e.error }

// rcptRefused marks the failure of a recipient the relay refused, and keeps the address; its text is the one of the relay, unchanged.
type rcptRefused struct {
	addr string
	error
}

func (e rcptRefused) Unwrap() error { return e.error }

type afterAccept struct{ error }

func (e afterAccept) Unwrap() error { return e.error }

// relay gives a mail (raw, headers and body, lines ended by CRLF) to the relay, in TLS when it offers it. What the relay does
// not offer is not asked for: an internal relay often takes the mail as it is. A recipient the relay refuses stops it before the
// content goes: nothing is sent.
func (e *Engine) relay(ctx context.Context, recipients []string, raw []byte) error {
	m := e.cfg.Mail
	host, _, err := net.SplitHostPort(m.Addr)
	if err != nil {
		return err
	}
	var d net.Dialer
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	conn, err := d.DialContext(ctx, "tcp", m.Addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		conn.SetDeadline(dl)
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer c.Close()
	secure := false
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(&tls.Config{ServerName: host}); err != nil {
			return err
		}
		secure = true
	}
	if m.Username != "" && !secure && !localhost(host) {
		// net/smtp sends no password in clear text: each try would fail alike.
		return fmt.Errorf("%w: the relay %s offers no STARTTLS and a password is only sent in TLS: remove the username from the mail configuration, or use a relay that offers STARTTLS", errPermanent, m.Addr)
	}
	if m.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", m.Username, m.Password, host)); err != nil {
			return err
		}
	}
	if err := c.Mail(m.From); err != nil {
		return err
	}
	for _, to := range recipients {
		if err := c.Rcpt(to); err != nil {
			return rcptRefused{to, err}
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(raw); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		var refused *textproto.Error
		if errors.As(err, &refused) {
			return err // the relay answered, and said no
		}
		return lostAnswer{err}
	}
	if err := c.Quit(); err != nil {
		return afterAccept{err}
	}
	return nil
}

// message is the mail of a notification. The subject comes from the cluster
// and its objects: a line break in it would add headers.
func message(from string, to []string, n Notification) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\n", from, strings.Join(to, ", "))
	fmt.Fprintf(&b, "Subject: %s\r\n", strings.NewReplacer("\r", " ", "\n", " ").Replace(n.Headline()))
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\n\r\n")
	// The body, as the lines of Text; its line breaks are those of mail.
	b.WriteString(strings.ReplaceAll(strings.ReplaceAll(n.body(), "\r\n", "\n"), "\n", "\r\n"))
	if n.Since > 0 { // no line for a notification that has no start: the epoch is not a date to tell
		fmt.Fprintf(&b, "\r\n\r\nSince %s\r\n", time.UnixMilli(n.Since).UTC().Format(time.RFC3339))
	}
	if n.Link != "" { // the last line
		fmt.Fprintf(&b, "%s\r\n", n.Link)
	}
	return b.Bytes()
}
