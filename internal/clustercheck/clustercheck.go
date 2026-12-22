// Package clustercheck is what the assistant "Add a cluster" asks while the person types: do the
// addresses answer, do the files and the connection hold. It reads, it writes nothing, and it
// answers in codes (the interface translates them) with a short cause in English.
package clustercheck

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"
)

// addressTimeout is the delay given to each address, name resolution and connection included.
const addressTimeout = 3 * time.Second

// States of an address.
const (
	StateOK          = "ok"
	StateUnknownHost = "unknown_host"
	StateRefused     = "refused"
	StateTimeout     = "timeout"
	StateInvalid     = "invalid"
)

// AddressLine is the answer for one bootstrap address.
type AddressLine struct {
	Address string `json:"address"`
	State   string `json:"state"`
	Cause   string `json:"cause,omitempty"`
}

// Addresses resolves then joins each address ("host:port") over TCP, all at once, 3 s at most for each.
// The lines come in the order of the addresses.
func Addresses(ctx context.Context, bootstrap []string) []AddressLine {
	out := make([]AddressLine, len(bootstrap))
	var wg sync.WaitGroup
	for i, a := range bootstrap {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = checkAddress(ctx, a)
		}()
	}
	wg.Wait()
	return out
}

func checkAddress(ctx context.Context, addr string) AddressLine {
	line := AddressLine{Address: addr}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host == "" || port == "" {
		line.State, line.Cause = StateInvalid, "expected host:port"
		return line
	}
	if n, err := net.LookupPort("tcp", port); err != nil || n == 0 {
		line.State, line.Cause = StateInvalid, "invalid port"
		return line
	}
	ctx, cancel := context.WithTimeout(ctx, addressTimeout)
	defer cancel()
	ips, err := net.DefaultResolver.LookupHost(ctx, host)
	if err != nil {
		var dns *net.DNSError
		switch {
		case errors.As(err, &dns) && dns.IsNotFound:
			line.State, line.Cause = StateUnknownHost, "name does not resolve"
		case errors.Is(err, context.DeadlineExceeded) || (dns != nil && dns.IsTimeout):
			line.State, line.Cause = StateTimeout, "name resolution timed out"
		default:
			line.State, line.Cause = StateUnknownHost, "name cannot be resolved"
		}
		return line
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(ips[0], port))
	if err != nil {
		var ne net.Error
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
			line.State, line.Cause = StateTimeout, "no answer within 3 s"
		} else {
			line.State, line.Cause = StateRefused, "connection refused or unreachable"
		}
		return line
	}
	conn.Close()
	line.State = StateOK
	return line
}
