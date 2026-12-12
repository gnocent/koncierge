package clusters

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"koncierge/internal/connect"
	connecthistory "koncierge/internal/connect/history"
)

// The offsets of the sources are read in the background, as the topics of a connector are: one call for each source,
// every topicsEvery. A sink has no such reading: its positions are those of its consumer group, which the collection reads.
// No route asks Connect for them.

// sourceOffsets is what was read of the offsets of one source.
type sourceOffsets struct {
	items []connect.Offset
	// at is when they were read for the last time (Unix ms; 0: never); tryAt when Connect was last asked.
	at, tryAt int64
	// unsupported: this Connect does not have the route (too old).
	unsupported bool
	// err is why the last try failed, when it did; it is the class (see connecthistory.Reason) and the status.
	err       error
	errReason string
	errStatus int
}

// versionGates say which gestures this version of Connect has. A version that is not known gates nothing.
type versionGates struct {
	Stop         bool `json:"stop"`
	OffsetsRead  bool `json:"offsets_read"`
	OffsetsWrite bool `json:"offsets_write"`
}

// gatesOf gives the gestes of a version of Connect: stopping and reading the offsets from 3.5 (KIP-875), changing them from 3.6.
func gatesOf(version string) versionGates {
	major, minor, ok := majorMinor(version)
	if !ok {
		return versionGates{true, true, true}
	}
	at := func(maj, min int) bool { return major > maj || major == maj && minor >= min }
	return versionGates{Stop: at(3, 5), OffsetsRead: at(3, 5), OffsetsWrite: at(3, 6)}
}

func majorMinor(version string) (int, int, bool) {
	parts := strings.SplitN(strings.TrimSpace(version), ".", 3)
	if len(parts) < 2 {
		return 0, 0, false
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	return major, minor, err1 == nil && err2 == nil
}

// connectOffsetsOut is the offsets of a source, as the detail of a connector gives them.
type connectOffsetsOut struct {
	Kind string `json:"kind"`
	// At is when they were read, Unix ms; 0 when they were not.
	At    int64                `json:"at"`
	Items []connectOffsetEntry `json:"items"`
	// Unsupported says that this Connect does not have them.
	Unsupported bool `json:"unsupported,omitempty"`
	// Error is the class of why the last reading failed (unreachable, rebalancing, error), ErrorStatus its HTTP status, ErrorAt when.
	Error       string `json:"error,omitempty"`
	ErrorStatus int    `json:"error_status,omitempty"`
	ErrorAt     int64  `json:"error_at,omitempty"`
}

type connectOffsetEntry struct {
	Partition map[string]any `json:"partition"`
	Offset    map[string]any `json:"offset"`
}

// offsetsOut gives the offsets that the last reading holds of a source; nil for a connector that is not one.
func (rd connectReading) offsetsOut(cn connect.Connector) *connectOffsetsOut {
	if cn.Type != connect.Source {
		return nil
	}
	out := &connectOffsetsOut{Kind: connect.Source, Items: []connectOffsetEntry{}}
	so, ok := rd.offsets[cn.Name]
	if !ok {
		return out
	}
	out.At, out.Unsupported = so.at, so.unsupported
	for _, o := range so.items {
		out.Items = append(out.Items, connectOffsetEntry{Partition: o.Partition, Offset: o.Offset})
	}
	if so.err != nil {
		out.Error, out.ErrorStatus, out.ErrorAt = so.errReason, so.errStatus, so.tryAt
	}
	return out
}

// noOffsetsKey marks a context of which the reading of Connect leaves the offsets of the sources to the background.
type noOffsetsKey struct{}

// readSourceOffsets asks Connect for the offsets of the sources that are due, keeping those it has for the others (and what it
// has of one that fails, with the reason). It changes next.offsets only.
func (c *Cluster) readSourceOffsets(ctx context.Context, cc *connectCluster, prev, next *connectReading) {
	next.offsets = make(map[string]sourceOffsets, len(next.list))
	if ctx.Value(noOffsetsKey{}) != nil {
		// A reading made for a screen (the detail with settle=1) never asks /offsets: it keeps what the background has.
		for _, cn := range next.list {
			if old, ok := prev.offsets[cn.Name]; ok {
				next.offsets[cn.Name] = old
			}
		}
		return
	}
	gates := gatesOf(next.info.Version)
	var ask []int
	for i, cn := range next.list {
		if cn.Type != connect.Source {
			continue
		}
		old, known := prev.offsets[cn.Name]
		switch {
		case !gates.OffsetsRead:
			next.offsets[cn.Name] = sourceOffsets{unsupported: true, tryAt: next.at}
		case known && next.at-old.tryAt < topicsEvery.Milliseconds():
			next.offsets[cn.Name] = old
		default:
			ask = append(ask, i)
		}
	}
	answers := make([]struct {
		items []connect.Offset
		err   error
	}, len(ask))
	var cursor atomic.Int64
	var wg sync.WaitGroup
	for range min(connectWorkers, len(ask)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				k := int(cursor.Add(1)) - 1
				if k >= len(ask) {
					return
				}
				answers[k].items, answers[k].err = cc.client.SourceOffsets(ctx, next.list[ask[k]].Name)
			}
		}()
	}
	wg.Wait()
	for k, i := range ask {
		name, a := next.list[i].Name, answers[k]
		so := prev.offsets[name]
		so.tryAt = next.at
		switch {
		case a.err == nil:
			so = sourceOffsets{items: a.items, at: next.at, tryAt: next.at}
		case connect.Unsupported(a.err):
			so = sourceOffsets{unsupported: true, tryAt: next.at}
		case connect.NotFound(a.err):
			continue // the connector went since the list
		case ctx.Err() != nil:
			so = prev.offsets[name]
		default:
			var e *connect.Error
			so.err, so.errReason, so.errStatus = a.err, connecthistory.Reason(a.err), 0
			if errors.As(a.err, &e) {
				so.errStatus = e.Status
			}
		}
		next.offsets[name] = so
	}
}

// sinkGroup is the sink of Kafka Connect that reads with a consumer group.
type sinkGroup struct{ connect, connector, state string }

// sinkOfGroup says which sink of the Connect clusters of the cluster has the group, from the last readings: connect-<name>, or the group
// that its settings give. A group that no connector has, whatever its name, is not one.
func (c *Cluster) sinkOfGroup(group string) (sinkGroup, bool) {
	for _, cc := range c.connects {
		for _, cn := range cc.snapshot().list {
			if cn.Type == connect.Sink && cn.Group() == group {
				return sinkGroup{cc.cfg.Name, cn.Name, cn.State}, true
			}
		}
	}
	return sinkGroup{}, false
}
