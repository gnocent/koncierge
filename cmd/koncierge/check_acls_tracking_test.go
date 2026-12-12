package main

import (
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kfake"
)

// An account that may not list the ACLs does not only miss a right: the changes of the ACLs, which the collection
// reads the same way to tell those made outside Koncierge, will not be followed. The line says it; the one of an
// account that may read them does not.
func TestCheckACLsLineSaysWhenTheChangesAreNotFollowed(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.EnableSASL(), kfake.EnableACLs(), kfake.Superuser("PLAIN", "root", "root"),
		kfake.User("PLAIN", "blind", "blind"), kfake.SeedTopics(1, "t"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	addr := fc.ListenAddrs()[0]

	code, out := checkOf(t, addr, "blind")
	if code != 1 || !strings.Contains(out, "denied  ACLs") || !strings.Contains(out, "the changes of the ACLs will not be followed") {
		t.Errorf("an account that may not read the ACLs: exit %d\n%s", code, out)
	}
	_, out = checkOf(t, addr, "root")
	if !strings.Contains(out, "ok      ACLs") || strings.Contains(out, "will not be followed") {
		t.Errorf("an account that may:\n%s", out)
	}
}
