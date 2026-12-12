package collector

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"maps"
	"net"
	"os"
	"slices"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// The kinds of source of a certificate.
const (
	CertBroker     = "broker"
	CertController = "controller"
	CertRegistry   = "registry"
	CertConnect    = "connect"
	CertAgent      = "agent"
	// CertClient and CertAuthority are the files of the configuration: the certificate (or keystore) that
	// Koncierge presents, and the authorities (or truststore) it trusts. CertState.For says what they serve.
	CertClient    = "client"
	CertAuthority = "authority"
)

// What each read of the certificates does: its rhythm, the delay of a probe and how many go at once.
// Variables so that the tests can shorten them.
var (
	certsEvery        = time.Hour
	certProbeTimeout  = 5 * time.Second
	certProbeParallel = 8
	// certNoteEvery is how rarely the same service address is noted from its ordinary answers.
	certNoteEvery = time.Minute
)

// CertState is what the last reading of one source showed: the certificate of the source that ends first.
type CertState struct {
	// Target is the address (host:port) probed or dialed, or the path of the file.
	Target string
	// Kind says what the source is (the Cert constants).
	Kind string
	// For says what a file serves: cluster, controller, registry, connect:<name>, agent:brokers or
	// agent:hosts; empty for an address.
	For string
	// Subject and Role name the certificate that ends first, in the chain or in the file.
	Subject  string
	Role     string
	NotAfter time.Time
	// ReadAt is when the source was last read.
	ReadAt time.Time
	// Verified says that the chain was verified by the authorities of the configuration: only an
	// address read in a handshake says it; false for a file.
	Verified bool
	// Soft says that the end is a guess that may weigh on nothing: a file of authorities read while
	// no server of what it serves has been read, so that none can say which of its authorities are
	// used. It is a warning at most, never a severe problem.
	Soft bool

	// cert is the certificate of the chain that ends first, top the last one of the chain (what the
	// chain stands on): they tell the same certificate seen by two addresses, and the authorities
	// that serve.
	cert, top *x509.Certificate
}

type certKey struct{ kind, target, forWhat string }

type certEntry struct {
	CertState
	// missed counts the readings that found the broker out of the topology.
	missed int
	// file holds every certificate of a file of authorities: the file is judged by those that serve.
	file []kafkaclient.CertExpiry
}

// certWatch is the state of the certificates of a cluster, in memory, under its own lock.
type certWatch struct {
	mu      sync.Mutex
	entries map[certKey]*certEntry
	// noted is when each service address was last noted from an ordinary answer.
	noted map[certKey]time.Time
	// stamps is the state of each file at its last good reading.
	stamps map[certKey]fileStamp
	// fileReads counts the readings of a file of the configuration (a test proves that nothing is read while
	// the files do not change).
	fileReads atomic.Int64
	// simulated gives the ends of a simulated cluster, which has no TLS to read; nil for a real one.
	simulated func() []CertState
	// attempted holds the broker addresses that a probe went to since the last full reading: a
	// broker of the topology that is not in it is probed at once, not at the next hour.
	attempted map[string]bool
	// kick wakes the loop of the readings; nil while it does not run. again says that the wake asks for a full reading
	// (the end of the state of the cluster change), not only for the brokers that no probe went to.
	kick  chan struct{}
	again bool
	// warned holds the reasons already said in the log, once each.
	warned map[string]bool
	// betweenCheckAndNote is a test seam: called by noteHandshake between the check of the generation and the note, so
	// that a test makes a transition happen there; nil in production.
	betweenCheckAndNote func()
}

// put keeps what a source showed, in place of its last reading.
func (w *certWatch) put(s CertState, fresh bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.entries == nil {
		w.entries = map[certKey]*certEntry{}
	}
	k := certKey{s.Kind, s.Target, s.For}
	if e := w.entries[k]; e != nil {
		e.CertState = s
		if fresh {
			e.missed = 0
		}
		return
	}
	w.entries[k] = &certEntry{CertState: s}
}

// putFile keeps what a file of authorities showed: every certificate it holds, which CertExpiries
// judges by those that serve.
func (w *certWatch) putFile(s CertState, file []kafkaclient.CertExpiry) {
	w.put(s, true)
	w.mu.Lock()
	w.entries[certKey{s.Kind, s.Target, s.For}].file = file
	w.mu.Unlock()
}

