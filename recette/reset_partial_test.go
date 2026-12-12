//go:build bench

package recette

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/plain"
)

// Item T8.4 of the v21 on a real Kafka, on the bench banc-consoles/offsets (recette/pass-offsets.sh partial plays
// 3.9.2 and 4.4.0). Three groups without members are aligned on a fourth one in a single action through /actions
// (offsets.align with groups: a reset takes one group, an alignment several), by Koncierge signed in as the account
// "limited", which has Read on every group and on the topic, except one group that an ACL Deny refuses: the write of
// that group fails and the others go through (nothing makes the action atomic across groups).
//
//   - the failure is said: the answer of the action is an error that names the group refused (and no other), the
//     audit trail holds an entry action.failed.offsets.align with the error and the changes;
//   - Kafka (kafka-consumer-groups --describe) holds the positions of the source on the two groups that were written,
//     and the old ones on the group that was refused;
//   - the Deny lifted, the restoration of the failed entry (offsets.restore) gives back the positions of before on the
//     three groups, checked by the same tool.
//
// The facts that the run finds out are logged as "fact: ..." lines.

const (
	rstTopic = "rst-t"
	rstParts = 3
	rstSrc   = "rst-src-g"
)

// rstGroups are the groups that the action aligns, in the order of their names; the second is refused.
var rstGroups = []string{"rst-a-g", "rst-b-g", "rst-c-g"}

const rstDenied = "rst-b-g"

