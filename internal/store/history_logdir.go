package store

import (
	"context"
	"encoding/json"
	"strconv"

	"koncierge/internal/source"
)

// The log directories that a broker reports failed (KAFKA_STORAGE_ERROR on the directory, the broker staying up) are
// told by two events, log_dir_offline and log_dir_online, written when a reading changes what the one before said.
// The mirror of that state (cstate.dirsOff) is not stored apart: after a restart it is read back from the last event
// of each directory, so that a panic that lasts through a stop of Koncierge is told once, and its end too.

// logDirEvent is the details of both events.
type logDirEvent struct {
	Broker int32  `json:"broker"`
	Dir    string `json:"dir"`
}

// logDirEvents writes the events of the directories whose state changed since the last reading. A directory that the
// reading could not read (Err) says nothing, and one that is not listed keeps its state.
func (w *writer) logDirEvents(topo *source.Topology) error {
	for i := range topo.LogDirs {
		d := &topo.LogDirs[i]
		if d.Err != "" {
			continue
		}
		k := logdirKey{d.Broker, d.Dir}
		if d.Offline == w.cs.dirsOff[k] {
			continue
		}
		typ, sev := EvLogDirOnline, SevInfo
		if d.Offline {
			typ, sev = EvLogDirOffline, SevSevere
			w.cs.dirsOff[k] = true
		} else {
			delete(w.cs.dirsOff, k)
		}
		if err := w.change(typ, sev, strconv.Itoa(int(d.Broker)), logDirEvent{Broker: d.Broker, Dir: d.Dir}); err != nil {
			return err
		}
	}
	return nil
}

// offlineBrokers are the brokers that have a directory reported failed by this reading.
func offlineBrokers(topo *source.Topology) map[int32]bool {
	var out map[int32]bool
	for i := range topo.LogDirs {
		if d := &topo.LogDirs[i]; d.Offline && d.Err == "" {
			if out == nil {
				out = map[int32]bool{}
			}
			out[d.Broker] = true
		}
	}
	return out
}

// offlineLogDirs reads, in the events of the weeks kept, which directories were last told offline: the newest event
// of each directory decides.
func (h *History) offlineLogDirs(ctx context.Context) (map[logdirKey]bool, error) {
	out := map[logdirKey]bool{}
	decided := map[logdirKey]bool{}
	weeks := h.weekList()
	for i := len(weeks) - 1; i >= 0; i-- {
		d, err := h.week(ctx, weeks[i], false)
		if err != nil {
			return nil, err
		}
		if d == nil {
			continue
		}
		rows, err := d.r.QueryContext(ctx, `SELECT type, details_json FROM event WHERE type IN (?, ?) ORDER BY ts_hi DESC, id DESC`, EvLogDirOffline, EvLogDirOnline)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var typ, details string
			if err := rows.Scan(&typ, &details); err != nil {
				rows.Close()
				return nil, err
			}
			var ev logDirEvent
			if json.Unmarshal([]byte(details), &ev) != nil {
				continue
			}
			k := logdirKey{ev.Broker, ev.Dir}
			if decided[k] {
				continue
			}
			decided[k] = true
			if typ == EvLogDirOffline {
				out[k] = true
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return out, nil
}
