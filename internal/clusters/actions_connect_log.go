package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/connect"
	"koncierge/internal/store"
)

// connector.log: the level of a logger of the workers of a Connect cluster, changed for a few minutes (the return is made by a loop of
// its own, see the lines of connect_log), or closed at once by writing the original level again.

var logLevels = []string{"ERROR", "WARN", "INFO", "DEBUG", "TRACE"}

var logMinutes = []int{5, 15, 30, 60}

// connectLogView is the level of a logger as a plan shows it, before and after.
type connectLogView struct {
	Connect string `json:"connect"`
	Logger  string `json:"logger"`
	Level   string `json:"level"`
	// Own are the descendants that have a level of their own, which the change takes away and the return gives back.
	Own []connect.Logger `json:"own"`
	// Minutes is how long the level stays; 0 for the return.
	Minutes int `json:"minutes,omitempty"`
	// Closes is the number of the line of levels that the gesture closes, 0 when it opens one.
	Closes int64 `json:"closes,omitempty"`
}

// logSupported says that Connect knows logging from 3.7 (KIP-976, the cluster scope); a version that is not known is not trusted.
func logSupported(version string) bool {
	major, minor, ok := majorMinor(version)
	return ok && (major > 3 || major == 3 && minor >= 7)
}

func (h *handlers) planConnectorLog(ctx context.Context, c *Cluster, b actionBody) (*prepared, error) {
	// The name is cleaned before anything reads it: "ROOT" is the root logger, " org.x " is "org.x".
	b.Logger = strings.TrimSpace(b.Logger)
	if strings.EqualFold(b.Logger, rootLogger) {
		b.Logger = rootLogger
	}
	switch {
	case len(c.connects) == 0:
		return nil, api.Error(http.StatusNotFound, "no_connect", "this cluster has no Kafka Connect")
	case b.Connect == "":
		return nil, api.BadRequest("connect is required: the name of a Kafka Connect cluster of this cluster")
	case b.Connector != "" || b.Task != nil || b.IncludeTasks || b.OnlyFailed:
		return nil, api.BadRequest("connector.log acts on a logger, not on a connector")
	case b.Logger == "":
		return nil, api.BadRequest("logger is required")
	case b.Logger == "." || b.Logger == "..":
		return nil, api.BadRequest("logger is a name, not a path segment")
	case !slices.Contains(logLevels, b.LogLevel):
		return nil, api.BadRequest("log_level is one of " + strings.Join(logLevels, ", "))
	}
	cc := c.connectNamed(b.Connect)
	switch {
	case cc == nil:
		return nil, api.NotFound("unknown Kafka Connect cluster")
	case cc.client == nil:
		return nil, api.Error(http.StatusBadGateway, "connect_unreachable", "Kafka Connect not started: "+cc.err.Error())
	}
	lines, err := h.s.Store().ConnectLogsNotRendered(ctx, c.Cfg.ID, b.Connect, "")
	if err != nil {
		return nil, err
	}
	// A level that names the original one of a line not rendered closes it; no other level is a closure.
	var closes *store.ConnectLog
	for i, l := range lines {
		if l.Logger == b.Logger && l.Before == b.LogLevel {
			closes = &lines[i]
		}
	}
	switch {
	case closes != nil && b.Minutes != 0:
		return nil, api.BadRequest("minutes does not go with the return to the original level: leave it out")
	case closes == nil && !slices.Contains(logMinutes, b.Minutes):
		return nil, api.BadRequest("minutes is 5, 15, 30 or 60")
	}

	p := &prepared{plan: planOut{Target: b.Connect}, quiet: true}
	if !logSupported(cc.snapshot().info.Version) {
		// Before 3.7 the scope is ignored: one worker would change, and nothing would say so.
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "unsupported"})
		p.plan.Before = connectLogView{Connect: b.Connect, Logger: b.Logger, Own: []connect.Logger{}}
		p.plan.After = p.plan.Before
		return p, nil
	}
	// The levels are read from Connect, on one address: the last reading does not hold them.
	levels, err := cc.client.Loggers(ctx)
	if err != nil {
		return nil, connectError(err)
	}
	current, _ := effectiveLevel(levels, b.Logger)
	own := ownLevels(levels, b.Logger)
	if own == nil {
		own = []connect.Logger{}
	}
	before := connectLogView{Connect: b.Connect, Logger: b.Logger, Level: current, Own: own}
	after := connectLogView{Connect: b.Connect, Logger: b.Logger, Level: b.LogLevel, Own: []connect.Logger{}, Minutes: b.Minutes}
	basisOwn := own
	if closes != nil {
		// The closure gives back what the line holds, not what is read now (the descendants read the posed level).
		held, err := lineChildren(*closes)
		if err != nil {
			return nil, err
		}
		after.Minutes, after.Closes, after.Own, basisOwn = 0, closes.ID, held, held
	}
	if b.Logger == rootLogger {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "root_logger"})
	}
	if closes == nil {
		if current == b.LogLevel {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "no_change"})
		}
		for _, l := range lines {
			if loggersOverlap(l.Logger, b.Logger) {
				p.plan.Blockers = append(p.plan.Blockers, note{Code: "overlap", Detail: l.Logger})
				break
			}
		}
		if len(own) > maxOwnLevels {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "too_many_levels", Detail: strconv.Itoa(len(own))})
		}
		if b.LogLevel == "DEBUG" || b.LogLevel == "TRACE" {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "log_content"})
		}
	}
	if len(cc.cfg.URLs) > 1 {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "log_one_worker"})
	}
	p.plan.Before, p.plan.After = before, after
	// The levels read are what the plan holds for: if they move before the execution, it is to be previewed again.
	p.basis = struct {
		Level  string
		Own    []connect.Logger
		Closes int64
	}{current, basisOwn, after.Closes}
	p.runAudited = func(ctx context.Context, entry int64) (any, error) {
		if closes != nil {
			return h.closeConnectLog(ctx, c, cc, *closes, entry)
		}
		return h.openConnectLog(ctx, c, cc, b, current, own, entry)
	}
	return p, nil
}

