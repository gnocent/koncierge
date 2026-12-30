package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// States of a request for approval. A request is pending until it is decided once;
// expired is also what a pending request past its date reads as, before anything
// writes it. An approval takes the request from pending to running before the action
// starts, and from running to executed or failed when it ends: a request left running
// is one that a stop of Koncierge interrupted.
const (
	ApprovalPending   = "pending"
	ApprovalRunning   = "running"
	ApprovalExecuted  = "executed"
	ApprovalFailed    = "failed"
	ApprovalRefused   = "refused"
	ApprovalWithdrawn = "withdrawn"
	ApprovalExpired   = "expired"
)

// ApprovalTTL is how long a request waits for a decision.
const ApprovalTTL = 24 * time.Hour

// Approval is the request of an operator to run an action that needs the agreement of
// a second one. Request is what the action was asked with, normalised: it is never
// sent by the API (it may hold the content of a message), Preview is.
type Approval struct {
	ID          int64           `json:"id"`
	Cluster     string          `json:"cluster"`
	Kind        string          `json:"kind"`
	Target      string          `json:"target"`
	Request     json.RawMessage `json:"-"`
	Preview     json.RawMessage `json:"preview,omitempty"`
	Destructive bool            `json:"destructive"`
	// Confirm is the name to type again.
	Confirm string `json:"confirm,omitempty"`
	Author  string `json:"author"`
	Reason  string `json:"reason,omitempty"`
	State   string `json:"state"`
	// Created, Expires and Decided are Unix ms; Decided is 0 while pending.
	Created        int64  `json:"created"`
	Expires        int64  `json:"expires"`
	DecidedBy      string `json:"decided_by,omitempty"`
	Decided        int64  `json:"decided,omitempty"`
	DecisionReason string `json:"decision_reason,omitempty"`
	// Result is a short JSON, or the message of an error.
	Result string `json:"result,omitempty"`
	// Secret is what the request holds that is a secret (the derived key of an account, as
	// JSON): written with the request, read by ApprovalSecret, never sent by the API.
	Secret string `json:"-"`
	// AuthorUnmasked says that the author read the masked fields in the clear when the request
	// was made: kept by the server, never sent and never read from a client. What a request
	// shows or copies in the clear to its approver is limited by it.
	AuthorUnmasked bool `json:"-"`
}

// InterruptedResult is what a request left running by a stop of Koncierge is given as result.
const InterruptedResult = "interrupted: Koncierge stopped during the run; check the cluster before submitting again"

// UnknownResult is what a request whose action Kafka did not answer (or answered in part, and then lost) keeps in front
// of its result: the action may have run, so it is neither counted as a failure nor read as one.
const UnknownResult = "unknown: "

// erasedKinds are the kinds whose request holds a secret or a content that must not outlive
// the wait: the request is emptied when it leaves "pending".
const erasedKinds = `('message.produce', 'scram.upsert', 'connector.create', 'connector.config')`

// erases says that a request of this kind holds something that erasedKinds empties.
func erases(kind string) bool {
	return kind == "message.produce" || kind == "scram.upsert" || kind == "connector.create" || kind == "connector.config"
}

// eraseClause is the part of an UPDATE that empties what a request holds: it is in every way
// out of "pending".
const eraseClause = `secret = '', request = CASE WHEN kind IN ` + erasedKinds + ` THEN '{}' ELSE request END`

const approvalColumns = `id, cluster, kind, target, request, preview, destructive, confirm, author, reason, state, created_ms, expires_ms, decided_by, decided_ms, decision_reason, result, author_unmasked`

func (s *Store) scanApproval(r interface{ Scan(...any) error }) (Approval, error) {
	var a Approval
	var request, preview string
	err := r.Scan(&a.ID, &a.Cluster, &a.Kind, &a.Target, &request, &preview, &a.Destructive, &a.Confirm, &a.Author, &a.Reason, &a.State,
		&a.Created, &a.Expires, &a.DecidedBy, &a.Decided, &a.DecisionReason, &a.Result, &a.AuthorUnmasked)
	a.Request, a.Preview = json.RawMessage(request), json.RawMessage(preview)
	// A request that waited too long is expired for whoever reads it; the sweep writes it.
	if a.State == ApprovalPending && a.Expires <= s.clock.Now().UnixMilli() {
		a.State = ApprovalExpired
		// Its content is gone for the readers from the date, as it will be on the disk when the sweep
		// writes the expiry (the sweep runs every minute, and at the start of Koncierge).
		if erases(a.Kind) {
			a.Request = json.RawMessage("{}")
		}
	}
	return a, err
}