// atAddress says that a source is read at an address of the cluster, which the state of the cluster change makes the
// address of another one: the brokers and the controllers, and the agents of the machines. The files of the configuration
// and the services (registry, Connect) have addresses of their own, that the cluster does not move.
func atAddress(k certKey) bool {
	return k.kind == CertBroker || k.kind == CertController || k.kind == CertAgent
}

// restart makes what was read at the addresses of the cluster start over, as at the start of the collection, when the
// state of the cluster change ends: their last readings (which nothing guarantees were the cluster's: a handshake may have
// been noted in the window before the change was known), the dates of their last notes, and the memory of the probes that
// went out. The files and the services are left: no reading of an address of the cluster made them.
func (w *certWatch) restart() {
	w.mu.Lock()
	defer w.mu.Unlock()
	maps.DeleteFunc(w.entries, func(k certKey, _ *certEntry) bool { return atAddress(k) })
	maps.DeleteFunc(w.noted, func(k certKey, _ time.Time) bool { return atAddress(k) })
	w.attempted = nil
}

// dropSince forgets the readings of the addresses of the cluster noted after t, and the dates of their notes after t: what
// a connection may have noted of another cluster since the last verdict that said it was the first.
func (w *certWatch) dropSince(t time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	maps.DeleteFunc(w.entries, func(k certKey, e *certEntry) bool { return atAddress(k) && e.ReadAt.After(t) })
	maps.DeleteFunc(w.noted, func(k certKey, at time.Time) bool { return atAddress(k) && at.After(t) })
}

// serverFor is what an address of a kind gives its chain to: the authorities of the file that
// serve it have this For.
func serverFor(s CertState) string {
	switch s.Kind {
	case CertBroker:
		return "cluster"
	case CertController:
		return "controller"
	}
	return s.For
}

// prune removes the brokers that a second reading in a row finds out of the topology: present holds the
// addresses the reading looked at.
func (w *certWatch) prune(present map[string]bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for k, e := range w.entries {
		if k.kind != CertBroker {
			continue
		}
		if present[k.target] {
			e.missed = 0
		} else if e.missed++; e.missed > 1 {
			delete(w.entries, k)
		}
	}
}

// SetSimCerts gives a simulated cluster the ends of its certificates: it has no TLS to read, so they come
// from its spec, as a reading would give them, and CertExpiries gives them with the others.
func (c *Cluster) SetSimCerts(f func() []CertState) {
	c.certs.mu.Lock()
	c.certs.simulated = f
	c.certs.mu.Unlock()
}

// CertExpiries gives the certificates the cluster is known by, the one that ends first at the head. Empty
// for a cluster without TLS and before the first reading; a simulated one gives those of its spec.
//
// A file of authorities is judged by the authorities that serve: those that a chain read from a server of what
// the file serves stands on. One that signs no chain that was read is not a problem, whatever its end (a
// rotation keeps the old root in the file, a bundle of the system holds expired ones). While no server was
// read, nothing says which serve, and the file is judged on its nearest end, as a warning at most (Soft).
// A bootstrap address that no broker announces and that shows the certificate of an announced broker (a virtual
// address, a balancer) is that broker's certificate, not one more.
func (c *Cluster) CertExpiries() []CertState {
	announced := c.announcedBrokers()
	c.certs.mu.Lock()
	tops := map[string][]*x509.Certificate{}
	byCert := map[[2]string]bool{} // the certificate that the announced brokers show
	for k, e := range c.certs.entries {
		if e.top != nil && k.kind != CertAuthority && k.kind != CertClient {
			f := serverFor(e.CertState)
			if !slices.ContainsFunc(tops[f], e.top.Equal) { // the brokers share a few
				tops[f] = append(tops[f], e.top)
			}
		}
		if k.kind == CertBroker && e.cert != nil && (announced == nil || announced[k.target]) {
			byCert[sameCert(e.CertState)] = true
		}
	}
	out := make([]CertState, 0, len(c.certs.entries))
	for k, e := range c.certs.entries {
		s := e.CertState
		switch {
		case k.kind == CertBroker && announced != nil && !announced[k.target] && slices.Contains(c.cfg.Bootstrap, k.target) && s.cert != nil && byCert[sameCert(s)]:
			continue
		case k.kind == CertAuthority && e.file != nil:
			if len(tops[s.For]) == 0 {
				s.Soft = true
				break
			}
			served := kafkaclient.Serving(e.file, tops[s.For])
			if len(served) == 0 {
				continue
			}
			s.Subject, s.Role, s.NotAfter = served[0].Subject, served[0].Role, served[0].NotAfter
		}
		out = append(out, s)
	}
	if c.certs.simulated != nil {
		out = append(out, c.certs.simulated()...)
	}
	c.certs.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if !a.NotAfter.Equal(b.NotAfter) {
			return a.NotAfter.Before(b.NotAfter)
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.Target < b.Target
	})
	return out
}