// commitAt commits a position for each partition, for a group that has no member (what a tool does), and does not
// return before Kafka says (OffsetFetch) that it holds them: a commit made as the internal topic was just created
// answers without error, yet a group has been seen without any position afterwards. A commit that is not read back
// is made again, for 30 seconds at most.
func (b *offsBench) commitAt(group, topic string, at map[int32]int64) {
	b.t.Helper()
	os := kadm.Offsets{}
	for p, o := range at {
		os.AddOffset(topic, p, o, -1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var last error
	for {
		last = b.commitOnce(ctx, group, topic, os, at)
		if last == nil {
			return
		}
		if ctx.Err() != nil {
			b.t.Fatalf("commit %s: %v", group, last)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// commitOnce commits, then reads back what Kafka holds for the group; it says what is missing or wrong.
func (b *offsBench) commitOnce(ctx context.Context, group, topic string, os kadm.Offsets, at map[int32]int64) error {
	rs, err := b.adm.CommitOffsets(ctx, group, os)
	if err == nil {
		err = rs.Error()
	}
	if err != nil {
		return err
	}
	got, err := b.adm.FetchOffsets(ctx, group)
	if err == nil {
		err = got.Error()
	}
	if err != nil {
		return fmt.Errorf("read back: %w", err)
	}
	for p, want := range at {
		if o, ok := got.Lookup(topic, p); !ok || o.At != want {
			return fmt.Errorf("committed %d on %s/%d, Kafka holds %v (found: %v)", want, topic, p, o.At, ok)
		}
	}
	return nil
}

// waitLimitedCommit waits, 30 seconds at most, until Kafka itself says that the account "limited" is refused (refused)
// or accepted (not refused) the commit of the group: an ACL added or removed with kafka-acls.sh is answered once the
// controller has written it, and each broker applies it a moment later, so that an action sent right away can still
// meet the old right. The commit is made at the positions the group already holds, so it changes nothing when it goes
// through. This is the oracle: it does not go through Koncierge.
func (b *offsBench) waitLimitedCommit(group, topic string, at map[int32]int64, refused bool) {
	b.t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(offsSASL...), kgo.ClientID("recette-limited-commit"), kgo.SASL(plain.Auth{User: "limited", Pass: "limited-banc"}.AsMechanism()))
	if err != nil {
		b.t.Fatal(err)
	}
	defer cl.Close()
	adm := kadm.NewClient(cl)
	os := kadm.Offsets{}
	for p, o := range at {
		os.AddOffset(topic, p, o, -1)
	}
	start := time.Now()
	deadline := start.Add(30 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		rs, err := adm.CommitOffsets(ctx, group, os)
		if err == nil {
			err = rs.Error()
		}
		cancel()
		if refused == errors.Is(err, kerr.GroupAuthorizationFailed) && (refused || err == nil) {
			b.t.Logf("fact: Kafka commits for %s as limited, refused=%v, %s after the ACL was written", group, refused, time.Since(start).Round(time.Millisecond))
			return
		}
		if time.Now().After(deadline) {
			b.t.Fatalf("30 s after the ACL, a commit of %s as limited gives %v, want refused=%v", group, err, refused)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// positionsOf is what kafka-consumer-groups says of the groups on the topic: group, then partition.
func (b *offsBench) positionsOf(topic string, groups ...string) map[string]map[int32]int64 {
	b.t.Helper()
	out := map[string]map[int32]int64{}
	for _, g := range groups {
		out[g] = map[int32]int64{}
		for p, pos := range b.groupPositions(g)[topic] {
			if pos.Committed {
				out[g][p] = pos.Current
			}
		}
	}
	return out
}

// waitPositions waits, 30 seconds at most, until kafka-consumer-groups says that each group holds a position on every
// partition of the topic (the tool can answer with nothing for a group whose coordinator has just moved), and
// returns what it last said. It is for the setup only: a count that stays short is left to the caller to refuse.
func (b *offsBench) waitPositions(topic string, parts int, groups ...string) map[string]map[int32]int64 {
	b.t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		out := b.positionsOf(topic, groups...)
		short := ""
		for _, g := range groups {
			if len(out[g]) != parts {
				short = g
			}
		}
		if short == "" || time.Now().After(deadline) {
			return out
		}
		b.t.Logf("positions not read yet (%s holds %v), asking again", short, out[short])
		time.Sleep(time.Second)
	}
}

func TestResetOfSeveralGroupsRefusedForOneByAnACLOnARealKafka(t *testing.T) {
	b := offsUp(t)
	b.limitedACLs()
	// What the account needs to write offsets: Read on the groups and on the topic.
	b.tool("kafka-acls.sh", "--add", "--allow-principal", "User:limited", "--operation", "Read", "--topic", rstTopic)
	b.tool("kafka-acls.sh", "--add", "--allow-principal", "User:limited", "--operation", "Read", "--group", "*")
	b.topic(rstTopic, rstParts)
	b.produce(rstTopic, 60, rstParts)

	// Positions that differ by group and by partition, so that a mix-up of two of them shows.
	b.commitAt(rstSrc, rstTopic, map[int32]int64{0: 15, 1: 16, 2: 17})
	b.commitAt("rst-a-g", rstTopic, map[int32]int64{0: 2, 1: 3, 2: 4})
	b.commitAt("rst-b-g", rstTopic, map[int32]int64{0: 5, 1: 6, 2: 7})
	b.commitAt("rst-c-g", rstTopic, map[int32]int64{0: 8, 1: 9, 2: 10})
	all := append([]string{rstSrc}, rstGroups...)
	before := b.waitPositions(rstTopic, rstParts, all...)
	t.Logf("fact: the positions before, by kafka-consumer-groups: %v", before)
	for g, parts := range before {
		if len(parts) != rstParts {
			t.Fatalf("%s holds %v, want %d positions", g, parts, rstParts)
		}
	}

	s := offsKoncierge(t, offsCluster("banc", offsSASL, offsFastNoStream, offsLimitedSASL+asgActions))
	c := s.client()
	waitFor(t, "the groups to be read", 90*time.Second, func() bool {
		var list struct {
			Items []struct {
				Name string `json:"name"`
			} `json:"items"`
		}
		if c.get("/api/v1/clusters/banc/groups?limit=100", &list) != 200 {
			return false
		}
		n := 0
		for _, g := range list.Items {
			if slices.Contains(all, g.Name) {
				n++
			}
		}
		return n == len(all)
	})

	align := action{"kind": "offsets.align", "groups": rstGroups, "source": rstSrc, "topics": []string{rstTopic}}
	p := c.plan(align)
	if len(p.Blockers) != 0 || len(p.Changes) != len(rstGroups)*rstParts {
		t.Fatalf("the plan of the alignment: %d changes, blockers %+v, want %d changes", len(p.Changes), p.Blockers, len(rstGroups)*rstParts)
	}
	for _, ch := range p.Changes {
		if want := before[ch.Group][ch.Partition]; ch.Old != want || ch.New != before[rstSrc][ch.Partition] {
			t.Errorf("preview %+v: Kafka holds %d, the source holds %d", ch, want, before[rstSrc][ch.Partition])
		}
	}

	// The refusal: Deny wins over the Allow of every group.
	b.tool("kafka-acls.sh", "--add", "--deny-principal", "User:limited", "--operation", "Read", "--group", rstDenied)
	b.waitLimitedCommit(rstDenied, rstTopic, before[rstDenied], true)
	status, body := c.execute(align, p, p.Confirm)
	t.Logf("fact: the answer of the action while %s is refused: %d %s", rstDenied, status, shortened(body))
	if status == 200 {
		t.Fatalf("the action was told done while %s is refused: %s", rstDenied, body)
	}
	if !strings.Contains(string(body), rstDenied) || !strings.Contains(string(body), "GROUP_AUTHORIZATION_FAILED") {
		t.Errorf("the answer does not name %s with GROUP_AUTHORIZATION_FAILED: %s", rstDenied, body)
	}
	t.Logf("fact: the limit: neither the answer nor the audit says which groups were written; only the group refused is named, and what was written is read in Kafka")

	// Kafka: the two groups written hold the positions of the source, the refused one holds its own.
	partial := b.waitPositions(rstTopic, rstParts, all...)
	t.Logf("fact: the positions after the partial failure, by kafka-consumer-groups: %v", partial)
	for _, g := range rstGroups {
		want := before[rstSrc]
		if g == rstDenied {
			want = before[g]
		}
		if fmt.Sprint(partial[g]) != fmt.Sprint(want) {
			t.Errorf("%s holds %v after the failure, want %v", g, partial[g], want)
		}
	}
	if fmt.Sprint(partial[rstSrc]) != fmt.Sprint(before[rstSrc]) {
		t.Errorf("the source moved: %v, was %v", partial[rstSrc], before[rstSrc])
	}

	// The audit trail.
	var journal []struct {
		ID      int64           `json:"id"`
		Action  string          `json:"action"`
		Target  string          `json:"target"`
		Details json.RawMessage `json:"details"`
	}
	if c.get("/api/v1/audit?cluster=banc", &journal) != 200 {
		t.Fatal("the audit trail is not readable")
	}
	var failedID int64
	for _, e := range journal {
		if e.Action != "action.failed.offsets.align" {
			continue
		}
		failedID = e.ID
		var d struct {
			Error   string `json:"error"`
			Changes []struct {
				Group string `json:"group"`
			} `json:"changes"`
		}
		if err := json.Unmarshal(e.Details, &d); err != nil {
			t.Fatalf("the details of the entry %d: %v: %s", e.ID, err, e.Details)
		}
		t.Logf("fact: audit entry %d %s %s: error %q, %d changes", e.ID, e.Action, e.Target, d.Error, len(d.Changes))
		if !strings.Contains(d.Error, rstDenied) || len(d.Changes) != len(rstGroups)*rstParts {
			t.Errorf("the entry says %q and holds %d changes, want the group %s named and %d changes", d.Error, len(d.Changes), rstDenied, len(rstGroups)*rstParts)
		}
	}
	if failedID == 0 {
		t.Fatalf("no entry action.failed.offsets.align in the audit trail: %s", shortened(mustJSON(journal)))
	}

	// The Deny lifted, the restoration of the failed entry gives the positions of before back on the three groups.
	b.tool("kafka-acls.sh", "--remove", "--deny-principal", "User:limited", "--operation", "Read", "--group", rstDenied, "--force")
	b.waitLimitedCommit(rstDenied, rstTopic, before[rstDenied], false)
	restore := action{"kind": "offsets.restore", "audit_id": failedID}
	rp := c.plan(restore)
	groupsRestored := map[string]int{}
	for _, ch := range rp.Changes {
		groupsRestored[ch.Group]++
	}
	t.Logf("fact: the restoration of entry %d plans %d changes: %v, blockers %+v", failedID, len(rp.Changes), groupsRestored, rp.Blockers)
	if len(rp.Blockers) != 0 {
		t.Fatalf("the restoration is blocked: %+v", rp.Blockers)
	}
	if groupsRestored[rstDenied] != 0 || groupsRestored["rst-a-g"] != rstParts || groupsRestored["rst-c-g"] != rstParts {
		t.Errorf("the restoration plans %v: the two groups that were written have to be given back, not the one that was not", groupsRestored)
	}
	if status, body := c.execute(restore, rp, rp.Confirm); status != 200 {
		t.Fatalf("restore: %d %s", status, body)
	}
	after := b.waitPositions(rstTopic, rstParts, all...)
	t.Logf("fact: the positions after the restoration, by kafka-consumer-groups: %v", after)
	if fmt.Sprint(after) != fmt.Sprint(before) {
		t.Errorf("the positions after the restoration are %v, were %v", after, before)
	}
	restored := false
	if c.get("/api/v1/audit?cluster=banc", &journal) == 200 {
		for _, e := range journal {
			restored = restored || e.Action == "action.offsets.restore"
		}
	}
	if !restored {
		t.Errorf("the restoration is not in the audit trail")
	}
}

// shortened is a body cut for the log.
func shortened(b []byte) string { return shorten(string(b), 600) }

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
