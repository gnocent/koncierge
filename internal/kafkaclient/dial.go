package kafkaclient

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"time"
)

const (
	// dialTimeout is the delay franz-go gives a connection by default.
	dialTimeout = 10 * time.Second
	// heardTimeout is how long a new connection waits for a broker to be done
	// with its handshake (versions, then SASL): two of them, one after the
	// other, fill a step.
	heardTimeout = StepTimeout / 2
)

// The keys of the requests that make the handshake of a connection.
const (
	apiSaslHandshake    int16 = 17
	apiVersions         int16 = 18
	apiSaslAuthenticate int16 = 36
)

// heardDialer opens the connections for a broker that may take them and never
// answer, as a paused one does (the system takes the connection for it).
// franz-go dials with a context that is for the opening of the connection only
// (it cancels it when the dial returns, as net.Dialer.DialContext allows), then
// asks the broker for its versions and leads the SASL on no context at all, with
// the read timeout of a request (10 s), and once more on a new connection if
// that fails: the request is held 20 s or more, the delay of its step
// (StepTimeout) said nothing, and the steps of a cycle, one after the other, go
// past its budget. The broker serves one request at a time, and the requests
// that the client makes of its own (the search of a coordinator, the metadata),
// on no delay either, hold the queue as long. A connection therefore, until the
// client sends its first request that is not of the handshake (ApiVersions,
// SaslHandshake, SaslAuthenticate: it reads the key of every request it writes),
//   - waits no more than limit after its opening, whoever opened it, in each
//     read: a broker that answers the versions and falls silent in the SASL is
//     held no longer than one that never spoke;
//   - says "no use asking again" when it timed out so: the second try would cost
//     the same delay again.
//
// A client that is not Kafka (no handshake request written) is let go at the
// first bytes it hears.
func heardDialer(limit time.Duration) func(ctx context.Context, network, host string) (net.Conn, error) {
	return heardDialerTLS(limit, nil)
}

// heardDialerTLS is heardDialer for a broker in TLS when tc is not nil:
// franz-go refuses its own TLS (DialTLSConfig) next to a dialer, so the
// handshake is made here, bounded by the context and by the limit, and the
// watch is over the clear text, where the requests can be read. The server
// name is the host dialed, as DialTLSConfig would set it.
func heardDialerTLS(limit time.Duration, tc *tls.Config) func(ctx context.Context, network, host string) (net.Conn, error) {
	return heardDialerSeen(limit, tc, nil)
}

// heardDialerSeen is heardDialerTLS that tells seen, when it is not nil, of every handshake that succeeds.
func heardDialerSeen(limit time.Duration, tc *tls.Config, seen handshakeSeen) func(ctx context.Context, network, host string) (net.Conn, error) {
	return func(ctx context.Context, network, host string) (net.Conn, error) {
		raw, err := (&net.Dialer{Timeout: dialTimeout}).DialContext(ctx, network, host)
		if err != nil {
			return nil, err
		}
		end := time.Now().Add(limit)
		var conn net.Conn = raw
		if tc != nil {
			if conn, err = shake(ctx, raw, tc, host, end, seen); err != nil {
				raw.Close()
				return nil, err
			}
		}
		conn.SetReadDeadline(end)
		return &heardConn{Conn: conn, limit: end}, nil
	}
}

// shake makes the TLS handshake, which ends with the context and at end.
func shake(ctx context.Context, raw net.Conn, tc *tls.Config, host string, end time.Time, seen handshakeSeen) (net.Conn, error) {
	cfg := cloneForHandshake(tc)
	if cfg.ServerName == "" {
		name, _, err := net.SplitHostPort(host)
		if err != nil {
			name = host
		}
		cfg.ServerName = name
	}
	hctx, cancel := context.WithDeadline(ctx, end)
	defer cancel()
	conn := tls.Client(raw, cfg)
	if err := conn.HandshakeContext(hctx); err != nil {
		if ctx.Err() == nil && hctx.Err() != nil {
			return nil, noUse{fmt.Errorf("tls handshake with %s: %w", host, os.ErrDeadlineExceeded)}
		}
		return nil, err
	}
	if seen != nil {
		seen(host, conn.ConnectionState(), cfg.RootCAs)
	}
	return conn, nil
}

// heardConn is a connection of heardDialer.
type heardConn struct {
	net.Conn
	limit time.Time // the end of the wait of every read, until the client's own requests

	mu    sync.Mutex
	free  bool      // the client's own: no limit
	spoke bool      // a request of the handshake was written
	want  time.Time // the read deadline the client asked for last
	head  [6]byte   // the start of the request being written: its size, its key
	nhead int
	skip  int // what is left to write of the request being written
}

// bounded says whether the limit still holds.
func (c *heardConn) bounded() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.free
}

// release lets the connection go to the client, with the deadline it asked for.
// c.mu is held.
func (c *heardConn) release() {
	c.free = true
	c.Conn.SetReadDeadline(c.want)
}

// SetReadDeadline keeps every read within the limit until the connection is the
// client's.
func (c *heardConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.want = t
	if !c.free && (t.IsZero() || t.After(c.limit)) {
		t = c.limit
	}
	return c.Conn.SetReadDeadline(t)
}

// Write reads the key of the requests: the first one that is not of the
// handshake gives the connection to the client.
func (c *heardConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	for rest := p; !c.free && len(rest) > 0; {
		if c.skip > 0 {
			n := min(c.skip, len(rest))
			c.skip -= n
			rest = rest[n:]
			continue
		}
		n := copy(c.head[c.nhead:], rest)
		c.nhead += n
		rest = rest[n:]
		if c.nhead < len(c.head) {
			break
		}
		c.nhead = 0
		switch int16(binary.BigEndian.Uint16(c.head[4:])) {
		case apiVersions, apiSaslHandshake, apiSaslAuthenticate:
			c.spoke = true
			c.skip = max(int(int32(binary.BigEndian.Uint32(c.head[:4])))-2, 0) // the key is read
		default:
			c.release()
		}
	}
	c.mu.Unlock()
	return c.Conn.Write(p)
}

// Read gives the connection to the client at the first bytes when it has made
// no handshake of Kafka, and turns what the limit does into its error.
func (c *heardConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.mu.Lock()
	if n > 0 && !c.spoke && !c.free {
		c.release()
	}
	bounded := !c.free
	c.mu.Unlock()
	if err != nil && bounded {
		var opErr *net.OpError
		if errors.As(err, &opErr) && opErr.Timeout() {
			opErr.Err = noUse{opErr.Err}
		}
	}
	return n, err
}

// noUse is the timeout of a broker that said nothing: not a hiccup that a new
// connection would cure, which franz-go decides on Temporary. It stays a
// timeout and a net.Error, so that a request to any broker goes on to the next.
type noUse struct{ error }

func (noUse) Temporary() bool { return false }
func (noUse) Timeout() bool   { return true }
func (e noUse) Unwrap() error { return e.error }
