package alerts

import (
	"io"
	"log/slog"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/diag"
)

var (
	lostBox = diag.Issue{ID: "machine_lost:kafka-b", Kind: diag.KindMachineLost, Severity: diag.Severe, Subject: "kafka-b", Total: 1, Focus: diag.Focus{Brokers: []int32{4}}}
	fenced  = diag.Issue{ID: "broker_fenced:4", Kind: diag.KindBrokerFenced, Severity: diag.Warn, Subject: "4", Total: 1, Focus: diag.Focus{Brokers: []int32{4}}}
)

func under(root diag.Issue, i diag.Issue) diag.Issue {
	i.Link = &diag.LinkTo{Root: root.ID, Touching: diag.Touching{Touch: 3, Of: 3, Complete: true}}
	return i
}

// The rack gives way to a machine: the linked alert stays held, behind the new root, and the window stays the first one's.
func TestSuccessionKeepsWhatIsHeldBehindTheNewRoot(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	opened := r.stored(rack.ID).Link.Opened
	lag2 := under(lostBox, lag)
	// The rack leaves and the lostBox comes, at the same reading.
	r.clk.Advance(time.Minute)
	r.tick(lostBox, lag2)
	r.clk.Advance(3 * time.Minute)
	r.tick(lostBox, lag2)
	if l := r.stored(lostBox.ID).Link; l.Opened != opened {
		t.Errorf("window of the new root: %d, not %d", l.Opened, opened)
	}
	if l := r.stored(lag.ID).Link; l.Root != lostBox.ID || len(l.Held) != 1 {
		t.Errorf("link: %+v", l)
	}
	if got := r.phases(); got != "rack_lost:dc-b:start machine_lost:kafka-b:start rack_lost:dc-b:end" {
		t.Errorf("channel: %s", got)
	}
	// The linked alert then ends with the new root, once.
	r.clk.Advance(time.Minute)
	r.tick(lostBox) // the linked alert is gone
	r.clk.Advance(3 * time.Minute)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.tick()
	if got := r.journal(); got != "rack_lost:dc-b:start growing_lag:start machine_lost:kafka-b:start rack_lost:dc-b:end growing_lag:end machine_lost:kafka-b:end" {
		t.Errorf("journal: %s", got)
	}
}

// A new root that is worse-scoped for the linked alert releases it: the linked alert is worse than a warning.
func TestSuccessionReleasesWhatIsWorseThanTheNewRoot(t *testing.T) {
	r := newRig(t)
	severe := lag
	severe.Severity = diag.Severe
	r.rootThen(rack, severe)
	f := fenced
	sev2 := under(f, severe)
	r.clk.Advance(time.Minute)
	r.tick(f, sev2)
	r.clk.Advance(3 * time.Minute)
	r.tick(f, sev2)
	if got := r.phases(); got != "rack_lost:dc-b:start broker_fenced:4:start growing_lag:start rack_lost:dc-b:end" {
		t.Errorf("channel: %s", got)
	}
}

// A new root that is not announced yet takes nothing: the linked alert is released.
func TestSuccessionWithANewRootNotAnnouncedReleases(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	lag2 := under(lostBox, lag)
	bare := lag // no root in this reading: no link
	bare.Link = nil
	r.clk.Advance(time.Minute)
	r.tick(bare) // the rack is absent
	r.clk.Advance(2 * time.Minute)
	r.tick(lag2, lostBox) // the lostBox just appears
	r.clk.Advance(time.Minute)
	r.tick(lag2, lostBox) // the rack is past its duration, the lostBox is not
	if got := r.phases(); got != "rack_lost:dc-b:start rack_lost:dc-b:end growing_lag:start" {
		t.Errorf("channel: %s", got)
	}
}

