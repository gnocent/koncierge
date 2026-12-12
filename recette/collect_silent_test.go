//go:build bench

package recette

import (
	"fmt"
	"io"
	"net"
	"os/exec"
	"regexp"
	"sync"
	"testing"
	"time"
)

// colProxy forwards the connections it takes to an agent, until it is stopped: the agent of a broker that is alive is
// made unreachable by closing it (a jmx_exporter or Jolokia cannot be stopped without its JVM).
type colProxy struct {
	ln    net.Listener
	mu    sync.Mutex
	conns []net.Conn
}

func colProxyTo(t *testing.T, target string) *colProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &colProxy{ln: ln}
	t.Cleanup(p.stop)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			up, err := net.DialTimeout("tcp", target, 5*time.Second)
			if err != nil {
				c.Close()
				continue
			}
			p.mu.Lock()
			p.conns = append(p.conns, c, up)
			p.mu.Unlock()
			go func() { io.Copy(up, c); up.Close() }()
			go func() { io.Copy(c, up); c.Close() }()
		}
	}()
	return p
}

func (p *colProxy) addr() string { return fmt.Sprintf("localhost:%d", p.ln.Addr().(*net.TCPAddr).Port) }

func (p *colProxy) stop() {
	p.ln.Close()
	p.mu.Lock()
	for _, c := range p.conns {
		c.Close()
	}
	p.conns = nil
	p.mu.Unlock()
}

// silentAgents: first the agents of a node that is alive stop answering (the proxies in front of its two agents, and the
// node_exporter of its host, are stopped): the problems, the lines of koncierge check; then the node stops too: the
// partitions under-replicated as Kafka counts them, and what the list of the agents becomes.
func (r *colRun) silentAgents() {
	t, b := r.t, r.b
	t.Logf("--- phase 2: the agents stop")
	r.promProxy.stop()
	r.jolProxy.stop()
	if out, err := exec.Command("docker", "stop", "-t", "10", colNodeName(2)).CombinedOutput(); err != nil {
		t.Fatalf("stop the node_exporter: %v\n%s", err, out)
	}
	// The agents are read once a minute: the silence comes within one.
	for _, cluster := range []string{"prom", "jol"} {
		waitFor(t, "the silence of the agent of the broker 2 in "+cluster, 150*time.Second, func() bool {
			for _, it := range r.agents(cluster).Brokers.Items {
				if it.Name == "2" && !it.OK && it.Error != "" {
					return true
				}
			}
			return false
		})
	}
	waitFor(t, "the silence of the host lab-b", 150*time.Second, func() bool {
		for _, it := range r.agents("prom").Hosts.Items {
			if it.Name == "lab-b" && !it.OK && it.Error != "" {
				return true
			}
		}
		return false
	})
	for _, it := range r.agents("prom").Brokers.Items {
		if it.Name == "2" {
			t.Logf("fact: the agent of the broker 2, whose broker is alive, is silent since %s, the reason: %.200s", time.UnixMilli(it.Since).Format("15:04:05"), it.Error)
		}
	}
	has := func(kind string) bool {
		for _, iss := range r.issuesOf("prom") {
			if iss.Kind == kind {
				return true
			}
		}
		return false
	}
	waitFor(t, "the problems agent_silent and host_agent_silent", 60*time.Second, func() bool { return has("agent_silent") && has("host_agent_silent") })
	for _, iss := range r.issuesOf("prom") {
		if iss.Kind == "agent_silent" || iss.Kind == "host_agent_silent" {
			t.Logf("fact: the problem %s (%s): %.160s", iss.Kind, iss.Severity, iss.Detail)
		}
	}
	out, err := r.check("prom")
	t.Logf("fact: koncierge check -cluster prom with the agents stopped: %s", out)
	if err == nil || !regexp.MustCompile(`failed +broker metrics +1 of 2 answer \(prometheus\); silent: broker 2`).MatchString(out) || !regexp.MustCompile(`failed +host metrics +1 of 2 answer \(node_exporter\); silent: host lab-b`).MatchString(out) {
		t.Errorf("koncierge check does not fail on the silent agents (%v): %s", err, out)
	}

	// Then the node itself stops: the partitions that fall out of sync are the count that Kafka gives, in both sources.
	if out, err := exec.Command("docker", "stop", "-t", "10", colName(2)).CombinedOutput(); err != nil {
		t.Fatalf("stop the node 2: %v\n%s", err, out)
	}
	began := time.Now()
	// The partitions of the stopped broker change leader, then their in-sync replicas shrink: the count is Kafka's once it stays.
	kafka := 0
	waitFor(t, "Kafka to settle the in-sync replicas without the stopped broker", 150*time.Second, func() bool {
		first := b.underReplicated(1)
		time.Sleep(6 * time.Second)
		kafka = b.underReplicated(1)
		return first > 0 && first == kafka
	})
	t.Logf("fact: %v after the stop of the broker 2, Kafka counts %d partitions of the broker 1 under-replicated", time.Since(began).Round(time.Second), kafka)
	for _, cluster := range []string{"prom", "jol"} {
		waitFor(t, "the under-replicated partitions in "+cluster, 150*time.Second, func() bool {
			for _, it := range r.brokerMetrics(cluster, 1, 0).Items {
				if it.Metric == "under_replicated_partitions" && it.Value != nil && int(*it.Value) == kafka {
					return true
				}
			}
			return false
		})
	}
	shrunk := 0.0
	for _, it := range r.brokerMetrics("prom", 1, 0).Items {
		if it.Metric == "isr_shrinks" && it.Value != nil {
			shrunk = *it.Value
		}
	}
	t.Logf("fact: the broker 1 says %d partitions under-replicated in the two sources, as Kafka counts them, and %.3g in-sync replica set shrinks a second over its last minute", kafka, shrunk)
	var listed []string
	for _, it := range r.agents("prom").Brokers.Items {
		listed = append(listed, fmt.Sprintf("%s ok=%v", it.Name, it.OK))
	}
	t.Logf("fact: once the broker 2 is stopped, the agents that Koncierge lists for the brokers are %v (they follow the brokers of the capture)", listed)
}
