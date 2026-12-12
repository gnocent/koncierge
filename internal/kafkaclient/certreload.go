package kafkaclient

import (
	"crypto/tls"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
)

// CertReloader presents the client certificate of a connection and reads its files again when they
// change on disk (a renewed certificate dropped by the operator), so that the connections made after
// the renewal show the new one without a restart. It is the GetClientCertificate of a tls.Config.
//
// A file counts as changed when its modification date or its size is not the one of the last
// successful load. A file that cannot be read or does not agree with its key (a write in progress,
// a key that does not match) leaves the previous certificate in place, is logged once for that state
// of the files, and is tried again at the next handshake.
type CertReloader struct {
	what  string   // for the log: "cluster TLS client certificate"
	files []string // the files whose state is watched: certificate and key, or the keystore
	load  func() (tls.Certificate, error)

	mu     sync.Mutex
	cert   *tls.Certificate
	loaded string // state of the files at the last successful load
	warned string // state of the files already logged as unreadable

	loads atomic.Int64 // number of loads, the first one included
}

// NewCertReloader loads the certificate once, which is a configuration error when it fails, and
// keeps load for the renewals. files are the files that load reads.
func NewCertReloader(what string, files []string, load func() (tls.Certificate, error)) (*CertReloader, error) {
	r := &CertReloader{what: what, files: files, load: load}
	state := r.state()
	cert, err := load()
	if err != nil {
		return nil, err
	}
	r.loads.Add(1)
	r.cert, r.loaded = &cert, state
	return r, nil
}

// state describes the files watched by their modification date and size, or their error: a single
// stat each. Two equal states are two readings of the same files.
func (r *CertReloader) state() string { return filesState(r.files) }

// filesState describes files by their modification date and size, or their error: a single stat each.
func filesState(files []string) string {
	var b strings.Builder
	for _, f := range files {
		st, err := os.Stat(f)
		if err != nil {
			fmt.Fprintf(&b, "%s:%v;", f, err)
			continue
		}
		fmt.Fprintf(&b, "%s:%d:%d;", f, st.ModTime().UnixNano(), st.Size())
	}
	return b.String()
}

// Certificate gives the certificate to present, after reloading it if its files changed. It never
// fails: with no usable new file, the previous certificate is given.
func (r *CertReloader) Certificate() *tls.Certificate {
	r.mu.Lock()
	defer r.mu.Unlock()
	state := r.state()
	if state == r.loaded {
		return r.cert
	}
	cert, err := r.load()
	if err != nil {
		if state != r.warned {
			r.warned = state
			slog.Warn(r.what+": the files changed but cannot be loaded, the previous certificate stays in use", "files", r.files, "error", err)
		}
		return r.cert
	}
	r.loads.Add(1)
	r.cert, r.loaded, r.warned = &cert, state, ""
	slog.Info(r.what+": reloaded", "files", r.files)
	return r.cert
}

// GetClientCertificate is the hook of tls.Config.
func (r *CertReloader) GetClientCertificate(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
	return r.Certificate(), nil
}

// Loads says how many times the files were loaded, the first time included.
func (r *CertReloader) Loads() int { return int(r.loads.Load()) }
