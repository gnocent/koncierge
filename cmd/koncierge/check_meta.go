package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/metalog"
)

// controllerStep bounds each request of the controllers (a variable for the tests): a
// controller that falls silent costs one step, whatever the other lines took.
var controllerStep = kafkaclient.StepTimeout

// controllerLine is the name of the line of the controllers, in the column of the steps.
const controllerLine = "controller"

// checkController tries the log of the metadata, in a line of the form of the others, when
// the cluster declares its controllers: whether __cluster_metadata can be read as the
// collection reads it to date the events. It is not the line of an optional right: a
// refusal (denied) fails the check, like any line that is not ok, and names the rights that
// are missing, in the list the caller prints with the others. Without the section there is no line.
func checkController(ctx context.Context, c config.Cluster, w io.Writer) (ok bool, rights []string) {
	if c.Controller == nil {
		return true, nil
	}
	start := time.Now()
	line := func(state, detail string) {
		fmt.Fprintf(w, "  %-7s %-22s %s (%s)\n", state, controllerLine, detail, time.Since(start).Round(time.Millisecond))
	}
	opts, err := kafkaclient.Options(c.ControllerCluster())
	if err != nil {
		line(kafkaclient.CheckFailed, err.Error())
		return false, nil
	}
	p, err := metalog.Probe(ctx, opts, controllerStep)
	if err != nil {
		line(kafkaclient.CheckFailed, err.Error())
		return false, nil
	}
	addr := c.Controller.Addresses[p.Seed]
	missing := missingRights(p)
	if len(missing) == 0 {
		line(kafkaclient.CheckOK, readableOn(addr, p))
		return true, nil
	}
	line(kafkaclient.CheckDenied, fmt.Sprintf("CLUSTER_AUTHORIZATION_FAILED, %s missing on the controller listener; falling back to the captures", strings.Join(missing, " and ")))
	for _, m := range missing {
		rights = append(rights, fmt.Sprintf("%s on the controller listener (%s)", m, addr))
	}
	return false, rights
}

// readableOn is the detail of the line of a log that can be read: where, and the
// version of Kafka between parentheses when franz-go is sure of it.
func readableOn(addr string, p metalog.Probed) string {
	s := metalog.Topic + " readable on " + addr
	if p.Version != "" {
		s += " (KRaft " + p.Version + ")"
	}
	return s
}

// missingRights names the right that each refusal stands for (the words are those of the
// reader, which names the right of the problem it raises).
func missingRights(p metalog.Probed) (rights []string) {
	if p.FetchDenied {
		rights = append(rights, metalog.RightFetch)
	}
	if p.DescribeDenied {
		rights = append(rights, metalog.RightDescribe)
	}
	return rights
}
