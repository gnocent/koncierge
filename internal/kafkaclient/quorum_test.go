package kafkaclient

import (
	"testing"

	"github.com/twmb/franz-go/pkg/kmsg"
)

func replica(id int32, lastFetch int64) kmsg.DescribeQuorumResponseTopicPartitionReplicaState {
	r := kmsg.NewDescribeQuorumResponseTopicPartitionReplicaState()
	r.ReplicaID, r.LastFetchTimestamp = id, lastFetch
	return r
}

// The quorum gives when each node fetched the metadata for the last time: the voters and the
// observers alike, the leader (which fetches from no one: -1) and an older answer (no date) left out.
func TestTheQuorumKeepsWhenEachNodeLastFetched(t *testing.T) {
	resp := kmsg.NewPtrDescribeQuorumResponse()
	topic := kmsg.NewDescribeQuorumResponseTopic()
	p := kmsg.NewDescribeQuorumResponseTopicPartition()
	p.LeaderID, p.LeaderEpoch = 1, 7
	p.CurrentVoters = []kmsg.DescribeQuorumResponseTopicPartitionReplicaState{replica(1, -1), replica(3, 1_700_000_003_000), replica(2, 1_700_000_002_000)}
	p.Observers = []kmsg.DescribeQuorumResponseTopicPartitionReplicaState{replica(5, 1_700_000_005_000), replica(4, 0)}
	topic.Partitions = append(topic.Partitions, p)
	resp.Topics = append(resp.Topics, topic)

	q, err := quorumOf(resp)
	if err != nil {
		t.Fatal(err)
	}
	if q.LeaderID != 1 || q.LeaderEpoch != 7 || len(q.Voters) != 3 || q.Voters[0] != 1 || q.Voters[2] != 3 || len(q.Observers) != 2 || q.Observers[0] != 4 {
		t.Errorf("the quorum: %+v", q)
	}
	want := map[int32]int64{2: 1_700_000_002_000, 3: 1_700_000_003_000, 5: 1_700_000_005_000}
	if len(q.LastFetch) != len(want) {
		t.Fatalf("last fetches: %v", q.LastFetch)
	}
	for id, at := range want {
		if q.LastFetch[id] != at {
			t.Errorf("node %d: %d, want %d", id, q.LastFetch[id], at)
		}
	}
}

// Newest is the most recent date of the answer, fetch or catch-up, of a voter or an observer: what the
// silence of a voter is read against, on the clock of the brokers.
func TestTheQuorumKeepsTheMostRecentDateOfTheAnswer(t *testing.T) {
	resp := kmsg.NewPtrDescribeQuorumResponse()
	topic := kmsg.NewDescribeQuorumResponseTopic()
	p := kmsg.NewDescribeQuorumResponseTopicPartition()
	leader := replica(1, -1)
	leader.LastCaughtUpTimestamp = 1_700_000_009_000
	p.CurrentVoters = []kmsg.DescribeQuorumResponseTopicPartitionReplicaState{leader, replica(2, 1_700_000_002_000)}
	p.Observers = []kmsg.DescribeQuorumResponseTopicPartitionReplicaState{replica(5, 1_700_000_005_000)}
	topic.Partitions = append(topic.Partitions, p)
	resp.Topics = append(resp.Topics, topic)
	q, err := quorumOf(resp)
	if err != nil {
		t.Fatal(err)
	}
	if q.Newest != 1_700_000_009_000 {
		t.Errorf("newest %d", q.Newest)
	}
}
