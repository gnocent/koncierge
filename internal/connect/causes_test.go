package connect

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// One trace for each code: those of the table are written after the code of Kafka and of the plugins, not taken from a bench (the
// bench has the FileStream plugins only), and the plan says so.
func TestEachCauseIsRecognisedInItsTrace(t *testing.T) {
	files, _ := filepath.Glob("testdata/traces/*.txt")
	seen := map[string]bool{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		code := strings.TrimSuffix(filepath.Base(f), ".txt")
		got := Classify(string(raw))
		if code == "none" {
			if len(got) != 0 {
				t.Errorf("a trace with no pattern gave %+v", got)
			}
			continue
		}
		seen[code] = true
		if len(got) == 0 || !slices.ContainsFunc(got, func(c Cause) bool { return c.Code == code }) {
			t.Errorf("%s: %+v", code, got)
			continue
		}
		if got[0].Code != code {
			t.Errorf("%s: the deepest cause recognised is %s", code, got[0].Code)
		}
	}
	for _, code := range Codes() {
		if !seen[code] {
			t.Errorf("no trace for %s", code)
		}
	}
	if len(Codes()) != 13 {
		t.Errorf("the table has %d causes, the plan 13", len(Codes()))
	}
}

// The deepest cause comes first, the one above it after (the example of the plan: a magic byte under a conversion error), and a
// code is given once.
func TestTheDeepestCauseComesFirstAndTheLineIsCleaned(t *testing.T) {
	raw, _ := os.ReadFile("testdata/traces/unreadable_message.txt")
	got := Classify(string(raw))
	if len(got) != 2 || got[0].Code != "unreadable_message" || got[0].Rank != 1 || got[0].Exception != "org.apache.kafka.common.errors.SerializationException" ||
		got[1].Code != "data_conversion" || got[1].Rank != 2 || !strings.Contains(got[0].Line, "Unknown magic byte") {
		t.Fatalf("%+v", got)
	}
	if !slices.Contains(got[0].Gestures, GestureReadMessage) {
		t.Errorf("gestures: %v", got[0].Gestures)
	}
	pw, _ := os.ReadFile("testdata/traces/target_auth.txt")
	for _, c := range Classify(string(pw)) {
		if strings.Contains(c.Line, "Sup3r-S3cret-Pw") {
			t.Errorf("a secret in a line: %q", c.Line)
		}
	}
	if got := Classify(""); len(got) != 0 {
		t.Errorf("empty: %+v", got)
	}
}

// A configuration that is refused for a value that says "timeout" is a configuration, not a timeout.
func TestAnInvalidConfigurationWithTimeoutInItsWordsIsNotATimeout(t *testing.T) {
	got := Classify("org.apache.kafka.common.config.ConfigException: Invalid value -1 for configuration request.timeout.ms: timeout must be positive")
	if len(got) == 0 || got[0].Code != "invalid_config" {
		t.Errorf("%+v", got)
	}
}

func TestWordsOfATrace(t *testing.T) {
	for file, want := range map[string]string{
		"target_missing":     "The specified bucket does not exist",
		"unreadable_message": "Unknown magic byte!",
		"target_unreachable": "Connection refused (Connection refused)",
		"target_auth":        `FATAL: password authentication failed for user "connect"`,
	} {
		raw, err := os.ReadFile("testdata/traces/" + file + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		if got := Words(string(raw)); got != want {
			t.Errorf("%s: %q, want %q", file, got, want)
		}
	}
	if got := Words("java.sql.SQLException: refused (password=Sup3r-S3cret-Pw)"); strings.Contains(got, "Sup3r") || !strings.HasPrefix(got, "refused") {
		t.Errorf("secret: %q", got)
	}
	if got := Words("java.lang.RuntimeException: " + strings.Repeat("é", 400)); len([]rune(got)) != 300 {
		t.Errorf("long: %d", len([]rune(got)))
	}
	// A deepest cause that is a class alone leaves the word to the line above it.
	if got := Words("org.x.ConnectException: top\nCaused by: java.io.IOException: disk is full\nCaused by: java.lang.NullPointerException"); got != "disk is full" {
		t.Errorf("class alone: %q", got)
	}
	for _, empty := range []string{"", "java.net.SocketTimeoutException"} {
		if got := Words(empty); got != "" {
			t.Errorf("%q: %q", empty, got)
		}
	}
}

// A column that the target lacks is a matter of the data, not a target that is not there.
func TestAMissingColumnIsNotAMissingTarget(t *testing.T) {
	for _, line := range []string{
		`org.postgresql.util.PSQLException: ERROR: column "total" of relation "orders" does not exist`,
		`java.sql.SQLSyntaxErrorException: Column 'total' in table 'orders' does not exist`,
	} {
		if got := Classify(line); slices.ContainsFunc(got, func(c Cause) bool { return c.Code == "target_missing" }) {
			t.Errorf("%s: %+v", line, got)
		}
	}
}
