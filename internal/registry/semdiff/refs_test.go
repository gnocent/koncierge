package semdiff

import (
	"encoding/json"
	"strings"
	"testing"
)

// A type taken by reference is read from the text the registry gives for it.
func TestAvroReferencesAreResolved(t *testing.T) {
	money := `{"type":"record","name":"Money","namespace":"common","fields":[{"name":"units","type":"long"}]}`
	inline := rec(f("price", money))
	byRef := rec(f("price", `"common.Money"`))
	r, err := DiffRefs("AVRO", inline, byRef, nil, Refs{"common.Money": money})
	if err != nil || r.Verdict.Partial || !r.Verdict.Full || len(r.Changes) != 0 {
		t.Fatalf("%v %+v", err, r)
	}
	grown := strings.Replace(money, `}]}`, `},{"name":"currency","type":"string"}]}`, 1)
	r, err = DiffRefs("AVRO", byRef, byRef, Refs{"common.Money": money}, Refs{"common.Money": grown})
	if err != nil || r.Verdict.Partial || r.Verdict.Backward || !r.Verdict.Forward {
		t.Fatalf("%v %+v", err, r.Verdict)
	}
}

func TestAPartialVerdictSaysNoDirection(t *testing.T) {
	r := mustDiff(t, rec(f("a", `"common.Money"`)), rec(f("a", `"common.Money"`), f("b", `"string"`)))
	raw, _ := json.Marshal(r.Verdict)
	if string(raw) != `{"partial":true}` || len(r.General) != 0 || len(r.Fields[1].Why) != 0 {
		t.Errorf("%s %+v", raw, r.Fields)
	}
}
