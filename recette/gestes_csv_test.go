//go:build bench

package recette

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"koncierge/internal/offsets"
)

// The CSV of the lot B2b of the v30 (step 14 of its plan), on a real Kafka: the file that the screen offers (a line
// "topic,partition,offset" for every partition of the topics, the position of the plan for those it moves, the one the group holds
// for the others, produced here by offsets.ResetFile, the function of the assistant, whose rule the screen has too) is read by
// kafka-consumer-groups --from-file with the positions of the plan; what the tool exports is imported as positions, and written as
// the preview said; a line outside the log is refused with its reason and nothing is written.

// csvOf is the file of the screen and of the assistant: offsets.ResetFile, the function of production (the same rule as resetFileText of
// web/src/lib/groupGestures.ts, whose cases are those of internal/offsets/testdata/reset_file.json), given the plan and the positions held.
func csvOf(t *testing.T, topic string, held map[int32]int64, p actionPlan) string {
	t.Helper()
	var moves []offsets.Change
	for _, ch := range p.Changes {
		moves = append(moves, offsets.Change{Topic: ch.Topic, Partition: ch.Partition, New: ch.New})
	}
	ids := make([]int32, 0, len(held))
	for id := range held {
		ids = append(ids, id)
	}
	file, err := offsets.ResetFile([]string{topic}, map[string][]int32{topic: ids}, moves, map[string]map[int32]int64{topic: held})
	if err != nil {
		t.Fatalf("the file of the plan: %v", err)
	}
	return file
}

// toolPositions reads the table of kafka-consumer-groups --reset-offsets (GROUP TOPIC PARTITION NEW-OFFSET) into positions.
func toolPositions(out string) map[int32]int64 {
	got := map[int32]int64{}
	// The tool of 3.9 writes its rows without a line break between them: the words after the header are read four by four.
	f := strings.Fields(out)
	for i := 0; i < len(f); i++ {
		if f[i] != "NEW-OFFSET" {
			continue
		}
		for rest := f[i+1:]; len(rest) >= 4; rest = rest[4:] {
			p, e1 := strconv.Atoi(rest[2])
			o, e2 := strconv.ParseInt(rest[3], 10, 64)
			if e1 != nil || e2 != nil {
				break
			}
			got[int32(p)] = o
		}
		break
	}
	return got
}

func TestGesteCSV(t *testing.T) {
	r := gestesStart(t, "gst-csv")
	const g, topic = "gst-csv-g", "gst-csv"
	r.b.commitAt(g, topic, map[int32]int64{0: 10, 1: 12, 2: 3})
	r.ready(g)

	// The file of the screen, for a jump back of two on the partitions 0 and 1 (the 2 is held where it is).
	held := r.held(g, topic)
	move := action{"kind": "offsets.reset", "group": g, "to": "shift:-2", "force": true, "parts": []map[string]any{{"topic": topic, "partitions": []int32{0, 1}}}}
	p := r.c.plan(move)
	if len(p.Blockers) != 0 || len(p.Changes) != 2 {
		t.Fatalf("plan: %+v", p)
	}
	file := csvOf(t, topic, held, p)
	r.b.sondeShell("printf '" + strings.ReplaceAll(file, "\n", "\\n") + "' > /tmp/gst.csv")
	out := r.b.sondeShell("/opt/kafka/bin/kafka-consumer-groups.sh --bootstrap-server kc-offsets-n1:9092 --reset-offsets --group " + g + " --from-file /tmp/gst.csv --dry-run 2>&1")
	tool := toolPositions(out)
	want := map[int32]int64{0: 8, 1: 10, 2: 3}
	for _, ch := range p.Changes {
		if want[ch.Partition] != ch.New {
			t.Errorf("the plan says %d for the partition %d, the test expected %d", ch.New, ch.Partition, want[ch.Partition])
		}
	}
	if fmt.Sprint(tool) != fmt.Sprint(want) {
		t.Errorf("the tool of Kafka reads the file as %v, the plan says %v:\n%s\nfile:\n%s", tool, want, out, file)
	}
	r.same("the dry run of the tool wrote nothing", r.held(g, topic), held)

	// What the tool exports is imported as positions, and written as the preview said.
	exp := r.b.sondeShell("/opt/kafka/bin/kafka-consumer-groups.sh --bootstrap-server kc-offsets-n1:9092 --reset-offsets --group " + g + " --topic " + topic + " --to-offset 6 --export --dry-run 2>/dev/null")
	var rows []map[string]any
	exported := map[int32]int64{}
	for _, ln := range strings.Split(strings.TrimSpace(exp), "\n") {
		f := strings.Split(strings.TrimSpace(ln), ",")
		if len(f) != 3 || f[0] != topic {
			t.Fatalf("a line of the export that is not topic,partition,offset: %q (all: %q)", ln, exp)
		}
		id, _ := strconv.Atoi(f[1])
		off, _ := strconv.ParseInt(f[2], 10, 64)
		rows = append(rows, map[string]any{"topic": topic, "partition": id, "offset": off})
		exported[int32(id)] = off
	}
	if len(exported) != 3 {
		t.Fatalf("the export has %d lines: %q", len(exported), exp)
	}
	imp := action{"kind": "offsets.reset", "group": g, "to": "positions", "force": true, "topics": []string{topic}, "positions": rows}
	r.run(g, topic, imp)
	r.same("the positions of the export of the tool", r.held(g, topic), exported)

	// A line outside the log: refused with its reason, nothing written.
	before := r.held(g, topic)
	out2 := r.c.plan(action{"kind": "offsets.reset", "group": g, "to": "positions", "force": true, "topics": []string{topic},
		"positions": []map[string]any{{"topic": topic, "partition": 0, "offset": 999}}})
	if !out2.blockedBy("offsets_refused") || !strings.Contains(out2.Blockers[0].Detail, "outside the log") {
		t.Errorf("a line outside the log: %+v", out2.Blockers)
	}
	if status, body := r.c.execute(action{"kind": "offsets.reset", "group": g, "to": "positions", "force": true, "topics": []string{topic},
		"positions": []map[string]any{{"topic": topic, "partition": 0, "offset": 999}}}, out2, ""); status != 409 {
		t.Errorf("a line outside the log, executed: %d %s", status, body)
	}
	r.same("after the refusal", r.held(g, topic), before)
	t.Logf("fact: %s the file of the screen (all the partitions, no header) and the export of the tool (topic,partition,offset) are the same format; the tool reads the first with the positions of the plan", r.b.image)
}
