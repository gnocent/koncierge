//go:build bench

package recette

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// Lot A2b of the v32, step 0 (0a): how a broker leaves, on a real Kafka. The bench is the one of the
// metadata log (banc-consoles/meta, the node 4 is a broker only). For each way of leaving the test
// prints, as "fact:" lines, what the log says about the node 4 (each record, dated against the start
// of the gesture), when Metadata stops listing it, and what DescribeQuorum says of its last fetch
// (as an observer) at that moment and after its return.
//
// The ways: a clean stop of a broker that leads no partition, then one that leads partitions, a kill,
// a kill during the clean stop, a kill followed by a start within 9 s (the session timeout).

// a2bObserver is the last fetch (ms) that DescribeQuorum gives for the node id, and whether it is listed.
func (m *metaTail) a2bObserver(id int32) (present bool, fetch int64) {
	for _, cl := range m.ctls {
		req := kmsg.NewPtrDescribeQuorumRequest()
		rt := kmsg.NewDescribeQuorumRequestTopic()
		rt.Topic = "__cluster_metadata"
		rt.Partitions = append(rt.Partitions, kmsg.NewDescribeQuorumRequestTopicPartition())
		req.Topics = append(req.Topics, rt)
		ctx, cancel := context.WithTimeout(m.ctx, 3*time.Second)
		resp, err := cl.SeedBrokers()[0].Request(ctx, req)
		cancel()
		if err != nil {
			continue
		}
		for _, tp := range resp.(*kmsg.DescribeQuorumResponse).Topics {
			for _, p := range tp.Partitions {
				if p.ErrorCode != 0 {
					continue
				}
				for _, r := range p.Observers {
					if r.ReplicaID == id {
						return true, r.LastFetchTimestamp
					}
				}
				return false, -1
			}
		}
	}
	return false, -1
}

type a2bRun struct {
	name   string
	lo, hi int64
	t0     time.Time
	notes  []string
}

var a2bRecord = regexp.MustCompile(`CreateTime: (\d+) .*payload: (\{"type":"(?:REGISTER_BROKER_RECORD|BROKER_REGISTRATION_CHANGE_RECORD|FENCE_BROKER_RECORD|UNFENCE_BROKER_RECORD|UNREGISTER_BROKER_RECORD)".*)$`)

