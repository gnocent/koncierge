package assistant

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// The client of an OpenAI-compatible endpoint: POST <url>/chat/completions
// with tools. vLLM, Ollama, LiteLLM, OpenRouter and most internal gateways
// speak it. Streamed (server-sent events) when the panel shows the answer
// as it comes, whole otherwise; an endpoint that answers whole to a request
// for a stream is read whole.

// message is a message of a conversation, in the shape of the endpoint.
type message struct {
	Role       string     `json:"role"` // system, user, assistant, tool
	Content    string     `json:"content"`
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type toolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

// llm calls a model on its endpoint.
type llm struct {
	url, model, key string
	// label is how the panel names the model.
	label string
	// budget bounds a whole answer, chatBudget when zero.
	budget time.Duration
	http   *http.Client
}

// complete asks the model for the next message, whole.
func (l *llm) complete(ctx context.Context, msgs []message, tools []*Tool) (message, usage, error) {
	return l.ask(ctx, msgs, tools, nil)
}

// maxThought is how many characters a model may think, streamed, before its
// first word or its first call. A small model goes round in circles at times,
// and would think until the budget ends: 240,000 characters in three minutes,
// where the answers of three models took 16,000 at most (a variable so a test
// can lower it).
var maxThought = 32_000

var errThinksOn = errors.New("the model thinks without answering")

// ask asks the model for the next message; with onText, streamed, each
// piece of its text given as it comes. A model that thinks on and on is
// stopped and asked the same again, once, then for as long as the budget lasts.
func (l *llm) ask(ctx context.Context, msgs []message, tools []*Tool, onText func(string)) (message, usage, error) {
	m, u, err := l.send(ctx, msgs, tools, onText, maxThought)
	if errors.Is(err, errThinksOn) {
		return l.send(ctx, msgs, tools, onText, 0)
	}
	return m, u, err
}

// send makes one request to the endpoint; thought caps what the model thinks
// before it answers, streamed, 0 for no cap.
func (l *llm) send(ctx context.Context, msgs []message, tools []*Tool, onText func(string), thought int) (message, usage, error) {
	type function struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Parameters  map[string]any `json:"parameters"`
	}
	type tool struct {
		Type     string   `json:"type"`
		Function function `json:"function"`
	}
	type options struct {
		IncludeUsage bool `json:"include_usage"`
	}
	req := struct {
		Model         string    `json:"model"`
		Messages      []message `json:"messages"`
		Tools         []tool    `json:"tools,omitempty"`
		Temperature   float64   `json:"temperature"`
		Stream        bool      `json:"stream,omitempty"`
		StreamOptions *options  `json:"stream_options,omitempty"`
	}{Model: l.model, Messages: msgs, Temperature: 0.2}
	if onText != nil {
		req.Stream, req.StreamOptions = true, &options{IncludeUsage: true}
	}
	for _, t := range tools {
		req.Tools = append(req.Tools, tool{"function", function{t.Name, t.Description, t.Params}})
	}
	body, err := json.Marshal(req)
	if err != nil {
		return message{}, usage{}, err
	}
	hr, err := http.NewRequestWithContext(ctx, "POST", strings.TrimSuffix(l.url, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return message{}, usage{}, err
	}
	hr.Header.Set("Content-Type", "application/json")
	if l.key != "" {
		hr.Header.Set("Authorization", "Bearer "+l.key)
	}
	resp, err := l.http.Do(hr)
	if err != nil {
		return message{}, usage{}, fmt.Errorf("the LLM endpoint is unreachable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return message{}, usage{}, errors.New("the LLM endpoint redirected: a redirection to another origin is refused")
	}
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return message{}, usage{}, fmt.Errorf("the LLM endpoint answered %d: %s", resp.StatusCode, clip(string(raw), 300))
	}
	if onText != nil && strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		return readStream(resp.Body, onText, thought)
	}
	m, u, err := readWhole(resp.Body)
	if err == nil && onText != nil && m.Content != "" {
		onText(m.Content)
	}
	return m, u, err
}