// AddApproval saves a new pending request, stamped with now and expiring after
// ApprovalTTL, and returns it with its id. The caller gives Request as JSON.
func (s *Store) AddApproval(ctx context.Context, a Approval) (Approval, error) {
	a.State = ApprovalPending
	a.Created = s.clock.Now().UnixMilli()
	a.Expires = a.Created + ApprovalTTL.Milliseconds()
	if len(a.Preview) == 0 {
		a.Preview = json.RawMessage("null")
	}
	res, err := s.Meta.ExecContext(ctx, `INSERT INTO approval_request(cluster, kind, target, request, preview, destructive, confirm, author, reason, state, created_ms, expires_ms, secret, author_unmasked) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		a.Cluster, a.Kind, a.Target, string(a.Request), string(a.Preview), a.Destructive, a.Confirm, a.Author, a.Reason, a.State, a.Created, a.Expires, a.Secret, a.AuthorUnmasked)
	if err != nil {
		return a, err
	}
	a.ID, err = res.LastInsertId()
	return a, err
}

// Approval reads a request of a cluster, ErrNotFound when there is none (or it is
// another cluster's).
func (s *Store) Approval(ctx context.Context, cluster string, id int64) (Approval, error) {
	a, err := s.scanApproval(s.rdb.QueryRowContext(ctx, `SELECT `+approvalColumns+` FROM approval_request WHERE cluster = ? AND id = ?`, cluster, id))
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	return a, err
}

// ApprovalSecret reads the secret that a request holds: empty once it left "pending", or
// when it never had one.
func (s *Store) ApprovalSecret(ctx context.Context, cluster string, id int64) (string, error) {
	var secret string
	err := s.rdb.QueryRowContext(ctx, `SELECT secret FROM approval_request WHERE cluster = ? AND id = ?`, cluster, id).Scan(&secret)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return secret, err
}

// stateFilter is the condition of a state, expired included: a pending request past its date
// is expired, whether or not the sweep wrote it. An empty state is all of them.
func stateFilter(state string, now int64) (string, []any) {
	switch state {
	case "":
		return "", nil
	case ApprovalPending:
		return ` AND state = 'pending' AND expires_ms > ?`, []any{now}
	case ApprovalExpired:
		return ` AND (state = 'expired' OR (state = 'pending' AND expires_ms <= ?))`, []any{now}
	}
	return ` AND state = ?`, []any{state}
}

// MaxApprovalPage is the most requests that one call lists.
const MaxApprovalPage = 200

// Approvals lists the requests of a cluster, the latest first, in the given state
// (empty: all). A page holds limit requests (default and most MaxApprovalPage) older
// than the one numbered before (0: from the latest).
func (s *Store) Approvals(ctx context.Context, cluster, state string, limit int, before int64) ([]Approval, error) {
	if limit <= 0 || limit > MaxApprovalPage {
		limit = MaxApprovalPage
	}
	cond, args := stateFilter(state, s.clock.Now().UnixMilli())
	q, all := `SELECT `+approvalColumns+` FROM approval_request WHERE cluster = ?`+cond, append([]any{cluster}, args...)
	if before > 0 {
		q += ` AND id < ?`
		all = append(all, before)
	}
	out := []Approval{}
	err := queryRows(ctx, s.rdb, q+` ORDER BY id DESC LIMIT ?`, append(all, limit), func(r *sql.Rows) error {
		a, err := s.scanApproval(r)
		if err == nil {
			out = append(out, a)
		}
		return err
	})
	return out, err
}

// ApprovalCounts counts the requests of a cluster by state, an expired pending one counted
// as expired.
func (s *Store) ApprovalCounts(ctx context.Context, cluster string) (map[string]int, error) {
	now := s.clock.Now().UnixMilli()
	counts := map[string]int{}
	err := queryRows(ctx, s.rdb, `SELECT CASE WHEN state = 'pending' AND expires_ms <= ? THEN 'expired' ELSE state END, COUNT(*) FROM approval_request WHERE cluster = ? GROUP BY 1`,
		[]any{now, cluster}, func(r *sql.Rows) error {
			var state string
			var n int
			if err := r.Scan(&state, &n); err != nil {
				return err
			}
			counts[state] = n
			return nil
		})
	return counts, err
}

// PendingApprovals counts the requests of a cluster that wait and that someone other
// than author wrote: those that author can decide. A request that writes to another cluster (a
// replay, in its target_cluster) counts only when that cluster is one of operated, the clusters that
// author operates: it takes an operator of both to decide it.
func (s *Store) PendingApprovals(ctx context.Context, cluster, author string, operated ...string) (int, error) {
	var n int
	args := []any{cluster, s.clock.Now().UnixMilli(), author}
	for _, id := range operated {
		args = append(args, id)
	}
	err := s.rdb.QueryRowContext(ctx, `SELECT COUNT(*) FROM approval_request WHERE cluster = ? AND state = 'pending' AND expires_ms > ? AND author <> ?
		AND coalesce(CASE WHEN json_valid(request) THEN json_extract(request, '$.target_cluster') END, '') IN (''`+strings.Repeat(", ?", len(operated))+`)`,
		args...).Scan(&n)
	return n, err
}

// leavePending runs an UPDATE ... RETURNING kind that takes requests out of "pending" and
// erases what they held. When one of them held a secret or a content, the log of the database
// is truncated once the write is done: with secure_delete (the meta database is opened with
// it) the page is overwritten, and the truncation drops the older image of the page that the
// log still holds. It says whether a request was taken.
func (s *Store) leavePending(ctx context.Context, query string, args ...any) (bool, error) {
	taken, scrub := false, false
	err := queryRows(ctx, s.Meta, query, args, func(r *sql.Rows) error {
		var kind string
		taken = true
		err := r.Scan(&kind)
		scrub = scrub || erases(kind)
		return err
	})
	if err != nil {
		return false, err
	}
	if scrub {
		s.truncateLog(ctx)
	}
	return taken, nil
}

// truncateLog empties the write-ahead log of the meta database into the file and cuts it. It is
// best effort: the decision is written whatever comes of it, and a reader that holds the log
// (the truncation waits for it as long as busy_timeout) only delays the cut to the next one.
func (s *Store) truncateLog(ctx context.Context) {
	var busy, logged, moved int
	_ = s.Meta.QueryRowContext(context.WithoutCancel(ctx), `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &logged, &moved)
}

