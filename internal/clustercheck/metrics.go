package clustercheck

import (
	"context"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/config"
	"koncierge/internal/promtext"
	"koncierge/internal/restclient"
)

// States of the agent of a broker.
const (
	AgentOK          = "ok"
	AgentHTTPError   = "http_error"
	AgentUnreachable = "unreachable"
	AgentNoMetrics   = "no_metrics"
)

// agentTimeout is the delay given to the agent of each broker.
const agentTimeout = 5 * time.Second

// AgentLine is what the agent of one broker answered.
type AgentLine struct {
	ID      int32  `json:"id"`
	Address string `json:"address"` // the URL read, without credentials
	State   string `json:"state"`
	Cause   string `json:"cause,omitempty"`
	Metrics int    `json:"metrics,omitempty"` // entries the answer held (series, or reads answered)
}

// Metrics reads once the agent (jmx_exporter or Jolokia, by cfg.Metrics.Source) of each broker that
// answered, all at once, 5 s at most for each. It reads the same way the collection does (the
// readers of brokermetrics), but never waits for a whole topology as collector.Probe does. The lines
// come in the order of brokers, those that were not joined left out. Nil when the cluster has no
// metrics section.
func Metrics(ctx context.Context, cfg config.Cluster, brokers []BrokerLine) []AgentLine {
	m := cfg.Metrics
	if m == nil {
		return nil
	}
	var rd brokermetrics.Reader
	if m.Source == config.MetricsJolokia {
		rd = brokermetrics.NewJolokia(brokermetrics.Options{})
	} else {
		rd = brokermetrics.NewPrometheus(brokermetrics.Options{})
	}
	if c, ok := rd.(interface{ Close() }); ok {
		defer c.Close()
	}
	tls, tlsErr := restclient.NewTLSSource("metrics", m.TLS)
	password := m.Password
	if password == "" && m.PasswordFile != "" {
		if b, err := os.ReadFile(m.PasswordFile); err == nil {
			password = strings.TrimRight(string(b), "\r\n")
		}
	}

	var joined []BrokerLine
	for _, b := range brokers {
		if b.State == BrokerOK {
			joined = append(joined, b)
		}
	}
	out := make([]AgentLine, len(joined))
	var wg sync.WaitGroup
	for i, b := range joined {
		wg.Add(1)
		go func() {
			defer wg.Done()
			host, portStr, _ := net.SplitHostPort(b.Address)
			port := m.Port
			if over, ok := m.Brokers[b.ID]; ok {
				host, portStr, _ = net.SplitHostPort(over)
				port, _ = strconv.Atoi(portStr)
			}
			ep := promtext.Endpoint{Scheme: m.Scheme, Host: host, Port: port, Path: m.Path,
				Username: m.Username, Password: password, TLS: tls.Config(), Timeout: agentTimeout}
			line := AgentLine{ID: b.ID, Address: ep.URL()}
			if tlsErr != nil {
				line.State, line.Cause = AgentUnreachable, tlsErr.Error()
				out[i] = line
				return
			}
			rctx, cancel := context.WithTimeout(ctx, agentTimeout)
			defer cancel()
			s, err := rd.Read(rctx, ep)
			var se *promtext.StatusError
			switch {
			case err == nil:
				line.State, line.Metrics = AgentOK, s.Diag.Entries
			case errors.As(err, &se):
				line.State, line.Cause = AgentHTTPError, "HTTP "+strconv.Itoa(se.Code)
			case errors.Is(err, brokermetrics.ErrNoMetric):
				line.State, line.Cause = AgentNoMetrics, err.Error()
			default:
				line.State, line.Cause = AgentUnreachable, err.Error()
			}
			out[i] = line
		}()
	}
	wg.Wait()
	return out
}
