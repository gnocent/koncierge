package connect

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
)

// Logger is a logger of a worker and its level, as /admin/loggers says it.
type Logger struct {
	Name  string `json:"name"`
	Level string `json:"level"`
}

// Loggers reads the loggers of one worker (the first address that answers), by name. Connect 3.9 lists the loggers that were set
// explicitly, 4.x all of them at their effective level: the lists of two workers may differ.
func (c *Client) Loggers(ctx context.Context) ([]Logger, error) {
	var raw map[string]struct {
		Level string `json:"level"`
	}
	if err := c.get(ctx, "/admin/loggers", &raw); err != nil {
		return nil, err
	}
	out := make([]Logger, 0, len(raw))
	for n, l := range raw {
		out = append(out, Logger{Name: n, Level: l.Level})
	}
	slices.SortFunc(out, func(a, b Logger) int {
		switch {
		case a.Name < b.Name:
			return -1
		case a.Name > b.Name:
			return 1
		}
		return 0
	})
	return out, nil
}

// SetLogger sets the level of a logger and of its descendants on every worker of the cluster (scope=cluster, the only scope sent:
// without it, or with another, only the worker that is asked changes). Like every write it is sent once; a refusal (an invalid level
// is a 404 with its message) is an *Error, an answer that did not come an Error with Unknown.
func (c *Client) SetLogger(ctx context.Context, logger, level string) error {
	body, _ := json.Marshal(map[string]string{"level": level})
	return c.write(ctx, http.MethodPut, "/admin/loggers/"+url.PathEscape(logger)+"?scope=cluster", body, nil)
}
