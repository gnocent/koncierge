package kafkaclient

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/kversion"

	"koncierge/internal/config"
)

// fakeShare is a cluster whose DescribeShareGroupOffsets answers what the test chose, kfake not
// letting a test choose a Lag. It keeps what was asked.
type fakeShare struct {
	mu    sync.Mutex
	asked [][]kmsg.DescribeShareGroupOffsetsRequestGroup // one entry per request
	by    map[string]func(*kmsg.DescribeShareGroupOffsetsResponseGroup)
}

func newFakeShare(t *testing.T, versions *kversion.Versions, by map[string]func(*kmsg.DescribeShareGroupOffsetsResponseGroup)) (*fakeShare, *Client) {
	t.Helper()
	opts := []kfake.Opt{kfake.NumBrokers(3), kfake.SeedTopics(2, "a", "b")}
	if versions != nil {
		opts = append(opts, kfake.MaxVersions(versions))
	}
	fc, err := kfake.NewCluster(opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	f := &fakeShare{by: by}
	fc.ControlKey(int16(kmsg.DescribeShareGroupOffsets), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.DescribeShareGroupOffsetsRequest)
		resp := req.ResponseKind().(*kmsg.DescribeShareGroupOffsetsResponse)
		f.mu.Lock()
		f.asked = append(f.asked, slices.Clone(r.Groups))
		f.mu.Unlock()
		for _, g := range r.Groups {
			out := kmsg.NewDescribeShareGroupOffsetsResponseGroup()
			out.GroupID = g.GroupID
			if fill := f.by[g.GroupID]; fill != nil {
				fill(&out)
			}
			resp.Groups = append(resp.Groups, out)
		}
		return resp, nil, true
	})
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return f, cl
}

// part is one partition of the answer.
func part(id int32, start, lag int64) kmsg.DescribeShareGroupOffsetsResponseGroupTopicPartition {
	p := kmsg.NewDescribeShareGroupOffsetsResponseGroupTopicPartition()
	p.Partition, p.StartOffset, p.Lag = id, start, lag
	return p
}

func topic(name string, parts ...kmsg.DescribeShareGroupOffsetsResponseGroupTopicPartition) kmsg.DescribeShareGroupOffsetsResponseGroupTopic {
	t := kmsg.NewDescribeShareGroupOffsetsResponseGroupTopic()
	t.Topic, t.Partitions = name, parts
	return t
}

func (f *fakeShare) requests() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.asked)
}

// The lag is the Lag of the broker, and the start is only the start: a group up to date has a lag
// of 0 though its start stays far behind the end (essay A1: Lag 0, start 0, end 100), a slow one
// the lag of the broker whatever the start.
func TestShareLagIsTheLagOfTheBrokerNotEndMinusStart(t *testing.T) {
	_, cl := newFakeShare(t, nil, map[string]func(*kmsg.DescribeShareGroupOffsetsResponseGroup){
		"uptodate": func(g *kmsg.DescribeShareGroupOffsetsResponseGroup) {
			g.Topics = append(g.Topics, topic("a", part(0, 0, 0)))
		},
		"slow": func(g *kmsg.DescribeShareGroupOffsetsResponseGroup) {
			g.Topics = append(g.Topics, topic("a", part(0, 298, 453), part(1, 10, 5)), topic("b", part(0, 0, 7)))
		},
	})
	got := cl.ShareLags(context.Background(), []string{"slow", "uptodate"})
	if p := got["uptodate"].Topics["a"][0]; got["uptodate"].Err != nil || p.Err != nil || p.Lag != 0 || p.Start != 0 {
		t.Errorf("up to date: %+v", got["uptodate"])
	}
	slow := got["slow"]
	if slow.Err != nil || len(slow.Topics) != 2 || len(slow.Topics["a"]) != 2 {
		t.Fatalf("slow: %+v", slow)
	}
	if p := slow.Topics["a"][0]; p.Err != nil || p.Lag != 453 || p.Start != 298 {
		t.Errorf("slow a/0: %+v", p)
	}
	if p := slow.Topics["b"][0]; p.Lag != 7 {
		t.Errorf("slow b/0: %+v", p)
	}
}

