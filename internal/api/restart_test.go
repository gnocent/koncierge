package api

import "testing"

func TestRequestRestartCallsTheFunctionOfTheServer(t *testing.T) {
	s := New(Options{})
	s.RequestRestart() // nothing set: no effect
	n := 0
	s.SetRestart(func() { n++ })
	s.RequestRestart()
	if n != 1 {
		t.Errorf("the restart function was called %d times", n)
	}
}