// DecideApproval moves a request out of "pending" to state (executed, failed, refused,
// withdrawn or expired), by decidedBy, with a reason and a result. It is the one door
// out for a decision that does not run anything: the update only takes a request that still
// waits and has not expired, and says false when it took nothing (decided already, withdrawn
// meanwhile, expired). The secret or the content that the request carries is erased in the
// same statement.
func (s *Store) DecideApproval(ctx context.Context, id int64, state, decidedBy, reason, result string) (bool, error) {
	now := s.clock.Now().UnixMilli()
	return s.leavePending(ctx, `UPDATE approval_request SET state = ?, decided_by = ?, decided_ms = ?, decision_reason = ?, result = ?,
		`+eraseClause+`
		WHERE id = ? AND state = 'pending' AND expires_ms > ? RETURNING kind`, state, decidedBy, now, reason, result, id, now)
}

// ReserveApproval takes a request from "pending" to "running" for the operator who approves
// it, before the action starts: the one door into a run. The update only takes a request that
// still waits and has not expired, and says false when it took nothing: the request is then
// decided already (or expired), and nothing runs. What the request held that is a secret or a
// content is erased here, the caller having read it: it does not outlive the start.
func (s *Store) ReserveApproval(ctx context.Context, id int64, decidedBy string) (bool, error) {
	return s.leavePending(ctx, `UPDATE approval_request SET state = 'running', decided_by = ?,
		`+eraseClause+`
		WHERE id = ? AND state = 'pending' AND expires_ms > ? RETURNING kind`, decidedBy, id, s.clock.Now().UnixMilli())
}

