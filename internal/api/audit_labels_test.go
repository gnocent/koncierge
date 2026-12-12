package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// Every action that the code writes in the journal of audit has a label on the screen, in both languages: the page shows words, never the
// code of an action. The actions are read in the code itself: the constants of the kinds of cluster action, the strings given to the
// calls that write an entry, the actions of the jobs, the table of the settings.

var actionShape = regexp.MustCompile(`^[a-z][a-z_]*(\.[a-z_]+)+$`)

// writers are the functions whose arguments name an action: those of the journal, and the two of the jobs that pass it on.
var writers = map[string]bool{"Audit": true, "AuditBegin": true, "AuditBeginOnce": true, "AuditFinish": true, "audit": true, "command": true}

// repoRoot is the root of the repository, from this package.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func str(e ast.Expr) (string, bool) {
	l, ok := e.(*ast.BasicLit)
	if !ok || l.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(l.Value)
	return s, err == nil
}

// actionsInCode lists what the code writes: "action.<kind>" is told by its kind, the other entries by their own code.
func actionsInCode(t *testing.T) (kinds, entries map[string]string) {
	t.Helper()
	root := repoRoot(t)
	kinds, entries = map[string]string{}, map[string]string{}
	fset := token.NewFileSet()
	for _, dir := range []string{"internal", "cmd"} {
		filepath.WalkDir(filepath.Join(root, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, perr := parser.ParseFile(fset, path, nil, 0)
			if perr != nil {
				t.Fatal(perr)
			}
			rel, _ := filepath.Rel(root, path)
			ast.Inspect(f, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.GenDecl:
					// The kinds of the actions of a cluster: the constants "actXxx" of the package clusters.
					for _, sp := range n.Specs {
						vs, ok := sp.(*ast.ValueSpec)
						if !ok || len(vs.Values) != len(vs.Names) {
							continue
						}
						for i, name := range vs.Names {
							if v, ok := str(vs.Values[i]); ok && strings.HasPrefix(name.Name, "act") && len(name.Name) > 3 && name.Name[3] >= 'A' && name.Name[3] <= 'Z' && actionShape.MatchString(v) {
								kinds[v] = rel + ":" + name.Name
							}
						}
					}
					// The table of the actions of the settings, by source of a version.
					for _, sp := range n.Specs {
						if vs, ok := sp.(*ast.ValueSpec); ok && len(vs.Names) == 1 && vs.Names[0].Name == "settingAudit" && len(vs.Values) == 1 {
							if cl, ok := vs.Values[0].(*ast.CompositeLit); ok {
								for _, el := range cl.Elts {
									if kv, ok := el.(*ast.KeyValueExpr); ok {
										if v, ok := str(kv.Value); ok {
											entries[v] = rel + ":settingAudit"
										}
									}
								}
							}
						}
					}
				case *ast.CallExpr:
					name := ""
					switch fn := n.Fun.(type) {
					case *ast.SelectorExpr:
						name = fn.Sel.Name
					case *ast.Ident:
						name = fn.Name
					}
					if !writers[name] {
						return true
					}
					for _, a := range n.Args {
						if v, ok := str(a); ok && (actionShape.MatchString(v) || v == "login") {
							entries[v] = rel + ":" + name
						}
						// "move."+end: the two ends of a job.
						if b, ok := a.(*ast.BinaryExpr); ok {
							if v, ok := str(b.X); ok && v == "move." {
								entries["move.done"], entries["move.cancelled"] = rel, rel
							}
						}
					}
				}
				return true
			})
			return nil
		})
	}
	return kinds, entries
}

// i18nKeys reads the keys that a file of translations gives, for French and for English.
func i18nKeys(t *testing.T, files ...string) (fr, en map[string]bool) {
	t.Helper()
	fr, en = map[string]bool{}, map[string]bool{}
	key := regexp.MustCompile(`(?m)^\s*'([^']+)':`)
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(repoRoot(t), "web/src/lib/i18n", f))
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		cut := strings.Index(src, "export const en")
		if cut < 0 {
			t.Fatalf("%s: no English block", f)
		}
		for _, m := range key.FindAllStringSubmatch(src[:cut], -1) {
			fr[m[1]] = true
		}
		for _, m := range key.FindAllStringSubmatch(src[cut:], -1) {
			en[m[1]] = true
		}
	}
	return fr, en
}

func TestEveryActionOfTheJournalHasALabel(t *testing.T) {
	kinds, entries := actionsInCode(t)
	if len(kinds) < 30 || len(entries) < 40 {
		t.Fatalf("the code gave %d kinds and %d entries: the reading of the code is broken", len(kinds), len(entries))
	}
	for _, must := range []string{"topic.create", "offsets.skip", "connector.config"} {
		if _, ok := kinds[must]; !ok {
			t.Errorf("the kind %s is not found in the code", must)
		}
	}
	for _, must := range []string{"settings.save", "settings.import", "settings.rollback", "settings.migrate", "settings.ldap_test", "settings.export", "move.pause", "replay.done", "approval.request", "login"} {
		if _, ok := entries[must]; !ok {
			t.Errorf("the entry %s is not found in the code", must)
		}
	}
	// The journal says an entry by audit.entry.<action>, then journal.action.<action>; an action of a cluster by journal.action.<kind>.
	frAll, enAll := i18nKeys(t, "platform.ts", "alerts.ts")
	var missing []string
	check := func(where, a string, candidates ...string) {
		for lang, set := range map[string]map[string]bool{"fr": frAll, "en": enAll} {
			found := false
			for _, c := range candidates {
				found = found || set[c]
			}
			if !found {
				missing = append(missing, lang+" "+a+" ("+where+")")
			}
		}
	}
	for k, where := range kinds {
		check(where, "action."+k, "journal.action."+k, "audit.entry.action."+k)
	}
	for a, where := range entries {
		check(where, a, "audit.entry."+a, "journal.action."+a)
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("actions written in the journal without a label (add audit.entry.<action> to i18n/platform.ts):\n  %s", strings.Join(missing, "\n  "))
	}
}