// The silence of the linked alert itself delays what is done with it, here its transfer: it stays behind the root that
// went, and is released when the silence ends.
func TestSuccessionLeavesASilencedLinkedAlertAlone(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	r.silence("growing_lag")
	lag2 := under(lostBox, lag)
	r.clk.Advance(time.Minute)
	r.tick(lostBox, lag2)
	r.clk.Advance(3 * time.Minute)
	r.tick(lostBox, lag2)
	if l := r.stored(lag.ID).Link; l.Root != rack.ID || len(l.Held) != 1 {
		t.Errorf("link: %+v", l)
	}
	r.clk.Advance(2 * time.Hour)
	r.tick(lostBox, lag2)
	if got := r.phases(); got != "rack_lost:dc-b:start machine_lost:kafka-b:start rack_lost:dc-b:end growing_lag:start" {
		t.Errorf("channel: %s", got)
	}
}

// A linked alert that is gone at this reading is not sent: its problem is over.
func TestSuccessionDoesNotCarryAGoneLinkedAlert(t *testing.T) {
	r := newRig(t)
	r.rootThen(rack, lag)
	lag2 := under(lostBox, lag)
	r.clk.Advance(time.Minute)
	r.tick(lostBox, lag2)
	r.clk.Advance(time.Minute)
	r.tick(lostBox, lag2)
	r.clk.Advance(time.Minute)
	r.tick(lostBox) // the rack is past its duration, and lag is absent for the first time: it is not handed over
	if got := r.phases(); strings.Contains(got, "growing_lag") {
		t.Errorf("a start for a problem that is over: %s", got)
	}
}

// Two roots take the place of the rack at once: each linked alert goes behind the one it coincides with, whatever the
// order of the rows.
func TestSuccessionWithTwoSuccessorsFollowsEachLinkedAlert(t *testing.T) {
	for range 8 {
		r := newRig(t)
		other := lag
		other.ID, other.Kind, other.Subject = "stopped_with_lag:g2", diag.KindStoppedWithLag, "g2"
		r.rootThen(rack, lag, other)
		first := under(lostBox, lag)
		second := under(fenced, other)
		r.clk.Advance(time.Minute)
		r.tick(lostBox, fenced, first, second)
		r.clk.Advance(3 * time.Minute)
		r.tick(lostBox, fenced, first, second)
		if l := r.stored(lag.ID).Link; l.Root != lostBox.ID {
			t.Fatalf("lag: %+v", l)
		}
		if l := r.stored(other.ID).Link; l.Root != fenced.ID {
			t.Fatalf("other: %+v", l)
		}
	}
}

// The transfer goes channel by channel: held on the webhook and the mail behind the rack, a linked alert goes behind a new
// root that only the webhook hears (the mail hears severe only): it stays held on the webhook, and the mail, which the new
// root does not hold, is let go (it hears nothing of this warning, so nothing is sent there).
func TestSuccessionKeepsHeldOnlyWhereTheNewRootHolds(t *testing.T) {
	r := newRig(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	mail := make(chan string, 8)
	go serveSMTP(ln, mail)
	r.cfg.Mail = config.AlertMail{Addr: ln.Addr().String(), From: "k@example", To: []string{"oncall@example"}}
	r.e = New(r.cfg, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.rootThen(rack, lag)
	before := r.stored(lag.ID).Link
	if !slices.Contains(before.Held, ChannelWebhook) || !slices.Contains(before.Held, ChannelMail) {
		t.Fatalf("held behind the rack: %+v", before)
	}
	r.setNotify(config.AlertNotify{Channels: []config.NotifyChannel{{Channel: "mail", MinSeverity: "severe"}}})
	lag2 := under(fenced, lag)
	r.clk.Advance(time.Minute)
	r.tick(fenced, lag2)
	r.clk.Advance(3 * time.Minute)
	r.tick(fenced, lag2)
	if l := r.stored(fenced.ID).Link; slices.Contains(l.Channels, ChannelMail) || !slices.Contains(l.Channels, ChannelWebhook) {
		t.Fatalf("channels of the new root: %+v", l)
	}
	l := r.stored(lag.ID).Link
	if l.Root != fenced.ID || !slices.Equal(l.Held, []string{ChannelWebhook}) {
		t.Errorf("link: %+v", l)
	}
	if strings.Contains(r.phases(), "growing_lag") {
		t.Errorf("a start for what the new root holds: %s", r.phases())
	}
	for len(mail) > 0 {
		if m := <-mail; strings.Contains(m, "growing_lag") {
			t.Errorf("mail for the linked alert:\n%s", m)
		}
	}
}
