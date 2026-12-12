package connect

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// Offset is one entry of the offsets of a connector, as Connect gives and takes them: the
// partition and the position are shaped by the plugin (a file name and a byte for FileStream, a
// topic and a partition, then a position, for a sink). A nil Offset, sent, erases the partition.
type Offset struct {
	Partition map[string]any `json:"partition"`
	Offset    map[string]any `json:"offset"`
}

// Outcome says what a change of offsets did, from the message of Connect.
type Outcome struct {
	// FrameworkOnly is true when Connect changed the offsets that it keeps itself and the plugin
	// does not handle offsets: what the plugin keeps outside Connect is not changed.
	FrameworkOnly bool
	// Message is what Connect said, cleaned.
	Message string
}

// Stop asks Connect to stop a connector: its tasks are stopped and freed, its configuration is
// kept (KIP-875). Connect answers 204, also for a connector that is stopped already.
func (c *Client) Stop(ctx context.Context, name string) error {
	return c.write(ctx, http.MethodPut, "/connectors/"+segment(name)+"/stop", nil, nil)
}

// SourceOffsets reads the offsets of a connector, as it keeps them (Connect 3.5 and later).
func (c *Client) SourceOffsets(ctx context.Context, name string) ([]Offset, error) {
	var raw struct {
		Offsets []Offset `json:"offsets"`
	}
	if err := c.get(ctx, "/connectors/"+segment(name)+"/offsets", &raw); err != nil {
		return nil, err
	}
	return raw.Offsets, nil
}

// AlterOffsets changes the offsets of a stopped connector (Connect 3.6 and later). Connect refuses
// (400) a connector that is not stopped.
func (c *Client) AlterOffsets(ctx context.Context, name string, offsets []Offset) (Outcome, error) {
	body, err := json.Marshal(struct {
		Offsets []Offset `json:"offsets"`
	}{offsets})
	if err != nil {
		return Outcome{}, err
	}
	data, err := c.writeRead(ctx, http.MethodPatch, "/connectors/"+segment(name)+"/offsets", body, nil)
	return outcomeOf(data, err)
}

// ResetOffsets erases the offsets of a stopped connector (Connect 3.6 and later).
func (c *Client) ResetOffsets(ctx context.Context, name string) (Outcome, error) {
	data, err := c.writeRead(ctx, http.MethodDelete, "/connectors/"+segment(name)+"/offsets", nil, nil)
	return outcomeOf(data, err)
}

func outcomeOf(data []byte, err error) (Outcome, error) {
	if err != nil {
		return Outcome{}, err
	}
	var body struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(data, &body)
	msg := hideIn(body.Message, nil)
	return Outcome{FrameworkOnly: strings.Contains(strings.ToLower(msg), "framework"), Message: msg}, nil
}

// Unsupported says that this Connect does not have the route (a 405, or a 404 whose message does
// not speak of a connector: the one for a connector that does not exist names it, "Unknown connector
// x" or "Connector x not found", and the one for a route that does not exist says "HTTP 404 Not
// Found"). A cluster older than KIP-875 answers so for /stop and /offsets.
func Unsupported(err error) bool {
	var e *Error
	if !errors.As(err, &e) {
		return false
	}
	switch e.Status {
	case http.StatusMethodNotAllowed:
		return true
	case http.StatusNotFound:
		return !strings.Contains(strings.ToLower(e.Message), "connector")
	}
	return false
}
