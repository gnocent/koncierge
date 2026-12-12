package compose

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"strings"
	"time"
	"unicode/utf8"
)

// ErrHeader is returned when a value that goes in a header holds a line break (or is not an address): the mail is refused, not repaired.
var ErrHeader = errors.New("a header value holds a line break or is not an address")

// ErrAddress is what Build adds to ErrHeader when it is an address (the sender or a recipient) that is not a plain name@domain.
var ErrAddress = errors.New("not a plain address")

// Envelope is what the header of the mail says besides the subject: the sender, the recipients (bare addresses) and the date.
type Envelope struct {
	From string
	To   []string
	Now  time.Time
}

// Build writes the mail: multipart/related whose root is multipart/alternative (the text, then the sheet) followed by the images the
// sheet points at with cid:. Without an image the root alone is the mail. Lines end with CRLF; the subject is encoded; Date and
// Message-ID are set. The result still has to be given to a relay as it is.
func Build(env Envelope, m Message) ([]byte, error) {
	if hasBreak(m.Subject) {
		return nil, fmt.Errorf("%w: subject", ErrHeader)
	}
	from, err := bare(env.From)
	if err != nil {
		return nil, fmt.Errorf("%w: %w: from", ErrHeader, ErrAddress)
	}
	if len(env.To) == 0 {
		return nil, errors.New("no recipient")
	}
	for _, t := range env.To {
		if _, err := bare(t); err != nil {
			return nil, fmt.Errorf("%w: %w: to", ErrHeader, ErrAddress)
		}
	}
	id := make([]byte, 12)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	domain := from[strings.LastIndex(from, "@")+1:]

	var out bytes.Buffer
	hdr := func(k, v string) { out.WriteString(k + ": " + v + "\r\n") }
	hdr("From", from)
	out.WriteString(fold("To", env.To))
	hdr("Subject", encodeSubject(Text(m.Subject, false)))
	hdr("Date", env.Now.Format(time.RFC1123Z))
	hdr("Message-ID", "<"+hex.EncodeToString(id)+"@"+domain+">")
	hdr("MIME-Version", "1.0")

	ids := m.imageIDs()
	if len(ids) == 0 {
		w := multipart.NewWriter(&out)
		hdr("Content-Type", mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": w.Boundary()}))
		out.WriteString("\r\n")
		if err := alternative(w, m); err != nil {
			return nil, err
		}
		return out.Bytes(), nil
	}
	w := multipart.NewWriter(&out)
	hdr("Content-Type", mime.FormatMediaType("multipart/related", map[string]string{"type": "multipart/alternative", "boundary": w.Boundary()}))
	out.WriteString("\r\n")
	inner := multipart.NewWriter(io.Discard).Boundary()
	root, err := w.CreatePart(textproto.MIMEHeader{"Content-Type": {mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": inner})}})
	if err != nil {
		return nil, err
	}
	alt := multipart.NewWriter(root)
	if err := alt.SetBoundary(inner); err != nil {
		return nil, err
	}
	if err := alternative(alt, m); err != nil {
		return nil, err
	}
	for i, it := range m.Items {
		cid, ok := ids[i]
		if !ok {
			continue
		}
		pw, err := w.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {"image/png"},
			"Content-Transfer-Encoding": {"base64"},
			"Content-Id":                {"<" + cid + ">"},
			"Content-Disposition":       {"inline"},
		})
		if err != nil {
			return nil, err
		}
		enc := base64.StdEncoding.EncodeToString(it.Image)
		for len(enc) > 0 {
			n := min(76, len(enc))
			pw.Write([]byte(enc[:n] + "\r\n"))
			enc = enc[n:]
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// alternative writes the text, then the sheet, as the two parts of w (which closes).
func alternative(w *multipart.Writer, m Message) error {
	for _, p := range []struct{ typ, body string }{{"text/plain", RenderText(m)}, {"text/html", RenderHTML(m)}} {
		pw, err := w.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {p.typ + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return err
		}
		q := quotedprintable.NewWriter(pw)
		if _, err := q.Write([]byte(p.body)); err != nil {
			return err
		}
		if err := q.Close(); err != nil {
			return err
		}
	}
	return w.Close()
}

// fold writes a header that lists addresses, cut between two of them so that no line passes 78 characters (an address is never cut): 20 long
// addresses on one line would pass the 998 octets a relay may refuse.
func fold(name string, items []string) string {
	head := name + ":"
	line, out := head, ""
	for i, it := range items {
		add := " " + it
		if i < len(items)-1 {
			add += ","
		}
		if len(line)+len(add) > 76 && line != head {
			out += line + "\r\n"
			line = ""
		}
		line += add
	}
	return out + line + "\r\n"
}

// encodeSubject encodes a subject that needs it. A subject that looks like an encoded word (it holds "=?") is encoded too, in words of
// at most 30 octets: left as it is, the reader would decode it and show something else than the preview.
func encodeSubject(s string) string {
	if !strings.Contains(s, "=?") {
		return mime.QEncoding.Encode("utf-8", s)
	}
	var words []string
	for len(s) > 0 {
		n := min(30, len(s))
		for n < len(s) && !utf8.RuneStart(s[n]) {
			n--
		}
		words = append(words, "=?utf-8?b?"+base64.StdEncoding.EncodeToString([]byte(s[:n]))+"?=")
		s = s[n:]
	}
	return strings.Join(words, "\r\n ")
}

func hasBreak(s string) bool { return strings.ContainsAny(s, "\r\n") }

// bare checks an address with no name, no line break and no angle bracket, and returns it.
func bare(s string) (string, error) {
	if hasBreak(s) {
		return "", ErrHeader
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Name != "" || a.Address != s || strings.ContainsAny(s, "<>,\"") {
		return "", ErrHeader
	}
	return s, nil
}
