package assistant

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

type voiceUpstream struct {
	srv  *httptest.Server
	got  map[string]string
	auth string
}

func newVoice(t *testing.T, status int, kind string, sound []byte) *voiceUpstream {
	u := &voiceUpstream{}
	u.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/speech" {
			t.Errorf("path: %s", r.URL.Path)
		}
		u.auth = r.Header.Get("Authorization")
		u.got = map[string]string{}
		json.NewDecoder(r.Body).Decode(&u.got)
		w.Header().Set("Content-Type", kind)
		w.WriteHeader(status)
		w.Write(sound)
	}))
	t.Cleanup(u.srv.Close)
	return u
}

func callSpeech(b *bench, base string, body string) *httptest.ResponseRecorder {
	h := serveSpeech(b.srv, config.AssistantSpeech{URL: base + "/v1", Model: "tts-x", Voice: "alloy", APIKey: "sk-tts"})
	r := httptest.NewRequest("POST", "/api/v1/assistant/speech", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

func TestSpeech(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	sound := []byte("ID3-fake-mp3")
	u := newVoice(t, 200, "audio/mpeg", sound)
	w := callSpeech(b, u.srv.URL, `{"text":"Le résumé.","lang":"fr"}`)
	if w.Code != 200 || w.Header().Get("Content-Type") != "audio/mpeg" || !bytes.Equal(w.Body.Bytes(), sound) {
		t.Fatalf("answer: %d %q %q", w.Code, w.Header().Get("Content-Type"), w.Body)
	}
	if u.auth != "Bearer sk-tts" || u.got["model"] != "tts-x" || u.got["voice"] != "alloy" || u.got["input"] != "Le résumé." || u.got["response_format"] != "mp3" {
		t.Errorf("upstream: %q %v", u.auth, u.got)
	}
	entries, _ := b.st.Audits(t.Context(), 5, 0)
	if len(entries) == 0 || entries[0].Action != "assistant.speech" || strings.Contains(string(entries[0].Details), "résumé") {
		t.Errorf("audit: %+v", entries)
	}
}

// A sentence heard before is not asked to the voice again; a failure is not kept.
func TestSpeechAsksTheVoiceOnce(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	calls, status := 0, 503
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "audio/mpeg")
		w.WriteHeader(status)
		w.Write(append([]byte("ID3-"), body...))
	}))
	t.Cleanup(up.Close)
	h := serveSpeech(b.srv, config.AssistantSpeech{URL: up.URL + "/v1", Model: "tts-x", Voice: "alloy"})
	ask := func(text string) (int, string) {
		r := httptest.NewRequest("POST", "/api/v1/assistant/speech", strings.NewReader(`{"text":"`+text+`","lang":"fr"}`))
		w := httptest.NewRecorder()
		h(w, r)
		return w.Code, w.Body.String()
	}
	if code, _ := ask("Le résumé."); code != 502 || calls != 1 {
		t.Fatalf("the voice fails: %d, %d calls", code, calls)
	}
	status = 200
	_, first := ask("Le résumé.")
	code, again := ask(" Le résumé. ")
	if code != 200 || again != first || calls != 2 {
		t.Errorf("the same sentence: %d, %d calls, %q then %q", code, calls, first, again)
	}
	if _, other := ask("Les brokers."); other == first || calls != 3 {
		t.Errorf("another sentence: %d calls, %q", calls, other)
	}
}

// The least used sound leaves when the room is taken.
func TestSoundsKeepTheLastUsed(t *testing.T) {
	k := newSounds(10)
	k.put("v", "a", []byte("1234"), "audio/mpeg")
	k.put("v", "b", []byte("1234"), "audio/mpeg")
	k.put("v", "a", []byte("1234"), "audio/mpeg") // already there: counted once
	k.get("v", "a")
	k.put("v", "c", []byte("1234"), "audio/mpeg")
	for text, want := range map[string]bool{"a": true, "b": false, "c": true} {
		if _, _, ok := k.get("v", text); ok != want {
			t.Errorf("%s kept: %v, want %v", text, ok, want)
		}
	}
	if k.size != 8 || len(k.byKey) != 2 || k.order.Len() != 2 {
		t.Errorf("size %d, %d keys, %d in order", k.size, len(k.byKey), k.order.Len())
	}
}

// A sentence read is kept as a reading, once a minute at most for a person.
func TestSpeechAuditOncePerMinute(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	u := newVoice(t, 200, "audio/mpeg", []byte("ID3"))
	h := serveSpeech(b.srv, config.AssistantSpeech{URL: u.srv.URL + "/v1", Model: "m", Voice: "v"})
	for range 3 {
		r := httptest.NewRequest("POST", "/api/v1/assistant/speech", strings.NewReader(`{"text":"Bonjour."}`))
		w := httptest.NewRecorder()
		h(w, r)
		if w.Code != 200 {
			t.Fatalf("answer: %d", w.Code)
		}
	}
	entries, _ := b.st.Audits(t.Context(), 10, 0)
	n := 0
	for _, e := range entries {
		if e.Action == "assistant.speech" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("audit lines for 3 sentences: %d, want 1", n)
	}
	if got, _ := store.ClassifyAudit("assistant.speech", nil); got != store.NatureRead {
		t.Errorf("nature: %q", got)
	}
}

