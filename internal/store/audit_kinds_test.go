package store

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// The actions written by the calls of Audit, AuditBegin and AuditFinish of the code (one line by action), with the nature and
// the family each must have. The kinds of the cluster actions come after, with their four forms.
var auditInventory = []struct{ action, nature, family string }{
	{"login", NatureGesture, FamilyPlatform}, {"login.rescue", NatureGesture, FamilyPlatform},
	{"login.failure", NatureDenied, FamilyPlatform}, {"login.ldap_unavailable", NatureGesture, FamilyPlatform},
	{"user.add", NatureGesture, FamilyPlatform}, {"user.role", NatureGesture, FamilyPlatform}, {"user.passwd", NatureGesture, FamilyPlatform},
	{"user.password", NatureGesture, FamilyPlatform}, {"user.revoke", NatureGesture, FamilyPlatform}, {"user.bootstrap", NatureGesture, FamilyPlatform},
	{"auth.rescue_open", NatureGesture, FamilyPlatform}, {"auth.rescue_refused", NatureGesture, FamilyPlatform},
	{"token.create", NatureGesture, FamilyPlatform}, {"token.revoke", NatureGesture, FamilyPlatform},
	{"platform.create", NatureGesture, FamilyPlatform}, {"platform.revoke", NatureGesture, FamilyPlatform},
	{"platform.refused_address", NatureDenied, FamilyPlatform}, {"platform.refused_person", NatureDenied, FamilyPlatform},
	{"settings.export", NatureGesture, FamilyPlatform}, {"settings.fallback", NatureGesture, FamilyPlatform},
	{"note.create", NatureGesture, FamilyPlatform}, {"note.update", NatureGesture, FamilyPlatform}, {"note.delete", NatureGesture, FamilyPlatform},
	{"annotation.create", NatureGesture, FamilyPlatform}, {"annotation.update", NatureGesture, FamilyPlatform}, {"annotation.delete", NatureGesture, FamilyPlatform},
	{"alert.silence", NatureGesture, FamilyPlatform}, {"alert.unsilence", NatureGesture, FamilyPlatform}, {"alert.take", NatureGesture, FamilyPlatform},
	{"alert.test", NatureGesture, FamilyPlatform}, {"alert.sent", NatureGesture, FamilyPlatform}, {"alert.failed", NatureGesture, FamilyPlatform}, {"alert.dropped", NatureGesture, FamilyPlatform},
	{"koncierge.diagnostic", NatureGesture, FamilyPlatform}, {"koncierge.rights.refresh", NatureGesture, FamilyPlatform},
	{"catalog.update", NatureGesture, FamilyTopics}, {"critical.update", NatureGesture, FamilyTopics},
	{"security.declare", NatureGesture, FamilyACL},
	{"approval.request", NatureGesture, FamilyApprovals}, {"approval.refuse", NatureGesture, FamilyApprovals}, {"approval.withdraw", NatureGesture, FamilyApprovals},
	{"approval.interrupted", NatureGesture, FamilyApprovals}, {"approval.expire", NatureGesture, FamilyApprovals},
	{"messages.saved.add", NatureGesture, FamilyMessages}, {"messages.saved.update", NatureGesture, FamilyMessages}, {"messages.saved.delete", NatureGesture, FamilyMessages},
	{"messages.read", NatureRead, FamilyMessages}, {"messages.tail", NatureRead, FamilyMessages}, {"messages.export", NatureRead, FamilyMessages}, {"messages.keys", NatureRead, FamilyMessages},
	{"assistant.tool", NatureRead, ""},
	{"assistant.speech", NatureRead, ""},
	{"auth.denied", NatureDenied, FamilyPlatform},
	{"unknown.thing", NatureGesture, ""},
}

var auditActionKinds = []struct{ kind, family string }{
	{"topic.create", FamilyTopics}, {"topic.delete", FamilyTopics}, {"topic.config", FamilyTopics}, {"topic.partitions", FamilyTopics},
	{"topic.purge", FamilyTopics}, {"topic.copy", FamilyTopics}, {"topic.replay", FamilyMoves},
	{"offsets.reset", FamilyGroups}, {"offsets.align", FamilyGroups}, {"offsets.clean", FamilyGroups}, {"offsets.delete", FamilyGroups},
	{"offsets.restore", FamilyGroups}, {"offsets.transfer", FamilyGroups},
	{"acl.create", FamilyACL}, {"acl.delete", FamilyACL}, {"quota.set", FamilyACL}, {"quota.delete", FamilyACL},
	{"scram.upsert", FamilyACL}, {"scram.delete", FamilyACL},
	{"connector.create", FamilyConnect}, {"connector.delete", FamilyConnect}, {"connector.config", FamilyConnect},
	{"connector.pause", FamilyConnect}, {"connector.resume", FamilyConnect}, {"connector.restart", FamilyConnect}, {"task.restart", FamilyConnect},
	{"schema.register", FamilySchemas}, {"schema.delete", FamilySchemas}, {"schema.compat", FamilySchemas},
	{"message.produce", FamilyMessages},
	{"placement.drain", FamilyMoves}, {"placement.move", FamilyMoves}, {"placement.rebalance", FamilyMoves},
	{"placement.leaders", FamilyMoves}, {"placement.replication", FamilyMoves}, {"placement.undo", FamilyMoves}, {"placement.cancel", FamilyMoves}, {"placement.unthrottle", FamilyMoves}, {"placement.retry", FamilyMoves},
	{"move.started", FamilyMoves}, {"move.done", FamilyMoves}, {"move.cancel", FamilyMoves}, {"move.lot", FamilyMoves},
	{"replay.done", FamilyMoves}, {"replay.pause", FamilyMoves}, {"replay.cancelled", FamilyMoves},
}

