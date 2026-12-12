package source

import (
	"context"
	"testing"

	"koncierge/internal/kafkaclient"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// A broker with two log directories, one of which has failed (KAFKA_STORAGE_ERROR on its own line), is a broker
// that answers: the directory is Offline, the reading is not failed (no Err, nothing in Errors), and the replicas
// of the healthy directory are read.
func TestAnOfflineLogDirIsNotAFailedReading(t *testing.T) {
	fc, k := onFake(t, KafkaOptions{}, kfake.NumBrokers(2), kfake.SeedTopics(2, "a"))
	fc.ControlKey(int16(kmsg.DescribeLogDirs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.(*kmsg.DescribeLogDirsRequest).ResponseKind().(*kmsg.DescribeLogDirsResponse)
		good := kmsg.NewDescribeLogDirsResponseDir()
		good.Dir, good.TotalBytes, good.UsableBytes = "/data/a", 100<<20, 60<<20
		topic := kmsg.NewDescribeLogDirsResponseDirTopic()
		topic.Topic = "a"
		part := kmsg.NewDescribeLogDirsResponseDirTopicPartition()
		part.Partition, part.Size = 0, 4096
		topic.Partitions = append(topic.Partitions, part)
		good.Topics = append(good.Topics, topic)
		resp.Dirs = append(resp.Dirs, good)
		if fc.CurrentNode() == 1 {
			bad := kmsg.NewDescribeLogDirsResponseDir()
			bad.Dir, bad.ErrorCode, bad.TotalBytes, bad.UsableBytes = "/data/b", kerr.KafkaStorageError.Code, -1, -1
			resp.Dirs = append(resp.Dirs, bad)
		}
		return resp, nil, true
	})
	topo, err := k.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var offline []LogDir
	for _, d := range topo.LogDirs {
		if d.Err != "" {
			t.Errorf("a log dir has an error: %+v", d)
		}
		if d.Offline {
			offline = append(offline, d)
		}
	}
	if len(offline) != 1 || offline[0].Broker != 1 || offline[0].Dir != "/data/b" {
		t.Errorf("offline log dirs: %+v", offline)
	}
	if len(topo.LogDirs) != 3 {
		t.Errorf("%d log dirs, want 3: %+v", len(topo.LogDirs), topo.LogDirs)
	}
	for _, e := range topo.Errors {
		t.Errorf("an error is said: %s", e)
	}
	if len(topo.ReplicaSizes) != 2 {
		t.Errorf("replica sizes: %+v", topo.ReplicaSizes)
	}
}

// A replica names its directory only when its broker has more than one: the sizes of a broker with a single directory name none.
func TestAReplicaNamesItsDirectoryOnlyWithSeveral(t *testing.T) {
	dirs := []kafkaclient.LogDir{
		{Broker: 1, Dir: "/a", Total: 10, Usable: 5, Replicas: map[string]map[int32]kafkaclient.ReplicaDir{"t": {0: {Size: 4}}}},
		{Broker: 1, Dir: "/b", Total: 10, Usable: 5, Replicas: map[string]map[int32]kafkaclient.ReplicaDir{"t": {1: {Size: 6}}}},
		{Broker: 2, Dir: "/a", Total: 10, Usable: 5, Replicas: map[string]map[int32]kafkaclient.ReplicaDir{"t": {0: {Size: 4}}}},
	}
	_, sizes, _ := reduceLogDirs(dirs)
	got := map[int32]map[int32]string{}
	for _, r := range sizes {
		if got[r.Broker] == nil {
			got[r.Broker] = map[int32]string{}
		}
		got[r.Broker][r.Partition] = r.Dir
	}
	if got[1][0] != "/a" || got[1][1] != "/b" || got[2][0] != "" {
		t.Errorf("%v", got)
	}
}