// sameCert is what tells that two addresses show the same certificate: the one of their chain that ends
// first, and its end.
func sameCert(s CertState) [2]string {
	return [2]string{string(s.cert.Raw), s.NotAfter.UTC().String()}
}

// announcedBrokers are the addresses that the brokers of the last topology announce; nil while there is none.
func (c *Cluster) announcedBrokers() map[string]bool {
	topo := c.Latest().Topology
	if topo == nil {
		return nil
	}
	out := make(map[string]bool, len(topo.Brokers))
	for _, b := range topo.Brokers {
		out[net.JoinHostPort(b.Host, strconv.Itoa(int(b.Port)))] = true
	}
	return out
}

// startCerts begins to read the certificates of the cluster, at once and then every certsEvery, and gives the
// function that waits for the end of the loop (which ends with ctx). It starts nothing for a simulated cluster
// and for one that has no TLS to read. It does not wait for the first topology: the first reading goes to the
// bootstrap addresses, and the brokers that the topology then shows are read as soon as it does (kickCerts),
// not at the next hour; a broker already read is not probed again before its hour.
func (c *Cluster) startCerts(ctx context.Context) (wait func()) {
	if !c.readsCerts() {
		return func() {}
	}
	stop := kafkaclient.WatchCerts(c.cfg.ID, c.noteHandshake)
	kick := make(chan struct{}, 1)
	c.certs.mu.Lock()
	c.certs.kick = kick
	c.certs.mu.Unlock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer stop()
		c.guard(ctx, c.readCerts)
		for {
			select {
			case <-ctx.Done():
				return
			case <-kick:
				if c.certs.takeAgain() {
					c.guard(ctx, c.readCerts)
				} else {
					c.guard(ctx, c.readNewBrokers)
				}
			case <-c.clk.After(certsEvery):
				c.guard(ctx, c.readCerts)
			}
		}
	}()
	return func() { <-done }
}

// takeAgain says whether the wake of the loop asks for a full reading, and clears the request.
func (w *certWatch) takeAgain() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	again := w.again
	w.again = false
	return again
}

// kickAllCerts has the loop read every source again, now: the end of the state of the cluster change emptied what was
// read at the addresses of the cluster (certWatch.restart), and the next hour is too far. Nothing without the loop.
func (c *Cluster) kickAllCerts() {
	c.certs.mu.Lock()
	defer c.certs.mu.Unlock()
	if c.certs.kick == nil {
		return
	}
	c.certs.again = true
	select {
	case c.certs.kick <- struct{}{}:
	default:
	}
}

// kickCerts has the loop of the certificates read the brokers of the topology that no probe went to yet:
// the topology shows them when it is read, and the first reading, made before it, went to the bootstrap
// addresses only. It costs a comparison when nothing is new.
func (c *Cluster) kickCerts(topo *source.Topology) {
	if !c.cfg.TLS.Enabled || topo == nil {
		return
	}
	c.certs.mu.Lock()
	defer c.certs.mu.Unlock()
	if c.certs.kick == nil {
		return
	}
	for _, b := range topo.Brokers {
		if !c.certs.attempted[net.JoinHostPort(b.Host, strconv.Itoa(int(b.Port)))] {
			select {
			case c.certs.kick <- struct{}{}:
			default:
			}
			return
		}
	}
}

// readsCerts says whether the configuration has a certificate to read: Kafka in TLS, the controllers in
// TLS, or files of the ecosystem.
func (c *Cluster) readsCerts() bool {
	if c.cfg.Sim != "" {
		return false
	}
	return c.cfg.TLS.Enabled || c.cfg.Controller != nil && c.cfg.Controller.TLS.Enabled || len(c.certFiles()) > 0
}

