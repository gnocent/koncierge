//go:build bench

package recette

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// The rights of Kafka that a replay takes, found by trying: on the secured mini-bench, Koncierge
// signs in as kc, a SCRAM account that is no super user, with the rights of a read-only
// collection and nothing on the messages. recette/pass-security.sh plays it with the tests of the
// security, on 3.9.2 and on 4.4.0. The findings are logged as "fact: ..." lines.

// removeACL removes the ACLs of one operation of a principal on a resource.
func (b *secureBench) removeACL(principal string, typ kmsg.ACLResourceType, name string, op kmsg.ACLOperation) {
	b.t.Helper()
	req := kmsg.NewPtrDeleteACLsRequest()
	f := kmsg.NewDeleteACLsRequestFilter()
	f.ResourceType, f.ResourcePatternType, f.Operation, f.PermissionType = typ, kmsg.ACLResourcePatternTypeLiteral, op, kmsg.ACLPermissionTypeAny
	f.ResourceName = &name
	f.Principal = &principal
	req.Filters = append(req.Filters, f)
	resp, err := req.RequestWith(context.Background(), b.admin)
	if err != nil {
		b.t.Fatal(err)
	}
	for _, r := range resp.Results {
		if e := kerr.ErrorForCode(r.ErrorCode); e != nil {
			b.t.Fatalf("delete ACL: %v", e)
		}
	}
}