func TestA2bDepartures(t *testing.T) {
	b := metaUp(t)
	b.startTail()
	m := b.tail
	const led, fol = "kc-a2b-led", "kc-a2b-fol"
	b.tool("kafka-topics.sh", "--create", "--topic", fol, "--replica-assignment", "1:2:4,2:3:4,3:4:1")
	var runs []*a2bRun
	fact := func(r *a2bRun, format string, a ...any) {
		s := fmt.Sprintf("t+%5dms %s", time.Since(r.t0).Milliseconds(), fmt.Sprintf(format, a...))
		r.notes = append(r.notes, s)
		t.Logf("fact: %s: %s", r.name, s)
	}
	absent := func() bool {
		v, err := b.view()
		return err == nil && !v.brokers[4]
	}
	// watch polls Metadata and the quorum until Metadata drops the node 4, and says when, with its last fetch.
	watchLeave := func(r *a2bRun, timeout time.Duration) {
		var lastFetch int64 = -1
		fetchSeen := time.Time{}
		start := time.Now()
		for time.Since(start) < timeout {
			if ok, f := m.a2bObserver(4); ok && f > 0 && f != lastFetch {
				lastFetch, fetchSeen = f, time.Now()
			}
			if absent() {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		fact(r, "Metadata no longer lists the node 4; last fetch read while it ran: %d (read at t+%dms)", lastFetch, fetchSeen.Sub(r.t0).Milliseconds())
		ok, f := m.a2bObserver(4)
		fact(r, "DescribeQuorum then: observer listed %v, last fetch %d (%d ms before now)", ok, f, time.Now().UnixMilli()-f)
		time.Sleep(3 * time.Second)
		ok, f = m.a2bObserver(4)
		fact(r, "3 s later: observer listed %v, last fetch %d (%d ms before now)", ok, f, time.Now().UnixMilli()-f)
	}
	watchBack := func(r *a2bRun, timeout time.Duration) {
		start := time.Now()
		var seenAt time.Duration
		for time.Since(start) < timeout {
			ok, f := m.a2bObserver(4)
			v, err := b.view()
			listed := err == nil && v.brokers[4]
			if ok && f > 0 && seenAt == 0 && time.Now().UnixMilli()-f < 2000 {
				seenAt = time.Since(r.t0)
				fact(r, "DescribeQuorum shows a fresh fetch (%d ms old) while Metadata lists the node 4: %v", time.Now().UnixMilli()-f, listed)
			}
			if listed && v.settled(fol) {
				fact(r, "Metadata lists the node 4 and the ISRs are full")
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		fact(r, "the node 4 is not back after %s", timeout)
	}
	preferred := func() {
		b.tool("kafka-leader-election.sh", "--election-type", "preferred", "--all-topic-partitions")
	}
	run := func(name string, do func(r *a2bRun)) {
		r := &a2bRun{name: name}
		b.waitBack4(180 * time.Second)
		if ok, _ := m.a2bObserver(4); !ok {
			t.Logf("fact: %s: before: the node 4 is not an observer yet", name)
		}
		r.lo = m.catchUp()
		r.t0 = time.Now()
		do(r)
		time.Sleep(2 * time.Second)
		r.hi = m.catchUp()
		runs = append(runs, r)
	}

	run("stop_no_lead", func(r *a2bRun) {
		metaDocker(t, "stop", "-t", "60", "kc-meta-n4")
		fact(r, "docker stop returned")
		watchLeave(r, 60*time.Second)
		metaDocker(t, "start", "kc-meta-n4")
		watchBack(r, 180*time.Second)
	})

	b.tool("kafka-topics.sh", "--create", "--topic", led, "--replica-assignment", "4:1:2,4:2:3")
	b.until("the led topic to be settled", 60*time.Second, func() bool { v, err := b.view(led); return err == nil && v.settled(led) })

	run("stop_leading", func(r *a2bRun) {
		preferred()
		time.Sleep(2 * time.Second)
		r.t0 = time.Now()
		metaDocker(t, "stop", "-t", "60", "kc-meta-n4")
		fact(r, "docker stop returned")
		watchLeave(r, 60*time.Second)
		metaDocker(t, "start", "kc-meta-n4")
		watchBack(r, 180*time.Second)
	})

	run("kill", func(r *a2bRun) {
		preferred()
		time.Sleep(2 * time.Second)
		r.t0 = time.Now()
		metaDocker(t, "kill", "kc-meta-n4")
		fact(r, "docker kill returned")
		watchLeave(r, 90*time.Second)
		metaDocker(t, "start", "kc-meta-n4")
		watchBack(r, 180*time.Second)
	})

	run("kill_during_stop", func(r *a2bRun) {
		preferred()
		time.Sleep(2 * time.Second)
		r.t0 = time.Now()
		done := make(chan struct{})
		go func() {
			exec.Command("docker", "stop", "-t", "60", "kc-meta-n4").Run()
			close(done)
		}()
		time.Sleep(700 * time.Millisecond)
		metaDocker(t, "kill", "kc-meta-n4")
		<-done
		fact(r, "stop then kill returned")
		watchLeave(r, 90*time.Second)
		metaDocker(t, "start", "kc-meta-n4")
		watchBack(r, 180*time.Second)
	})

	run("kill_quick_start", func(r *a2bRun) {
		preferred()
		time.Sleep(2 * time.Second)
		r.t0 = time.Now()
		metaDocker(t, "kill", "kc-meta-n4")
		metaDocker(t, "start", "kc-meta-n4")
		fact(r, "killed and started again at once")
		watchBack(r, 180*time.Second)
		// Metadata still lists the old session: wait for the new registration to reach the log.
		time.Sleep(30 * time.Second)
		ok, f := m.a2bObserver(4)
		fact(r, "30 s later: observer listed %v, last fetch %d ms old", ok, time.Now().UnixMilli()-f)
	})

	// What the log holds for each run.
	chunks := b.dump(runs[len(runs)-1].hi - 1)
	for _, r := range runs {
		for _, c := range chunks {
			if c.last < r.lo || c.first >= r.hi {
				continue
			}
			for _, line := range strings.Split(c.text, "\n") {
				mm := a2bRecord.FindStringSubmatch(line)
				if mm == nil || !strings.Contains(mm[2], `"brokerId":4`) {
					continue
				}
				var ms int64
				fmt.Sscan(mm[1], &ms)
				p := mm[2]
				// the long fields of a registration are dropped
				p = regexp.MustCompile(`"(endPoints|features)":\[.*?\](,|\})`).ReplaceAllString(p, `"$1":[...]$2`)
				if len(p) > 420 {
					p = p[:420]
				}
				t.Logf("fact: %s: log t%+dms %s", r.name, ms-r.t0.UnixMilli(), p)
			}
		}
	}
}