// lineChildren gives the descendants that a line holds with their levels, the shortest name first.
func lineChildren(line store.ConnectLog) ([]connect.Logger, error) {
	names, kept, err := writeNames(line.Children)
	if err != nil {
		return nil, err
	}
	out := make([]connect.Logger, 0, len(names))
	for _, n := range names {
		out = append(out, connect.Logger{Name: n, Level: kept[n]})
	}
	return out, nil
}

// logAuthor is who asked for the gesture of an entry of the journal: the requester of an approval, else the one who acted.
func (h *handlers) logAuthor(ctx context.Context, entry int64) (string, error) {
	e, err := h.s.Store().AuditByID(ctx, entry)
	if err != nil {
		return "", err
	}
	var d struct {
		RequestedBy string `json:"requested_by"`
	}
	_ = json.Unmarshal(e.Details, &d)
	if d.RequestedBy != "" {
		return d.RequestedBy, nil
	}
	return e.Actor, nil
}

// openConnectLog writes the line of the level (preparing) before Connect is asked, then asks: a refusal leaves no line in progress
// (abandoned), an answer that did not come leaves it as it is, for the return to look at.
func (h *handlers) openConnectLog(ctx context.Context, c *Cluster, cc *connectCluster, b actionBody, before string, own []connect.Logger, entry int64) (any, error) {
	author, err := h.logAuthor(ctx, entry)
	if err != nil {
		return nil, err
	}
	kept := make(map[string]string, len(own))
	for _, l := range own {
		kept[l.Name] = l.Level
	}
	children, _ := json.Marshal(kept)
	now := c.clk.Now().UnixMilli()
	line := store.ConnectLog{Cluster: c.Cfg.ID, Connect: b.Connect, Logger: b.Logger, Level: b.LogLevel, Before: before,
		Addresses: addressesFingerprint(cc.cfg.URLs), Children: string(children), Author: author, Audit: entry,
		FromMs: now, DueMs: now + int64(b.Minutes)*60_000}
	id, err := h.s.Store().TakeConnectLog(ctx, line)
	if err != nil {
		return nil, err
	}
	line.ID = id
	if err := cc.client.SetLogger(ctx, b.Logger, b.LogLevel); err != nil {
		var ce *connect.Error
		if !errors.As(err, &ce) || !(ce.Status >= 400 && ce.Status < 500 || ce.Status == 0 && !ce.Unknown) {
			// Only a refusal (4xx) or a request never sent proves that nothing was applied; a 500 or a lost answer may have been:
			// the line stays, the return reads the level.
			return nil, err
		}
		line.State, line.EndedMs, line.Error = store.ConnectLogAbandoned, c.clk.Now().UnixMilli(), err.Error()
		// The same detached, bounded context as the end of a return: the request that was cut must not leave the line "preparing".
		uctx, ucancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer ucancel()
		if uerr := h.s.Store().UpdateConnectLog(uctx, line); uerr != nil {
			return nil, errors.Join(err, uerr)
		}
		return nil, err
	}
	line.State, line.Children = store.ConnectLogRunning, string(children)
	if err := h.s.Store().UpdateConnectLog(ctx, line); err != nil {
		return nil, err
	}
	return map[string]any{"line": id, "due_ms": line.DueMs}, nil
}

