package collector

import "testing"

// The start of a log is dated like the message of a commit: between the mark before it and the one after it; open
// when nothing remembered is older, absent when the log is empty.
func TestStartDatesFromTheMarksOfTheEnds(t *testing.T) {
	var m marks
	// The end was 100 at t=1000, 200 at t=2000, 300 at t=3000 (each read from 10 ms before to the time itself).
	m = m.observe(100, 990, 1000)
	m = m.observe(200, 1990, 2000)
	m = m.observe(300, 2990, 3000)

	// The message at 150 was written after the end was 100 (still 100 at t=990) and no later than when it was seen at 200 (t=2000).
	if b, ok := m.startBracket(150, 3000, 3000); !ok || b.Open || b.Since != 990 || b.Until != 2000 {
		t.Errorf("a message of the second interval: %+v %v", b, ok)
	}
	if b, ok := m.startBracket(50, 3000, 3000); !ok || !b.Open {
		t.Errorf("older than anything remembered: %+v %v", b, ok)
	}
	if _, ok := m.startBracket(300, 3000, 3000); ok {
		t.Error("an empty log (start at the end) has no message to date")
	}
	if _, ok := (marks{}).startBracket(0, 3000, 3000); ok {
		t.Error("nothing remembered")
	}
}
