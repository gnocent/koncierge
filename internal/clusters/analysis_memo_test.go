package clusters

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func bigStructure() *structureOut {
	st := &structureOut{Fields: []fieldOut{}, Shapes: [][]int{}, Changes: []changeOut{}}
	for i := 0; i < 1000; i++ {
		st.Fields = append(st.Fields, fieldOut{Path: []string{fmt.Sprint("f", i)}, Genre: "text"})
		st.named = append(st.named, true)
		st.Shapes = append(st.Shapes, []int{i, 999 - i})
	}
	for i := 0; i < 100; i++ {
		st.Changes = append(st.Changes, changeOut{Offset: int64(i), From: i, To: i + 1, Added: []int{i, 500 + i}})
	}
	for i := 0; i < 100; i++ {
		st.Odd.Big = append(st.Odd.Big, bigOut{posOut{0, int64(i)}, 9})
		st.Odd.InvalidJSON = append(st.Odd.InvalidJSON, posOut{0, int64(i)})
	}
	st.Odd.BigCount, st.Odd.InvalidJSONCount = 100, 100
	return st
}

// What is kept is bounded, holds no shape per message, and says what was cut.
func TestAnalysisMemoKeepsABoundedSummary(t *testing.T) {
	e := summaryOf(bigStructure(), time.Unix(1, 0), 1000)
	s := e.Structure
	if len(s.Fields) != memoFields || len(s.named) != memoFields || len(s.Changes) != memoChanges || len(s.Shapes) != 0 || e.Shapes != 1000 {
		t.Fatalf("not bounded: %d fields %d changes %d shapes (%d)", len(s.Fields), len(s.Changes), len(s.Shapes), e.Shapes)
	}
	if s.ChangesMore != 80 || len(s.Odd.Big) != memoOdd || s.Odd.BigCount != 100 || len(s.Odd.InvalidJSON) != memoOdd {
		t.Errorf("cut not said: %+v", s.Odd)
	}
	if got := s.Changes[19].Added; len(got) != 1 || got[0] != 19 {
		t.Errorf("an index of a field that was not kept: %v", got)
	}
	if b, _ := json.Marshal(e); len(b) > 40<<10 {
		t.Errorf("%d bytes for one analysis", len(b))
	}
}

// The oldest of two hundred is forgotten; the key says the account and the exemption.
func TestAnalysisMemoTwoHundredAndTheKey(t *testing.T) {
	var m analysisMemo
	e := summaryOf(&structureOut{}, time.Unix(1, 0), 1)
	for i := 0; i < memoEntries+5; i++ {
		m.put(analysisKey{topic: fmt.Sprint("t", i), account: "alice"}, e)
	}
	if _, ok := m.get(analysisKey{topic: "t0", account: "alice"}); ok {
		t.Error("the oldest should be forgotten")
	}
	if _, ok := m.get(analysisKey{topic: "t5", account: "alice"}); !ok || len(m.items) != memoEntries {
		t.Errorf("kept %d", len(m.items))
	}
	k := analysisKey{topic: "t", account: "carol", exempt: true}
	m.put(k, e)
	for _, other := range []analysisKey{{topic: "t", account: "carol"}, {topic: "t", account: "alice", exempt: true}} {
		if _, ok := m.get(other); ok {
			t.Errorf("%+v read what another key kept (the exemption withdrawn gives nothing)", other)
		}
	}
	if _, ok := m.get(k); !ok {
		t.Error("the same key gets it")
	}
	m.put(k, e)
	if len(m.order) != memoEntries {
		t.Errorf("a key put again is kept once: %d", len(m.order))
	}
}

// The bound of 40 Ko holds for long names and long retyped paths too: nothing of the fields or the changes is kept above it, and it is said.
func TestAnalysisMemoKeepsNothingAboveFortyKilobytes(t *testing.T) {
	long := strings.Repeat("n", 1000)
	st := &structureOut{Fields: []fieldOut{}, Shapes: [][]int{}, Changes: []changeOut{}}
	for i := 0; i < memoFields; i++ {
		st.Fields = append(st.Fields, fieldOut{Path: []string{fmt.Sprint(long, i)}, Genre: "text"})
		st.named = append(st.named, true)
	}
	for i := 0; i < memoChanges; i++ {
		st.Changes = append(st.Changes, changeOut{Offset: int64(i), Retyped: []retypeOut{{Path: []string{long, long}, From: []string{"number"}, To: []string{"text"}}}})
	}
	e := summaryOf(st, time.Unix(1, 0), 10)
	if b, _ := json.Marshal(e); len(b) > memoBytes {
		t.Errorf("%d bytes for one analysis", len(b))
	}
	if !e.Structure.TooMany || len(e.Structure.Fields) != 0 || len(e.Structure.Changes) != 0 {
		t.Errorf("not said: %+v", e.Structure)
	}
	if small := summaryOf(bigStructure(), time.Unix(1, 0), 1000); small.Structure.TooMany {
		t.Error("a bounded summary of short names is kept")
	}
}
