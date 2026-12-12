//go:build race

package offsetstream

// The race detector slows everything down several times over: the load test
// scales down.
const raceEnabled = true
