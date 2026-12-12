package store

import (
	"context"
	"database/sql"
	"errors"
)

// ConnectState is the last reading of a connector of Kafka Connect: what the next reading is compared with (see
// internal/connect/history). The JSON columns are opaque here.
type ConnectState struct {
	Connect, Name string
	FirstMs       int64 // the first reading that saw it
	Created       bool  // its creation was seen
	FirstState    string
	AtMs, WallMs  int64 // the last reading that saw it: clock of the cluster, clock of the store
	State, Config string
	TraceDay      string
	Traces        int
	RecoveredMs   int64
}

// ConnectRead is what is known of the readings of a Connect cluster.
type ConnectRead struct {
	Connect string
	// SinceMs is the first reading kept (complete_from); OkMs the last that succeeded; DownMs since when it does not
	// answer, 0 when it does.
	SinceMs, OkMs, DownMs int64
}

// ConnectStates gives the connectors kept of a Connect cluster, and its readings; found is false before its first
// reading.
func (h *History) ConnectStates(ctx context.Context, connect string) (rows []ConnectState, read ConnectRead, found bool, err error) {
	read.Connect = connect
	switch err = h.marks.QueryRowContext(ctx, `SELECT since_ms, ok_ms, down_ms FROM connect_read WHERE connect = ?`, connect).Scan(&read.SinceMs, &read.OkMs, &read.DownMs); {
	case errors.Is(err, sql.ErrNoRows):
		return nil, read, false, nil
	case err != nil:
		return nil, read, false, err
	}
	err = queryRows(ctx, h.marks, `SELECT name, first_ms, created, first_state, at_ms, wall_ms, state, config, trace_day, traces, recovered_ms
		FROM connector_state WHERE connect = ? ORDER BY name`, []any{connect}, func(r *sql.Rows) error {
		s := ConnectState{Connect: connect}
		var created int
		if err := r.Scan(&s.Name, &s.FirstMs, &created, &s.FirstState, &s.AtMs, &s.WallMs, &s.State, &s.Config, &s.TraceDay, &s.Traces, &s.RecoveredMs); err != nil {
			return err
		}
		s.Created = created != 0
		rows = append(rows, s)
		return nil
	})
	return rows, read, true, err
}

// PutConnectStates writes the rows and the readings of a Connect cluster, and removes the connectors named in gone,
// in one transaction: all of it or none. A row that exists keeps its first reading (first_ms, created, first_state),
// and the cluster keeps the date of its first reading (since_ms).
func (h *History) PutConnectStates(ctx context.Context, rows []ConnectState, read ConnectRead, gone []string) error {
	done, err := h.writing()
	if err != nil {
		return err
	}
	defer done()
	tx, err := h.marks.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // no effect after the commit
	if _, err := tx.ExecContext(ctx, `INSERT INTO connect_read(connect, since_ms, ok_ms, down_ms) VALUES (?,?,?,?)
		ON CONFLICT (connect) DO UPDATE SET ok_ms = excluded.ok_ms, down_ms = excluded.down_ms`, read.Connect, read.SinceMs, read.OkMs, read.DownMs); err != nil {
		return err
	}
	for _, name := range gone {
		if _, err := tx.ExecContext(ctx, `DELETE FROM connector_state WHERE connect = ? AND name = ?`, read.Connect, name); err != nil {
			return err
		}
	}
	st, err := tx.PrepareContext(ctx, `INSERT INTO connector_state(connect, name, first_ms, created, first_state, at_ms, wall_ms, state, config, trace_day, traces, recovered_ms)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT (connect, name) DO UPDATE SET at_ms = excluded.at_ms, wall_ms = excluded.wall_ms, state = excluded.state, config = excluded.config,
			trace_day = excluded.trace_day, traces = excluded.traces, recovered_ms = excluded.recovered_ms`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, s := range rows {
		created := 0
		if s.Created {
			created = 1
		}
		if _, err := st.ExecContext(ctx, read.Connect, s.Name, s.FirstMs, created, s.FirstState, s.AtMs, s.WallMs, s.State, s.Config, s.TraceDay, s.Traces, s.RecoveredMs); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteConnectState removes the rows of a connector: it is gone.
func (h *History) DeleteConnectState(ctx context.Context, connect, name string) error {
	done, err := h.writing()
	if err != nil {
		return err
	}
	defer done()
	_, err = h.marks.ExecContext(ctx, `DELETE FROM connector_state WHERE connect = ? AND name = ?`, connect, name)
	return err
}