// For every action of the inventory, the Go classification and the SQL one agree, and both say what the table says; a
// failure of the action that Kafka refused for a right is a refusal, a failure for another reason is not.
func TestAuditKindsSQLAndGoAgree(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	type want struct{ nature, family string }
	byID := map[int64]want{}
	add := func(action string, details any, w want) {
		t.Helper()
		if err := st.Audit(ctx, "x", action, "c/t", details); err != nil {
			t.Fatal(err)
		}
		var id int64
		st.Meta.QueryRow(`SELECT max(id) FROM audit`).Scan(&id)
		byID[id] = w
	}
	for _, a := range auditInventory {
		add(a.action, nil, want{a.nature, a.family})
	}
	for _, k := range auditActionKinds {
		for _, p := range actionPrefixes {
			nature := NatureGesture
			add(p+k.kind, map[string]any{"state": "x"}, want{nature, k.family})
		}
		add("action.failed."+k.kind, map[string]any{"error": "describe: TOPIC_AUTHORIZATION_FAILED: not authorized"}, want{NatureDenied, k.family})
		add("action.failed."+k.kind, map[string]any{"error": "broker unreachable"}, want{NatureGesture, k.family})
		add("action.failed."+k.kind, map[string]any{"error": 12}, want{NatureGesture, k.family})
		// Only a failure is a refusal: the text of another form does not count.
		add("action."+k.kind, map[string]any{"error": "CLUSTER_AUTHORIZATION_FAILED"}, want{NatureGesture, k.family})
	}
	add("action.failed.topic.create", nil, want{NatureGesture, FamilyTopics})
	st.Meta.ExecContext(ctx, `INSERT INTO audit(ts, actor, action, target, details) VALUES (1, 'x', 'action.failed.topic.create', 'c/t', 'not json')`)
	var bad int64
	st.Meta.QueryRow(`SELECT max(id) FROM audit`).Scan(&bad)
	byID[bad] = want{NatureGesture, FamilyTopics}

	rows, err := st.Meta.QueryContext(ctx, `SELECT id, action, coalesce(details, ''), `+AuditNatureSQL+`, coalesce(`+AuditFamilySQL+`, '') FROM audit`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var id int64
		var action, details, sn, sf string
		if err := rows.Scan(&id, &action, &details, &sn, &sf); err != nil {
			t.Fatal(err)
		}
		n++
		w := byID[id]
		gn, gf := ClassifyAudit(action, []byte(details))
		if gn != w.nature || gf != w.family {
			t.Errorf("%s %s: Go says %s/%s, want %s/%s", action, details, gn, gf, w.nature, w.family)
		}
		if sn != gn || sf != gf {
			t.Errorf("%s %s: SQL says %s/%s, Go %s/%s", action, details, sn, sf, gn, gf)
		}
	}
	if n != len(byID) {
		t.Errorf("%d rows read, %d written", n, len(byID))
	}
}

// Every family and every nature is one the page offers, and the families have no duplicate: the rules only name families
// that exist.
func TestAuditKindsRulesNameKnownValues(t *testing.T) {
	fams := map[string]bool{}
	for _, f := range AuditFamilies {
		if fams[f] {
			t.Errorf("family %s twice", f)
		}
		fams[f] = true
	}
	for _, r := range familyRules {
		if !fams[r.value] {
			t.Errorf("rule %q gives the family %q, which is not listed", r.prefix, r.value)
		}
	}
	nats := strings.Join(AuditNatures, ",")
	for _, r := range natureRules {
		if !strings.Contains(nats, r.value) {
			t.Errorf("rule %q gives the nature %q, which is not listed", r.prefix, r.value)
		}
	}
}

func TestAuditRightsAreGestures(t *testing.T) {
	if want := []string{"user.add", "user.role", "platform.create", "token.create"}; !slices.Equal(AuditRights, want) {
		t.Errorf("rights: %v", AuditRights)
	}
}
