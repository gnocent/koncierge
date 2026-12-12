package logging

import (
	"bytes"
	"strings"
	"testing"
)

func TestLevelsAndFormats(t *testing.T) {
	var buf bytes.Buffer
	log := New(&buf, "warn", "json")
	log.Info("hidden")
	log.Warn("shown", "k", "v")
	if out := buf.String(); strings.Contains(out, "hidden") || !strings.HasPrefix(out, `{"time"`) || !strings.Contains(out, `"k":"v"`) {
		t.Errorf("json at warn: %q", out)
	}
	buf.Reset()
	New(&buf, "debug", "text").Debug("dbg")
	if out := buf.String(); !strings.Contains(out, "level=DEBUG msg=dbg") {
		t.Errorf("text at debug: %q", out)
	}
	buf.Reset()
	New(&buf, "bogus", "bogus").Debug("dbg")
	if buf.Len() != 0 {
		t.Errorf("unknown level is info: %q", buf.String())
	}
}
