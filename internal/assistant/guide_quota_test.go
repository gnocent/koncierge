package assistant

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Every code that a plan on quotas can carry is in the sheet on the security, so
// that a code added to the plans without its words there fails here.
func TestTheSecuritySheetNamesTheCodesOfAQuotaPlan(t *testing.T) {
	src, err := os.ReadFile("../clusters/actions_security.go")
	if err != nil {
		t.Fatal(err)
	}
	_, quotas, ok := strings.Cut(string(src), "// --- quotas")
	if !ok {
		t.Fatal("the quotas are not where they were")
	}
	var sheet string
	for _, s := range sheets {
		if s.Name == "security" {
			sheet = s.Text
		}
	}
	if sheet == "" {
		t.Fatal("no sheet on the security")
	}
	codes := map[string]bool{}
	for _, re := range []string{`block\("([a-z_]+)"`, `Code: "([a-z_]+)"`, `return "([a-z_]+)", `} {
		for _, m := range regexp.MustCompile(re).FindAllStringSubmatch(quotas, -1) {
			codes[m[1]] = true
		}
	}
	if len(codes) < 8 || !codes["koncierge_quota"] {
		t.Fatalf("codes found: %v", codes)
	}
	for code := range codes {
		if !strings.Contains(sheet, code) {
			t.Errorf("the code %s of a plan on quotas is not in the sheet on the security", code)
		}
	}
}
