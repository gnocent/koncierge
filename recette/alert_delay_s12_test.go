//go:build bench

package recette

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Item 9 of the v16 (C9.F), the case S12: how long after a producer stops is the notification of the silent topic received, with
// alerts.producer_silent.silence of 5 minutes and everything else by default (alerts.min_duration 2 min, the offsets read every
// 15 s, the alerts looking at the problems every 30 s). Played by recette/pass-alertdelay.sh s12 on the bench of the offsets
// (offsUp, four brokers). The silent topic is a topic "usually active": the test writes a week of history of its total into the
// store of Koncierge before Koncierge starts (tvSeed, as C5 does; min_rate 0.5 message a minute for it, nothing in the product is
// changed), then a producer writes to it at a steady 5 messages a second.
//
// The test dates, from the last message of the producer (the timestamp of the last record of its partitions, read in Kafka): the
// last write that Koncierge dates (the grid of 15 s), the problem producer_silent in the API (polled every second), and the
// notification received by the webhook (a receiver in the process of the test). Nothing is asserted about the delays but what the
// settings say; the figures are told as facts, with the decomposition: silence + grid + cycle + alert pass + min_duration.

const (
	adSilence = 5 * time.Minute
	adTopic   = "s12-feed"
	// adAlerts is the setting: min_rate adapted to the history that is written, silence 5m, nothing else.
	adAlerts = "alerts:\n  webhook: {url: %s}\n  producer_silent:\n    min_rate: 0.5\n    silence: 5m\n"
)

// adKoncierge starts Koncierge on the cluster of the bench at the pace of the defaults, with the history seeded first.
func adKoncierge(t *testing.T, hookURL string, seed func(dataDir string)) *server {
	t.Helper()
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	seed(dataDir)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	cfg := fmt.Sprintf("server:\n  listen: %s\n  data_dir: %s\nauth:\n  mode: none\n"+adAlerts+"clusters:\n%s",
		addr, filepath.ToSlash(dataDir), hookURL, offsCluster(tvCluster, offsPlain, offsDefaults, ""))
	path := filepath.Join(dir, "koncierge.yaml")
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return launch(t, path, addr, dataDir)
}