// closeConnectLog puts the original level back at once, as the automatic return does (connect_log_revert): the logger, then the
// descendants that had their own level, from the shortest name to the longest (a parent written after its child would take the level
// away), after the names that an earlier attempt already put back, each one kept in the base once Connect took it. What is refused, or
// what the time of the request does not allow, leaves the line in its state, with the tries and the error: a line that is preparing or
// running is gone on by the loop at its date, one that changed or failed waits for another closure (the loop does not write for it).
func (h *handlers) closeConnectLog(ctx context.Context, c *Cluster, cc *connectCluster, line store.ConnectLog, entry int64) (any, error) {
	st := h.s.Store()
	// The line is read again: the names put back, the tries and the entry are those of the base, not those of the preview.
	cur, err := st.ConnectLogByID(ctx, line.ID)
	if err != nil {
		return nil, err
	}
	line.Rendered, line.Tries, line.RevertAudit = cur.Rendered, cur.Tries, cur.RevertAudit
	names, kept, err := writeNames(line.Children)
	if err != nil {
		return nil, err
	}
	done := renderedSet(line.Rendered)
	var failed []string
	// write says whether to stop: a logger that Connect refused (its descendants would be written under it), or a name that Connect
	// took and the base did not keep.
	write := func(name, level string) (stop bool) {
		if err := cc.client.SetLogger(ctx, name, level); err != nil {
			failed = append(failed, name+": "+err.Error())
			return name == line.Logger
		}
		done = append(done, name)
		if err := c.keepRendered(ctx, st, line.ID, done); err != nil {
			failed = append(failed, name+": "+errNotKept+err.Error())
			return true
		}
		return false
	}
	// The logger is written again when it is not in the list or no longer at its original level (a level not read counts as moved);
	// the list is emptied first, in the base, and nothing is written to Connect if that fails.
	read := ""
	if levels, err := cc.client.Loggers(ctx); err == nil {
		read, _ = effectiveLevel(levels, line.Logger)
	}
	stop := false
	if !slices.Contains(done, line.Logger) || read != line.Before {
		if len(done) > 0 {
			done = nil
			if err := c.keepRendered(ctx, st, line.ID, done); err != nil {
				failed, stop = append(failed, line.Logger+": "+err.Error()), true
			}
		}
		if !stop {
			stop = write(line.Logger, line.Before)
		}
	}
	for _, n := range names {
		if stop {
			break
		}
		if !slices.Contains(done, n) {
			stop = write(n, kept[n])
		}
	}
	// What follows is written with a context that does not end with the request: its budget may be what ran out.
	fctx, fcancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer fcancel()
	line.Tries++
	if len(failed) > 0 {
		// The line keeps its state; only the tries and the error change.
		line.Error = strings.Join(failed, "; ")
		if uerr := st.UpdateConnectLog(fctx, line); uerr != nil {
			return nil, errors.Join(errors.New(line.Error), uerr)
		}
		return nil, errors.New(line.Error)
	}
	// An entry of an automatic return that was begun is closed with its own words: it is not left "started" for ever.
	// Only a line still in progress has one that is open; one that was pruned is not a failure of the closing.
	if old := line.RevertAudit; old != 0 && old != entry && (line.State == store.ConnectLogPreparing || line.State == store.ConnectLogRunning) {
		if err := st.AuditFinish(fctx, old, "action.failed."+actConnectorLog, map[string]any{"state": "closed", "error": "closed by hand", "closed_by": entry}); err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	line.State, line.Error, line.EndedMs, line.RevertAudit = store.ConnectLogDone, "", c.clk.Now().UnixMilli(), entry
	if err := st.UpdateConnectLog(fctx, line); err != nil {
		return nil, err
	}
	return map[string]any{"line": line.ID, "closed": true}, nil
}
