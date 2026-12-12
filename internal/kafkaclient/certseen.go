package kafkaclient

import (
	"crypto/tls"
	"crypto/x509"
	"sync"
)

// handshakeSeen is told of every TLS handshake that a dialer completed: the address dialed, the state of
// the connection and the authorities of its configuration.
type handshakeSeen func(addr string, cs tls.ConnectionState, roots *x509.CertPool)

// CertSeen is told of the certificate of a chain that ends first, in the chain a server showed in an
// ordinary handshake (the clients of the cluster, not a probe) that the authorities of the configuration
// verified. addr is the address dialed, as host:port.
type CertSeen func(addr string, e CertExpiry)

var certWatch struct {
	mu sync.RWMutex
	by map[string]*watcher // by cluster ID
}

type watcher struct{ f CertSeen }

// WatchCerts has f told of the certificate that ends first in the chain of every handshake that the
// connections of the cluster id (its client, its stream of offsets, the reading of its controllers) complete.
// It gives the function that ends the watch. One watch per cluster: a second one replaces the first. A
// cluster without a watch pays one lookup per handshake.
func WatchCerts(id string, f CertSeen) (stop func()) {
	w := &watcher{f: f}
	certWatch.mu.Lock()
	if certWatch.by == nil {
		certWatch.by = map[string]*watcher{}
	}
	certWatch.by[id] = w
	certWatch.mu.Unlock()
	return func() {
		certWatch.mu.Lock()
		defer certWatch.mu.Unlock()
		if certWatch.by[id] == w {
			delete(certWatch.by, id)
		}
	}
}

// seenFor is the handshakeSeen of the connections of cluster id: it looks the watch up when a handshake ends,
// since the client is made before the collection that watches.
func seenFor(id string) handshakeSeen {
	return func(addr string, cs tls.ConnectionState, roots *x509.CertPool) {
		certWatch.mu.RLock()
		w := certWatch.by[id]
		certWatch.mu.RUnlock()
		if w == nil {
			return
		}
		if e, ok := Expiry(VerifiedChain(cs, roots)); ok {
			w.f(addr, e)
		}
	}
}