// noteHandshake keeps the chain that an ordinary connection saw, for the case where the probe is refused.
func (c *Cluster) noteHandshake(addr string, e kafkaclient.CertExpiry) {
	since := c.lastSame()
	gen, changed := c.begin()
	if changed { // the connection is to the other cluster
		return
	}
	if f := c.certs.betweenCheckAndNote; f != nil {
		f()
	}
	kind := CertBroker
	if k := c.cfg.Controller; k != nil {
		for _, a := range k.Addresses {
			if a == addr {
				kind = CertController
			}
		}
	}
	c.certs.put(CertState{Target: addr, Kind: kind, Subject: e.Subject, Role: e.Role, NotAfter: e.NotAfter, ReadAt: c.clk.Now(), Verified: true,
		cert: e.Cert, top: e.Top}, false)
	if !c.current(gen) { // a transition came between the check and the note: the entry forgot what it found, as it does
		c.certs.dropSince(since)
	}
}

// readCerts reads every source once: the brokers and the controllers by a handshake, the files of the
// configuration. An error is for the debug log; a source that does not answer keeps its last reading.
func (c *Cluster) readCerts(ctx context.Context) { c.readCertSources(ctx, true) }

// readNewBrokers probes the brokers of the topology that no probe went to yet, and nothing else.
func (c *Cluster) readNewBrokers(ctx context.Context) { c.readCertSources(ctx, false) }

// probeTLS is the TLS configuration of a probe. A client certificate that cannot be read just now (its file
// is being written) is no reason to probe nothing for an hour: the probe reads the chain of the server
// whether or not it presents one, so it goes without. The reason is written once.
func (c *Cluster) probeTLS(what string, t config.TLS) *tls.Config {
	tc, err := kafkaclient.TLSConfig(t)
	if err == nil {
		return tc
	}
	c.warnOnce("certificates: tls of the "+what+": "+err.Error(), "certificates: the TLS settings cannot be read, the probes go without the client certificate", what, err)
	if t.CertFile == "" && t.KeystoreFile == "" {
		return nil
	}
	t.CertFile, t.KeyFile, t.KeystoreFile = "", "", ""
	if tc, err = kafkaclient.TLSConfig(t); err != nil {
		return nil
	}
	return tc
}

// warnOnce writes a warning the first time its reason (the key) comes.
func (c *Cluster) warnOnce(key, msg, what string, err error) {
	c.certs.mu.Lock()
	seen := c.certs.warned[key]
	if c.certs.warned == nil {
		c.certs.warned = map[string]bool{}
	}
	c.certs.warned[key] = true
	c.certs.mu.Unlock()
	if !seen {
		c.log.Warn(msg, "what", what, "err", err)
	}
}

// readCertSources reads the sources, then keeps what it read. The same rule as for the other readings: nothing is kept
// before the id is confirmed after the reading, which admitReading asks, and admits an id that cannot be read (the
// reading of a certificate must not depend on a Kafka that is mute, which an expired certificate makes so). While the state
// of the cluster change lasts nothing is read, files included (the cycle that follows its end reads everything).
func (c *Cluster) readCertSources(ctx context.Context, full bool) {
	gen, changed := c.begin()
	if changed {
		return
	}
	type probe struct {
		addr, kind string
		tc         *tls.Config
	}
	var probes []probe
	present := map[string]bool{}
	if c.cfg.TLS.Enabled {
		if tc := c.probeTLS("cluster", c.cfg.TLS); tc != nil {
			addrs := c.brokerAddrs()
			c.certs.mu.Lock()
			if c.certs.attempted == nil || full {
				c.certs.attempted = map[string]bool{}
			}
			for _, a := range addrs {
				present[a] = true
				if full || !c.certs.attempted[a] {
					probes = append(probes, probe{a, CertBroker, tc})
				}
				c.certs.attempted[a] = true
			}
			c.certs.mu.Unlock()
		}
	}
	if k := c.cfg.Controller; k != nil && k.TLS.Enabled && full {
		if tc := c.probeTLS("controllers", k.TLS); tc != nil {
			for _, a := range k.Addresses {
				probes = append(probes, probe{a, CertController, tc})
			}
		}
	}
	var wg sync.WaitGroup
	var gotMu sync.Mutex
	var got []CertState
	sem := make(chan struct{}, certProbeParallel)
	for _, p := range probes {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			r, err := kafkaclient.ProbeCert(ctx, p.addr, p.tc, certProbeTimeout)
			if err != nil {
				if ctx.Err() == nil {
					c.log.Debug("certificates: probe", "target", p.addr, "err", err)
				}
				return
			}
			s := CertState{Target: p.addr, Kind: p.kind, Subject: r.Nearest.Subject, Role: r.Nearest.Role,
				NotAfter: r.Nearest.NotAfter, ReadAt: c.clk.Now(), Verified: r.Verified, cert: r.Nearest.Cert, top: r.Nearest.Top}
			gotMu.Lock()
			got = append(got, s)
			gotMu.Unlock()
		}()
	}
	wg.Wait()
	if !c.current(gen) || len(got) > 0 && !c.admitReading(ctx, gen) {
		return
	}
	for _, s := range got {
		c.certs.put(s, true)
	}
	if !full {
		return
	}
	if c.cfg.TLS.Enabled {
		c.certs.prune(present)
	}
	c.readCertFiles(ctx, false)
}

