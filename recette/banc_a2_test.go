//go:build bench

package recette

import (
	"context"
	"crypto/rand"
	"fmt"
	"os/exec"
	"slices"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/plain"
)

// The v31, lot A2, step 0: two facts of Kafka that the plan of the lot leans on, played on the bench of the offsets (four brokers,
// ACLs, the SASL account "limited"), in 3.9.2 and in 4.4.0 (KC_KAFKA_IMAGE; recette/pass-a2.sh plays both):
//
//  1. the four keys of the listeners (listeners, advertised.listeners, listener.security.protocol.map, inter.broker.listener.name)
//     as DescribeConfigs rends them, to the account "limited" (with the rights of the describe) and to the super user: the value,
//     its source, whether it is sensitive;
//  2. a follower stopped for two minutes under a steady write then started again: the size of its replica against the leader's at
//     each reading, and the OffsetLag that DescribeLogDirs gives for it.
//
// An experiment: the test logs "fact:" lines, and fails only when the size of the follower does not climb back after the restart
// (K-1 would then say "unknown").
func TestA2FactsOfListenersAndOfAReturningReplica(t *testing.T) {
	b := offsUp(t)
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	t.Logf("fact: image %s", b.image)

	// 1. The keys of the listeners.
	lim, err := kgo.NewClient(kgo.SeedBrokers(offsSASL...), kgo.ClientID("recette-a2"), kgo.SASL(plain.Auth{User: "limited", Pass: "limited-banc"}.AsMechanism()))
	if err != nil {
		t.Fatal(err)
	}
	defer lim.Close()
	limAdm := kadm.NewClient(lim)
	b.limitedACLs()
	time.Sleep(3 * time.Second)
	keys := []string{"listeners", "advertised.listeners", "listener.security.protocol.map", "inter.broker.listener.name"}
	for _, who := range []struct {
		name string
		adm  *kadm.Client
	}{{"limited", limAdm}, {"super user", b.adm}} {
		for _, id := range []int32{1, 4} { // 4 is a broker only, 1 is a voter too
			cfgs, err := who.adm.DescribeBrokerConfigs(ctx, id)
			if err != nil {
				t.Logf("fact: %s, broker %d: DescribeConfigs fails: %v", who.name, id, err)
				continue
			}
			for _, rc := range cfgs {
				if rc.Err != nil {
					t.Logf("fact: %s, broker %d: refused: %v", who.name, id, rc.Err)
				}
				for _, c := range rc.Configs {
					if slices.Contains(keys, c.Key) {
						v := "<nil>"
						if c.Value != nil {
							v = *c.Value
						}
						t.Logf("fact: %s, broker %d: %s = %s (source %v, sensitive %v)", who.name, id, c.Key, v, c.Source, c.Sensitive)
					}
				}
			}
		}
	}
	t.Logf("fact: the bench sets advertised.listeners on every broker: the case 'not set' (listeners taken instead) is not playable here, the plan keeps its fallback")

	// 2. A follower stopped under write, then started again.
	b.tool("kafka-topics.sh", "--create", "--topic", "a2-gap", "--replica-assignment", "1:2", "--config", "min.insync.replicas=1")
	buf := make([]byte, 64<<10)
	if _, err := rand.Read(buf); err != nil {
		t.Fatal(err)
	}
	stopWrite := make(chan struct{})
	written := make(chan struct{})
	go func() {
		defer close(written)
		for {
			select {
			case <-stopWrite:
				return
			default:
			}
			b.prod.Produce(ctx, &kgo.Record{Topic: "a2-gap", Partition: 0, Value: slices.Clone(buf)}, nil)
			time.Sleep(50 * time.Millisecond) // about 1.2 MiB/s
		}
	}()
	read := func(label string) (leader, follower int64) {
		line := "fact: " + label + ":"
		for _, id := range []int32{1, 2} {
			dirs, err := b.adm.DescribeBrokerLogDirs(ctx, id, nil)
			if err != nil {
				line += fmt.Sprintf(" broker %d: %v;", id, err)
				continue
			}
			found := false
			for _, d := range dirs {
				if p, ok := d.Topics["a2-gap"][0]; ok {
					found = true
					line += fmt.Sprintf(" broker %d: %d bytes, OffsetLag %d, future=%v;", id, p.Size, p.OffsetLag, p.IsFuture)
					if id == 1 {
						leader = p.Size
					} else {
						follower = p.Size
					}
				}
			}
			if !found {
				line += fmt.Sprintf(" broker %d: not listed;", id)
			}
		}
		t.Log(line)
		return
	}
	time.Sleep(10 * time.Second)
	read("before the stop")
	if out, err := exec.Command("docker", "stop", "kc-offsets-n2").CombinedOutput(); err != nil {
		t.Fatalf("stop: %v %s", err, out)
	}
	for range 4 {
		time.Sleep(30 * time.Second)
		read("follower stopped")
	}
	if out, err := exec.Command("docker", "start", "kc-offsets-n2").CombinedOutput(); err != nil {
		t.Fatalf("start: %v %s", err, out)
	}
	var gaps []int64
	for i := range 24 {
		time.Sleep(5 * time.Second)
		l, f := read(fmt.Sprintf("restarted +%ds", (i+1)*5))
		if f > 0 {
			gaps = append(gaps, l-f)
		}
	}
	close(stopWrite)
	<-written
	t.Logf("fact: gap leader minus follower after the restart, by reading: %v", gaps)
	climbs := false
	for i := 1; i < len(gaps); i++ {
		if gaps[i] < gaps[i-1] {
			climbs = true
		}
	}
	if !climbs {
		t.Errorf("the size of the follower does not climb back toward the leader's after the restart: K-1 would say unknown")
	}
}
