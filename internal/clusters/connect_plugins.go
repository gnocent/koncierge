package clusters

import (
	"context"
	"errors"
	"net/http"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/connect"
)

// What a form that creates a connector reads before any validation: the plugins of a Connect
// cluster and the settings of one. Reserved to the operators of a cluster open to actions, as
// the actions on Connect are. Nothing sent to Connect is a setting of a person, and nothing that
// comes back is a value: the settings are the plugin's definitions, the default of a secret masked.

// pluginsEvery is how often the plugins of a Connect cluster are read in the background: they change when a worker is installed, not
// when a connector fails.
const pluginsEvery = time.Hour

// pluginsBudget bounds the reading of the plugins in the background (a variable: a test shortens it).
var pluginsBudget = 5 * time.Second

// registerConnectPlugins registers the routes of the plugins, apart from /connect/..., where a connector may be named plugins.
func registerConnectPlugins(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/connect-plugins", api.OperatorAnywhere, h.connectPluginsCompare)
	s.Handle("GET /api/v1/clusters/{id}/connect-plugins/{connect}", api.Operator, h.connectPlugins)
	s.Handle("GET /api/v1/clusters/{id}/connect-plugins/{connect}/{class}/fields", api.Operator, h.connectPluginFields)
}

// readPlugins asks Connect for its plugins when the last reading is older than an hour. A reading that fails keeps what was known,
// with its date, and is tried again after five minutes (topicsEvery), not at each reading of 30 seconds.
func (c *Cluster) readPlugins(ctx context.Context, cc *connectCluster, next *connectReading) {
	if next.pluginsAt != 0 && next.at-next.pluginsAt < pluginsEvery.Milliseconds() {
		return
	}
	if next.pluginsTried != 0 && next.at-next.pluginsTried < topicsEvery.Milliseconds() {
		return
	}
	next.pluginsTried = next.at
	ctx, cancel := context.WithTimeout(ctx, pluginsBudget)
	defer cancel()
	if items, err := cc.client.Plugins(ctx); err == nil {
		next.plugins, next.pluginsAt = items, next.at
	}
}

// pluginsOut is the plugins that a Connect cluster can create.
type pluginsOut struct {
	Connect string           `json:"connect"`
	Items   []connect.Plugin `json:"items"`
}

// pluginFieldsOut is the settings of one plugin.
type pluginFieldsOut struct {
	Connect string           `json:"connect"`
	Plugin  string           `json:"plugin"`
	Items   []pluginFieldOut `json:"items"`
}

// pluginFieldOut is a setting of a plugin: its definition, never a value.
type pluginFieldOut struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
	Default  string `json:"default,omitempty"`
	Doc      string `json:"doc,omitempty"`
	Group    string `json:"group,omitempty"`
	// Secret says that the value of the setting is a secret: its type is PASSWORD, its name says so,
	// or the configuration of the cluster names it (secret_settings). The screen hides what it types.
	Secret bool `json:"secret"`
}

// connectWritable resolves the cluster and the Connect cluster of a route that prepares a write.
func (h *handlers) connectWritable(w http.ResponseWriter, r *http.Request) (*connectCluster, bool) {
	c, ok := h.ready(w, r)
	if !ok {
		return nil, false
	}
	if len(c.connects) == 0 {
		h.s.Fail(w, r, api.Error(http.StatusNotFound, "no_connect", "this cluster has no Kafka Connect"))
		return nil, false
	}
	cc := c.connectNamed(r.PathValue("connect"))
	if cc == nil {
		h.s.Fail(w, r, api.NotFound("unknown Kafka Connect cluster"))
		return nil, false
	}
	if cc.client == nil {
		h.s.Fail(w, r, api.Error(http.StatusBadGateway, "connect_unreachable", "Kafka Connect not started: "+cc.err.Error()))
		return nil, false
	}
	return cc, true
}

func (h *handlers) connectPlugins(w http.ResponseWriter, r *http.Request) {
	cc, ok := h.connectWritable(w, r)
	if !ok {
		return
	}
	items, err := cc.client.Plugins(r.Context())
	if err != nil {
		h.s.Fail(w, r, connectError(err))
		return
	}
	if items == nil {
		items = []connect.Plugin{}
	}
	api.WriteJSON(w, http.StatusOK, pluginsOut{Connect: cc.cfg.Name, Items: items})
}

func (h *handlers) connectPluginFields(w http.ResponseWriter, r *http.Request) {
	cc, ok := h.connectWritable(w, r)
	if !ok {
		return
	}
	class := r.PathValue("class")
	items, err := cc.client.Fields(r.Context(), class)
	if err != nil {
		var he *connect.Error
		if errors.As(err, &he) && he.Status == http.StatusBadRequest {
			h.s.Fail(w, r, api.NotFound("Kafka Connect has no plugin "+class))
			return
		}
		h.s.Fail(w, r, connectError(err))
		return
	}
	out := pluginFieldsOut{Connect: cc.cfg.Name, Plugin: class, Items: make([]pluginFieldOut, len(items))}
	for i, f := range items {
		out.Items[i] = pluginFieldOut{Name: f.Name, Type: f.Type, Required: f.Required, Default: f.Default, Doc: f.Doc, Group: f.Group, Secret: cc.client.IsSecret(f)}
	}
	api.WriteJSON(w, http.StatusOK, out)
}
