package kafkaclient

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

// broker serves connections to handle, in clear or in TLS, and gives the
// address and the TLS configuration a client dials it with (nil in clear).
func broker(t *testing.T, tlsOn bool, handle func(net.Conn)) (string, *tls.Config) {
	t.Helper()
	var serving, dialing *tls.Config
	if tlsOn {
		cert, _ := testCert(t)
		serving = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
		dialing = &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12} // the certificate is the test's own
	}
	addr := listening(t, func(conn net.Conn) {
		if serving != nil {
			conn = tls.Server(conn, serving)
		}
		handle(conn)
	})
	return addr, dialing
}

// The context given to a dial is for the opening of the connection only, as
// net.Dialer.DialContext says: franz-go 1.22.3 cancels it as soon as the dial
// returns, and the connection is the client's from then on.
func TestAConnectionOutlivesTheContextOfItsDial(t *testing.T) {
	for name, tlsOn := range map[string]bool{"clear": false, "tls": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			addr, tc := broker(t, tlsOn, func(conn net.Conn) { io.Copy(conn, conn) })
			ctx, cancel := context.WithCancel(context.Background())
			conn, err := heardDialerTLS(time.Minute, tc)(ctx, "tcp", addr)
			cancel() // what franz-go does when the dial returns
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			time.Sleep(100 * time.Millisecond) // the time to close it, if it were to be
			ping := []byte("ping!!")           // not a request of the handshake: the connection is the client's
			conn.SetDeadline(time.Now().Add(5 * time.Second))
			if _, err := conn.Write(ping); err != nil {
				t.Fatalf("written after the end of the dial: %v", err)
			}
			got := make([]byte, len(ping))
			if _, err := io.ReadFull(conn, got); err != nil || string(got) != string(ping) {
				t.Errorf("read after the end of the dial: %q, %v", got, err)
			}
		})
	}
}

// What the end of the dial must not change: a connection that wrote a request
// of the handshake and hears nothing is held for the wait of a connection, and
// says it is no use asking again, not that the context ended.
func TestTheWaitStillBoundsAHandshakeAfterTheEndOfTheDial(t *testing.T) {
	for name, tlsOn := range map[string]bool{"clear": false, "tls": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			addr, tc := broker(t, tlsOn, func(conn net.Conn) { io.Copy(io.Discard, conn) }) // silent
			ctx, cancel := context.WithCancel(context.Background())
			conn, err := heardDialerTLS(300*time.Millisecond, tc)(ctx, "tcp", addr)
			cancel()
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			frame := binary.BigEndian.AppendUint32(nil, 10)
			frame = binary.BigEndian.AppendUint16(frame, uint16(apiVersions))
			conn.Write(append(frame, make([]byte, 8)...))
			conn.SetReadDeadline(time.Now().Add(time.Hour)) // what the client asks for
			start := time.Now()
			_, err = conn.Read(make([]byte, 1))
			if took := time.Since(start); took > 3*time.Second {
				t.Errorf("the read waited %s", took.Round(time.Millisecond))
			}
			var ne net.Error
			if !errors.As(err, &ne) || !ne.Timeout() {
				t.Fatalf("a timeout is expected, not the end of the dial: %v", err)
			}
			var temporary interface{ Temporary() bool }
			if !errors.As(err, &temporary) || temporary.Temporary() {
				t.Errorf("asked again at once, for the same delay: %v", err)
			}
		})
	}
}
