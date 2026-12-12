package connect

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/connect/fake"
)

// twoWorkers serves one fake Connect on two addresses (two workers, told apart by their host) and gives a client of each and of both.
func twoWorkers(t *testing.T) (both, w1, w2 *Client, f *fake.Connect, h1, h2 string) {
	t.Helper()
	f = fake.New()
	s1, s2 := httptest.NewServer(f), httptest.NewServer(f)
	t.Cleanup(s1.Close)
	t.Cleanup(s2.Close)
	mk := func(urls ...string) *Client {
		c, err := New(config.Connect{Name: "main", URLs: urls}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	return mk(s1.URL, s2.URL), mk(s1.URL), mk(s2.URL), f, strings.TrimPrefix(s1.URL, "http://"), strings.TrimPrefix(s2.URL, "http://")
}

func levelOf(t *testing.T, c *Client, name string) string {
	t.Helper()
	ls, err := c.Loggers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range ls {
		if l.Name == name {
			return l.Level
		}
	}
	return "absent"
}

func TestLoggersOfTwoWorkersAreSetTogether(t *testing.T) {
	both, w1, w2, f, h1, h2 := twoWorkers(t)
	ctx := context.Background()
	f.SetFileLevel("org.apache.kafka.connect.runtime.WorkerSinkTask", "WARN")
	if levelOf(t, w1, "root") != "INFO" || levelOf(t, w2, "root") != "INFO" {
		t.Fatal("the workers do not start at INFO")
	}
	// A worker restarts while a level is temporary: it has lost the logger that was set; the other keeps it.
	if err := both.SetLogger(ctx, "org.apache.kafka.connect.runtime", "DEBUG"); err != nil {
		t.Fatal(err)
	}
	if levelOf(t, w1, "org.apache.kafka.connect.runtime") != "DEBUG" || levelOf(t, w2, "org.apache.kafka.connect.runtime") != "DEBUG" {
		t.Fatal("scope=cluster did not reach both")
	}
	// The descendant loses its own level with its parent.
	if got := levelOf(t, w2, "org.apache.kafka.connect.runtime.WorkerSinkTask"); got != "DEBUG" {
		t.Errorf("descendant: %s", got)
	}
	f.RestartWorker(h2)
	if got := levelOf(t, w2, "org.apache.kafka.connect.runtime"); got != "absent" {
		t.Errorf("restarted worker: %s", got)
	}
	if levelOf(t, w1, "org.apache.kafka.connect.runtime") != "DEBUG" {
		t.Error("the other worker changed")
	}
	// scope=cluster brings them back together, sent to the worker that restarted.
	if err := w2.SetLogger(ctx, "org.apache.kafka.connect.runtime", "INFO"); err != nil {
		t.Fatal(err)
	}
	if levelOf(t, w1, "org.apache.kafka.connect.runtime") != "INFO" || levelOf(t, w2, "org.apache.kafka.connect.runtime") != "INFO" {
		t.Error("not together again")
	}
	_ = h1
}

func TestALoggerNeverSeenIsCreatedAndAnInvalidLevelIsRefused(t *testing.T) {
	both, w1, _, _, _, _ := twoWorkers(t)
	ctx := context.Background()
	if err := both.SetLogger(ctx, "com.example.nope", "TRACE"); err != nil {
		t.Fatal(err)
	}
	if levelOf(t, w1, "com.example.nope") != "TRACE" {
		t.Error("not created")
	}
	var e *Error
	err := both.SetLogger(ctx, "root", "LOUD")
	if !errors.As(err, &e) || e.Status != 404 || !strings.Contains(e.Message, "invalid log level") || StateUnknown(err) {
		t.Errorf("invalid level: %v", err)
	}
}

func TestASetLoggerToADeadAddressSentNothing(t *testing.T) {
	c, err := New(config.Connect{Name: "main", URLs: []string{"http://127.0.0.1:1"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Loggers(context.Background()); err == nil {
		t.Fatal("no error")
	}
	err = c.SetLogger(context.Background(), "root", "INFO")
	if err == nil || Unreachable(err) != true {
		t.Errorf("a refused connection is nothing sent: %v", err)
	}
}
