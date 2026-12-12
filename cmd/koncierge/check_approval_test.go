package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A cluster that submits actions to approval, with auth.mode none, gets a warning (the
// check still passes: the configuration is valid); with a mode that knows its people, or
// without approval, it gets none.
func TestCheckWarnsApprovalWithoutAuthentication(t *testing.T) {
	cluster := "  - {id: s, sim: small, actions: {enabled: true, approval: [destructive]}}\n"
	for name, tc := range map[string]struct {
		src  string
		warn bool
	}{
		"none":        {"clusters:\n" + cluster, true},
		"local":       {"auth:\n  mode: local\nclusters:\n" + cluster, false},
		"no approval": {"clusters:\n  - {id: s, sim: small, actions: {enabled: true}}\n", false},
	} {
		path := filepath.Join(t.TempDir(), "koncierge.yaml")
		if err := os.WriteFile(path, []byte(tc.src), 0o600); err != nil {
			t.Fatal(err)
		}
		var out, errs bytes.Buffer
		code := run(context.Background(), []string{"check", "-config", path}, func(string) string { return "" }, nil, &out, &errs)
		if code != 0 || strings.Contains(out.String(), "warning: actions.approval") != tc.warn {
			t.Errorf("%s: exit %d, warning wanted %v\n%s%s", name, code, tc.warn, out.String(), errs.String())
		}
	}
}
