package clusters

import (
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
)

// logsYAML is the preset logs, with an agent on every broker and none on the machines.
const logsYAML = "clusters:\n  - id: demo\n    name: Demo\n    sim: logs\n    metrics: {sim: true, source: jolokia}\n"

// Two routes on the preset logs. The topics of logs, 25 alike, each a small part of the lots of the cluster, some under 2 messages a second a
// partition, are all to regroup with a lot of 128 KiB. A broker whose answers leave late, threads and processor free, on a machine that nobody
// measures: the machine is looked at first.
func TestTheRoutesOfTheWritesOnThePresetLogs(t *testing.T) {
	r := batchingRig(t, logsYAML)
	out := r.batching("")
	if out.Regroup != 25 || out.State != diag.BatchRegroup || out.Spared == nil || *out.Spared < 0.85 || *out.Spared > 0.95 {
		t.Fatalf("regroup %d, state %q, spared %v", out.Regroup, out.State, out.Spared)
	}
	slow := 0
	for _, tp := range out.Topics {
		logs := strings.HasPrefix(tp.Topic, "logs.")
		if tp.Regroup != logs {
			t.Errorf("%s: regroup %v, state %q", tp.Topic, tp.Regroup, tp.State)
		}
		if !logs {
			continue
		}
		if tp.Logstash == nil || tp.Logstash.BatchSize == nil || *tp.Logstash.BatchSize != 128<<10 {
			t.Errorf("%s: %+v", tp.Topic, tp.Logstash)
		}
		if tp.Messages/float64(tp.Partitions) < 2 {
			slow++
		}
	}
	if slow < 5 {
		t.Errorf("%d topics of logs under 2 messages a second a partition", slow)
	}

	if !r.sim.SetLateAnswers(7, 45) {
		t.Fatal("no broker 7")
	}
	for i := 0; i < 6; i++ {
		r.c.coll.CollectOffsets(r.ctx)
		r.c.coll.CollectBrokerAgents(r.ctx)
		r.clk.Advance(time.Minute)
	}
	b := writeBrokerOf(t, r.writes(""), 7)
	if b.Step != diag.StepResponse || b.Advice == nil || b.Advice.Code != "check_cpu" || !b.Advice.Machine || b.Advice.Key != "" || b.CPU == nil || b.MachineCPU != nil {
		t.Errorf("broker 7: step %q, processor %v, machine %v, advice %+v", b.Step, b.CPU, b.MachineCPU, b.Advice)
	}
}
