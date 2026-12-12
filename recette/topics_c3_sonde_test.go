//go:build bench

package recette

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/sasl/plain"
)

// Step 0 of the lot C3a of the v31: the facts of Kafka that the purge up to the position of a group relies on, on a real
// cluster (recette/pass-topics.sh plays 3.9.2 and 4.4.0, with KC_PASS_RUN='^TestTopicsC3Sonde$'). The facts are logged
// as "fact: ..." lines:
//   - the rights: DeleteRecords wants DELETE on the topic, OffsetFetch DESCRIBE on the group and on the topic;
//   - a group with no member (assign(), a tool) holds positions that OffsetFetch reads;
//   - the positions of a deleted group are not answered (the expiry by offsets.retention.minutes, 7 days, does not wait
//     at the bench: the deletion is the same absence);
//   - a purge at the positions of a group leaves the start of each log at that position.
func TestTopicsC3Sonde(t *testing.T) {
	b := tvUp(t)
	const topic, group = "c3-sonde", "c3-sonde-group"
	b.tvTopicWith(topic, 3, nil)
	b.produce(topic, 60, 3)
	ctx := context.Background()

	lim, err := kgo.NewClient(kgo.SeedBrokers(offsSASL...), kgo.ClientID("c3-limited"), kgo.SASL(plain.Auth{User: "limited", Pass: "limited-banc"}.AsMechanism()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(lim.Close)

	deleteRecords := func(cl *kgo.Client, at int64) string {
		req := kmsg.NewPtrDeleteRecordsRequest()
		rt := kmsg.NewDeleteRecordsRequestTopic()
		rt.Topic = topic
		for p := int32(0); p < 3; p++ {
			rp := kmsg.NewDeleteRecordsRequestTopicPartition()
			rp.Partition = p
			rp.Offset = at
			rt.Partitions = append(rt.Partitions, rp)
		}
		req.Topics = append(req.Topics, rt)
		req.TimeoutMillis = 15000
		resp, err := req.RequestWith(ctx, cl)
		if err != nil {
			return "request: " + err.Error()
		}
		out := ""
		for _, rt := range resp.Topics {
			for _, rp := range rt.Partitions {
				out += fmt.Sprintf("p%d=%v(low %d) ", rp.Partition, kerrOf(rp.ErrorCode), rp.LowWatermark)
			}
		}
		return out
	}
	fetch := func(cl *kgo.Client, g string) string {
		rs, err := kadm.NewClient(cl).FetchOffsets(ctx, g)
		if err != nil {
			return "request: " + err.Error()
		}
		out := ""
		rs.Each(func(o kadm.OffsetResponse) { out += fmt.Sprintf("%s/%d=%d(%v) ", o.Topic, o.Partition, o.At, o.Err) })
		return out
	}

	// The rights of the account "limited".
	b.limitedACLs()
	t.Logf("fact: DeleteRecords without DELETE on the topic: %s", deleteRecords(lim, 5))
	b.tool("kafka-acls.sh", "--add", "--allow-principal", "User:limited", "--operation", "Delete", "--topic", topic)
	time.Sleep(time.Second)
	t.Logf("fact: DeleteRecords with DELETE on the topic (to 5): %s", deleteRecords(lim, 5))

	// A group with no member: its positions are read by OffsetFetch.
	if err := b.commitAdmin(group, topic, 3, 12); err != nil {
		t.Fatalf("commit: %v", err)
	}
	t.Logf("fact: positions of a group with no member, read by the administrator: %v", b.committed(group))
	t.Logf("fact: OffsetFetch of the group by 'limited' with DESCRIBE on every group and topic: %s", fetch(lim, group))
	// No DESCRIBE on the group at all: another group, another account state is not playable without removing the ACL.
	b.tool("kafka-acls.sh", "--remove", "--force", "--allow-principal", "User:limited", "--operation", "Describe", "--group", "*")
	time.Sleep(time.Second)
	t.Logf("fact: OffsetFetch of the group by 'limited' without DESCRIBE on the group: %s", fetch(lim, group))
	b.tool("kafka-acls.sh", "--add", "--allow-principal", "User:limited", "--operation", "Describe", "--group", "*")
	b.tool("kafka-acls.sh", "--remove", "--force", "--allow-principal", "User:limited", "--operation", "Describe", "--topic", "*")
	time.Sleep(time.Second)
	t.Logf("fact: OffsetFetch of the group by 'limited' without DESCRIBE on the topic: %s", fetch(lim, group))

	// A partition that the group has no position on: absent from the answer, or -1.
	b.tvTopicWith(topic+"-two", 3, nil)
	b.produce(topic+"-two", 30, 3)
	one := kadm.Offsets{topic + "-two": {0: {Topic: topic + "-two", Partition: 0, At: 4}}}
	if _, err := b.adm.CommitOffsets(ctx, group+"-two", one); err != nil {
		t.Fatalf("commit one partition: %v", err)
	}
	t.Logf("fact: a group with a position on one partition of three: %v", b.committed(group+"-two"))
	rs, err := b.adm.FetchOffsetsForTopics(ctx, group+"-two", topic+"-two")
	if err != nil {
		t.Fatalf("fetch for topics: %v", err)
	}
	line := ""
	rs.Each(func(o kadm.OffsetResponse) { line += fmt.Sprintf("p%d=%d(%v) ", o.Partition, o.At, o.Err) })
	t.Logf("fact: OffsetFetch of the three partitions by name, for a group with one position: %s", line)

	// The purge at the positions of the group: the start of each log is that position.
	t.Logf("fact: DeleteRecords to the positions of the group (12) as the administrator: %s", deleteRecords(b.prod, 12))
	starts, err := b.adm.ListStartOffsets(ctx, topic)
	if err != nil {
		t.Fatal(err)
	}
	starts.Each(func(o kadm.ListedOffset) {
		t.Logf("fact: start of %s/%d after the purge to 12: %d", o.Topic, o.Partition, o.Offset)
	})
	t.Logf("fact: the positions of the group after the purge: %v", b.committed(group))

	// The same, past the end of the log: refused.
	t.Logf("fact: DeleteRecords past the end (to 9999): %s", deleteRecords(b.prod, 9999))

	// A deleted group: its positions are no longer answered.
	rsd, err := b.adm.DeleteGroups(ctx, group)
	if err != nil || rsd[group].Err != nil {
		t.Fatalf("delete group: %v %v", err, rsd)
	}
	t.Logf("fact: positions of the group once it is deleted: %q (as the administrator)", fetch(b.prod, group))
	t.Logf("fact: expiry by offsets.retention.minutes (7 days) not played at the bench: the deleted group is the same absence")
}

func kerrOf(code int16) any {
	if code == 0 {
		return "none"
	}
	return fmt.Sprintf("error %d", code)
}
