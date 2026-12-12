package collector

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"

	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// bounded is a source whose groups were read between two dates after the date of the capture, as a
// real reading takes time: asked from from ms after it, answered at to ms after it.
type bounded struct {
	source.Source
	from, to int64
}

func (b bounded) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := b.Source.Topology(ctx)
	if err != nil {
		return nil, err
	}
	topo.GroupsFrom, topo.GroupsAt = topo.At+b.from, topo.At+b.to
	return topo, nil
}

func (r *rig) withBoundedStream(fs *fakeStream, from, to int64) {
	r.t.Helper()
	r.coll = New(r.cfg, bounded{r.sim, from, to}, r.hist, Options{Clock: r.clk, OffsetStream: fs})
}

// rebalanceAt is the date of a rebalance, ms after the instant the next capture is made.
func (r *rig) rebalanceAt(ms int64) time.Time {
	return r.clk.Now().Add(time.Duration(ms) * time.Millisecond)
}

// A group that the stream does not hold (it has no room for it: its limit of groups is reached)
// is told by no one: the captures go on deducing its changes.
func TestAGroupTheStreamDoesNotHoldIsStillDeduced(t *testing.T) {
	r := newRig(t)
	fs := newFakeStream(offsetstream.Live)
	fs.refuse["billing"] = true
	fs.dropped.Groups = 1
	r.withStream(fs)
	r.capture()
	r.capture() // covered from here
	r.sim.SetGroupMembers("billing", 3)
	r.sim.SetGroupMembers("payments-svc", 3)
	fs.rebalance("payments-svc", r.clk.Now().Add(-10*time.Second), 2, "m3", "m2")
	r.capture()
	got := r.journal(store.EvGroupMembersChanged)
	if len(about(got, "billing")) != 1 || len(about(got, "payments-svc")) != 0 {
		t.Fatalf("the group the stream does not hold is deduced, the one it explains is not: %+v", got)
	}
	if got := r.journal(store.EvGroupRebalanced); len(got) != 1 || got[0].Subject != "payments-svc" {
		t.Errorf("the rebalances of the stream: %+v", got)
	}
}

// Asked for the commits of such a group, the answer is the captures', not "nothing since the stream began".
func TestTheCommitsOfAGroupTheStreamDoesNotHoldComeFromTheCaptures(t *testing.T) {
	r := newRig(t)
	fs := newFakeStream(offsetstream.Live)
	r.withStream(fs)
	if got := r.coll.GroupCommits("billing", 10); got.Source != CommitsFromStream || got.Dropped {
		t.Errorf("nothing was dropped: a group that committed nothing since the stream began: %+v", got)
	}
	fs.dropped.Groups = 3
	got := r.coll.GroupCommits("billing", 10)
	if got.Source != CommitsFromCaptures || !got.Dropped || got.Stream != "live" || got.LastCommit != 0 {
		t.Errorf("a group that may have been dropped: %+v", got)
	}
	// One it holds is the stream's whatever was dropped.
	fs.groups["billing"] = offsetstream.GroupInfo{Name: "billing", CommitsTotal: 4, LastCommit: r.clk.Now(), PerMinute: make([]uint32, 15)}
	if got = r.coll.GroupCommits("billing", 10); got.Source != CommitsFromStream || got.Dropped {
		t.Errorf("a group it holds: %+v", got)
	}
}

// A rebalance that a covered capture took in without an event (its members are in the capture, the
// rebalance is still to be dated) is told by the next capture, even when the stream is no longer live then.
func TestARebalanceAbsorbedBeforeAFailureIsStillTold(t *testing.T) {
	r := newRig(t)
	fs := newFakeStream(offsetstream.Live)
	r.withBoundedStream(fs, 200, 900)
	r.capture()
	at := r.rebalanceAt(500) // while the groups were being read, after the date of the capture
	r.sim.SetGroupMembers("billing", 3)
	fs.rebalance("billing", at, 2, "m3", "m2")
	r.capture() // covered: the change is the stream's
	fs.setState(offsetstream.Failing)
	r.capture() // not covered
	got := about(r.journal(store.EvGroupRebalanced), "billing")
	if len(got) != 1 || got[0].TsHi != at.UnixMilli() {
		t.Fatalf("the rebalance of the capture that took it in: %+v", got)
	}
	if deduced := r.journal(store.EvGroupMembersChanged); len(about(deduced, "billing")) != 0 {
		t.Errorf("deduced as well: %+v", deduced)
	}
}

