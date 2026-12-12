package clusters

import (
	"strings"
	"testing"
)

// The summary of a cluster says whether its readers see the contents (absent when they do not), and the masking of a topic says
// "messages_disabled", not "forbidden", when reading is off: that is not a refusal of role.
func TestMessagesReadersAndMaskingOfADisabledReading(t *testing.T) {
	m := newMaskRig(t)
	c := m.c
	summary := func() string {
		status, out := m.alice.do("GET", "/api/v1/clusters", nil)
		if status != 200 {
			t.Fatalf("clusters: %d %s", status, out)
		}
		return out
	}
	masking := func(p *person) (int, string) {
		return p.do("GET", "/api/v1/clusters/demo/topics/legacy-events/masking", nil)
	}
	// Reading on and closed to the readers: no field; the reader is refused for its role.
	if c.Cfg.Messages.Readers {
		t.Fatal("the rig opens the messages to the readers")
	}
	if strings.Contains(summary(), "messages_readers") {
		t.Errorf("closed to the readers: %s", summary())
	}
	if status, out := masking(m.rita); status != 403 || !strings.Contains(out, `"forbidden"`) {
		t.Errorf("reader: %d %s", status, out)
	}
	// Open to the readers: the field is there.
	c.Cfg.Messages.Readers = true
	if !strings.Contains(summary(), `"messages_readers":true`) {
		t.Errorf("open to the readers: %s", summary())
	}
	// Reading off: no field, and the operator and the reader are told the same, whatever the role.
	off := false
	c.Cfg.Messages.Enabled = &off
	if strings.Contains(summary(), "messages_readers") {
		t.Errorf("reading off: %s", summary())
	}
	for name, p := range map[string]*person{"operator": m.alice, "reader": m.rita} {
		if status, out := masking(p); status != 403 || !strings.Contains(out, `"messages_disabled"`) {
			t.Errorf("%s, reading off: %d %s", name, status, out)
		}
	}
}
