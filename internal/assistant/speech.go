package assistant

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"koncierge/internal/api"
	"koncierge/internal/config"
	"koncierge/internal/netsafe"
)

const (
	// maxSpeechText is the most characters of one sentence sent to the voice.
	maxSpeechText = 600
	// maxSpeechAudio is the most bytes of sound taken back (2 MiB).
	maxSpeechAudio = 2 << 20
	// maxSpeechKept is the most bytes of sound kept in memory (32 MiB).
	maxSpeechKept = 32 << 20
	// speechBudget is the time given to the text-to-speech endpoint.
	speechBudget = 30 * time.Second
	// speechAuditEvery is the most often a person's reading is written to the audit.
	speechAuditEvery = time.Minute
)

// speaker relays a sentence to an OpenAI-compatible text-to-speech endpoint.
type speaker struct {
	cfg    config.AssistantSpeech
	http   *http.Client
	budget time.Duration
}

// sounds keeps the last sounds in memory: the explanations of the screens are
// the same for everyone, and one heard before starts at once. The least used
// leaves first. The key is a digest: the text is not kept.
type sounds struct {
	mu    sync.Mutex
	max   int
	size  int
	order *list.List // of keptSound, the last used in front
	byKey map[[sha256.Size]byte]*list.Element
}

type keptSound struct {
	key  [sha256.Size]byte
	data []byte
	kind string
}

func newSounds(max int) *sounds {
	return &sounds{max: max, order: list.New(), byKey: map[[sha256.Size]byte]*list.Element{}}
}

// soundKey is the digest of a voice and a text: the same sentence in two
// voices is two sounds.
func soundKey(voice, text string) [sha256.Size]byte {
	return sha256.Sum256([]byte(voice + "\x00" + text))
}

func (k *sounds) get(voice, text string) ([]byte, string, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	e, ok := k.byKey[soundKey(voice, text)]
	if !ok {
		return nil, "", false
	}
	k.order.MoveToFront(e)
	s := e.Value.(keptSound)
	return s.data, s.kind, true
}

func (k *sounds) put(voice, text string, data []byte, kind string) {
	key := soundKey(voice, text)
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, ok := k.byKey[key]; ok {
		return // two people asked for it at the same time
	}
	k.byKey[key] = k.order.PushFront(keptSound{key, data, kind})
	k.size += len(data)
	for k.size > k.max {
		old := k.order.Remove(k.order.Back()).(keptSound)
		delete(k.byKey, old.key)
		k.size -= len(old.data)
	}
}

// serveSpeech answers POST /api/v1/assistant/speech: {"text": "...", "lang":
// "fr"} in, the sound (mp3) out. The last sounds are kept in memory (sounds),
// never the text; the audit has the length and the duration, never the text,
// and at most one line a minute for each person: a sentence read is not a
// gesture, it is kept as a tool of reading is.
func serveSpeech(s *api.Server, cfg config.AssistantSpeech) http.HandlerFunc {
	sp := &speaker{cfg: cfg, http: &http.Client{CheckRedirect: netsafe.SameOrigin}, budget: speechBudget}
	kept := newSounds(maxSpeechKept)
	var mu sync.Mutex
	lastAudit := map[string]time.Time{}
	return func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		var in struct {
			Text string `json:"text"`
			Lang string `json:"lang"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
			s.Fail(w, r, api.BadRequest("the body is not understood"))
			return
		}
		text := strings.TrimSpace(in.Text)
		if text == "" || utf8.RuneCountInString(text) > maxSpeechText {
			s.Fail(w, r, api.BadRequest(fmt.Sprintf("text: between 1 and %d characters", maxSpeechText)))
			return
		}
		voice := cfg.Voice
		if v := cfg.Voices[in.Lang]; v != "" {
			voice = v
		}
		sound, kind, ok := kept.get(voice, text)
		if !ok {
			var err error
			if sound, kind, err = sp.withVoice(voice).speak(r.Context(), text); err != nil {
				if r.Context().Err() != nil {
					return // the person cut the voice: nobody is waiting for the answer, and nothing failed
				}
				// The text is not logged, whatever the error.
				s.Logger().Warn("assistant: the voice failed", "err", err)
				api.WriteError(w, http.StatusBadGateway, "speech_failed", "the voice service did not answer")
				return
			}
			kept.put(voice, text, sound, kind)
		}
		who := s.User(r).Name
		mu.Lock()
		due := started.Sub(lastAudit[who]) >= speechAuditEvery
		if due {
			lastAudit[who] = started
		}
		mu.Unlock()
		if due {
			s.Audit(r, "assistant.speech", "", map[string]any{"ms": time.Since(started).Milliseconds(), "chars": utf8.RuneCountInString(text)})
		}
		w.Header().Set("Content-Type", kind)
		w.Header().Set("Cache-Control", "no-store")
		w.Write(sound)
	}
}

// withVoice is the speaker with the voice of one request.
func (sp *speaker) withVoice(voice string) *speaker {
	c := *sp
	c.cfg.Voice = voice
	return &c
}

// speak returns the sound and its type. The error keeps the detail for the
// logs of the caller; it is never shown as is, and never holds the text or
// the body of the answer.
func (sp *speaker) speak(ctx context.Context, text string) ([]byte, string, error) {
	ctx, cancel := context.WithTimeout(ctx, sp.budget)
	defer cancel()
	body, err := json.Marshal(map[string]string{"model": sp.cfg.Model, "voice": sp.cfg.Voice, "input": text, "response_format": "mp3"})
	if err != nil {
		return nil, "", err
	}
	hr, err := http.NewRequestWithContext(ctx, "POST", strings.TrimSuffix(sp.cfg.URL, "/")+"/audio/speech", bytes.NewReader(body))
	if err != nil {
		return nil, "", err
	}
	hr.Header.Set("Content-Type", "application/json")
	if sp.cfg.APIKey != "" {
		hr.Header.Set("Authorization", "Bearer "+sp.cfg.APIKey)
	}
	resp, err := sp.http.Do(hr)
	if err != nil {
		return nil, "", fmt.Errorf("the speech endpoint is unreachable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, "", errors.New("the speech endpoint redirected: a redirection to another origin is refused")
	}
	if resp.StatusCode != http.StatusOK {
		// The body may repeat the sentence read, or the key: only the code, the type and the size are kept.
		n, _ := io.Copy(io.Discard, io.LimitReader(resp.Body, maxSpeechAudio))
		return nil, "", fmt.Errorf("the speech endpoint answered %d (type %q, %d bytes)", resp.StatusCode, resp.Header.Get("Content-Type"), n)
	}
	kind := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(kind, "audio/") {
		return nil, "", errors.New("the speech endpoint answered a type that is not audio")
	}
	sound, err := io.ReadAll(io.LimitReader(resp.Body, maxSpeechAudio+1))
	if err != nil {
		return nil, "", fmt.Errorf("the speech endpoint answered a sound that could not be read: %w", err)
	}
	if len(sound) > maxSpeechAudio {
		return nil, "", errors.New("the speech endpoint answered a sound larger than 2 MiB")
	}
	if len(sound) == 0 {
		return nil, "", errors.New("the speech endpoint answered an empty sound")
	}
	return sound, kind, nil
}
