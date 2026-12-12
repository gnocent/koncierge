package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
)

// offsetsProbe bounds the time the stream of __consumer_offsets is given to say what it can read; a
// variable for the tests.
var offsetsProbe = 10 * time.Second

// checkOffsets tries the stream of __consumer_offsets, in a line of the form of the others: whether the
// topic can be read, as the collection reads it to date the commits and the rebalances of the
// groups. Without Read on the topic the collection goes on with the captures: that is a way the
// check says (denied) and does not fail on. It fails when the reading breaks for another reason.
// A cluster whose metadata lacks that topic has no group that ever committed, or hides it, and nothing to read; one that
// turns the stream off has no line. It says whether the line is not a failure, and the right it lacks when it
// is denied (an optional one: the caller lists it among the others, and the check still exits 0).
func checkOffsets(ctx context.Context, c config.Cluster, topo *source.Topology, w io.Writer) (ok bool, right string) {
	if !c.ReadsConsumerOffsets() {
		return true, ""
	}
	const step = offsetstream.Topic
	if topo != nil && topo.Topic(step) == nil {
		fmt.Fprintf(w, "  %-7s %-22s %s\n", kafkaclient.CheckNone, step, "the topic is not in the metadata: no group has committed yet, or this account cannot see it; nothing to read")
		return true, ""
	}
	opts, err := kafkaclient.Options(c)
	if err != nil {
		fmt.Fprintf(w, "  %-7s %-22s %v\n", kafkaclient.CheckFailed, step, err)
		return false, ""
	}
	start := time.Now()
	line := func(state, detail string) {
		fmt.Fprintf(w, "  %-7s %-22s %s (%s)\n", state, step, detail, time.Since(start).Round(time.Millisecond))
	}
	ctx, cancel := context.WithTimeout(ctx, offsetsProbe)
	defer cancel()
	st, err := offsetstream.Start(ctx, opts, offsetstream.Options{})
	if err != nil {
		line(kafkaclient.CheckFailed, err.Error())
		return false, ""
	}
	defer st.Close()
	var status offsetstream.Status
	for tick := time.NewTicker(50 * time.Millisecond); ; <-tick.C {
		if status = st.Status(); status.State != offsetstream.Starting || ctx.Err() != nil {
			tick.Stop()
			break
		}
	}
	switch status.State {
	case offsetstream.Live:
		line(kafkaclient.CheckOK, "readable: the commits and the rebalances of the groups are read as they are written")
	case offsetstream.Denied:
		// A way the collection goes on: the line says what it does in place, and the right is the optional one.
		line(kafkaclient.CheckDenied, "fallback to the captures (Read on the topic "+step+" is missing): the commits and the rebalances are deduced, not read")
		return true, "Read on the topic " + step + " (optional: the captures are used without it)"
	case offsetstream.Failing:
		line(kafkaclient.CheckFailed, "not readable: "+status.Error)
		return false, ""
	default:
		line(kafkaclient.CheckFailed, fmt.Sprintf("no answer in %s", offsetsProbe))
		return false, ""
	}
	return true, ""
}
