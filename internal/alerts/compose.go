package alerts

import (
	"context"
	"errors"
	"fmt"
	"net/textproto"
	"strings"
)

// The states of a composed mail given to the relay.
const (
	MailSent    = "sent"    // the relay took it ("handed to the relay": nothing says it reached the reader)
	MailFailed  = "failed"  // the relay said no, or could not be reached: nothing went
	MailUnknown = "unknown" // the content went and the answer did not come: it may have gone
)

// MaxMailRecipients bounds the addresses of one composed mail.
const MaxMailRecipients = 20

// Errors of the choice of recipients: nothing was sent.
var (
	errNotMail      = errors.New("not a mail channel")
	ErrNoRecipient  = errors.New("no recipient")
	ErrTooManyAddrs = fmt.Errorf("more than %d recipients", MaxMailRecipients)
)

// MailResult is the outcome of SendMail. Reason is a class of the list of reason.go; Detail is the text of the error, for the audit
// only (it may hold an address).
type MailResult struct {
	State, Reason, Detail string
	To                    []string
	Refused               string // the recipient the relay refused, when it did
	RefusedCode           int    // the SMTP code of that refusal (0 when the relay gave none)
}

// MailRecipients resolves mail channels ("mail", or a team's, "team:<name>:mail") into the addresses they stand for now, with no
// duplicate (the case of an address does not tell two apart), and the sender address of the relay. A channel that is not configured, or
// is not a mail channel, is an error: the teams change while Koncierge runs, and a name read earlier may no longer mean anything.
func (e *Engine) MailRecipients(channels []string) (from string, to []string, err error) {
	seen := map[string]bool{}
	for _, ch := range channels {
		var addrs []string
		switch {
		case ch == ChannelMail:
			if e.send[ChannelMail] == nil {
				return "", nil, fmt.Errorf("%w: %s", errNoChannel, ch)
			}
			addrs = e.cfg.Mail.To
		case strings.HasPrefix(ch, "team:") && strings.HasSuffix(ch, ":"+ChannelMail):
			ts := e.teamsNow()
			if _, ok := ts.send[ch]; !ok {
				return "", nil, fmt.Errorf("%w: %s", errNoChannel, ch)
			}
			addrs = ts.to[ch]
		default:
			return "", nil, fmt.Errorf("%w: %s", errNotMail, ch)
		}
		for _, a := range addrs {
			if k := strings.ToLower(a); !seen[k] {
				seen[k] = true
				to = append(to, a)
			}
		}
	}
	switch {
	case len(to) == 0:
		return "", nil, ErrNoRecipient
	case len(to) > MaxMailRecipients:
		return "", nil, ErrTooManyAddrs
	}
	return e.cfg.Mail.From, to, nil
}

// SendMail gives a composed mail to the relay, for the addresses that the channels mean at this moment. build makes the mail from
// the sender and those addresses (so that the To header is the truth). No try is repeated. An error returned is a mail not sent for a
// reason before the relay (channels, build); one of the relay is in the result.
func (e *Engine) SendMail(ctx context.Context, channels []string, build func(from string, to []string) ([]byte, error)) (MailResult, error) {
	from, to, err := e.MailRecipients(channels)
	if err != nil {
		return MailResult{}, err
	}
	raw, err := build(from, to)
	if err != nil {
		return MailResult{To: to}, err
	}
	err = e.relay(ctx, to, raw)
	res := MailResult{State: MailSent, To: to}
	var lost lostAnswer
	switch {
	case err == nil, errors.As(err, new(afterAccept)):
	case errors.As(err, &lost):
		res.State, res.Reason, res.Detail = MailUnknown, classify(err), err.Error()
	default:
		res.State, res.Reason, res.Detail = MailFailed, classify(err), err.Error()
		var rr rcptRefused
		if errors.As(err, &rr) {
			res.Refused, res.Detail = rr.addr, "recipient "+rr.addr+": "+err.Error()
			var te *textproto.Error
			if errors.As(err, &te) {
				res.RefusedCode = te.Code
			}
		}
	}
	return res, nil
}