// The same for a rebalance the stream reads late: after the capture that has its members.
func TestARebalanceTheStreamReadsLateIsStillTold(t *testing.T) {
	r := newRig(t)
	fs := newFakeStream(offsetstream.Live)
	r.withStream(fs)
	r.capture()
	r.capture() // covered
	at := r.clk.Now().Add(-5 * time.Second)
	last := r.capture()                    // covered, and the stream has not read the record yet
	fs.rebalance("billing", at, 2, "", "") // a new generation, the same members
	fs.setState(offsetstream.Failing)
	r.capture() // not covered: what the stream read of a covered interval is not dropped
	// It is dated at the capture that is the last write, not before it: the journal is read and exported by date.
	if got := about(r.journal(store.EvGroupRebalanced), "billing"); len(got) != 1 || got[0].TsHi != last {
		t.Fatalf("the rebalance read late: %+v", got)
	}
}

// The fate of a rebalance is decided by the capture it belongs to, however late the stream reads it:
// the collector remembers the captures of the last hour for that. Here the capture that has it covered
// the stream and the ones that follow do not, so that the newest captures alone would deduce it
// (and the stream would not tell it); the one it belongs to says the stream does.
func TestARebalanceReadManyCapturesLateIsToldByTheCaptureItBelongsTo(t *testing.T) {
	r := newRig(t)
	fs := newFakeStream(offsetstream.Live)
	r.withStream(fs)
	r.capture()
	r.capture() // covered
	at := r.clk.Now().Add(-5 * time.Second)
	r.capture() // covered: the capture it belongs to; the stream has not read the record yet
	fs.setState(offsetstream.Failing)
	var last int64
	for i := 0; i < 5; i++ {
		last = r.capture() // not covered, and the stream still has not read it
	}
	fs.rebalance("billing", at, 2, "", "") // a new generation, the same members
	r.capture()                            // not covered: the rebalance is read many intervals after its date
	if got := about(r.journal(store.EvGroupRebalanced), "billing"); len(got) != 1 || got[0].TsHi != last {
		t.Fatalf("the rebalance read many captures late: %+v (the capture before is at %d)", got, last)
	}
	if got := r.journal(store.EvGroupMembersChanged); len(about(got, "billing")) != 0 {
		t.Errorf("deduced as well: %+v", got)
	}
}

// What a capture deduced, a stream that comes back does not tell again: a rebalance between two
// captures that did not cover it, and a covered one before, is the second capture's.
func TestARebalanceTheNextCaptureDeducedIsNotToldTwice(t *testing.T) {
	r := newRig(t)
	fs := newFakeStream(offsetstream.Live)
	r.withBoundedStream(fs, 200, 900)
	r.capture()
	r.capture() // covered
	r.sim.SetGroupMembers("billing", 3)
	fs.rebalance("billing", r.clk.Now().Add(-10*time.Second), 2, "m3", "m2") // after the groups were read by the covered capture
	fs.setState(offsetstream.Failing)
	r.capture() // not covered: it deduces the change, and the stream is not heard
	if got := about(r.journal(store.EvGroupMembersChanged), "billing"); len(got) != 1 {
		t.Fatalf("deduced: %+v", got)
	}
	if got := about(r.journal(store.EvGroupRebalanced), "billing"); len(got) != 0 {
		t.Errorf("told twice: %+v", got)
	}
}

// A rebalance written while the groups were being read may or may not be in what a capture
// saw: when the one that did not cover it deduced it and the next one covers, it is told both
// ways rather than not at all.
func TestARebalanceInTheSpanOfADescriptionIsToldRatherThanLost(t *testing.T) {
	r := newRig(t)
	fs := newFakeStream(offsetstream.Starting)
	r.withBoundedStream(fs, 200, 900)
	r.capture() // the stream is starting: not covered
	fs.setState(offsetstream.Live)
	at := r.rebalanceAt(500) // between the start and the end of the reading of the groups
	r.sim.SetGroupMembers("billing", 3)
	fs.rebalance("billing", at, 2, "m3", "m2")
	r.capture() // live, but it was not at the last capture: not covered
	r.capture() // covered
	if got := about(r.journal(store.EvGroupRebalanced), "billing"); len(got) != 1 || got[0].TsHi != at.UnixMilli() {
		t.Fatalf("the rebalance of the span: %+v", got)
	}
}

