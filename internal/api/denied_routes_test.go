package api

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A route that a guard refuses (operator, anywhere, super audit) has its words in the page of the journal: audit.route.<key>, in both
// languages, so that a refusal never reads as a raw route. The routes are those the code registers; a route added without its words
// fails here.
func TestEveryGuardedRouteHasItsWords(t *testing.T) {
	re := regexp.MustCompile(`\.Handle\("([A-Z]+) ([^"]+)",\s*(?:api\.)?(?:Operator|OperatorAnywhere|OperatorOrSuperAudit)\b`)
	words, err := os.ReadFile("../../web/src/lib/i18n/platform.ts")
	if err != nil {
		t.Fatal(err)
	}
	routes := 0
	err = filepath.Walk("..", func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			routes++
			path := strings.TrimPrefix(strings.TrimPrefix(m[2], "/api/v1/"), "clusters/{id}/")
			var keys []string
			for _, seg := range strings.Split(path, "/") {
				if seg != "" && !strings.HasPrefix(seg, "{") {
					keys = append(keys, seg)
				}
			}
			key := "'audit.route." + strings.Join(keys, ".") + "':"
			if strings.Count(string(words), key) < 2 {
				t.Errorf("%s %s (%s): no words %s in both languages", m[1], m[2], p, key)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if routes < 30 {
		t.Errorf("only %d guarded routes found: the scan is broken", routes)
	}
}
