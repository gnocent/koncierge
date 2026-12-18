package assistant

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"koncierge/internal/config"
)

// The routes go through the guard of the server, which refuses audio/wav until
// the guard is widened: these tests call the handler directly.

func wav(n int) []byte {
	b := make([]byte, n)
	copy(b, "RIFF")
	copy(b[8:], "WAVE")
	return b
}

type upstream struct {
	srv    *httptest.Server
	fields map[string]string
	file   []byte
	fname  string
	ftype  string
	auth   string
}

func newUpstream(t *testing.T, status int, reply string) *upstream {
	u := &upstream{fields: map[string]string{}}
	u.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.auth = r.Header.Get("Authorization")
		if r.URL.Path != "/v1/audio/transcriptions" {
			t.Errorf("path: %s", r.URL.Path)
		}
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			t.Errorf("multipart: %v", err)
		}
		u.fields = map[string]string{}
		for k, v := range r.MultipartForm.Value {
			u.fields[k] = v[0]
		}
		f, fh, err := r.FormFile("file")
		if err == nil {
			u.file, _ = io.ReadAll(f)
			u.fname, u.ftype = fh.Filename, fh.Header.Get("Content-Type")
		}
		w.WriteHeader(status)
		io.WriteString(w, reply)
	}))
	t.Cleanup(u.srv.Close)
	return u
}

func callTranscribe(b *bench, u *upstream, configured, lang string, body []byte) *httptest.ResponseRecorder {
	cfg := config.AssistantTranscription{URL: u.srv.URL + "/v1", Model: "whisper-x", APIKey: "sk-stt", Language: configured}
	h := serveTranscribe(b.srv, cfg)
	r := httptest.NewRequest("POST", "/api/v1/assistant/transcribe"+lang, bytes.NewReader(body))
	r.Header.Set("Content-Type", "audio/wav")
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

func TestTranscribe(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	u := newUpstream(t, 200, `{"text":"  show the lag of the groups \n"}`)
	audio := wav(1000)
	w := callTranscribe(b, u, "", "?lang=en", audio)
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"text":"show the lag of the groups"}` {
		t.Fatalf("answer: %d %s", w.Code, w.Body)
	}
	if u.auth != "Bearer sk-stt" || u.fields["model"] != "whisper-x" || u.fields["language"] != "en" ||
		u.fields["response_format"] != "json" || !strings.Contains(u.fields["prompt"], "consumer group") {
		t.Errorf("upstream fields: %q %v", u.auth, u.fields)
	}
	if u.fname != "dictation.wav" || u.ftype != "audio/wav" || !bytes.Equal(u.file, audio) {
		t.Errorf("upstream file: %q %q %d", u.fname, u.ftype, len(u.file))
	}
	// Language: the configured one wins over the language of the interface; an unknown value is not sent.
	callTranscribe(b, u, "fr", "?lang=en", audio)
	if u.fields["language"] != "fr" {
		t.Errorf("configured language: %q", u.fields["language"])
	}
	callTranscribe(b, u, "", "?lang=de", audio)
	if l, ok := u.fields["language"]; ok {
		t.Errorf("unknown language sent: %q", l)
	}
	// The audit has the size and the duration, never the content.
	entries, _ := b.st.Audits(context.Background(), 5, 0)
	if len(entries) == 0 || entries[0].Action != "assistant.transcribe" {
		t.Fatalf("audit: %+v", entries)
	}
	if d := string(entries[0].Details); !strings.Contains(d, `"bytes":1000`) || !strings.Contains(d, `"ms"`) || strings.Contains(d, "lag of the groups") {
		t.Errorf("audit details: %s", d)
	}
}

func TestTranscribeRefuses(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	u := newUpstream(t, 200, `{"text":"x"}`)
	if w := callTranscribe(b, u, "", "", []byte("not a wav at all, just text")); w.Code != 400 {
		t.Errorf("not a WAV: %d", w.Code)
	}
	if w := callTranscribe(b, u, "", "", wav(maxDictation+1)); w.Code != 413 {
		t.Errorf("too large: %d", w.Code)
	}
	if w := callTranscribe(b, u, "", "", wav(maxDictation)); w.Code != 200 {
		t.Errorf("exactly 2 MiB: %d", w.Code)
	}
}

func TestTranscribeUpstreamError(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	u := newUpstream(t, 500, `secret internal detail sk-leak`)
	w := callTranscribe(b, u, "", "", wav(100))
	if w.Code != 502 || strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), "sk-") {
		t.Errorf("upstream 500: %d %s", w.Code, w.Body)
	}
	if entries, _ := b.st.Audits(context.Background(), 5, 0); len(entries) != 0 {
		t.Errorf("a failure is not audited as a transcription: %+v", entries)
	}
}

func TestTranscribeCancelled(t *testing.T) {
	tr := &transcriber{cfg: config.AssistantTranscription{URL: "http://127.0.0.1:1", Model: "m"}, http: &http.Client{}, budget: transcribeBudget}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := tr.transcribe(ctx, wav(20), ""); err == nil {
		t.Error("a cancelled context must fail")
	}
}

func TestTranscribeRoute(t *testing.T) {
	probe := func(cfg config.Assistant) int {
		b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
		Register(b.srv, b.cat, cfg)
		srv := httptest.NewServer(b.srv)
		defer srv.Close()
		// JSON passes the guard; a registered route then refuses it as not a WAV (400).
		req, _ := http.NewRequest("POST", srv.URL+"/api/v1/assistant/transcribe", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	on := config.Assistant{URL: "http://x/v1", Model: "m", Transcription: config.AssistantTranscription{URL: "http://x/v1", Model: "w"}}
	if code := probe(on); code != 400 {
		t.Errorf("route with dictation: %d", code)
	}
	off := on
	off.Transcription.URL = ""
	if code := probe(off); code != 404 && code != 405 {
		t.Errorf("route without dictation must be absent: %d", code)
	}
}