// The seed is the membership as it was before the groups were asked: a rebalance written while they
// were read is then a rebalance against the seed, and no longer taken for one the seed shows.
func TestTheSeedIsDatedBeforeTheGroupsWereAsked(t *testing.T) {
	r := newRig(t)
	fs := newFakeStream(offsetstream.Starting)
	r.withBoundedStream(fs, 200, 900)
	at := r.clk.Now().UnixMilli()
	r.capture()
	if got := fs.seedAt["billing"]; !got.Equal(time.UnixMilli(at + 200)) {
		t.Errorf("seeded at %v, the groups were asked from %d", got, at+200)
	}
}

// A change that no rebalance of the stream explains is still deduced: members that change at the same
// generation (a static member replaced), a state that changes alone.
func TestAChangeNoRebalanceExplainsIsStillDeduced(t *testing.T) {
	r := newRig(t)
	fs := newFakeStream(offsetstream.Live)
	r.withStream(fs)
	r.capture()
	r.capture() // covered
	r.sim.SetGroupMembers("billing", 3)
	if err := r.sim.SetGroupBehaviour("analytics", "caught_up"); err != nil {
		t.Fatal(err)
	}
	r.capture()
	if got := r.journal(store.EvGroupMembersChanged); len(about(got, "billing")) != 1 || len(about(got, "analytics")) != 1 {
		t.Errorf("members changed with no rebalance: %+v", got)
	}
	if got := r.journal(store.EvGroupStateChanged); len(about(got, "analytics")) != 1 {
		t.Errorf("a state that changed with no rebalance: %+v", got)
	}
	// And once the stream has the rebalance, the capture that comes does not deduce what it explains.
	r.sim.SetGroupMembers("billing", 4)
	fs.rebalance("billing", r.clk.Now().Add(-8*time.Second), 3, "m4", "m3")
	r.capture()
	if got := r.journal(store.EvGroupMembersChanged); len(about(got, "billing")) != 1 {
		t.Errorf("deduced a change that the stream explains: %+v", got)
	}
	if got := r.journal(store.EvGroupRebalanced); len(about(got, "billing")) != 1 {
		t.Errorf("the rebalance of the stream: %+v", got)
	}
}

// A loss of data that the stream reports leaves a hole: the capture that follows deduces, the
// rebalance the stream reads of that time is not told twice, and the groups are seeded again.
func TestALossOfDataIsAHoleTheCapturesDeduceAndTheGroupsAreSeededAgainFor(t *testing.T) {
	r := newRig(t)
	fs := newFakeStream(offsetstream.Live)
	r.withStream(fs)
	r.capture()
	r.capture() // covered
	seeded := fs.seedN["billing"]
	fs.gap()
	r.sim.SetGroupMembers("billing", 3)
	fs.rebalance("billing", r.clk.Now().Add(-10*time.Second), 2, "m3", "m2")
	r.capture()
	if got := about(r.journal(store.EvGroupMembersChanged), "billing"); len(got) != 1 {
		t.Fatalf("the hole is deduced: %+v", got)
	}
	if got := about(r.journal(store.EvGroupRebalanced), "billing"); len(got) != 0 {
		t.Errorf("told twice: %+v", got)
	}
	if fs.seedN["billing"] <= seeded {
		t.Errorf("seeded %d times, again expected after the gap (%d before)", fs.seedN["billing"], seeded)
	}
	// Behind it, the stream covers again.
	r.sim.SetGroupMembers("billing", 4)
	fs.rebalance("billing", r.clk.Now().Add(-10*time.Second), 3, "m4", "m3")
	r.capture()
	if got := about(r.journal(store.EvGroupRebalanced), "billing"); len(got) != 1 {
		t.Errorf("after the hole: %+v", got)
	}
}

