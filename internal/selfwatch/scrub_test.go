package selfwatch

import (
	"strings"
	"testing"
)

func TestScrubReducesURLsToSchemeAndHost(t *testing.T) {
	cases := map[string]string{
		`Get "https://registry.example:8081/subjects?token=SECRET": dial tcp: refused`: `Get "https://registry.example:8081": dial tcp: refused`,
		"post https://user:pw@hooks.example/services/T000/B000/XXXX failed":            "post https://hooks.example failed",
		"connect http://10.0.0.5:8083/connectors, then more":                           "connect http://10.0.0.5:8083, then more",
		"nothing here: broker 7 timed out":                                             "nothing here: broker 7 timed out",
		"open /etc/koncierge/tls/key.pem: permission denied":                           "open ‹chemin›: permission denied",
		`load "/var/lib/kc/a.db" (/run/x.sock): no, 3/4 done`:                          `load "‹chemin›" (‹chemin›): no, 3/4 done`,
		"two https://a.example/x?y=1 and http://b.example/z#frag.":                     "two https://a.example and http://b.example.",
		"get http://[fd00::8]:8083/x?token=T failed":                                   "get http://[fd00::8]:8083 failed",
		`Get "http://[fd00::8]:8083/x?token=T": refused`:                               `Get "http://[fd00::8]:8083": refused`,
		"(see http://[fd00::8]/x?token=T)":                                             "(see http://[fd00::8])",
		"dial https://svc:Pa)ss@hote failed":                                           "dial https://hote failed",
		`dial "https://svc:Pa)]}'<>ss@hote:9/p?k=V": no`:                               `dial "https://‹illisible›": no`,
		"bad https://%zz/SECRETPATH here":                                              "bad https://‹illisible› here",
		"bad https://u:p]w@h/x?token=T1.":                                              "bad https://‹illisible›.",
	}
	for in, want := range cases {
		if got := Scrub(in); got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
	}
	if got := Scrub("x https://" + strings.Repeat("h", 400) + ".example/p"); len(got) > maxErrorText+4 {
		t.Errorf("not cut: %d", len(got))
	}
	for _, leak := range []string{"SECRET", "XXXX", "pw@", "frag", "/connectors", "token=T", "Pa)", "ss@", "SECRETPATH", "w@h", "=V", "<>", "key.pem", "a.db"} {
		for in := range cases {
			if strings.Contains(Scrub(in), leak) {
				t.Errorf("%q leaks %q", in, leak)
			}
		}
	}
}

func TestMotifFoldsNumbers(t *testing.T) {
	a, b := motifOf("broker 7: dial tcp 10.0.0.1:9092: i/o timeout"), motifOf("broker 3: dial tcp 10.0.0.2:9093: i/o timeout")
	if a != b {
		t.Errorf("%q != %q", a, b)
	}
}
