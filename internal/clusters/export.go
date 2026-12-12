package clusters

import (
	"context"
	"errors"

	"koncierge/internal/export"
)

// errNoReading says that the cluster has not been read yet.
var errNoReading = errors.New("no reading of this cluster yet")

// SetExport has Run send the figures of every cluster to the targets of the
// export; nil leaves the export off.
func (r *Registry) SetExport(e *export.Runner) { r.export = e }

// ExportFrame is the live reading of the cluster as the export sends it, with
// at most maxSeries series. It takes what the collection already holds, the
// same readings the screens answer from, and reads nothing from the history.
func (c *Cluster) ExportFrame(ctx context.Context, maxSeries int) (export.Frame, error) {
	if c.coll == nil {
		return export.Frame{}, errNoReading
	}
	snap := c.coll.Latest()
	if snap.Topology == nil {
		// A cluster that has never been read, and that the collection tried and
		// failed to reach, still says so: the problem is all there is to send.
		if issues := c.collectionIssue(); len(issues) > 0 {
			return export.Unread(c.Cfg.ID, c.Cfg.Name, issues), nil
		}
		return export.Frame{}, errNoReading
	}
	v := &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap}
	in, err := c.input(ctx, v)
	if err != nil {
		return export.Frame{}, err
	}
	issues, err := c.issuesOf(ctx, v, in)
	if err != nil {
		return export.Frame{}, err
	}
	return export.Build(export.Input{Cluster: c.Cfg.ID, Name: c.Cfg.Name, Snapshot: snap, Lags: in.Lags, Rates: in.Rates, Known: in.Known, Issues: issues, Agents: c.coll.Agents()}, maxSeries), nil
}

// ExportFrames gives the frame of every cluster that has a reading, in the order
// of the configuration. A cluster that cannot be framed is left out and told.
func (r *Registry) ExportFrames(ctx context.Context, maxSeries int) []export.Frame {
	var frames []export.Frame
	for _, c := range r.list {
		if f, ok := r.exportFrame(ctx, c, maxSeries); ok {
			frames = append(frames, f)
		}
	}
	return frames
}

// exportFrame frames one cluster; a fault stays with it, as in an alert check.
func (r *Registry) exportFrame(ctx context.Context, c *Cluster, maxSeries int) (f export.Frame, ok bool) {
	defer func() {
		if p := recover(); p != nil {
			r.log.Error("export: the frame broke", "cluster", c.Cfg.ID, "panic", p)
			ok = false
		}
	}()
	f, err := c.ExportFrame(ctx, maxSeries)
	switch {
	case errors.Is(err, errNoReading):
		return f, false
	case err != nil:
		if ctx.Err() == nil {
			r.log.Error("export: no frame", "cluster", c.Cfg.ID, "err", err)
		}
		return f, false
	}
	return f, true
}