// FinishApproval records what came of the run of a request that ReserveApproval took: executed,
// or failed with the message of the error in result. It does not look at the date: an action
// that ran has to be written down whatever the time it took. False when the request is not
// running any more.
func (s *Store) FinishApproval(ctx context.Context, id int64, state, decidedBy, result string) (bool, error) {
	res, err := s.Meta.ExecContext(ctx, `UPDATE approval_request SET state = ?, decided_by = ?, decided_ms = ?, result = ?
		WHERE id = ? AND state = 'running'`, state, decidedBy, s.clock.Now().UnixMilli(), result, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ApprovalClusters lists the clusters that have a request still waiting or running, whether the configuration lists them or
// not: what the sweep of the expiry has to visit, since a cluster that was removed keeps what its requests carry.
func (s *Store) ApprovalClusters(ctx context.Context) ([]string, error) {
	out := []string{}
	err := queryRows(ctx, s.Meta, `SELECT DISTINCT cluster FROM approval_request WHERE state IN ('pending', 'running') ORDER BY cluster`, nil, func(r *sql.Rows) error {
		var c string
		err := r.Scan(&c)
		out = append(out, c)
		return err
	})
	return out, err
}

// ExpireApprovals writes "expired" on the requests of a cluster that waited past their date,
// erases what they carried, and returns them (for the audit trail).
func (s *Store) ExpireApprovals(ctx context.Context, cluster string) ([]Approval, error) {
	now := s.clock.Now().UnixMilli()
	out := []Approval{}
	scrub := false
	err := queryRows(ctx, s.Meta, `UPDATE approval_request SET state = 'expired', decided_ms = ?,
		`+eraseClause+`
		WHERE cluster = ? AND state = 'pending' AND expires_ms <= ? RETURNING id, kind, target, author, expires_ms`,
		[]any{now, cluster, now}, func(r *sql.Rows) error {
			a := Approval{Cluster: cluster, State: ApprovalExpired, Decided: now}
			err := r.Scan(&a.ID, &a.Kind, &a.Target, &a.Author, &a.Expires)
			out = append(out, a)
			scrub = scrub || erases(a.Kind)
			return err
		})
	if err == nil && scrub {
		s.truncateLog(ctx)
	}
	return out, err
}

// FailInterrupted writes "failed" (InterruptedResult) on the requests of a cluster that are
// still "running", and returns them (for the audit trail). The caller holds the lock of the
// cluster, which every approval holds from the reservation to the outcome: a request running
// without it is one that nothing runs any more, because Koncierge stopped or its outcome could
// not be written.
func (s *Store) FailInterrupted(ctx context.Context, cluster string) ([]Approval, error) {
	now := s.clock.Now().UnixMilli()
	out := []Approval{}
	err := queryRows(ctx, s.Meta, `UPDATE approval_request SET state = 'failed', decided_ms = ?, result = ?
		WHERE cluster = ? AND state = 'running' RETURNING id, kind, target, author, decided_by`,
		[]any{now, InterruptedResult, cluster}, func(r *sql.Rows) error {
			a := Approval{Cluster: cluster, State: ApprovalFailed, Decided: now, Result: InterruptedResult}
			err := r.Scan(&a.ID, &a.Kind, &a.Target, &a.Author, &a.DecidedBy)
			out = append(out, a)
			return err
		})
	return out, err
}

// ApprovalStats counts the requests of a cluster that a second person decided since a date in Unix ms (executed, failed
// or refused: a withdrawal or an expiry is no decision), those that failed (not the interrupted ones, nor those with no answer
// from Kafka: they are to check), and the median time from the asking to the
// decision, in ms (0 when none was).
func (s *Store) ApprovalStats(ctx context.Context, cluster string, since int64) (decided, failed int, medianMs int64, err error) {
	err = s.rdb.QueryRowContext(ctx, `WITH d AS (SELECT MAX(0, decided_ms - created_ms) AS ms, state,
				(state = 'failed' AND COALESCE(result, '') NOT LIKE 'interrupted:%' AND COALESCE(result, '') NOT LIKE 'unknown:%') AS bad
			FROM approval_request
			WHERE cluster = ? AND state IN ('executed', 'failed', 'refused') AND decided_ms > ?)
		SELECT COUNT(*), COALESCE(SUM(bad), 0),
			COALESCE((SELECT CAST(ROUND(AVG(ms)) AS INTEGER) FROM (SELECT ms FROM d ORDER BY ms
				LIMIT 2 - (SELECT COUNT(*) FROM d) % 2 OFFSET (SELECT MAX(0, COUNT(*) - 1) / 2 FROM d))), 0)
		FROM d`, cluster, since).Scan(&decided, &failed, &medianMs)
	return decided, failed, medianMs, err
}
