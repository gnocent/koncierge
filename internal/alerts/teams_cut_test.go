package alerts

import (
	"fmt"
	"testing"
	"time"

	"koncierge/internal/config"
)

// The objects of a problem are cut at 50: the team that owns only one that was cut
// is named by the diagnosis, which counted before the cut, and it hears the alert
// and its end like the teams of the objects shown.
func TestATeamThatOwnsAnObjectPastTheCutHearsTheAlert(t *testing.T) {
	r := newRig(t)
	paid, other := newHook(t), newHook(t)
	r.e.SetTeams([]config.Team{
		{Name: "payments", Topics: []string{`payments\..*`}, Webhook: config.AlertWebhook{URL: paid.URL}},
		{Name: "shop", Topics: []string{`shop\..*`}, Webhook: config.AlertWebhook{URL: other.URL}},
	})
	var shown []string
	for i := range 50 {
		shown = append(shown, fmt.Sprintf("shop.%02d", i))
	}
	cut := offline(shown...)
	cut.Total = 51 // payments.in is the 51st: not among the items
	cut.Teams = []string{"payments", "shop"}
	r.confirm(cut)
	if p, o := paid.phases(), other.phases(); p != "partitions_offline:start" || o != "partitions_offline:start" {
		t.Fatalf("payments %q, shop %q", p, o)
	}
	// It still hears the end, when the 51st is no longer there to name it.
	r.clk.Advance(time.Minute)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.tick()
	const both = "partitions_offline:start partitions_offline:end"
	if p, o := paid.phases(), other.phases(); p != both || o != both {
		t.Errorf("payments %q, shop %q", p, o)
	}

	// A team that the diagnosis does not name, and that owns nothing shown, hears nothing.
	r = newRig(t)
	paid = newHook(t)
	r.e.SetTeams([]config.Team{{Name: "payments", Topics: []string{`payments\..*`}, Webhook: config.AlertWebhook{URL: paid.URL}}})
	cut.Teams = nil
	r.confirm(cut)
	if p := paid.phases(); p != "" {
		t.Errorf("a team that nothing names: %q", p)
	}
}
