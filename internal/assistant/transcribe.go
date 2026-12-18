package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/config"
	"koncierge/internal/netsafe"
)

const (
	// maxDictation is the most bytes of audio taken (2 MiB).
	maxDictation = 2 << 20
	// transcribeBudget is the time given to the speech-to-text endpoint.
	transcribeBudget = 30 * time.Second
	// dictationGlossary helps the model with the words of the trade.
	dictationGlossary = "Kafka, topic, partition, consumer group, broker, rack, ISR, offset, Koncierge"
)

// transcriber relays the audio of the dictation to an OpenAI-compatible
// speech-to-text endpoint.
type transcriber struct {
	cfg    config.AssistantTranscription
	http   *http.Client
	budget time.Duration
}

// serveTranscribe answers POST /api/v1/assistant/transcribe: a WAV body
// (2 MiB at most), the text said in {"text": "..."}. It never touches the
// cluster nor the chat model; the audit keeps the size and the duration only.
func serveTranscribe(s *api.Server, cfg config.AssistantTranscription) http.HandlerFunc {
	t := &transcriber{cfg: cfg, http: &http.Client{CheckRedirect: netsafe.SameOrigin}, budget: transcribeBudget}
	return func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		audio, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxDictation))
		if err != nil {
			var big *http.MaxBytesError
			if errors.As(err, &big) {
				api.WriteError(w, http.StatusRequestEntityTooLarge, "too_large", fmt.Sprintf("the audio is larger than %d bytes", maxDictation))
				return
			}
			s.Fail(w, r, api.BadRequest("the audio could not be read"))
			return
		}
		if len(audio) < 12 || string(audio[:4]) != "RIFF" || string(audio[8:12]) != "WAVE" {
			s.Fail(w, r, api.BadRequest("the body is not a WAV audio"))
			return
		}
		// The configured language wins; empty, the language of the interface (lang) is taken.
		lang := cfg.Language
		if q := r.URL.Query().Get("lang"); lang == "" && (q == "en" || q == "fr") {
			lang = q
		}
		text, err := t.transcribe(r.Context(), audio, lang)
		if err != nil {
			s.Logger().Warn("assistant: the transcription failed", "err", err)
			api.WriteError(w, http.StatusBadGateway, "transcription_failed", "the transcription service did not answer")
			return
		}
		s.Audit(r, "assistant.transcribe", "", map[string]any{"ms": time.Since(started).Milliseconds(), "bytes": len(audio)})
		api.WriteJSON(w, http.StatusOK, map[string]string{"text": text})
	}
}

// transcribe sends the audio and returns the text, trimmed. The error keeps
// the detail for the logs of the caller; it is never shown as is.
func (t *transcriber) transcribe(ctx context.Context, audio []byte, lang string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, t.budget)
	defer cancel()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="file"; filename="dictation.wav"`)
	h.Set("Content-Type", "audio/wav")
	part, err := mw.CreatePart(h)
	if err != nil {
		return "", err
	}
	part.Write(audio)
	fields := [][2]string{{"model", t.cfg.Model}, {"prompt", dictationGlossary}, {"response_format", "json"}}
	if lang != "" {
		fields = append(fields, [2]string{"language", lang})
	}
	for _, f := range fields {
		if err := mw.WriteField(f[0], f[1]); err != nil {
			return "", err
		}
	}
	if err := mw.Close(); err != nil {
		return "", err
	}
	hr, err := http.NewRequestWithContext(ctx, "POST", strings.TrimSuffix(t.cfg.URL, "/")+"/audio/transcriptions", &body)
	if err != nil {
		return "", err
	}
	hr.Header.Set("Content-Type", mw.FormDataContentType())
	if t.cfg.APIKey != "" {
		hr.Header.Set("Authorization", "Bearer "+t.cfg.APIKey)
	}
	resp, err := t.http.Do(hr)
	if err != nil {
		return "", fmt.Errorf("the transcription endpoint is unreachable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return "", errors.New("the transcription endpoint redirected: a redirection to another origin is refused")
	}
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return "", fmt.Errorf("the transcription endpoint answered %d: %s", resp.StatusCode, clip(string(raw), 300))
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return "", fmt.Errorf("the transcription endpoint answered a text that is not understood: %w", err)
	}
	return strings.TrimSpace(out.Text), nil
}
