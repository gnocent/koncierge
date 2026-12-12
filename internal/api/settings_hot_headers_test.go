package api

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"koncierge/internal/config"
)

// The headers of the webhook of a team are read for the teams that changed their address or their files only; those in
// force are kept for the others, so that a file that is gone does not stop a hardening of the masking and a team
// that did not change is no change.
func TestHotKeepsTheHeadersInForceAndReadsTheFilesOfAChangedTeam(t *testing.T) {
	h := newHotEnv(t)
	live, _, err := config.Compose(h.file, "", config.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var seen []map[string]string
	var flags []HotChange
	h.srv.SetHot(live, func(next *config.Config, change HotChange) (func(), error) {
		mu.Lock()
		defer mu.Unlock()
		var hs map[string]string
		if len(next.Teams) > 0 {
			hs = next.Teams[0].Webhook.Headers
		}
		seen = append(seen, hs)
		flags = append(flags, change)
		return func() {}, nil
	})
	write := func(name, value string) string {
		p := filepath.Join(h.secrets, name)
		if err := os.WriteFile(p, []byte(value+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	teams := func(file string) string {
		return "teams:\n  - {name: t, topics: ['^a'], webhook: {url: 'https://t.local/h', header_files: {X-Token: " + file + "}}}\n"
	}
	one := write("one.tok", "one")
	a := h.hotSave("teams", teams(one), 0, withPassword)
	if a.Applies != "hot" || a.ApplyError != "" || seen[len(seen)-1]["X-Token"] != "one" {
		t.Fatalf("a team that comes: %+v %v", a, seen)
	}
	// The file is gone: a hardening of the masking is not stopped, and the headers in force are those of before.
	if err := os.Remove(one); err != nil {
		t.Fatal(err)
	}
	cur := h.current().ID
	a = h.hotSave("masking", "masking:\n  rules:\n    - {name: r, topics: [orders], fields: [value.card], method: all}\n", cur, `"confirm_weaker":true`)
	if a.Applies != "hot" || a.ApplyError != "" || seen[len(seen)-1]["X-Token"] != "one" || flags[len(flags)-1].Teams {
		t.Fatalf("masking with the file gone: %+v %v %+v", a, seen, flags[len(flags)-1])
	}
	// Another file: read.
	two := write("two.tok", "two")
	a = h.hotSave("teams", teams(two), h.current().ID, withPassword)
	if a.Applies != "hot" || a.ApplyError != "" || seen[len(seen)-1]["X-Token"] != "two" {
		t.Fatalf("a team whose file changes: %+v %v", a, seen)
	}
	// Another file that is gone: the application is refused, with the file in the error and not its value.
	a = h.hotSave("teams", teams(filepath.Join(h.secrets, "none.tok")), h.current().ID, withPassword)
	if a.ApplyError == "" {
		t.Fatalf("a file that is gone: %+v", a)
	}
}
