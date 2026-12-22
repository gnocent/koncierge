//go:build !unix

package main

// restartSupported is false here: the process cannot replace itself, the operator starts Koncierge again.
const restartSupported = false

// restartSelf does nothing: main exits as after a stop.
func restartSelf() {}
