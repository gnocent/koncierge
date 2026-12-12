package sim

import (
	"testing"
	"time"

	"koncierge/internal/clock"
)

// The preset kafka4 dates its certificates from its own clock; the other presets have none.
func TestKafka4CertsAreRelativeToTheClock(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC))
	c, err := New("kafka4", clk)
	if err != nil {
		t.Fatal(err)
	}
	ends := c.CertEnds()
	var client, expired, together int
	for _, e := range ends {
		d := e.NotAfter.Sub(clk.Now())
		switch {
		case e.Source == "client" && e.Subject == "CN=koncierge-prod" && d > 6*24*time.Hour && d < 7*24*time.Hour:
			client++
		case e.Source == "registry" && d < -2*24*time.Hour && d > -3*24*time.Hour:
			expired++
		case e.Source == "broker" && d > 20*24*time.Hour && d < 21*24*time.Hour:
			together++
		}
		if e.Role == "" {
			t.Errorf("%s has no role", e.Target)
		}
	}
	if client != 1 || expired != 1 || together != 8 {
		t.Errorf("client %d, expired %d, brokers together %d in %+v", client, expired, together, ends)
	}
	for _, preset := range []string{"small", "demo", "meta", "agents"} {
		p, err := New(preset, clk)
		if err != nil {
			t.Fatal(err)
		}
		if got := p.CertEnds(); len(got) != 0 {
			t.Errorf("%s: %+v", preset, got)
		}
	}
}