// The body of an error of the voice service is in neither the log nor the answer: it may repeat the text or the key.
func TestSpeechErrorHasNoBody(t *testing.T) {
	u := newVoice(t, 500, "text/plain", []byte("secret internal detail sk-leak Bonjour"))
	sp := &speaker{cfg: config.AssistantSpeech{URL: u.srv.URL + "/v1", Model: "m", Voice: "v"}, http: u.srv.Client(), budget: speechBudget}
	_, _, err := sp.speak(t.Context(), "Bonjour")
	if err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "sk-leak") || strings.Contains(err.Error(), "Bonjour") ||
		!strings.Contains(err.Error(), "500") || !strings.Contains(err.Error(), "text/plain") || !strings.Contains(err.Error(), "38 bytes") {
		t.Errorf("error: %v", err)
	}
}

func TestSpeechRefuses(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	u := newVoice(t, 200, "audio/mpeg", []byte("x"))
	for name, body := range map[string]string{
		"empty":    `{"text":"  "}`,
		"too long": `{"text":"` + strings.Repeat("é", maxSpeechText+1) + `"}`,
		"not json": `text`,
	} {
		if w := callSpeech(b, u.srv.URL, body); w.Code != 400 {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	if w := callSpeech(b, u.srv.URL, `{"text":"`+strings.Repeat("é", maxSpeechText)+`"}`); w.Code != 200 {
		t.Errorf("exactly the limit: %d", w.Code)
	}
}

func TestSpeechUpstreamFailures(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	for name, u := range map[string]*voiceUpstream{
		"500":         newVoice(t, 500, "text/plain", []byte("secret internal detail sk-leak")),
		"not audio":   newVoice(t, 200, "text/html", []byte("<html>")),
		"too large":   newVoice(t, 200, "audio/mpeg", make([]byte, maxSpeechAudio+1)),
		"empty sound": newVoice(t, 200, "audio/mpeg", nil),
	} {
		w := callSpeech(b, u.srv.URL, `{"text":"Bonjour."}`)
		if w.Code != 502 || strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), "sk-") {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	// Exactly 2 MiB passes.
	if w := callSpeech(b, newVoice(t, 200, "audio/mpeg", make([]byte, maxSpeechAudio)).srv.URL, `{"text":"Bonjour."}`); w.Code != 200 {
		t.Errorf("exactly 2 MiB: %d", w.Code)
	}
	// The service is absent.
	dead := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := dead.URL
	dead.Close()
	if w := callSpeech(b, url, `{"text":"Bonjour."}`); w.Code != 502 {
		t.Errorf("service absent: %d", w.Code)
	}
}

func TestSpeechDoesNotFollowARedirectToAnotherOrigin(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	srv, hits := redirectedAway(t)
	if w := callSpeech(b, srv.URL, `{"text":"Bonjour."}`); w.Code != 502 || hits.Load() != 0 {
		t.Errorf("redirect: %d, hits %d", w.Code, hits.Load())
	}
}

func TestSpeechRoute(t *testing.T) {
	probe := func(cfg config.Assistant) int {
		b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
		Register(b.srv, b.cat, cfg)
		srv := httptest.NewServer(b.srv)
		defer srv.Close()
		req, _ := http.NewRequest("POST", srv.URL+"/api/v1/assistant/speech", strings.NewReader(`{"text":""}`))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.StatusCode
	}
	on := config.Assistant{URL: "http://x/v1", Model: "m", Speech: config.AssistantSpeech{URL: "http://x/v1", Model: "t", Voice: "v"}}
	if code := probe(on); code != 400 {
		t.Errorf("route with a voice: %d", code)
	}
	off := on
	off.Speech.URL = ""
	if code := probe(off); code != 404 && code != 405 {
		t.Errorf("route without a voice must be absent: %d", code)
	}
}

// The voice of a language is the one asked; the others, and no language, take the default one,
// and a sound kept in one voice is never given for another.
func TestSpeechVoicePerLanguage(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	var voices []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var got map[string]string
		json.NewDecoder(r.Body).Decode(&got)
		voices = append(voices, got["voice"])
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Write([]byte("ID3-" + got["voice"]))
	}))
	t.Cleanup(up.Close)
	h := serveSpeech(b.srv, config.AssistantSpeech{URL: up.URL + "/v1", Model: "tts-x", Voice: "ff_siwis", Voices: map[string]string{"en": "af_heart"}})
	ask := func(body string) string {
		r := httptest.NewRequest("POST", "/api/v1/assistant/speech", strings.NewReader(body))
		w := httptest.NewRecorder()
		h(w, r)
		return w.Body.String()
	}
	if got := ask(`{"text":"Hello.","lang":"en"}`); got != "ID3-af_heart" {
		t.Errorf("en: %q", got)
	}
	if got := ask(`{"text":"Hello.","lang":"fr"}`); got != "ID3-ff_siwis" || len(voices) != 2 {
		t.Errorf("fr: %q, %d calls", got, len(voices))
	}
	if got := ask(`{"text":"Hello."}`); got != "ID3-ff_siwis" || len(voices) != 2 {
		t.Errorf("no lang: %q, %d calls", got, len(voices))
	}
	if got := ask(`{"text":"Hello.","lang":"de"}`); got != "ID3-ff_siwis" || len(voices) != 2 {
		t.Errorf("unknown lang: %q, %d calls", got, len(voices))
	}
	if got := ask(`{"text":"Hello.","lang":"en"}`); got != "ID3-af_heart" || len(voices) != 2 {
		t.Errorf("en again: %q, %d calls", got, len(voices))
	}
}