// TestAlertDelayProducerSilent is S12: a producer at a steady rate stops, and the delays are dated.
func TestAlertDelayProducerSilent(t *testing.T) {
	b := offsUp(t)
	b.topic(adTopic, tvParts)
	b.produce(adTopic, tvBacklog, tvParts)
	t.Logf("fact: image %s; four brokers; topic %s of %d partitions, replication factor 3; alerts.producer_silent silence %v, min_rate 0.5 message a minute (a week of history of %d messages written into the store before Koncierge starts), the rest by default (alerts.min_duration %v, offsets every 15 s)", b.image, adTopic, tvParts, adSilence, tvBacklog, alertDelayMin)

	hooks := alertDelayWebhook(t)
	s := adKoncierge(t, hooks.srv.URL, func(dataDir string) {
		tvSeed(t, dataDir, tvCluster, map[string]int64{adTopic: tvBacklog}, 7*24*time.Hour+30*time.Minute)
	})
	c := s.client()
	waitFor(t, "the first reading", 90*time.Second, func() bool {
		var sum struct{ Counts struct{ Brokers int } }
		return c.get("/api/v1/clusters/"+tvCluster+"/summary", &sum) == 200
	})
	waitFor(t, "the topic in the list", 90*time.Second, func() bool { return tvList(c)[adTopic].End != nil })

	// ---- the producer writes at a steady rate; Koncierge has to see it (a last write dated, not "open") and say nothing.
	stop := b.tvFeed(adTopic, 5, tvParts, 100, false)
	started := time.Now()
	waitDump(t, "the last write of the topic to be dated by the readings", 3*time.Minute, func() bool {
		l := tvList(c)[adTopic]
		return l.LastWrite != nil && !l.LastWriteOpen
	}, func() { t.Logf("dump: the list says %+v", tvList(c)[adTopic]) })
	for time.Since(started) < 90*time.Second {
		if names, _ := tvSilentOf(c); len(names) > 0 || tvList(c)[adTopic].Silent {
			t.Errorf("%v after the producer started: the problem names %v, or the list says %s silent", time.Since(started).Round(time.Second), names, adTopic)
			break
		}
		time.Sleep(3 * time.Second)
	}
	beforeN := len(hooks.all())
	t.Logf("fact: the producer has written to %s at 5 messages a second for %v; the problem is not raised and the webhook has received %d notifications", adTopic, time.Since(started).Round(time.Second), beforeN)

	// ---- the producer stops: the last message is dated in Kafka itself.
	stop()
	stoppedAt := time.Now()
	time.Sleep(time.Second)
	var last time.Time
	for _, at := range b.tvLastRecords(adTopic) {
		if at.After(last) {
			last = at
		}
	}
	t.Logf("fact: [%s] the producer stopped; its last message is dated %s in Kafka (the stop returned %v after it)", b.image, last.Format("15:04:05.000"), rounded(stoppedAt.Sub(last)))

	var (
		problemAt, noticeAt time.Time
		silentFor           int64
		lastWrite           time.Time
		notice              alertDelayHook
		haveWrite           bool
	)
	find := func() (alertDelayHook, bool) {
		for _, n := range hooks.all() {
			if n.Kind == "producer_silent" && n.Phase == "start" {
				return n, true
			}
		}
		return alertDelayHook{}, false
	}
	for end := last.Add(adSilence + alertDelayMin + 3*time.Minute); time.Now().Before(end); time.Sleep(time.Second) {
		if problemAt.IsZero() {
			if names, raised := tvSilentOf(c); raised {
				problemAt, silentFor = time.Now(), names[adTopic]
				if l := tvList(c)[adTopic]; l.LastWrite != nil {
					lastWrite, haveWrite = time.UnixMilli(*l.LastWrite), true
				}
			}
		}
		if n, ok := find(); ok {
			noticeAt, notice = n.got, n
			break
		}
	}

	if problemAt.IsZero() {
		t.Errorf("no problem producer_silent in the API %v after the last message", adSilence+alertDelayMin+3*time.Minute)
	} else {
		t.Logf("fact: [%s] delay of the problem: producer_silent is in the API %v after the last message (silence %v; polled every second); it says %s silent for %d ms at the reading that raised it",
			b.image, rounded(problemAt.Sub(last)), adSilence, adTopic, silentFor)
		if problemAt.Sub(last) < adSilence-time.Second {
			t.Errorf("producer_silent is in the API %v after the last message, before the silence of %v", rounded(problemAt.Sub(last)), adSilence)
		}
	}
	if haveWrite {
		t.Logf("fact: [%s] Koncierge dates the last write of %s at %s, %v after the last message (the grid of the offsets, 15 s)", b.image, adTopic, lastWrite.Format("15:04:05.000"), rounded(lastWrite.Sub(last)))
	}
	if noticeAt.IsZero() {
		t.Errorf("no notification of the start of producer_silent at the webhook %v after the last message", adSilence+alertDelayMin+3*time.Minute)
	} else {
		held := time.UnixMilli(notice.At).Sub(time.UnixMilli(notice.Since))
		t.Logf("fact: [%s] delay of the notification: the webhook receives the start of producer_silent (%s) %v after the last message (silence %v); the notification says since %s and at %s (%v apart; alerts.min_duration is %v by default)",
			b.image, notice.Sev, rounded(noticeAt.Sub(last)), adSilence, time.UnixMilli(notice.Since).Format("15:04:05.000"), time.UnixMilli(notice.At).Format("15:04:05.000"), held.Round(time.Second), alertDelayMin)
		if !problemAt.IsZero() {
			t.Logf("fact: [%s] the notification is received %v after the problem was in the API", b.image, rounded(noticeAt.Sub(problemAt)))
		}
		if held < alertDelayMin-time.Second {
			t.Errorf("the notification says since %d and at %d, %v apart: it was sent before the problem lasted alerts.min_duration (%v)", notice.Since, notice.At, held, alertDelayMin)
		}
		if noticeAt.Sub(last) < adSilence+alertDelayMin-time.Second {
			t.Errorf("the notification is received %v after the last message, before silence + min_duration", rounded(noticeAt.Sub(last)))
		}
		if haveWrite && !problemAt.IsZero() {
			// The parts add up to the delay: grid + silence + cycle (to the problem in the API) + alert pass + min_duration + the receipt.
			grid := lastWrite.Sub(last)
			cycle := problemAt.Sub(lastWrite) - adSilence
			pass := time.UnixMilli(notice.Since).Sub(problemAt)
			receipt := noticeAt.Sub(time.UnixMilli(notice.At))
			t.Logf("fact: [%s] decomposition of %v: grid of the last write %v + silence %v + cycle of the offsets to the problem in the API %v + wait for the alerts pass that sees it %v + min_duration %v + receipt %v (sum %v; the cycle and the pass are dated to the second by the polling)",
				b.image, rounded(noticeAt.Sub(last)), rounded(grid), adSilence, rounded(cycle), rounded(pass), held.Round(100*time.Millisecond), rounded(receipt),
				rounded(grid+adSilence+cycle+pass+held+receipt))
		}
	}
	for _, n := range hooks.all()[beforeN:] {
		t.Logf("fact: [%s] the webhook received %s %s %q (%s) %v after the last message", b.image, n.Phase, n.Kind, n.Subject, n.Sev, rounded(n.got.Sub(last)))
	}
}
