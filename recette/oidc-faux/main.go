// Command oidc-faux is a fake OpenID Connect identity provider, a TOOL FOR THE RECETTE AND THE SCREENSHOTS ONLY: it signs in whoever
// asks, with the simulated accounts written below, and it checks nothing a real provider checks about people. It is not part of the
// koncierge binary and must never stand in front of real data. The keys are generated at launch and kept in memory, nothing is written
// on disk. It listens on a loopback address, unless -allow-remote says otherwise; it runs until it is stopped.
//
//	go run ./recette/oidc-faux -listen 127.0.0.1:8190
//
// Koncierge is pointed at it with the issuer printed at launch, the client id and secret printed with it, and the groups claim "groups".
package main

import (
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"

	"koncierge/internal/auth/oidctest"
)

// The simulated people. `prompt=select_account` shows this list; without it, the account chosen last signs in again (alice at first).
var accounts = []oidctest.Account{
	{Subject: "sub-alice", Name: "alice.martin", Groups: []string{"kafka-ops"}},    // a group that gives a role
	{Subject: "sub-bob", Name: "bob.durand", Groups: []string{"finance", "rh"}},    // no group that Koncierge authorizes
	{Subject: "sub-carol", Name: "carol.petit", Groups: []string{"kafka-readers"}}, // a second account, "another account"
}

func main() {
	listen := flag.String("listen", "127.0.0.1:8190", "address to listen on (loopback unless -allow-remote)")
	remote := flag.Bool("allow-remote", false, "accept an address that is not a loopback one")
	flag.Parse()
	if err := run(*listen, *remote); err != nil {
		fmt.Fprintln(os.Stderr, "oidc-faux:", err)
		os.Exit(1)
	}
}

func run(listen string, remote bool) error {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); !remote && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("%q is not a loopback address: this fake provider signs anyone in, add -allow-remote if you mean it", listen)
	}
	s, err := oidctest.New(listen)
	if err != nil {
		return err
	}
	defer s.Close()
	s.SetAccounts(accounts)
	fmt.Printf("fake OIDC provider (recette tool) on %s\n  client id: %s\n  client secret: %s\n  groups claim: groups, name claim: preferred_username\n", s.URL, s.ClientID, s.ClientSecret)
	for _, a := range accounts {
		fmt.Printf("  account %s: groups %v\n", a.Name, a.Groups)
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	return nil
}
