package metalog_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/metalog"

	"github.com/twmb/franz-go/pkg/kmsg"
)

func probe(t *testing.T, step time.Duration, addrs ...string) (metalog.Probed, error) {
	t.Helper()
	opts, err := kafkaclient.Options(clusterOf(addrs...))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return metalog.Probe(ctx, opts, step)
}

func TestProbeSaysWhatIsRefused(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ fetch, describe bool }{
		"readable":        {false, false},
		"fetch":           {true, false},
		"describe quorum": {false, true},
		"both":            {true, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newController(t)
			c.Refuse(tc.fetch, tc.describe)
			p, err := probe(t, testStep, c.Addr())
			if err != nil {
				t.Fatal(err)
			}
			if p.FetchDenied != tc.fetch || p.DescribeDenied != tc.describe || p.Seed != 0 {
				t.Errorf("probed %+v, refused: fetch %v, describe quorum %v", p, tc.fetch, tc.describe)
			}
		})
	}
}

// The probe reads, and reads only what the reader sends: it fetches at the high
// watermark without waiting, so it takes no record and holds no connection open.
func TestProbeSendsTheReadRequestsAndTakesNothing(t *testing.T) {
	t.Parallel()
	c := newController(t)
	began := time.Now()
	if _, err := probe(t, testStep, c.Addr()); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took > testStep {
		t.Errorf("probe took %v, a Fetch that waits for nothing is not held", took)
	}
	seen := map[int16]bool{}
	for _, k := range c.Received() {
		seen[k] = true
	}
	want := map[int16]bool{18: true, 17: true, 36: true, 1: true, 55: true}
	if len(seen) != len(want) {
		t.Errorf("keys received: %v, want only %v", seen, want)
	}
	for k := range want {
		if !seen[k] {
			t.Errorf("key %d never received: %v", k, seen)
		}
	}
}

// A refused DescribeQuorum does not hide the Fetch: both rights are told.
func TestProbeFetchesWithoutTheHighWatermark(t *testing.T) {
	t.Parallel()
	c := newController(t)
	c.Refuse(true, true)
	if _, err := probe(t, testStep, c.Addr()); err != nil {
		t.Fatal(err)
	}
	if n := c.Count(1); n != 1 {
		t.Errorf("%d Fetch for a denied DescribeQuorum, want 1", n)
	}
}

func TestProbeOfAMuteControllerCostsOneStep(t *testing.T) {
	t.Parallel()
	c := newController(t)
	c.Mute(true)
	began := time.Now()
	_, err := probe(t, testStep, c.Addr())
	if err == nil {
		t.Fatal("a mute controller is no answer")
	}
	if took := time.Since(began); took < testStep || took > 3*testStep+time.Second {
		t.Errorf("failed after %v, a step is %v", took, testStep)
	}
}

func TestProbeTriesTheNextAddress(t *testing.T) {
	t.Parallel()
	c := newController(t)
	p, err := probe(t, testStep, "127.0.0.1:1", c.Addr())
	if err != nil {
		t.Fatal(err)
	}
	if p.Seed != 1 {
		t.Errorf("answered by address %d, want the second", p.Seed)
	}
	if _, err := probe(t, testStep, "127.0.0.1:1"); err == nil || !strings.Contains(err.Error(), "127.0.0.1:1") {
		t.Errorf("nobody answers: %v", err)
	}
}

// A wrong password is a failure, not a refusal of a right.
func TestProbeWithAWrongPasswordFails(t *testing.T) {
	t.Parallel()
	c := newController(t)
	cl := clusterOf(c.Addr())
	cl.SASL = config.SASL{Mechanism: "PLAIN", Username: "reader", Password: "wrong"}
	opts, err := kafkaclient.Options(cl)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := metalog.Probe(context.Background(), opts, testStep); err == nil {
		t.Errorf("probed %+v with a wrong password", p)
	}
}

// The same account is given to every controller: a failed authentication is not tried on
// the next address.
func TestProbeStopsAtAFailedAuthentication(t *testing.T) {
	t.Parallel()
	a, b := newController(t), newController(t)
	cl := clusterOf(a.Addr(), b.Addr())
	cl.SASL = config.SASL{Mechanism: "PLAIN", Username: "reader", Password: "wrong"}
	opts, err := kafkaclient.Options(cl)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := metalog.Probe(context.Background(), opts, testStep); err == nil || !strings.Contains(err.Error(), "SASL_AUTHENTICATION_FAILED") {
		t.Fatalf("probed with a wrong password: %v", err)
	}
	if na, nb := a.Count(kmsg.SASLAuthenticate), b.Count(kmsg.SASLAuthenticate); na != 1 || nb != 0 {
		t.Errorf("%d authentications on the first controller, %d on the second, want 1 and 0", na, nb)
	}
}
