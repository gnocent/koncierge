package store

import (
	"context"
	"database/sql"
)

// NewestStamp is the largest timestamp of a partition and the position of its message, as the last round of the
// collector read them. At and Offset are -1 for a partition with no message.
type NewestStamp struct {
	Topic     string
	Partition int32
	At        int64 // ms, clock of the message
	Offset    int64
	End       int64 // the end offset at the reading
	ReadAt    int64 // ms, when it was read
}

// NewestKey names a partition whose stamp is forgotten.
type NewestKey struct {
	Topic     string
	Partition int32
}

// NewestStamps gives every stamp kept, in the order of topic and partition.
func (h *History) NewestStamps(ctx context.Context) ([]NewestStamp, error) {
	var out []NewestStamp
	err := queryRows(ctx, h.marks, `SELECT topic, "partition", at, "offset", "end", read_at FROM newest_stamp ORDER BY topic, "partition"`, nil, func(r *sql.Rows) error {
		var s NewestStamp
		if err := r.Scan(&s.Topic, &s.Partition, &s.At, &s.Offset, &s.End, &s.ReadAt); err != nil {
			return err
		}
		out = append(out, s)
		return nil
	})
	return out, err
}

// PutNewestStamps replaces the stamps of the rows and forgets those named in gone, in one transaction.
func (h *History) PutNewestStamps(ctx context.Context, rows []NewestStamp, gone []NewestKey) error {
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
	for _, g := range gone {
		if _, err := tx.ExecContext(ctx, `DELETE FROM newest_stamp WHERE topic = ? AND "partition" = ?`, g.Topic, g.Partition); err != nil {
			return err
		}
	}
	st, err := tx.PrepareContext(ctx, `INSERT INTO newest_stamp(topic, "partition", at, "offset", "end", read_at) VALUES (?,?,?,?,?,?)
		ON CONFLICT (topic, "partition") DO UPDATE SET at = excluded.at, "offset" = excluded."offset", "end" = excluded."end", read_at = excluded.read_at`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, s := range rows {
		if _, err := st.ExecContext(ctx, s.Topic, s.Partition, s.At, s.Offset, s.End, s.ReadAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}
