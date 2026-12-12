package compose

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"testing"
	"time"
)

func mimePNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 3, 3))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

var mimeEnv = Envelope{From: "koncierge@exemple.local", To: []string{"paiement-run@exemple.local", "c.durand@exemple.local"}, Now: time.Date(2026, 11, 30, 9, 17, 0, 0, time.FixedZone("", 3600))}

func readParts(t *testing.T, body io.Reader, boundary string) (types []string, bodies [][]byte, heads []mail.Header) {
	t.Helper()
	r := multipart.NewReader(body, boundary)
	for {
		p, err := r.NextRawPart()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(p)
		types = append(types, p.Header.Get("Content-Type"))
		bodies = append(bodies, b)
		heads = append(heads, mail.Header(p.Header))
	}
}

func TestMIMEStructureIsRelatedOverAlternativeThenImages(t *testing.T) {
	m := sampleMessage()
	m.Subject = "Rack dc-b perdu cette nuit — équipe Stock"
	m.Items[0].Image = mimePNG(t)
	raw, err := Build(mimeEnv, m)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Header.Get("Date") == "" || !strings.HasPrefix(msg.Header.Get("Message-Id"), "<") || !strings.HasSuffix(msg.Header.Get("Message-Id"), "@exemple.local>") {
		t.Errorf("Date or Message-ID: %v", msg.Header)
	}
	if d, err := msg.Header.Date(); err != nil || !d.Equal(mimeEnv.Now) {
		t.Errorf("date %v %v", d, err)
	}
	subj, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil || subj != m.Subject || strings.ContainsAny(msg.Header.Get("Subject"), "—é") {
		t.Errorf("subject %q (%v)", msg.Header.Get("Subject"), err)
	}
	if got := msg.Header.Get("To"); got != "paiement-run@exemple.local, c.durand@exemple.local" {
		t.Errorf("to %q", got)
	}
	typ, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || typ != "multipart/related" || params["type"] != "multipart/alternative" {
		t.Fatalf("root %q %v %v", typ, params, err)
	}
	types, bodies, heads := readParts(t, msg.Body, params["boundary"])
	if len(types) != 2 {
		t.Fatalf("parts of the root: %v", types)
	}
	altType, altParams, _ := mime.ParseMediaType(types[0])
	if altType != "multipart/alternative" {
		t.Fatalf("first part %q", types[0])
	}
	at, ab, ah := readParts(t, bytes.NewReader(bodies[0]), altParams["boundary"])
	if len(at) != 2 || !strings.HasPrefix(at[0], "text/plain") || !strings.HasPrefix(at[1], "text/html") {
		t.Fatalf("alternative: %v", at)
	}
	for i, want := range []string{RenderText(m), RenderHTML(m)} {
		if ah[i].Get("Content-Transfer-Encoding") != "quoted-printable" {
			t.Errorf("part %d encoding", i)
		}
		got, _ := io.ReadAll(quotedprintable.NewReader(bytes.NewReader(ab[i])))
		if strings.ReplaceAll(string(got), "\r\n", "\n") != want {
			t.Errorf("part %d differs from the sheet", i)
		}
	}
	if types[1] != "image/png" || heads[1].Get("Content-Id") != "<photo1@koncierge>" || !strings.Contains(RenderHTML(m), "cid:photo1@koncierge") {
		t.Errorf("image part: %v %v", types[1], heads[1])
	}
	img, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(string(bodies[1]), "\r\n", ""))
	if err != nil || !bytes.Equal(img, m.Items[0].Image) {
		t.Errorf("image bytes: %v", err)
	}
}

func TestMIMEWithoutImageTheRootIsAlternative(t *testing.T) {
	raw, err := Build(mimeEnv, sampleMessage())
	if err != nil {
		t.Fatal(err)
	}
	msg, _ := mail.ReadMessage(bytes.NewReader(raw))
	if typ, _, _ := mime.ParseMediaType(msg.Header.Get("Content-Type")); typ != "multipart/alternative" {
		t.Errorf("root %q", typ)
	}
}

func TestMIMELinesAreCRLFAndShort(t *testing.T) {
	m := sampleMessage()
	m.Body = strings.Repeat("très long ", 400)
	m.Items[0].Image = mimePNG(t)
	raw, _ := Build(mimeEnv, m)
	if bytes.Contains(bytes.ReplaceAll(raw, []byte("\r\n"), nil), []byte("\n")) {
		t.Error("a bare line feed")
	}
	for _, l := range bytes.Split(raw, []byte("\r\n")) {
		if len(l) > 998 {
			t.Fatalf("line of %d bytes", len(l))
		}
	}
}

func TestMIMERefusesAHeaderInjection(t *testing.T) {
	for name, f := range map[string]func(*Envelope, *Message){
		"subject":  func(_ *Envelope, m *Message) { m.Subject = "x\r\nBcc: evil@exemple.local" },
		"subject2": func(_ *Envelope, m *Message) { m.Subject = "x\nBcc: evil@exemple.local" },
		"from":     func(e *Envelope, _ *Message) { e.From = "a@exemple.local\r\nBcc: evil@exemple.local" },
		"to":       func(e *Envelope, _ *Message) { e.To = []string{"a@exemple.local\r\nBcc: evil@exemple.local"} },
		"to name":  func(e *Envelope, _ *Message) { e.To = []string{"Eve <evil@exemple.local>"} },
		"to list":  func(e *Envelope, _ *Message) { e.To = []string{"a@exemple.local, evil@exemple.local"} },
	} {
		env, m := mimeEnv, sampleMessage()
		f(&env, &m)
		if _, err := Build(env, m); !errors.Is(err, ErrHeader) {
			t.Errorf("%s: err %v", name, err)
		}
	}
	if _, err := Build(Envelope{From: mimeEnv.From, Now: mimeEnv.Now}, sampleMessage()); err == nil {
		t.Error("no recipient accepted")
	}
}
