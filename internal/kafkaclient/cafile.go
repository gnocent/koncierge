package kafkaclient

import (
	"crypto/tls"
	"crypto/x509"
	"log/slog"
	"runtime"
	"sync"
	"sync/atomic"
	"weak"
)

// CAReloader gives the authorities that judge the servers of a connection, and reads their file again
// when it changes on disk (a rotation of the authority dropped by the operator), so that the
// connections made after the change are judged by the new ones without a restart. It is the sibling of
// CertReloader for the authorities, with the same rule: the file counts as changed when its modification
// date or its size is not the one of the last successful load; a file that cannot be read, or that holds
// no authority (a write in progress, an empty file), leaves the previous pool in place, is logged once
// for that state of the file, and is tried again at the next call.
//
// A connection that is open asks nothing: TLS does not judge it again. Only the next handshake does.
type CAReloader struct {
	what string // for the log: "kafka authorities"
	file string
	load func() (*x509.CertPool, error)

	mu     sync.Mutex
	pool   *x509.CertPool
	loaded string // state of the file at the last successful load
	warned string // state of the file already logged as unreadable

	loads atomic.Int64 // number of loads, the first one included
}

// NewCAReloader loads the authorities once, which is a configuration error when it fails, and keeps
// load for the rotations.
func NewCAReloader(what, file string, load func() (*x509.CertPool, error)) (*CAReloader, error) {
	r := &CAReloader{what: what, file: file, load: load}
	state := filesState([]string{file})
	pool, err := load()
	if err != nil {
		return nil, err
	}
	r.loads.Add(1)
	r.pool, r.loaded = pool, state
	return r, nil
}

// Pool gives the authorities to judge a new connection with, after reading the file again if it changed.
// It never fails: with no usable new file, the previous pool is given.
func (r *CAReloader) Pool() *x509.CertPool {
	r.mu.Lock()
	defer r.mu.Unlock()
	state := filesState([]string{r.file})
	if state == r.loaded {
		return r.pool
	}
	pool, err := r.load()
	if err != nil {
		if state != r.warned {
			r.warned = state
			slog.Warn(r.what+": the file changed but cannot be loaded, the previous authorities stay in use", "file", r.file, "error", err)
		}
		return r.pool
	}
	r.loads.Add(1)
	r.pool, r.loaded, r.warned = pool, state, ""
	slog.Info(r.what+": reloaded", "file", r.file)
	return r.pool
}

// Current gives the pool of the last load, without looking at the file: what a verification that goes
// with a handshake already begun needs.
func (r *CAReloader) Current() *x509.CertPool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pool
}

// Loads says how many times the file was loaded, the first time included.
func (r *CAReloader) Loads() int { return int(r.loads.Load()) }

// reloaders tell the handshakes of a configuration where to find its current authorities: the
// *tls.Config of a cluster is built once and cloned at each handshake, and a clone carries no hook for
// its RootCAs. The key is weak, so that a configuration that nobody holds anymore takes its entry away.
var reloaders sync.Map // weak.Pointer[tls.Config] -> *CAReloader

// watchAuthorities has the handshakes of tc judged by the current authorities of r.
func watchAuthorities(tc *tls.Config, r *CAReloader) {
	k := weak.Make(tc)
	reloaders.Store(k, r)
	runtime.AddCleanup(tc, func(k weak.Pointer[tls.Config]) { reloaders.Delete(k) }, k)
}

// cloneForHandshake is tc.Clone() with the authorities of the moment, which the standard verification of
// Go then uses, the host name included.
func cloneForHandshake(tc *tls.Config) *tls.Config {
	cfg := tc.Clone()
	if r, ok := reloaders.Load(weak.Make(tc)); ok {
		cfg.RootCAs = r.(*CAReloader).Pool()
	}
	return cfg
}