// readWhole reads an answer in one block.
func readWhole(body io.Reader) (message, usage, error) {
	raw, err := io.ReadAll(io.LimitReader(body, 4<<20))
	if err != nil {
		return message{}, usage{}, err
	}
	var out struct {
		Choices []struct {
			Message message `json:"message"`
		} `json:"choices"`
		Usage usage `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return message{}, usage{}, fmt.Errorf("the LLM endpoint answered something else than JSON: %s", clip(string(raw), 200))
	}
	if out.Error != nil {
		return message{}, usage{}, fmt.Errorf("the LLM endpoint refused: %s", out.Error.Message)
	}
	if len(out.Choices) == 0 {
		return message{}, usage{}, fmt.Errorf("the LLM endpoint gave no answer")
	}
	return out.Choices[0].Message, out.Usage, nil
}

// maxStreamBytes caps the body read from a stream (a variable so a test can lower it).
var maxStreamBytes int64 = 16 << 20

var errStreamTooBig = errors.New("the LLM endpoint answered too much")

// capReader fails with errStreamTooBig once more than max bytes have been read.
type capReader struct {
	r    io.Reader
	left int64
}

func (c *capReader) Read(p []byte) (int, error) {
	if c.left < 0 {
		return 0, errStreamTooBig
	}
	if int64(len(p)) > c.left+1 {
		p = p[:c.left+1]
	}
	n, err := c.r.Read(p)
	c.left -= int64(n)
	if c.left < 0 {
		return n, errStreamTooBig
	}
	return n, err
}

// readStream reads server-sent events: pieces of text, and calls of tools
// whose arguments come in pieces too, by index. It gives up with errThinksOn
// once the model has thought more than thought characters (0 for no cap) and
// said and called nothing.
func readStream(body io.Reader, onText func(string), thought int) (message, usage, error) {
	m := message{Role: "assistant"}
	var u usage
	var text strings.Builder
	calls := map[int]*toolCall{} // the call being made at each index
	var order []*toolCall        // the calls, as they started
	thinks := 0                  // the characters thought before the answer
	sc := bufio.NewScanner(&capReader{r: body, left: maxStreamBytes})
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue // comments (": keep-alive"), event names, blank lines
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
					// What the model thinks: the name depends on the endpoint.
					Reasoning        string `json:"reasoning"`
					ReasoningContent string `json:"reasoning_content"`
					ToolCalls        []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Type     string `json:"type"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *usage `json:"usage"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Error != nil {
			return m, u, fmt.Errorf("the LLM endpoint refused: %s", chunk.Error.Message)
		}
		if chunk.Usage != nil {
			u = *chunk.Usage
		}
		for _, ch := range chunk.Choices {
			thinks += max(len(ch.Delta.Reasoning), len(ch.Delta.ReasoningContent))
			if thought > 0 && thinks > thought && text.Len() == 0 && len(order) == 0 {
				return m, u, errThinksOn
			}
			if ch.Delta.Content != "" {
				text.WriteString(ch.Delta.Content)
				onText(ch.Delta.Content)
			}
			for _, tc := range ch.Delta.ToolCalls {
				// A new id at an index already used starts another call: some
				// endpoints give every call the index 0.
				c := calls[tc.Index]
				if c == nil || (tc.ID != "" && c.ID != "" && tc.ID != c.ID) {
					c = &toolCall{Type: "function"}
					calls[tc.Index] = c
					order = append(order, c)
				}
				if tc.ID != "" {
					c.ID = tc.ID
				}
				// The name comes whole, once; some endpoints repeat it.
				if c.Function.Name == "" {
					c.Function.Name = tc.Function.Name
				}
				c.Function.Arguments += tc.Function.Arguments
			}
		}
	}
	if err := sc.Err(); errors.Is(err, errStreamTooBig) {
		return m, u, err
	} else if err != nil {
		return m, u, fmt.Errorf("the LLM endpoint broke off: %w", err)
	}
	m.Content = text.String()
	for i, c := range order {
		if c.ID == "" {
			c.ID = fmt.Sprintf("call-%d", i)
		}
		m.ToolCalls = append(m.ToolCalls, *c)
	}
	return m, u, nil
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
