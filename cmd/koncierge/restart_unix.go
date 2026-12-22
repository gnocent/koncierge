//go:build unix

package main

import (
	"fmt"
	"os"
	"syscall"
)

// restartSupported says that the process can replace itself by a new run of its binary.
const restartSupported = true

// restartSelf replaces the process by a new run of the same binary; it only returns by exiting.
func restartSelf() {
	exe, err := os.Executable()
	if err == nil {
		fmt.Fprintln(os.Stderr, "koncierge: restarting")
		err = syscall.Exec(exe, os.Args, os.Environ())
	}
	fmt.Fprintf(os.Stderr, "koncierge: restart failed: %v\n", err)
	os.Exit(1)
}
