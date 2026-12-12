package clusters

import (
	"context"
	"errors"
	"sync"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/registry"
)

// The probe of the Schema Registry. Nothing kept its state until now: it was read when a screen asked. The home screen
// shows a pastille and a problem for it, so a light request, once a minute, tells whether it answers and whether it is
// usable: the list of the subjects (GET /subjects), which is what Koncierge asks first of a registry in every screen. It is
// the only thing of the lot that reaches out, and it reaches a registry, not a cluster. A client that could not be built
// (a CA file, a certificate) cannot ask: that is said at once, with the cause.

// probeEvery is the pace of the probe.
const probeEvery = time.Minute

// The states of the registry of a cluster, as the home screen tells them.
const (
	RegistryOK          = "ok"
	RegistryUnreachable = "unreachable" // no address answered
	RegistryUnusable    = "unusable"    // it answered, with an error that is not the absence of the route
	RegistryUnread      = "unread"      // the probe has not run yet
	RegistryNotStarted  = "not_started" // the client could not be built: Detail says why
)

// registryProbe is the last answer of the probe.
type registryProbe struct {
	mu     sync.Mutex
	tried  bool
	ok     bool
	status int    // the HTTP code of the failure; 0: nothing answered
	detail string // what the system says
	since  int64  // when it first failed, in ms of the clock of the cluster; 0 while it answers
}

// FleetRegistry is the pastille of the registry.
type FleetRegistry struct {
	State string `json:"state"`
	// Status is the HTTP code of an unusable registry.
	Status int `json:"status,omitempty"`
	// Detail is, for a registry that is not started, why its client could not be built.
	Detail string `json:"detail,omitempty"`
}

// probeRegistry asks the registry once and keeps what it said: the list of its subjects, which any registry answers. It
// gives the error back, so that the pass of the collection (schema_state.go) is not made against a registry that is down.
func (c *Cluster) probeRegistry(ctx context.Context) error {
	if c.schemas == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := c.schemas.Subjects(ctx)
	now := c.clk.Now().UnixMilli()
	p := &c.probe
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tried, p.ok, p.status, p.detail = true, err == nil, 0, ""
	if err == nil {
		p.since = 0
		return nil
	}
	var re *registry.Error
	if errors.As(err, &re) {
		p.status = re.Status
	}
	p.detail = cut(err.Error(), 300)
	if p.since == 0 {
		p.since = now
	}
	return err
}

// registryState is what the probe last said; nil when the cluster declares no registry.
func (c *Cluster) registryState() *FleetRegistry {
	if c.Cfg.SchemaRegistry == nil {
		return nil
	}
	if c.schemasErr != nil {
		return &FleetRegistry{State: RegistryNotStarted, Detail: cut(c.schemasErr.Error(), 300)}
	}
	p := &c.probe
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case !p.tried:
		return &FleetRegistry{State: RegistryUnread}
	case p.ok:
		return &FleetRegistry{State: RegistryOK}
	case p.status > 0:
		return &FleetRegistry{State: RegistryUnusable, Status: p.status}
	}
	return &FleetRegistry{State: RegistryUnreachable}
}

// registryIssue is the problem of a registry that the last probe found failing.
func (c *Cluster) registryIssue() []diag.Issue {
	if c.Cfg.SchemaRegistry != nil && c.schemasErr != nil {
		return []diag.Issue{diag.RegistryNotStartedIssue(cut(c.schemasErr.Error(), 300))}
	}
	p := &c.probe
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.tried || p.ok {
		return nil
	}
	return []diag.Issue{diag.RegistryUnreachableIssue(p.status, p.detail, p.since)}
}

// followRegistry probes the registry of a cluster now, then every probeEvery or when a record of its topic waits for a
// reading of its subject (at most every schemaWake), until ctx ends. Once a pass has gone through, it has the topic of the
// registry read (schema_history.go).
func (r *Registry) followRegistry(ctx context.Context, c *Cluster) {
	var wg sync.WaitGroup
	defer wg.Wait()
	if c.schemas != nil {
		// What the last reading left in the base is what the screens draw from at once: a registry that is down at the start
		// of Koncierge shows its last reading, with the date it stopped answering, not an error.
		c.loadSchemaStates(ctx)
	}
	for {
		func() {
			defer func() {
				if p := recover(); p != nil {
					r.log.Error("registry: the probe broke", "cluster", c.Cfg.ID, "panic", p)
				}
			}()
			if err := c.probeRegistry(ctx); err != nil {
				c.failSchemaPass(ctx, err)
			} else {
				c.schemaPass(ctx)
			}
			c.schemaSt.mu.Lock()
			read := c.schemaSt.readMs != 0
			c.schemaSt.mu.Unlock()
			if read {
				r.startSchemaReader(ctx, c, &wg)
			}
		}()
		select {
		case <-ctx.Done():
			return
		case <-r.clk.After(probeEvery):
		case <-c.schemaSt.woken():
			select {
			case <-ctx.Done():
				return
			case <-r.clk.After(schemaWake):
			}
		}
	}
}