// fileStamp is what a stat says of a file: its date of modification and its size.
type fileStamp struct {
	mod  time.Time
	size int64
}

// readCertFiles reads the files of the configuration that hold a certificate. With changedOnly, it
// stats each one and reads only those whose date or size is not the one of their last good reading:
// a file renewed on disk shows its new end at the next cycle of the topology, and nothing is read while
// the files stay as they are. A file that cannot be read (or stat) keeps its last reading, and is
// tried again at the next cycle since its stamp is not kept.
func (c *Cluster) readCertFiles(ctx context.Context, changedOnly bool) {
	for _, f := range c.certFiles() {
		if ctx.Err() != nil {
			return
		}
		k := certKey{f.kind, f.path, f.forWhat}
		var stamp fileStamp
		st, statErr := os.Stat(f.path)
		if statErr == nil {
			stamp = fileStamp{st.ModTime(), st.Size()}
		}
		if changedOnly {
			c.certs.mu.Lock()
			last, seen := c.certs.stamps[k]
			c.certs.mu.Unlock()
			if statErr != nil || seen && last == stamp {
				continue
			}
		}
		c.certs.fileReads.Add(1)
		certs, err := kafkaclient.FileExpiry(f.path, f.password)
		if err != nil || len(certs) == 0 {
			c.log.Debug("certificates: file", "file", f.path, "err", err)
			continue
		}
		e := certs[0] // the one that ends first
		state := CertState{Target: f.path, Kind: f.kind, For: f.forWhat, Subject: e.Subject, Role: e.Role,
			NotAfter: e.NotAfter, ReadAt: c.clk.Now()}
		if f.kind == CertAuthority {
			c.certs.putFile(state, certs)
		} else {
			c.certs.put(state, true)
		}
		if statErr == nil { // taken before the reading: a change during it is read at the next cycle
			c.certs.mu.Lock()
			if c.certs.stamps == nil {
				c.certs.stamps = map[certKey]fileStamp{}
			}
			c.certs.stamps[k] = stamp
			c.certs.mu.Unlock()
		}
	}
}

// refreshCertFiles is the cheap turn of the files, made at each cycle of the topology: see readCertFiles.
func (c *Cluster) refreshCertFiles(ctx context.Context) {
	if c.readsCerts() && !c.clusterChanged() {
		c.readCertFiles(ctx, true)
	}
}

// brokerAddrs are the brokers of the last topology, as host:port, or the bootstrap addresses of the
// configuration while no topology has been read: with a certificate that is expired at the start there
// never is a first topology.
func (c *Cluster) brokerAddrs() []string {
	topo := c.Latest().Topology
	if topo == nil {
		return c.cfg.Bootstrap
	}
	out := make([]string, 0, len(topo.Brokers))
	for _, b := range topo.Brokers {
		out = append(out, net.JoinHostPort(b.Host, strconv.Itoa(int(b.Port))))
	}
	return out
}

type certFile struct {
	path, password, kind, forWhat string
}

