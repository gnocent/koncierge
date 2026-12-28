package rules

import "testing"

func TestNear(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	over := &Rule{Op: ">", Value: 100}
	under := &Rule{Op: "<", Value: 10}
	drop := &Rule{Op: "<", Value: -50, Vs: "1h", Floor: 5}
	both := &Rule{Op: ">", Value: 100, And: []Cond{{Op: "<=", Value: 2}}}
	for _, c := range []struct {
		name string
		rule *Rule
		rd   Reading
		near float64
		ok   bool
	}{
		{"half", over, Reading{Value: 50}, 0.5, true},
		{"past", over, Reading{Value: 500}, 1, true},
		{"downwards", under, Reading{Value: 40}, 0.25, true},
		{"downwards at zero", under, Reading{Value: 0}, 1, true},
		{"threshold of 0", &Rule{Op: ">"}, Reading{Value: 3}, 0, false},
		{"relative", drop, Reading{Value: 75, Ref: f(100)}, 0.5, true},
		{"relative, other sign", drop, Reading{Value: 150, Ref: f(100)}, 0, true},
		{"no reference", drop, Reading{Value: 1}, 0, false},
		{"under the floor", drop, Reading{Value: 1, Ref: f(4)}, 0, false},
		{"and, the farthest", both, Reading{Value: 90, Added: []*float64{f(8)}}, 0.25, true},
		{"and, not known", both, Reading{Value: 90, Added: []*float64{nil}}, 0, false},
		{"and, missing", both, Reading{Value: 90}, 0, false},
	} {
		if near, ok := c.rule.Near(c.rd); near != c.near || ok != c.ok {
			t.Errorf("%s: %v %v, want %v %v", c.name, near, ok, c.near, c.ok)
		}
	}
}
