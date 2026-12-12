package kafkaclient

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

// listening takes the connections of a broker and hands each one to serve, in
// its own goroutine; the connections are closed with the test.
func listening(t *testing.T, serve func(net.Conn)) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { conn.Close() })
			go serve(conn)
		}
	}()
	return ln.Addr().String()
}

// A request on no delay (the client's own, which the steps wait behind) does not
// hold the broker for more than the wait for the first bytes, and that silence
// is a broker that answers nothing: franz-go, which asks again on a new
// connection when the error is Temporary, must not, and a request to any broker
// must go on to the next, which it does for a timeout.
func TestSilentBrokerIsWaitedForOnceAndNotAskedAgain(t *testing.T) {
	addr := listening(t, func(net.Conn) {})
	conn, err := heardDialer(200*time.Millisecond)(context.Background(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	start := time.Now()
	_, err = conn.Read(make([]byte, 1))
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the read waited %s, not the wait for the first bytes", took.Round(time.Millisecond))
	}
	var ne net.Error
	if !errors.As(err, &ne) || !ne.Timeout() {
		t.Fatalf("a timeout is expected: %v", err)
	}
	var temporary interface{ Temporary() bool }
	if !errors.As(err, &temporary) || temporary.Temporary() {
		t.Errorf("asked again at once, for the same delay: %v", err)
	}
	if !errors.Is(err, os.ErrDeadlineExceeded) || !strings.Contains(err.Error(), "i/o timeout") {
		t.Errorf("the cause is lost: %v", err)
	}
}

// A broker that spoke has a connection that the client keeps for the requests
// that follow: the end of the context of the one that opened it, and the end of
// the wait for the first bytes, leave it as it is.
func TestConnectionOfABrokerThatSpokeIsTheClients(t *testing.T) {
	addr := listening(t, func(conn net.Conn) {
		conn.Write([]byte("a"))
		one := make([]byte, 1)
		if _, err := conn.Read(one); err == nil {
			conn.Write([]byte("b"))
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	conn, err := heardDialer(200*time.Millisecond)(ctx, "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	one := make([]byte, 1)
	if _, err := conn.Read(one); err != nil || one[0] != 'a' {
		t.Fatalf("the first bytes: %q, %v", one, err)
	}
	cancel()
	time.Sleep(400 * time.Millisecond) // the time to close it, if it were to be, and the wait is over
	if _, err := conn.Write([]byte("x")); err != nil {
		t.Fatalf("written after the context: %v", err)
	}
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Read(one); err != nil || one[0] != 'b' {
		t.Errorf("read after the context: %q, %v", one, err)
	}
	// A broker that spoke and then fell silent is a request lost, asked again as before.
	conn.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	_, err = conn.Read(one)
	var temporary interface{ Temporary() bool }
	if !errors.As(err, &temporary) || !temporary.Temporary() {
		t.Errorf("a connection that spoke changed its errors: %v", err)
	}
}