// A stream that did not start (a certificate not there yet) is tried again, not only when Koncierge
// restarts: with the captures, at most once a minute.
func TestAStreamThatDidNotStartIsTriedAgain(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(50, offsetstream.Topic))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	r := newRig(t)
	r.cfg.Sim, r.cfg.Bootstrap, r.cfg.ClientID = "", fc.ListenAddrs(), "koncierge"
	r.cfg.TLS.Enabled, r.cfg.TLS.CAFile = true, filepath.Join(t.TempDir(), "ca.pem") // not there yet
	r.coll = New(r.cfg, r.sim, r.hist, Options{Clock: r.clk})
	ctx, cancel := context.WithCancel(r.ctx)
	t.Cleanup(cancel)
	r.coll.startStream(ctx)
	if r.coll.OffsetStream() != nil {
		t.Fatal("a stream started with a certificate that is not there")
	}
	// The file comes (a valid certificate: the stream will not reach the fake cluster in TLS, it need only start).
	if err := os.WriteFile(r.cfg.TLS.CAFile, selfSigned(t), 0o600); err != nil {
		t.Fatal(err)
	}
	r.coll.CollectTopology(r.ctx)
	if r.coll.OffsetStream() != nil {
		t.Fatal("tried again at once: at most once a minute")
	}
	r.clk.Advance(61 * time.Second)
	r.coll.CollectTopology(r.ctx)
	if r.coll.OffsetStream() == nil {
		t.Fatal("not tried again after a minute")
	}
	r.coll.stopStream()
}

// selfSigned makes a certificate, only to be a readable CA.
func selfSigned(t *testing.T) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test-ca"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// A rebalance the stream reads late, of a time before the last capture, does not explain a change that
// the capture finds since: that one is deduced.
func TestARebalanceReadLateDoesNotExplainALaterChange(t *testing.T) {
	r := newRig(t)
	fs := newFakeStream(offsetstream.Live)
	r.withStream(fs)
	r.capture()
	r.capture()                             // covered
	at := r.clk.Now().Add(-5 * time.Second) // before the next capture, which is the last write
	r.capture()
	fs.rebalance("billing", at, 2, "", "") // read late, with no change of members
	r.sim.SetGroupMembers("billing", 3)    // a change since the last capture, that no rebalance explains
	r.capture()
	if got := about(r.journal(store.EvGroupMembersChanged), "billing"); len(got) != 1 {
		t.Errorf("the change that no rebalance explains: %+v", got)
	}
	if got := about(r.journal(store.EvGroupRebalanced), "billing"); len(got) != 1 {
		t.Errorf("the rebalance read late: %+v", got)
	}
}

// A group the stream does not hold is not explained by anything it says.
func TestAGroupTheStreamDoesNotHoldIsNotExplainedByIt(t *testing.T) {
	r := newRig(t)
	fs := newFakeStream(offsetstream.Live)
	fs.refuse["billing"] = true
	r.withStream(fs)
	r.capture()
	r.capture() // covered
	r.sim.SetGroupMembers("billing", 3)
	fs.rebalance("billing", r.clk.Now().Add(-10*time.Second), 2, "m3", "m2")
	r.capture()
	if got := about(r.journal(store.EvGroupMembersChanged), "billing"); len(got) != 1 {
		t.Errorf("deduced for a group the stream does not hold: %+v", got)
	}
}

// The stream tells the classic groups it holds, on a capture it covers, and no others: a group seen in
// the middle of a rebalance is not deduced for those (the record of the rebalance comes), and is for
// the rest (nothing will).
func TestTheStreamTellsTheClassicGroupsItHoldsOnACoveredCapture(t *testing.T) {
	r := newRig(t)
	fs := newFakeStream(offsetstream.Starting)
	fs.refuse["analytics"] = true
	r.withStream(fs)
	r.capture()
	// Not covered yet: the stream was not live at the capture before.
	fs.setState(offsetstream.Live)
	first := *r.coll.Latest().Topology
	ex, done := r.coll.exactFor(&first)
	if ex.Tells != nil {
		t.Errorf("a capture that the stream does not cover has a stream that tells")
	}
	done()
	topo := *r.coll.Latest().Topology
	ex, done = r.coll.exactFor(&topo)
	done()
	if ex == nil || ex.Tells == nil {
		t.Fatalf("a covered capture has no stream that tells: %+v", ex)
	}
	var billing, analytics source.Group
	for _, g := range topo.Groups {
		switch g.Name {
		case "billing":
			billing = g
		case "analytics":
			analytics = g
		}
	}
	newProtocol := billing
	newProtocol.Type = "consumer"
	for _, c := range []struct {
		name string
		g    source.Group
		want bool
	}{{"a classic group it holds", billing, true}, {"a group it has no room for", analytics, false}, {"a group of the consumer protocol", newProtocol, false}} {
		if got := ex.Tells(&c.g); got != c.want {
			t.Errorf("%s: tells %v, want %v", c.name, got, c.want)
		}
	}
}