func TestReplayRightsOnARealKafka(t *testing.T) {
	b := secureUp(t)
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	t.Logf("fact: replay rights, image %s", image)

	for _, name := range []string{"rp-src", "rp-a", "rp-b", "rp-c", "rp-d"} {
		b.topic(name, 2, nil)
	}
	for p := int32(0); p < 2; p++ {
		b.produce("rp-src", p, 50, nil)
	}
	// The rights of a read-only collection, those of the README, and nothing on the messages.
	b.addACLs(slices.Concat(
		acls(yes, "User:kc", clus, lit, "kafka-cluster", kmsg.ACLOperationDescribe, kmsg.ACLOperationDescribeConfigs, kmsg.ACLOperationAlter, kmsg.ACLOperationAlterConfigs),
		acls(yes, "User:kc", tpc, lit, "*", kmsg.ACLOperationDescribe, kmsg.ACLOperationDescribeConfigs),
		acls(yes, "User:kc", grp, lit, "*", kmsg.ACLOperationDescribe),
	)...)

	cfg := fmt.Sprintf(`  - id: secure
    name: secure
    bootstrap: [%s]
    sasl: {mechanism: SCRAM-SHA-512, username: kc, password: kc-banc}
    tls: {enabled: true, ca_file: %s}
    collect: {topology_interval: 2s, offsets_interval: 2s, config_interval: 2s}
    actions: {enabled: true}
`, secureBroker, filepath.ToSlash(b.ca))
	s := start(t, "auth:\n  mode: none\n", cfg)
	c := s.client()
	waitFor(t, "the topics to be read", 60*time.Second, func() bool {
		var sum summary
		return c.get("/api/v1/clusters/secure/summary", &sum) == 200 && sum.Counts.Topics >= 5
	})
	settle := func() { time.Sleep(2 * time.Second) } // the brokers apply an ACL a moment after they answer
	path := func(rest string) string { return "/api/v1/clusters/secure" + rest }

	// try previews the replay of rp-src to a target, runs it, and says how it ended.
	type outcome struct {
		planStatus int
		blockers   []string
		planBody   string
		state      string
		reason     string
		written    int64
	}
	try := func(target string) outcome {
		t.Helper()
		a := action{"kind": "topic.replay", "topic": "rp-src", "target": target}
		var out outcome
		status, raw := c.do("POST", path("/actions/plan"), a)
		out.planStatus = status
		if status != 200 {
			out.planBody = strings.TrimSpace(string(raw))
			return out
		}
		var p actionPlan
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		for _, n := range p.Blockers {
			out.blockers = append(out.blockers, n.Code)
		}
		if len(p.Blockers) > 0 {
			return out
		}
		status, raw = c.do("POST", path("/actions/execute"), action{"kind": "topic.replay", "topic": "rp-src", "target": target, "fingerprint": p.Fingerprint, "confirm": p.Confirm})
		if status != 200 {
			out.state = fmt.Sprintf("execute %d %s", status, strings.TrimSpace(string(raw)))
			return out
		}
		var res struct {
			Result struct {
				Replay int64 `json:"replay"`
			} `json:"result"`
		}
		json.Unmarshal(raw, &res)
		var job ecoJob
		waitFor(t, "the replay to end or to pause", 90*time.Second, func() bool {
			var got struct {
				Job ecoJob `json:"job"`
			}
			c.get(path(fmt.Sprintf("/replays/%d", res.Result.Replay)), &got)
			job = got.Job
			return job.State != "running"
		})
		out.state, out.reason = job.State, job.Reason
		if job.State == "paused" {
			c.do("POST", path(fmt.Sprintf("/replays/%d/cancel", res.Result.Replay)), nil)
		}
		ends, err := b.adm.ListEndOffsets(context.Background(), target)
		if err != nil {
			t.Fatal(err)
		}
		ends.Each(func(o kadm.ListedOffset) { out.written += o.Offset })
		return out
	}

	// A. Neither Read on the source nor Write on the target.
	a := try("rp-a")
	t.Logf("fact: with no Read on the source and no Write on the target, the preview answers HTTP %d, blockers %v, %s", a.planStatus, a.blockers, a.planBody)
	if a.planStatus != 502 || !strings.Contains(a.planBody, "kafka_denied") || !strings.Contains(a.planBody, "Read on the topic") {
		t.Errorf("the preview of a replay for an account that may not read the source: %+v", a)
	}

	// B. Read on the source: the preview counts; Write is still missing on the target.
	b.addACLs(acls(yes, "User:kc", tpc, lit, "rp-src", kmsg.ACLOperationRead)...)
	settle()
	bb := try("rp-b")
	t.Logf("fact: with Read on the source only, the preview answers HTTP %d, blockers %v; the replay ends %q (%s), %d messages in the target", bb.planStatus, bb.blockers, bb.state, bb.reason, bb.written)
	if bb.planStatus != 200 || len(bb.blockers) != 0 {
		t.Errorf("Read on the source should be enough for the preview: %+v", bb)
	}
	if bb.state != "paused" || !strings.Contains(bb.reason, "needs Write on the topic") || bb.written != 0 {
		t.Errorf("the replay of an account with no Write on the target: %+v", bb)
	}

	// C. IdempotentWrite on the cluster is not Write on the target.
	b.addACLs(acls(yes, "User:kc", clus, lit, "kafka-cluster", kmsg.ACLOperationIdempotentWrite)...)
	settle()
	cc := try("rp-c")
	t.Logf("fact: with Read on the source and IdempotentWrite on the cluster, the replay ends %q (%s), %d messages in the target", cc.state, cc.reason, cc.written)
	if cc.state != "paused" || !strings.Contains(cc.reason, "needs Write on the topic") || cc.written != 0 {
		t.Errorf("the replay of an account with IdempotentWrite on the cluster but no Write on the target: %+v", cc)
	}
	b.removeACL("User:kc", clus, "kafka-cluster", kmsg.ACLOperationIdempotentWrite)

	// D. Write on the target: enough, without IdempotentWrite.
	b.addACLs(acls(yes, "User:kc", tpc, lit, "rp-d", kmsg.ACLOperationWrite)...)
	settle()
	d := try("rp-d")
	t.Logf("fact: with Read on the source and Write on the target (no IdempotentWrite), the replay ends %q, %d messages in the target (100 expected)", d.state, d.written)
	if d.state != "done" || d.written != 100 {
		t.Errorf("Read on the source and Write on the target should be enough: %+v", d)
	}
}