// certFiles are the files of the configuration that hold a certificate: those of Kafka, of the
// controllers, and of the clients of the registry, of Connect and of the agents.
func (c *Cluster) certFiles() []certFile {
	var out []certFile
	add := func(forWhat string, t config.TLS) {
		if t.CertFile != "" {
			out = append(out, certFile{t.CertFile, "", CertClient, forWhat})
		} else if t.KeystoreFile != "" {
			out = append(out, certFile{t.KeystoreFile, t.KeystorePassword, CertClient, forWhat})
		}
		if t.CAFile != "" {
			out = append(out, certFile{t.CAFile, "", CertAuthority, forWhat})
		} else if t.TruststoreFile != "" {
			out = append(out, certFile{t.TruststoreFile, t.TruststorePassword, CertAuthority, forWhat})
		}
	}
	addClient := func(forWhat string, t config.ClientTLS) {
		if t.CertFile != "" {
			out = append(out, certFile{t.CertFile, "", CertClient, forWhat})
		}
		if t.CAFile != "" {
			out = append(out, certFile{t.CAFile, "", CertAuthority, forWhat})
		}
	}
	if c.cfg.TLS.Enabled {
		add("cluster", c.cfg.TLS)
	}
	if k := c.cfg.Controller; k != nil && k.TLS.Enabled {
		add("controller", k.TLS)
	}
	if sr := c.cfg.SchemaRegistry; sr != nil && !sr.Sim {
		addClient("registry", sr.TLS)
	}
	for _, cn := range c.cfg.Connect {
		if !cn.Sim {
			addClient("connect:"+cn.Name, cn.TLS)
		}
	}
	if m := c.cfg.Metrics; m != nil && !m.Sim {
		addClient("agent:brokers", m.TLS)
	}
	if !c.cfg.Hosts.Sim {
		addClient("agent:hosts", c.cfg.Hosts.TLS)
	}
	return out
}

// NoteServiceCert keeps what an https answer of the registry, of Connect or of an agent showed: kind says
// which (CertRegistry, CertConnect, CertAgent), forWhat names it (registry, connect:<name>, agent:brokers,
// agent:hosts), addr is the address as host:port. The chain, leaf first, is asked of the function only when
// the address is due: at most one note a minute for each, so that the readings of the service pay nothing.
// A chain that is not verified is not kept: nothing in the answer says when it ends for the cluster.
func (c *Cluster) NoteServiceCert(kind, forWhat, addr string, chain func() []*x509.Certificate) {
	k := certKey{kind, addr, forWhat}
	now := c.clk.Now()
	c.certs.mu.Lock()
	if last, ok := c.certs.noted[k]; ok && now.Sub(last) < certNoteEvery {
		c.certs.mu.Unlock()
		return
	}
	if c.certs.noted == nil {
		c.certs.noted = map[certKey]time.Time{}
	}
	c.certs.noted[k] = now
	c.certs.mu.Unlock()
	e, ok := kafkaclient.Expiry(chain())
	if !ok {
		return
	}
	c.certs.put(CertState{Target: addr, Kind: kind, For: forWhat, Subject: e.Subject, Role: e.Role,
		NotAfter: e.NotAfter, ReadAt: now, Verified: true, cert: e.Cert, top: e.Top}, true)
}

// agentCertSeen is the TLSSeen of an endpoint of an agent: it notes the chain that the answers of addr show,
// verified by roots (the authorities of the section, the system's when nil).
func (c *Cluster) agentCertSeen(forWhat, addr string, tc *tls.Config) func(*tls.ConnectionState) {
	var roots *x509.CertPool
	if tc != nil {
		roots = tc.RootCAs
	}
	return func(cs *tls.ConnectionState) {
		c.NoteServiceCert(CertAgent, forWhat, addr, func() []*x509.Certificate { return kafkaclient.VerifiedChain(*cs, roots) })
	}
}

// CertFile is a file of the configuration that holds a certificate, for what reads the configuration
// without a cluster running (koncierge check): Kind is CertClient or CertAuthority, For what it serves
// (cluster, controller, registry, connect:<name>, agent:brokers or agent:hosts).
type CertFile struct {
	Path, Password, Kind, For string
}

// ConfigCertFiles lists the certificate files of the configuration of a cluster, the ones the hourly reading
// reads: those of Kafka, of the controllers, and of the clients of the registry, of Connect and of the agents.
func ConfigCertFiles(cfg config.Cluster) []CertFile {
	var out []CertFile
	for _, f := range (&Cluster{cfg: cfg}).certFiles() {
		out = append(out, CertFile{f.path, f.password, f.kind, f.forWhat})
	}
	return out
}
