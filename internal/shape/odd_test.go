package shape

import (
	"fmt"
	"strings"
	"testing"
)

func msgs(n int, size func(i int) int) *Odds {
	o := &Odds{}
	for i := 0; i < n; i++ {
		o.Add(Message{Pos: Pos{Partition: int32(i % 3), Offset: int64(i)}, Size: size(i)})
	}
	return o
}

func TestBigIsTenTimesTheMedianOnTwentyMessages(t *testing.T) {
	size := func(i int) int {
		switch i {
		case 7:
			return 1000 // exactly 10 times
		case 8:
			return 999
		case 9:
			return 5000
		}
		return 100
	}
	r := msgs(20, size).Result()
	if r.Median != 100 || r.BigCount != 2 || len(r.Big) != 2 || r.Big[0].Offset != 9 || r.Big[1].Offset != 7 {
		t.Fatalf("%+v", r)
	}
	// One message fewer: nothing is called abnormal.
	if r := msgs(19, size).Result(); r.Big != nil || r.Median != 0 {
		t.Fatalf("19 messages: %+v", r)
	}
	// A median of zero says nothing.
	if r := msgs(30, func(i int) int { return map[bool]int{true: 5000}[i == 3] }).Result(); r.Big != nil {
		t.Fatalf("%+v", r)
	}
}

func TestOddListsAreBounded(t *testing.T) {
	o := msgs(100, func(i int) int {
		if i < 30 {
			return 10000 + i
		}
		return 10
	})
	for i := 0; i < 30; i++ {
		o.Add(Message{Pos: Pos{Offset: int64(1000 + i)}, Size: 10, InvalidJSON: true, KeyNull: i%2 == 0, ValueNull: i < 5})
	}
	r := o.Result()
	if r.BigCount != 30 || len(r.Big) != MaxOdd || r.Big[0].Size != 10029 {
		t.Fatalf("big %d/%d %+v", r.BigCount, len(r.Big), r.Big[0])
	}
	if r.InvalidJSONCount != 30 || len(r.InvalidJSON) != MaxOdd || r.KeyNull != 15 || r.ValueNull != 5 {
		t.Fatalf("%+v", r)
	}
}

func TestOddMerge(t *testing.T) {
	a, b := msgs(10, func(int) int { return 10 }), msgs(10, func(int) int { return 10 })
	b.Add(Message{Size: 900})
	a.Merge(b)
	if r := a.Result(); r.Messages != 21 || r.BigCount != 1 {
		t.Fatalf("%+v", r)
	}
}

func objectOf(prefix string, n int) string {
	var s []string
	for i := 0; i < n; i++ {
		s = append(s, fmt.Sprintf(`"%s%d":{"v":%d}`, prefix, i, i))
	}
	return "{" + strings.Join(s, ",") + "}"
}

func TestVariableNamesFoldAtMoreThanFifty(t *testing.T) {
	s := NewSummary()
	add(t, s, 0, 1, `{"m":`+objectOf("a", MaxNames)+`,"id":1}`)
	add(t, s, 0, 2, `{"m":`+objectOf("b", MaxNames)+`,"id":1}`) // 100 names in the reading
	add(t, s, 0, 3, `{"m":`+objectOf("a", 3)+`,"id":"x"}`)
	st := s.Structure()
	var got []string
	for _, f := range st.Fields {
		got = append(got, strings.Join(f.Path, "/")+":"+f.Genre.String())
	}
	want := ":object id:number m:object m/" + VariableNames + ":object m/" + VariableNames + "/v:number id:text"
	if strings.Join(got, " ") != want {
		t.Fatalf("got  %s\nwant %s", strings.Join(got, " "), want)
	}
	// Only the names changed between messages 1 and 2: no change. Message 3 retypes id.
	if len(st.Changes) != 1 || st.Changes[0].Offset != 3 || len(st.Changes[0].Retyped) != 1 || len(st.Changes[0].Added)+len(st.Changes[0].Removed) != 0 {
		t.Fatalf("%+v", st.Changes)
	}
	// Exactly MaxNames distinct names: kept.
	k := NewSummary()
	add(t, k, 0, 1, `{"m":`+objectOf("a", MaxNames)+`}`)
	if f := k.Structure().Fields; len(f) != 2+2*MaxNames {
		t.Fatalf("%d fields", len(f))
	}
	// The summary itself keeps its names.
	if len(s.fields) <= 2*MaxNames {
		t.Fatal("the dictionary was changed")
	}
}

// A record that a schema declares is not a bag of keys: more than MaxNames declared fields stay as they are (their changes stay), where
// the same names without a schema fold.
func TestDeclaredRecordIsNotFolded(t *testing.T) {
	s := NewSummary()
	add(t, s, 0, 1, objectOf("f", MaxNames+5))
	add(t, s, 0, 2, strings.Replace(objectOf("f", MaxNames+5), `"f0":{"v":0}`, `"f0":{"v":"x"}`, 1))
	declared := func([]string) bool { return true }
	st, _ := s.StructureMapKeeping(declared)
	if len(st.Fields) != 2*(MaxNames+5)+2 || len(st.Changes) != 1 || len(st.Changes[0].Retyped) != 1 {
		t.Fatalf("%d fields, %+v", len(st.Fields), st.Changes)
	}
	bag, _ := s.StructureMapKeeping(func([]string) bool { return false })
	if len(bag.Fields) != 4 {
		t.Fatalf("undeclared names fold: %d fields, %+v", len(bag.Fields), bag.Changes)
	}
}
