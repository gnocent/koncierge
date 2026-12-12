// Command ldapd runs the directory of the tests of the authentication (internal/auth/ldaptest: alice, operator; bob, reader; carol, no
// group; dave, viewer; passwords <name>-password, service account koncierge / service-secret) as a program, for the end-to-end tests of
// the settings screen: a test of a directory that succeeds needs a directory that answers. It prints one line of JSON (the addresses and
// the file of the test CA) and runs until it is stopped. Nothing here is the server: it only starts the test directory.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"testing"

	"koncierge/internal/auth/ldaptest"
)

// tb is the little of testing.TB that the test directory uses: a program has no test to hold them.
type tb struct {
	testing.TB
	dir     string
	cleanup []func()
}

func (t *tb) Helper()          {}
func (t *tb) TempDir() string  { return t.dir }
func (t *tb) Cleanup(f func()) { t.cleanup = append(t.cleanup, f) }
func (t *tb) Fatal(a ...any)   { fmt.Fprintln(os.Stderr, a...); os.Exit(1) }
func (t *tb) Fatalf(f string, a ...any) {
	fmt.Fprintf(os.Stderr, f+"\n", a...)
	os.Exit(1)
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: ldapd <folder for the test CA>")
		os.Exit(2)
	}
	t := &tb{dir: os.Args[1]}
	s := ldaptest.Start(t)
	out, _ := json.Marshal(map[string]string{"url": s.URL, "plain_url": s.PlainURL, "ca_file": s.CAFile})
	fmt.Println(string(out))
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
	<-stop
	for _, f := range t.cleanup {
		f()
	}
}
