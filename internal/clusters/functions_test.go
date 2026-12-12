package clusters

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"koncierge/internal/selfwatch"
)

// No gesture of Koncierge is outside the table of its functions (selfwatch.Functions): every kind of action of the API is in a line of it,
// and every request that writes, in the code that talks to Kafka, is one of the requests of a line. A gesture added without its line
// (so without its right in the page of the rights of Koncierge) breaks this test.
func TestFunctionsCoverEveryGesture(t *testing.T) {
	actions, requests := map[string]bool{}, map[string]bool{}
	for _, f := range selfwatch.Functions {
		for _, a := range f.Actions {
			actions[a] = true
		}
		for _, r := range f.Requests {
			requests[strings.ToLower(r)] = true
		}
	}
	// The kinds of actions: the constants act* of the package.
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "actions.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	ast.Inspect(file, func(n ast.Node) bool {
		if vs, ok := n.(*ast.ValueSpec); ok {
			for i, name := range vs.Names {
				if !strings.HasPrefix(name.Name, "act") || i >= len(vs.Values) {
					continue
				}
				if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if s, err := strconv.Unquote(lit.Value); err == nil && strings.Contains(s, ".") {
						kinds = append(kinds, s)
					}
				}
			}
		}
		return true
	})
	if len(kinds) < 30 {
		t.Fatalf("only %d kinds of actions read from actions.go", len(kinds))
	}
	for _, k := range kinds {
		if !actions[k] {
			t.Errorf("the action %q is in no function of the table (internal/selfwatch/functions.go)", k)
		}
	}
	// The writes of the code that talks to Kafka, by their name in the client (kadm) or in the protocol (kmsg), and what the table calls them.
	alias := map[string]string{
		"altertopicconfigs": "incrementalalterconfigs", "alterbrokerconfigs": "incrementalalterconfigs", "alterpartitionassignments": "alterpartitionreassignments",
		"createacls": "createacls", "deleteacls": "deleteacls", "commitoffsets": "offsetcommit", "deleteoffsets": "offsetdelete", "createtopic": "createtopics",
		"deletetopic": "deletetopics", "producesync": "produce", "alteruserscrams": "alteruserscramcredentials", "alteruserscramcredentials": "alteruserscramcredentials",
		"initproducerid": "initproducerid", "electleaders": "electleaders", "alterclientquotas": "alterclientquotas", "deleterecords": "deleterecords",
		"createpartitions": "createpartitions", "incrementalalterconfigs": "incrementalalterconfigs", "createtopics": "createtopics", "deletetopics": "deletetopics",
		"produce": "produce", "offsetcommit": "offsetcommit", "offsetdelete": "offsetdelete", "alterconfigs": "incrementalalterconfigs",
		"deletegroup": "deletegroups", "deletegroups": "deletegroups", "leavegroup": "leavegroup",
	}
	verb := regexp.MustCompile(`(?:kmsg\.New|kmsg\.|\.)(CreateTopics?|DeleteTopics?|DeleteRecords|CreatePartitions|AlterConfigs|AlterTopicConfigs|AlterBrokerConfigs|IncrementalAlterConfigs|AlterPartitionAssignments|ElectLeaders|CreateACLs|DeleteACLs|AlterUserSCRAMs|AlterUserScramCredentials|AlterClientQuotas|CommitOffsets|DeleteOffsets|OffsetCommit|OffsetDelete|InitProducerID|InitProducerId|ProduceSync|Produce|UpdateFeatures|DeleteGroups?|LeaveGroup|AlterReplicaLogDirs)(?:Request)?\b`)
	seen := 0
	for _, dir := range []string{"../kafkaclient", "../source", "../moves", "../replay"} {
		files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range verb.FindAllStringSubmatch(string(b), -1) {
				seen++
				name := strings.ToLower(m[1])
				canon, ok := alias[name]
				if !ok {
					t.Errorf("%s: the write %q has no alias in this test: say what the table calls it", f, m[1])
					continue
				}
				if !requests[canon] {
					t.Errorf("%s: the write %s (%s) is in no function of the table (internal/selfwatch/functions.go)", f, m[1], canon)
				}
			}
		}
	}
	if seen < 10 {
		t.Errorf("only %d writes found in the code of the clients: the scan is not reading it", seen)
	}
}
