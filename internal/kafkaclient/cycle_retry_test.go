package kafkaclient

import (
	"context"
	"sync"
	"testing"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// Like franz-go in its own route, a cycle asks once more for the partitions whose
// broker is no longer the leader or does not know them: their offsets are read in
// the same call, and nothing is said partial.
func TestACycleReadsAgainThePartitionsOfAChangedLeader(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		code      int16
		timestamp int64
		want      int64
	}{
		"not the leader, end":      {kerr.NotLeaderForPartition.Code, -1, 3},
		"unknown partition, end":   {kerr.UnknownTopicOrPartition.Code, -1, 3},
		"not the leader, start":    {kerr.NotLeaderForPartition.Code, -2, 0},
		"unknown partition, start": {kerr.UnknownTopicOrPartition.Code, -2, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fc, cl := fake(t)
			prod, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.RecordPartitioner(kgo.ManualPartitioner()))
			if err != nil {
				t.Fatal(err)
			}
			defer prod.Close()
			for range 3 {
				if err := prod.ProduceSync(context.Background(), &kgo.Record{Topic: "a", Partition: 0, Value: []byte("m")}).FirstErr(); err != nil {
					t.Fatal(err)
				}
			}
			// The first ListOffsets that each broker gets says the partitions it
			// was asked are not its own; the next ones go to the cluster.
			var mu sync.Mutex
			faulted := map[int32]bool{}
			fc.ControlKey(int16(kmsg.ListOffsets), func(req kmsg.Request) (kmsg.Response, error, bool) {
				fc.KeepControl()
				mu.Lock()
				defer mu.Unlock()
				if faulted[fc.CurrentNode()] {
					return nil, nil, false
				}
				faulted[fc.CurrentNode()] = true
				resp := req.ResponseKind().(*kmsg.ListOffsetsResponse)
				for _, tp := range req.(*kmsg.ListOffsetsRequest).Topics {
					out := kmsg.NewListOffsetsResponseTopic()
					out.Topic = tp.Topic
					for _, p := range tp.Partitions {
						res := kmsg.NewListOffsetsResponseTopicPartition()
						res.Partition, res.ErrorCode = p.Partition, tc.code
						out.Partitions = append(out.Partitions, res)
					}
					resp.Topics = append(resp.Topics, out)
				}
				return resp, nil, true
			})
			ctx := Cycle(context.Background())
			read := cl.EndOffsets
			if tc.timestamp == -2 {
				read = cl.StartOffsets
			}
			got, partial, err := read(ctx, nil)
			if err != nil || len(partial) != 0 {
				t.Fatalf("%v, partial %v", err, partial)
			}
			for _, topic := range []string{"a", "b"} {
				for part := int32(0); part < 2; part++ {
					want := int64(0)
					if topic == "a" && part == 0 {
						want = tc.want
					}
					if v, ok := got.Get(topic, part); !ok || v != want {
						t.Errorf("%s/%d: %d, %v, want %d", topic, part, v, ok, want)
					}
				}
			}
		})
	}
}

// commitTo commits offset 5 of a/0 for the groups.
func commitTo(t *testing.T, cl *Client, groups ...string) {
	t.Helper()
	for _, g := range groups {
		offs := kadm.Offsets{}
		offs.Add(kadm.Offset{Topic: "a", Partition: 0, At: 5, LeaderEpoch: -1})
		if _, err := cl.adm.CommitOffsets(context.Background(), g, offs); err != nil {
			t.Fatal(err)
		}
	}
}

// A coordinator that is not available, is loading or has moved, in the search or
// in the answer, costs the groups one new try in the same call, not a cycle
// without their commits. The groups that did answer are not asked again.
func TestACycleReadsAgainTheCommitsOfAMovedCoordinator(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		key  kmsg.Key
		code int16
	}{
		"search, not available": {kmsg.FindCoordinator, kerr.CoordinatorNotAvailable.Code},
		"search, loading":       {kmsg.FindCoordinator, kerr.CoordinatorLoadInProgress.Code},
		"search, moved":         {kmsg.FindCoordinator, kerr.NotCoordinator.Code},
		"answer, not available": {kmsg.OffsetFetch, kerr.CoordinatorNotAvailable.Code},
		"answer, loading":       {kmsg.OffsetFetch, kerr.CoordinatorLoadInProgress.Code},
		"answer, moved":         {kmsg.OffsetFetch, kerr.NotCoordinator.Code},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fc, cl := fake(t)
			groups := []string{"g1", "g2", "g3", "g4", "g5", "g6"}
			commitTo(t, cl, groups...)
			// The first request of the key says every group it holds is in error;
			// the observer counts the groups that every OffsetFetch holds.
			var mu sync.Mutex
			asked, failed := 0, 0
			fc.ControlKey(int16(kmsg.OffsetFetch), func(req kmsg.Request) (kmsg.Response, error, bool) {
				fc.KeepControl()
				mu.Lock()
				asked += len(req.(*kmsg.OffsetFetchRequest).Groups)
				mu.Unlock()
				return nil, nil, false
			})
			fc.ControlKey(int16(tc.key), func(req kmsg.Request) (kmsg.Response, error, bool) {
				mu.Lock()
				defer mu.Unlock()
				switch r := req.(type) {
				case *kmsg.FindCoordinatorRequest:
					resp := req.ResponseKind().(*kmsg.FindCoordinatorResponse)
					for _, k := range r.CoordinatorKeys {
						c := kmsg.NewFindCoordinatorResponseCoordinator()
						c.Key, c.ErrorCode = k, tc.code
						resp.Coordinators = append(resp.Coordinators, c)
					}
					return resp, nil, true
				case *kmsg.OffsetFetchRequest:
					failed += len(r.Groups)
					resp := req.ResponseKind().(*kmsg.OffsetFetchResponse)
					for _, g := range r.Groups {
						rg := kmsg.NewOffsetFetchResponseGroup()
						rg.Group, rg.ErrorCode = g.Group, tc.code
						resp.Groups = append(resp.Groups, rg)
					}
					return resp, nil, true
				}
				return nil, nil, false
			})
			got, groupErrs, err := cl.Commits(Cycle(context.Background()), groups)
			if err != nil || len(groupErrs) != 0 {
				t.Fatalf("%v, errors %v", err, groupErrs)
			}
			for _, g := range groups {
				if c, ok := got[g]["a"][0]; !ok || c.Offset != 5 {
					t.Errorf("%s: %+v, %v", g, c, ok)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if tc.key == kmsg.OffsetFetch && asked != len(groups)+failed {
				t.Errorf("%d groups asked for, %d failed: only those should be asked again", asked, failed)
			}
		})
	}
}
