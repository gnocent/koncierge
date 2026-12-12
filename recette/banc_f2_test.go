//go:build bench

package recette

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

// The v31, lot F2, step 0: the facts of a restart that the plan of the lot leans on, played on the main bench (banc-consoles:
// 12 brokers in KRaft, 3 racks of one machine of 4 brokers) in 3.9.2 and in 4.4.0 (KC_KAFKA_IMAGE changes kafka-a-1 only; the
// other brokers stay in 4.4.0; recette/pass-f2.sh plays both). It must run under `flock /tmp/kc-banc.lock`.
//
// For a clean stop, an abrupt stop (kill) of kafka-a-1, and (4.4.0) the same for the four brokers of the machine host-b:
//   - how long the broker is absent from Metadata (read every 3 s), and what a capture every 30 s would have seen of it;
//   - the share of its leaders it lost at the worst, the replicas out of the ISR at the worst, the time until every ISR is whole;
//   - whether its leaders come back by themselves (auto.leader.rebalance.enable true with a check every 30 s, then false).
//
// An experiment: it logs "fact:" lines and fails only when the bench does not come up.
func TestF2FactsOfRestarts(t *testing.T) {
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	compose := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("docker", append([]string{"compose", "-f", "../banc-consoles/compose.yaml"}, args...)...)
		cmd.Env = append(cmd.Environ(), "KC_KAFKA_IMAGE="+image)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("compose %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	var services []string
	for _, h := range []string{"a", "b", "c"} {
		services = append(services, "host-"+h)
		for j := 1; j <= 4; j++ {
			services = append(services, fmt.Sprintf("kafka-%s-%d", h, j))
		}
	}
	compose(append([]string{"up", "-d", "--wait"}, services...)...)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
	defer cancel()
	t.Logf("fact: image of kafka-a-1 %s", image)
	cl, err := kgo.NewClient(kgo.SeedBrokers("localhost:29092", "localhost:29192", "localhost:29292"), kgo.ClientID("recette-f2"))
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	adm := kadm.NewClient(cl)
	if _, err := adm.CreateTopic(ctx, 24, 3, map[string]*string{"min.insync.replicas": ptr("2")}, "f2-facts"); err != nil {
		t.Logf("create topic: %v", err)
	}

	type view struct {
		present        map[int32]bool
		leaders        map[int32]int
		outOfISR, offl int
	}
	read := func() (view, error) {
		rc, cc := context.WithTimeout(ctx, 8*time.Second)
		defer cc()
		md, err := adm.Metadata(rc, "f2-facts")
		if err != nil {
			return view{}, err
		}
		v := view{present: map[int32]bool{}, leaders: map[int32]int{}}
		for _, b := range md.Brokers {
			v.present[b.NodeID] = true
		}
		for _, td := range md.Topics {
			for _, p := range td.Partitions {
				if p.Leader < 0 {
					v.offl++
				} else {
					v.leaders[p.Leader]++
				}
				if len(p.ISR) < len(p.Replicas) {
					v.outOfISR += len(p.Replicas) - len(p.ISR)
				}
			}
		}
		return v, nil
	}
	waitWhole := func(max time.Duration) (time.Duration, bool) {
		start := time.Now()
		for time.Since(start) < max {
			if v, err := read(); err == nil && len(v.present) == 12 && v.outOfISR == 0 && v.offl == 0 {
				return time.Since(start), true
			}
			time.Sleep(3 * time.Second)
		}
		return time.Since(start), false
	}
	if d, ok := waitWhole(5 * time.Minute); !ok {
		t.Fatalf("the bench is not whole after %v", d)
	}
	setRebalance := func(on bool) {
		t.Helper()
		out, err := exec.Command("docker", "exec", "kafka-b-1", "/opt/kafka/bin/kafka-configs.sh", "--bootstrap-server", "kafka-b:9092",
			"--alter", "--entity-type", "brokers", "--entity-default", "--add-config",
			fmt.Sprintf("auto.leader.rebalance.enable=%v,leader.imbalance.check.interval.seconds=30", on)).CombinedOutput()
		t.Logf("fact: set auto.leader.rebalance.enable=%v (check 30 s): err=%v %s", on, err, strings.TrimSpace(string(out)))
	}

	play := func(label string, containers []string, stop func(), brokers []int32, watch time.Duration) {
		before, err := read()
		if err != nil {
			t.Fatal(err)
		}
		lead0 := 0
		for _, b := range brokers {
			lead0 += before.leaders[b]
		}
		t0 := time.Now()
		stop()
		var absentFrom, absentTo time.Duration = -1, -1
		minLead, maxOut, maxOffl := lead0, 0, 0
		restarted := false
		var wholeAt, leadersBackAt time.Duration = -1, -1
		var samples []bool // 30 s captures: was an absence seen?
		nextCapture := 0 * time.Second
		for time.Since(t0) < watch {
			el := time.Since(t0)
			if !restarted && el > 10*time.Second {
				for _, c := range containers {
					exec.Command("docker", "start", c).Run()
				}
				restarted = true
			}
			v, err := read()
			if err == nil {
				gone := 0
				for _, b := range brokers {
					if !v.present[b] {
						gone++
					}
				}
				now := time.Since(t0)
				if gone > 0 {
					if absentFrom < 0 {
						absentFrom = now
					}
					absentTo = now
				}
				lead := 0
				for _, b := range brokers {
					lead += v.leaders[b]
				}
				minLead = min(minLead, lead)
				maxOut = max(maxOut, v.outOfISR)
				maxOffl = max(maxOffl, v.offl)
				if now >= nextCapture {
					samples = append(samples, gone > 0)
					nextCapture += 30 * time.Second
				}
				if restarted && wholeAt < 0 && len(v.present) == 12 && v.outOfISR == 0 && v.offl == 0 {
					wholeAt = now
				}
				if restarted && leadersBackAt < 0 && lead >= lead0 && lead0 > 0 {
					leadersBackAt = now
				}
			}
			time.Sleep(3 * time.Second)
		}
		seen := 0
		for _, s := range samples {
			if s {
				seen++
			}
		}
		t.Logf("fact: [%s] leaders before %d, minimum %d (%d%% lost); absent from Metadata from +%v to +%v (seen every 3 s; a 30 s capture saw it in %d of %d); at worst %d replicas out of the ISR, %d partitions offline; ISR whole at +%v; leaders back at +%v (-1: not within %v)",
			label, lead0, minLead, 100*(lead0-minLead)/max(lead0, 1), absentFrom.Round(time.Second), absentTo.Round(time.Second), seen, len(samples), maxOut, maxOffl, wholeAt.Round(time.Second), leadersBackAt.Round(time.Second), watch)
		if d, ok := waitWhole(5 * time.Minute); !ok {
			t.Fatalf("[%s] not whole again after %v", label, d)
		}
	}
	docker := func(args ...string) func() {
		return func() {
			if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
				t.Errorf("docker %v: %v %s", args, err, out)
			}
		}
	}
	one := []string{"kafka-a-1"}
	machine := []string{"kafka-b-1", "kafka-b-2", "kafka-b-3", "kafka-b-4"}
	ids := []int32{5, 6, 7, 8}
	// rebalancing true, checked every 30 s: the leaders come back by themselves (the bench's default is true, every 300 s)
	setRebalance(true)
	play("broker clean, rebalance true", one, docker("stop", "-t", "60", "kafka-a-1"), []int32{1}, 4*time.Minute)
	play("broker abrupt, rebalance true", one, docker("kill", "kafka-a-1"), []int32{1}, 3*time.Minute)
	setRebalance(false)
	play("broker clean, rebalance false", one, docker("stop", "-t", "60", "kafka-a-1"), []int32{1}, 3*time.Minute)
	if !strings.Contains(image, "3.9") {
		setRebalance(true)
		play("machine clean, rebalance true", machine, docker(append([]string{"stop", "-t", "60"}, machine...)...), ids, 4*time.Minute)
		play("machine abrupt, rebalance true", machine, docker(append([]string{"kill"}, machine...)...), ids, 3*time.Minute)
	}
	// leave the bench as found
	exec.Command("docker", "exec", "kafka-b-1", "/opt/kafka/bin/kafka-configs.sh", "--bootstrap-server", "kafka-b:9092",
		"--alter", "--entity-type", "brokers", "--entity-default", "--delete-config", "auto.leader.rebalance.enable,leader.imbalance.check.interval.seconds").Run()
}
