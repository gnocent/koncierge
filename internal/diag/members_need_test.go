package diag

import (
	"encoding/json"
	"os"
	"testing"
)

func TestMembersNeed(t *testing.T) {
	data, err := os.ReadFile("testdata/members_need.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Written, Read             float64
		Members, Partitions, Need int
		Capped                    bool
		Assignor                  string
		Topics                    []int
		Tasks                     int
		Cap                       int
		By                        string
	}
	if err := json.Unmarshal(data, &cases); err != nil || len(cases) == 0 {
		t.Fatal("no case", err)
	}
	for _, c := range cases {
		if c.Topics == nil {
			c.Topics = []int{c.Partitions} // the cases without topics read one
		}
		cap, by := MembersCap(c.Assignor, c.Topics, c.Tasks)
		if need, capped := MembersNeed(c.Written, c.Read, c.Members, cap); need != c.Need || capped != c.Capped || (c.By != "" && (by != c.By || cap != c.Cap)) {
			t.Errorf("%+v: got %d, %v, cap %d by %s", c, need, capped, cap, by)
		}
	}
	for _, c := range [][4]float64{{10, 0, 2, 6}, {0, 0, 2, 6}, {10, 5, 0, 6}} {
		if need, _ := MembersNeed(c[0], c[1], int(c[2]), int(c[3])); need != 0 {
			t.Errorf("%v: got %d, want 0", c, need)
		}
	}
}
