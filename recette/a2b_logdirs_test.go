//go:build bench

package recette

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Lot A2b of the v32, step 1 (0b): what the registration of a broker says of its log directories
// when it comes back. The node 4 of the bench has two directories (compose.jbod.yaml). Each way of
// coming back is: stopped (cleanly), the second directory changed on disk as root, started again.
// The registrations of the node 4 are printed from the log (incarnation, epoch, logDirs).

var a2bRegister = regexp.MustCompile(`"type":"REGISTER_BROKER_RECORD".*?"brokerId":4,.*?"incarnationId":"([^"]*)","brokerEpoch":(\d+).*?"logDirs":(\[[^\]]*\])`)

func TestA2bLogDirs(t *testing.T) {
	b := metaUp(t, "compose.jbod.yaml")
	b.startTail()
	m := b.tail
	const topic = "kc-a2b-dirs"
	b.tool("kafka-topics.sh", "--create", "--topic", topic, "--replica-assignment", "1:2:4,2:3:4,3:4:1")
	root := func(cmd string) string {
		out, err := execDocker("exec", "-u", "root", "kc-meta-n4", "sh", "-c", cmd)
		if err != nil {
			t.Logf("fact: root %q: %v %s", cmd, err, strings.TrimSpace(out))
		}
		return out
	}
	// pre copies a script that the entrypoint runs, as the user of Kafka, just before the start.
	pre := func(script string) {
		f := filepath.Join(t.TempDir(), "kc-pre.sh")
		if err := os.WriteFile(f, []byte(script+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := execDocker("cp", f, "kc-meta-n4:/tmp/kc-pre.sh"); err != nil {
			t.Fatalf("docker cp: %v %s", err, out)
		}
	}
	t.Logf("fact: directories of the node 4 at the start: %s", strings.Join(strings.Fields(root("ls -d /tmp/kraft-logs*; grep directory.id /tmp/kraft-logs*/meta.properties")), " "))
	type win struct {
		name   string
		lo, hi int64
	}
	var wins []win
	way := func(name, change string) bool {
		b.waitBack4(180 * time.Second)
		lo := m.catchUp()
		metaDocker(t, "stop", "-t", "60", "kc-meta-n4")
		b.until("the node 4 to leave", 60*time.Second, func() bool { v, err := b.view(); return err == nil && !v.brokers[4] })
		if change != "" {
			pre(change)
		}
		metaDocker(t, "start", "kc-meta-n4")
		d := func() time.Duration {
			start := time.Now()
			for time.Since(start) < 60*time.Second {
				v, err := b.view(topic)
				if err == nil && v.brokers[4] && v.settled(topic) {
					return time.Since(start)
				}
				time.Sleep(200 * time.Millisecond)
			}
			return -1
		}()
		if d < 0 {
			v, err := b.view(topic)
			t.Logf("fact: %s: the node 4 did not come back within 60 s (in Metadata: %v, settled: %v, error: %v)", name, v.brokers[4], v.settled(topic), err)
			out, _ := execDocker("logs", "--tail", "60", "kc-meta-n4")
			for _, l := range strings.Split(out, "\n") {
				if strings.Contains(l, "ERROR") || strings.Contains(l, "Exception") || strings.Contains(l, "WARN") || strings.Contains(l, "ffline") || strings.Contains(l, "kraft-logs2") {
					if len(l) > 260 {
						l = l[:260]
					}
					t.Logf("fact: %s: broker log: %s", name, l)
				}
			}
			wins = append(wins, win{name, lo, m.catchUp()})
			return false
		}
		t.Logf("fact: %s: the node 4 is back in Metadata after %s", name, d.Round(100*time.Millisecond))
		time.Sleep(3 * time.Second)
		wins = append(wins, win{name, lo, m.catchUp()})
		t.Logf("fact: %s: directories after: %s", name, strings.Join(strings.Fields(root("ls -d /tmp/kraft-logs*; ls /tmp/kraft-logs2 2>&1 | head -3; grep directory.id /tmp/kraft-logs*/meta.properties 2>&1")), " "))
		out, _ := execDocker("logs", "--tail", "400", "kc-meta-n4")
		for _, l := range strings.Split(out, "\n") {
			if strings.Contains(l, "kraft-logs2") && (strings.Contains(l, "ERROR") || strings.Contains(l, "WARN") || strings.Contains(l, "offline") || strings.Contains(l, "Failed") || strings.Contains(l, "Formatting")) {
				if len(l) > 260 {
					l = l[:260]
				}
				t.Logf("fact: %s: broker log: %s", name, l)
			}
		}
		return true
	}
	// heal brings a broker that did not start back: stop, run the repair as the broker's user, start.
	heal := func(script string) {
		metaDocker(t, "stop", "-t", "30", "kc-meta-n4")
		pre(script)
		metaDocker(t, "start", "kc-meta-n4")
		b.waitBack4(180 * time.Second)
	}
	formatCmd := "mkdir -p /tmp/kraft-logs2; rm -rf /tmp/kraft-logs2/* /tmp/kraft-logs2/.[a-z]*; printf 'process.roles=broker\\nnode.id=4\\nlog.dirs=/tmp/kraft-logs,/tmp/kraft-logs2\\ncontroller.quorum.voters=1@kc-meta-n1:9093\\ncontroller.listener.names=CONTROLLER\\nlisteners=PLAINTEXT://:9092\\n' > /tmp/f.properties; /opt/kafka/bin/kafka-storage.sh format --ignore-formatted -t koncierge-meta-0001 -c /tmp/f.properties"
	report := func() {
		chunks := b.dump(wins[len(wins)-1].hi - 1)
		for _, w := range wins {
			for _, c := range chunks {
				if c.last < w.lo || c.first >= w.hi {
					continue
				}
				for _, line := range strings.Split(c.text, "\n") {
					if mm := a2bRegister.FindStringSubmatch(line); mm != nil {
						t.Logf("fact: %s: registration incarnation %s epoch %s logDirs %s", w.name, mm[1], mm[2], mm[3])
					}
				}
			}
		}
	}
	defer func() {
		if len(wins) > 0 {
			report()
		}
	}()
	way("plain_restart", "")
	// A new, formatted directory (a disk replaced and formatted by the operator).
	way("second_new_formatted", "rm -rf /tmp/kraft-logs2/* /tmp/kraft-logs2/.[a-z]*; printf 'process.roles=broker\\nnode.id=4\\nlog.dirs=/tmp/kraft-logs,/tmp/kraft-logs2\\ncontroller.quorum.voters=1@kc-meta-n1:9093\\ncontroller.listener.names=CONTROLLER\\nlisteners=PLAINTEXT://:9092\\n' > /tmp/f.properties; /opt/kafka/bin/kafka-storage.sh format --ignore-formatted -t koncierge-meta-0001 -c /tmp/f.properties")
	way("plain_restart_again", "")
	// An unreadable directory: the broker starts without it, or does not start.
	if !way("second_unreadable", "chmod 000 /tmp/kraft-logs2") {
		heal("chmod 755 /tmp/kraft-logs2")
	}
	// The directory is gone (the whole directory, not its content).
	if !way("second_deleted", "rm -rf /tmp/kraft-logs2") {
		heal(formatCmd)
	}
	// The directory is empty, without meta.properties.
	if !way("second_empty", "rm -rf /tmp/kraft-logs2/* /tmp/kraft-logs2/.[a-z]*") {
		heal(formatCmd)
	}
	// One directory fewer: KAFKA_LOG_DIRS reduced at the restart (the pre script is sourced by the entrypoint).
	way("one_dir_fewer", "export KAFKA_LOG_DIRS=/tmp/kraft-logs")
	// Both directories again: the second one is intact, with its old identity.
	way("two_dirs_again", "export KAFKA_LOG_DIRS=/tmp/kraft-logs,/tmp/kraft-logs2")
}

// execDocker runs a docker command and returns its output (both streams) and its error.
func execDocker(args ...string) (string, error) {
	out, err := exec.Command("docker", args...).CombinedOutput()
	return string(out), err
}
