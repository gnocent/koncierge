package alerts

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"koncierge/internal/config"
	"koncierge/internal/netsafe"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"net/textproto"
	"net/url"
	"os"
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
	if kind == "teams" || kind == "mattermost" { // read by people: the language of the assistant, said at the moment of sending
		n.Lang = cmp.Or(n.Lang, e.lang)
	}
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
	n.Lang = cmp.Or(n.Lang, e.lang) // the language of the assistant, said at the moment of sending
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
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	c, _, err := dialRelay(ctx, m)
	if err != nil {
		return err
	}
	defer c.Close()
	if m.Username != "" {
		host, _, _ := net.SplitHostPort(m.Addr)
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

// message is the mail of a notification, in clear words (clear.go). The subject comes from the cluster and its objects: a line break
// in it would add headers, and a word that is not ASCII goes in an encoded word.
func message(from string, to []string, n Notification) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\n", from, strings.Join(to, ", "))
	subject := strings.NewReplacer("\r", " ", "\n", " ").Replace(n.sayHeadline())
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", subject))
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n")
	// The text, link last; its line breaks are those of mail.
	b.WriteString(strings.ReplaceAll(strings.ReplaceAll(n.clearText(), "\r\n", "\n"), "\n", "\r\n"))
	b.WriteString("\r\n")
	return b.Bytes()
}

// dialRelay connects to the relay up to STARTTLS, which it uses when the relay offers it, with the authorities of alerts.mail.ca_file
// besides those of the system. It refuses, for good and before anything is said, a relay without STARTTLS when alerts.mail.require_tls
// is set, or when a password would travel to it; the caller closes the client. secure says whether the connection is in TLS.
func dialRelay(ctx context.Context, m config.AlertMail) (c *smtp.Client, secure bool, err error) {
	host, _, err := net.SplitHostPort(m.Addr)
	if err != nil {
		return nil, false, err
	}
	cfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if m.CAFile != "" {
		pem, err := os.ReadFile(m.CAFile)
		if err != nil {
			return nil, false, err
		}
		if cfg.RootCAs, _ = x509.SystemCertPool(); cfg.RootCAs == nil {
			cfg.RootCAs = x509.NewCertPool()
		}
		if !cfg.RootCAs.AppendCertsFromPEM(pem) {
			return nil, false, fmt.Errorf("alerts.mail.ca_file %s holds no certificate", m.CAFile)
		}
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", m.Addr)
	if err != nil {
		return nil, false, err
	}
	if dl, ok := ctx.Deadline(); ok {
		conn.SetDeadline(dl)
	}
	c, err = smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return nil, false, err
	}
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(cfg); err != nil {
			c.Close()
			return nil, false, err
		}
		return c, true, nil
	}
	if m.RequireTLS {
		c.Close()
		return nil, false, fmt.Errorf("%w: the relay %s offers no STARTTLS and alerts.mail.require_tls is set: nothing was sent", errPermanent, m.Addr)
	}
	if m.Username != "" && !localhost(host) {
		c.Close()
		// net/smtp sends no password in clear text: each try would fail alike.
		return nil, false, fmt.Errorf("%w: the relay %s offers no STARTTLS and a password is only sent in TLS: remove the username from the mail configuration, or use a relay that offers STARTTLS", errPermanent, m.Addr)
	}
	return c, false, nil
}

// CheckRelay reaches the relay of alerts.mail as a mail would, up to STARTTLS: connection, EHLO, STARTTLS, QUIT. It identifies nobody
// and names no sender nor recipient, so no mail leaves. secure says whether the connection is in TLS; the error is the one a mail would
// meet, a relay without STARTTLS being refused when alerts.mail.require_tls is set or a username is.
func CheckRelay(ctx context.Context, m config.AlertMail) (secure bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	c, secure, err := dialRelay(ctx, m)
	if errors.Is(err, errPermanent) {
		// Nothing was to be sent here: the refusal is said without the words of a mail that will not be tried again.
		return false, errors.New(strings.TrimPrefix(err.Error(), errPermanent.Error()+": "))
	}
	if err != nil {
		return false, err
	}
	defer c.Close()
	c.Quit()
	return secure, nil
}

// MailInClear says what to set when a mail may leave in clear: an address is set, nothing requires TLS, and no username already
// refuses a relay without STARTTLS. Empty when it is fine, or when the relay is on this machine.
func MailInClear(m config.AlertMail) string {
	host, _, err := net.SplitHostPort(m.Addr)
	if m.Addr == "" || err != nil || m.RequireTLS || m.Username != "" || localhost(host) {
		return ""
	}
	return "alerts.mail: a mail leaves in clear when the relay offers no STARTTLS: set alerts.mail.require_tls"
}
