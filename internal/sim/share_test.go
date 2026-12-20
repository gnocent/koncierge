package sim

import "testing"

// The preset kafka4 has the groups of the four types, a share group having no commit and a lag of its own.
func TestKafka4GroupsHaveTheirTypes(t *testing.T) {
	c, _ := preset(t, "kafka4")
	topo := read(t, c)
	s := sample(t, c)
	want := map[string][3]string{ // type, protocol type, protocol
		"fraud-scorer":                         {"classic", "consumer", "cooperative-sticky"},
		"commandes-facturation":                {"classic", "consumer", "range"},
		"legacy-kstreams-reporting-app":        {"classic", "consumer", "stream"},
		"flink-commandes-agregation":           {"classic", "", ""},
		"inventory-sync":                       {"consumer", "consumer", "uniform"},
		"prod-paiements-ordres-enrichment-app": {"streams", "streams", ""},
		"notifications-mail-dispatch":          {"share", "share", "simple"},
		"paiements-relances-batch":             {"share", "share", "simple"},
		"securite-alertes-triage":              {"share", "share", "simple"},
	}
	for name, w := range want {
		g := topo.Group(name)
		if g == nil {
			t.Fatalf("no group %s", name)
		}
		if g.Type != w[0] || g.ProtocolType != w[1] || g.Protocol != w[2] {
			t.Errorf("%s: %s %s/%s, want %v", name, g.Type, g.ProtocolType, g.Protocol, w)
		}
		if _, committed := s.Commits[name]; committed == (w[0] == "share") {
			t.Errorf("%s: commits %v, a share group has none and the others have", name, committed)
		}
	}
	if g := topo.Group("paiements-relances-batch"); g.State != "Empty" || len(g.Members) != 0 {
		t.Errorf("share group without member: %s, %d members", g.State, len(g.Members))
	}
	if sl := s.Share["paiements-relances-batch"]; sl.Unreadable != "" || len(sl.Topics["prod.paiements.relances"]) != 3 {
		t.Errorf("share group without member: %+v", sl)
	}
	if sl := s.Share["securite-alertes-triage"]; sl.Unreadable == "" || len(sl.Topics) != 0 {
		t.Errorf("share group that cannot be read: %+v", sl)
	}
	if len(s.Share) != 3 {
		t.Errorf("%d share groups read, want 3", len(s.Share))
	}
	g := topo.Group("notifications-mail-dispatch")
	several := false
	for p := int32(0); p < 6; p++ {
		n := 0
		for _, m := range g.Members {
			for _, q := range m.Assigned["notifications.mail.a-envoyer"] {
				if q == p {
					n++
				}
			}
		}
		if n == 0 {
			t.Errorf("partition %d is held by nobody", p)
		}
		several = several || n > 1
	}
	if !several {
		t.Error("no partition is held by several members")
	}
}

// The groups of every other preset are the classic ones, or the consumer ones of the preset storm: no
// share group, no streams group, nothing to read for a share group.
func TestOtherPresetsHaveNoShareGroup(t *testing.T) {
	for _, name := range []string{"small", "demo", "streams", "manual", "storm", "verdicts", "silent", "retention", "controllers", "meta", "rewind"} {
		t.Run(name, func(t *testing.T) {
			c, _ := preset(t, name)
			topo := read(t, c)
			if len(topo.Groups) == 0 {
				t.Fatal("no group")
			}
			for _, g := range topo.Groups {
				if g.Type != "classic" && g.Type != "consumer" {
					t.Errorf("%s: type %q", g.Name, g.Type)
				}
			}
			if s := sample(t, c); s.Share != nil || len(s.Commits) == 0 {
				t.Errorf("share %v, %d commits", s.Share, len(s.Commits))
			}
		})
	}
}

// A share group gives the epoch of each member and no target; a classic group gives neither.
func TestShareMembersHaveAnEpochAndNoTarget(t *testing.T) {
	c, _ := preset(t, "kafka4")
	topo := read(t, c)
	g := topo.Group("notifications-mail-dispatch")
	if len(g.Members) == 0 {
		t.Fatal("no member")
	}
	for _, m := range g.Members {
		if m.MemberEpoch != nil && *m.MemberEpoch != g.Epoch {
			t.Errorf("share member %s: epoch %d, the group is at %d", m.ID, *m.MemberEpoch, g.Epoch)
		}
		if m.MemberEpoch == nil || m.Target != nil {
			t.Errorf("share member %s: epoch %v, target %v", m.ID, m.MemberEpoch, m.Target)
		}
	}
	for _, m := range topo.Group("fraud-scorer").Members {
		if m.MemberEpoch != nil || m.Target != nil {
			t.Errorf("classic member %s has an epoch or a target", m.ID)
		}
	}
}
