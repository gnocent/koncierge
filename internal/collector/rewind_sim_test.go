package collector

import (
	"encoding/json"
	"testing"

	"koncierge/internal/sim"
	"koncierge/internal/store"
)

// rewindSimRig is a collector over the preset rewind of the simulator, which plays the stream of
// __consumer_offsets, and the audit trail.
func rewindSimRig(t *testing.T) (*rig, *store.Store) {
	t.Helper()
	r := newRig(t)
	spec, err := sim.Preset("rewind")
	if err != nil {
		t.Fatal(err)
	}
	r.sim = sim.NewSpec(spec, r.clk)
	r.coll = New(r.cfg, r.sim, r.hist, Options{Clock: r.clk, OffsetStream: r.sim.OffsetStream()})
	st, err := store.Open(r.ctx, t.TempDir(), r.clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	r.coll.SetAudits(st)
	return r, st
}

// The actions of the simulator that move the positions of a group from outside Koncierge give the events
// of the journal, from the stream it plays: the positions put back (one event, by someone else, the
// messages to read again) and a commit past the end (once). The script of the preset runs them 20 s and
// 25 s after its creation.
func TestTheSimulatorsResetAndCommitPastTheEndReachTheJournal(t *testing.T) {
	r, _ := rewindSimRig(t)
	r.run(24) // six minutes: both actions, then the delays of the events
	rewinds := about(r.journal(store.EvOffsetsRewound), "commandes-notifications")
	if len(rewinds) != 1 {
		t.Fatalf("rewinds: %+v", rewinds)
	}
	// Dated by the stream (ts_lo is 0), not deduced from two captures.
	var d rewound
	if err := json.Unmarshal(rewinds[0].Details, &d); err != nil {
		t.Fatal(err)
	}
	if d.By != "outside" || d.AuditID != 0 || d.PartitionsTotal != 6 || d.Messages != 6*200_000 || rewinds[0].Severity != store.SevWarn ||
		rewinds[0].TsLo != 0 || d.Partitions[0].Topic != "commandes.validees.v3" || d.Partitions[0].Old-d.Partitions[0].New != 200_000 {
		t.Errorf("rewind: %s", rewinds[0].Details)
	}
	if all := r.journal(store.EvOffsetsRewound); len(all) != 1 {
		t.Errorf("other rewinds in the journal: %+v", all)
	}

	beyond := about(r.journal(store.EvOffsetBeyondEnd), "audit-archivage")
	if len(beyond) != 1 {
		t.Fatalf("beyond the end: %+v", beyond)
	}
	var b beyondDetails
	if err := json.Unmarshal(beyond[0].Details, &b); err != nil {
		t.Fatal(err)
	}
	if b.PartitionsTotal != 1 || len(b.Partitions) != 1 || b.Partitions[0].Topic != "audit.evenements" || b.Partitions[0].Partition != 0 ||
		b.Beyond < 999_000 || b.Beyond > 1_000_000 || b.Partitions[0].Commit-b.Partitions[0].End != b.Beyond || beyond[0].Severity != store.SevWarn {
		t.Errorf("beyond the end: %s", beyond[0].Details)
	}
	if all := r.journal(store.EvOffsetBeyondEnd); len(all) != 1 {
		t.Errorf("other events past the end: %+v", all)
	}
}

// The offsets that Koncierge writes to a group without members are rewinds of the stream of the simulator
// too: with the audit entry of the action, the event is by Koncierge and names the entry and who ran it.
func TestAResetByKonciergeOnTheSimulatorIsByKonciergeWithItsAuditEntry(t *testing.T) {
	r, st := rewindSimRig(t)
	r.run(6)
	changes := make([]map[string]any, 0, 6)
	to := map[int32]int64{}
	for p := int32(0); p < 6; p++ {
		to[p] = 100
		changes = append(changes, map[string]any{"group": "relance", "topic": "commandes.validees.v3", "partition": p, "new": 100})
	}
	if err := r.sim.OffsetsCommit(r.ctx, "relance", map[string]map[int32]int64{"commandes.validees.v3": to}); err != nil {
		t.Fatal(err)
	}
	if err := st.Audit(r.ctx, "m.durand", "action.offsets.reset", "demo/relance", map[string]any{"changes": changes}); err != nil {
		t.Fatal(err)
	}
	r.run(12)
	got := about(r.journal(store.EvOffsetsRewound), "relance")
	if len(got) != 1 {
		t.Fatalf("rewinds: %+v", got)
	}
	var d struct {
		By      string
		AuditID int64 `json:"audit_id"`
		Actor   string
		Total   int `json:"partitions_total"`
	}
	if err := json.Unmarshal(got[0].Details, &d); err != nil {
		t.Fatal(err)
	}
	if d.By != "koncierge" || d.AuditID == 0 || d.Actor != "m.durand" || d.Total != 6 || got[0].Severity != store.SevInfo {
		t.Errorf("rewind: %s", got[0].Details)
	}
}