// Topics are never named, so that the broker gives all of them (the only way to see the topics of
// a group without member), and the groups of one coordinator go in one request.
func TestShareLagAsksWithNoTopicsAndOncePerCoordinator(t *testing.T) {
	f, cl := newFakeShare(t, nil, map[string]func(*kmsg.DescribeShareGroupOffsetsResponseGroup){
		"empty": func(g *kmsg.DescribeShareGroupOffsetsResponseGroup) {
			g.Topics = append(g.Topics, topic("a", part(0, 3, 509)))
		},
	})
	groups := []string{"empty", "g1", "g2", "g3", "g4", "g5", "g6"}
	got := cl.ShareLags(context.Background(), groups)
	if p := got["empty"].Topics["a"][0]; p.Lag != 509 || p.Err != nil {
		t.Errorf("a group without member, read from its state: %+v", got["empty"])
	}
	seen := map[string]int{}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.asked) > 3 {
		t.Errorf("%d requests for 3 coordinators", len(f.asked))
	}
	for _, req := range f.asked {
		for _, g := range req {
			seen[g.GroupID]++
			if g.Topics != nil {
				t.Errorf("group %s: topics named: %+v", g.GroupID, g.Topics)
			}
		}
	}
	for _, g := range groups {
		if seen[g] != 1 {
			t.Errorf("group %s asked %d times", g, seen[g])
		}
	}
}

// What cannot be read is said with its cause, never as a lag of 0.
func TestShareLagUnreadableIsNeverZero(t *testing.T) {
	denied := func(g *kmsg.DescribeShareGroupOffsetsResponseGroup) {
		g.ErrorCode = kerr.GroupAuthorizationFailed.Code
	}
	_, cl := newFakeShare(t, nil, map[string]func(*kmsg.DescribeShareGroupOffsetsResponseGroup){
		"denied": denied,
		"notread": func(g *kmsg.DescribeShareGroupOffsetsResponseGroup) {
			g.Topics = append(g.Topics, topic("a", part(0, -1, -1), part(1, 4, 12)))
		},
		"broken": func(g *kmsg.DescribeShareGroupOffsetsResponseGroup) {
			p := part(0, -1, -1)
			p.ErrorCode = kerr.UnknownServerError.Code
			msg := "state is loading"
			p.ErrorMessage = &msg
			g.Topics = append(g.Topics, topic("a", p))
		},
		"ghost": func(g *kmsg.DescribeShareGroupOffsetsResponseGroup) {
			g.ErrorCode = kerr.GroupIDNotFound.Code
		},
	})
	got := cl.ShareLags(context.Background(), []string{"denied", "notread", "broken", "ghost"})
	if g := got["denied"]; !errors.Is(g.Err, kerr.GroupAuthorizationFailed) || len(g.Topics) != 0 {
		t.Errorf("denied: %+v", g)
	}
	nr := got["notread"]
	if nr.Err != nil || !errors.Is(nr.Topics["a"][0].Err, ErrShareLagNotRead) || nr.Topics["a"][0].Lag != -1 {
		t.Errorf("a lag of -1 is not read: %+v", nr)
	}
	if p := nr.Topics["a"][1]; p.Err != nil || p.Lag != 12 {
		t.Errorf("the other partition is read: %+v", p)
	}
	if p := got["broken"].Topics["a"][0]; !errors.Is(p.Err, kerr.UnknownServerError) || p.Lag != -1 {
		t.Errorf("an error of the partition: %+v", p)
	}
	// A group that does not exist has no topic and nothing is wrong with it.
	if g := got["ghost"]; g.Err != nil || len(g.Topics) != 0 {
		t.Errorf("ghost: %+v", g)
	}
}

// A broker that knows the request in v0 only gives no lag: unreadable, not 0.
func TestShareLagOfAVersionZeroBrokerIsUnreadable(t *testing.T) {
	v := kversion.V4_0_0()
	v.SetMaxKeyVersion(int16(kmsg.DescribeShareGroupOffsets), 0)
	_, cl := newFakeShare(t, v, map[string]func(*kmsg.DescribeShareGroupOffsetsResponseGroup){
		"g": func(g *kmsg.DescribeShareGroupOffsetsResponseGroup) {
			g.Topics = append(g.Topics, topic("a", part(0, 5, 40)))
		},
	})
	p := cl.ShareLags(context.Background(), []string{"g"})["g"].Topics["a"][0]
	if !errors.Is(p.Err, ErrShareLagNotRead) || p.Lag != -1 || p.Start != 5 {
		t.Errorf("v0: %+v", p)
	}
}

// Kafka 3.9 does not have the request: the groups are unreadable for that, no error to raise.
func TestShareLagOnKafka39(t *testing.T) {
	f, cl := newFakeShare(t, kversion.V3_9_0(), nil)
	got := cl.ShareLags(context.Background(), []string{"g"})
	if g := got["g"]; !errors.Is(g.Err, ErrShareUnsupported) || len(g.Topics) != 0 {
		t.Errorf("3.9: %+v", g)
	}
	if f.requests() != 0 {
		t.Errorf("3.9 answered %d requests it does not have", f.requests())
	}
}

// Without a share group nothing is sent.
func TestShareLagWithoutGroupSendsNothing(t *testing.T) {
	f, cl := newFakeShare(t, nil, nil)
	if got := cl.ShareLags(context.Background(), nil); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	if f.requests() != 0 {
		t.Errorf("%d requests", f.requests())
	}
}
