package compose

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"mime"
	"net/mail"
	"strings"
	"testing"
	"time"
)

func longAddresses(n int) []string {
	var to []string
	for i := 0; i < n; i++ {
		to = append(to, fmt.Sprintf("person.%02d.%s@team-%02d.example.org", i, strings.Repeat("x", 40), i))
	}
	return to
}

// 20 long addresses: no line of the header passes the limit, and the reader finds the 20 addresses.
func TestMIMEToIsFoldedByAddress(t *testing.T) {
	to := longAddresses(20)
	raw, err := Build(Envelope{From: "k@example.org", To: to, Now: time.Unix(1700000000, 0)}, Message{Lang: "en", Subject: "s"})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(raw), "\r\n") {
		if (strings.HasPrefix(l, "To:") || strings.HasPrefix(l, " ")) && len(l) > 100 {
			t.Fatalf("a line of %d octets: %q", len(l), l[:60])
		}
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	got, err := msg.Header.AddressList("To")
	if err != nil || len(got) != 20 {
		t.Fatalf("addresses read: %d, %v", len(got), err)
	}
	for i, a := range got {
		if a.Address != to[i] {
			t.Errorf("address %d: %q", i, a.Address)
		}
	}
}

// A subject that looks like an encoded word is encoded, so that the reader shows what the preview showed.
func TestMIMESubjectThatLooksEncodedIsEncoded(t *testing.T) {
	for _, subject := range []string{"=?utf-8?B?SGVsbG8=?=", "re: =?iso-8859-1?q?caf=E9?= and a very long end that goes on and on and on, é"} {
		raw, err := Build(Envelope{From: "k@example.org", To: []string{"a@example.org"}, Now: time.Unix(1700000000, 0)}, Message{Lang: "en", Subject: subject})
		if err != nil {
			t.Fatal(err)
		}
		msg, err := mail.ReadMessage(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		line := msg.Header.Get("Subject")
		if strings.Contains(line, "SGVsbG8=?=") && !strings.Contains(line, "=?utf-8?b?") {
			t.Errorf("sent as it is: %q", line)
		}
		dec, err := new(mime.WordDecoder).DecodeHeader(line)
		if err != nil || dec != subject {
			t.Errorf("read %q (%v), want %q", dec, err, subject)
		}
	}
}

func TestRenderHTMLTwoModesForTheImage(t *testing.T) {
	png := []byte("\x89PNG-bytes")
	m := Message{Lang: "en", Subject: "s", Items: []Item{{Piece: Piece{Kind: "topic", Title: "t", At: 1700000000000}, Image: png}}}
	cid, data := RenderHTML(m), RenderHTMLAs(m, ImageData)
	if !strings.Contains(cid, `src="cid:photo1@koncierge"`) || strings.Contains(cid, "data:") {
		t.Errorf("mail mode: %s", cid)
	}
	if !strings.Contains(data, `src="data:image/png;base64,`+base64.StdEncoding.EncodeToString(png)+`"`) || strings.Contains(data, "cid:") {
		t.Errorf("page mode: %s", data)
	}
}
