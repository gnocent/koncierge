package alerts

import (
	"bytes"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"koncierge/internal/store"
)

func (r *rig) sentHours() []store.SentHour {
	r.t.Helper()
	got, err := r.st.SentHours(r.ctx, []string{"c"}, 0, r.clk.Now().UnixMilli()+1)
	if err != nil {
		r.t.Fatal(err)
	}
	return got
}

// Every message that left is counted, capped channel or not; what failed or waits is not.
func TestSentCountOfWhatLeft(t *testing.T) {
	r := newRig(t)
	r.capRig(2)
	for _, id := range []string{"a", "b", "c"} {
		r.queue(PhaseStart, "warn", id, 0)
	}
	r.e.Deliver(r.ctx)
	r.queue(PhaseReminder, "severe", "d", 0) // a reminder that names no alert does not leave
	r.queue(PhaseStart, "severe", "e", 0)
	r.code = 500
	r.e.Deliver(r.ctx)
	got := r.sentHours()
	if len(got) != 1 || got[0].Channel != "webhook" || got[0].Sent != 2 {
		t.Fatalf("counted: %+v", got)
	}
}

// Neither the address of a channel nor its credentials reach the base or the log, whether the message leaves or not.
func TestSentCountKeepsNoSecretOfTheChannel(t *testing.T) {
	r := newRig(t)
	log := &bytes.Buffer{}
	r.cfg.Webhook.URL = strings.Replace(r.cfg.Webhook.URL, "http://", "http://bot:s3cretpass@", 1) + "/hook?token=s3crettoken"
	r.e = New(r.cfg, r.st, r.clk, slog.New(slog.NewTextHandler(log, nil)))
	r.queue(PhaseStart, "warn", "a", 0)
	r.e.Deliver(r.ctx)
	r.code = 500
	r.queue(PhaseStart, "warn", "b", 0)
	r.e.Deliver(r.ctx)
	if got := r.sentHours(); len(got) != 1 || got[0].Sent != 1 {
		t.Fatalf("counted: %+v", got)
	}
	var tables []string
	rows := func(q string, f func(*sql.Rows)) {
		t.Helper()
		res, err := r.st.Meta.QueryContext(r.ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Close()
		for res.Next() {
			f(res)
		}
	}
	rows(`SELECT name FROM sqlite_master WHERE type = 'table'`, func(res *sql.Rows) {
		var name string
		res.Scan(&name)
		tables = append(tables, name)
	})
	all := log.String()
	for _, tb := range tables {
		rows(`SELECT * FROM "`+tb+`"`, func(res *sql.Rows) {
			cols, _ := res.Columns()
			vals := make([]any, len(cols))
			for i := range vals {
				vals[i] = new(any)
			}
			res.Scan(vals...)
			for _, v := range vals {
				if b, ok := (*v.(*any)).([]byte); ok {
					all += string(b) + "\n"
				} else {
					all += fmt.Sprint(*v.(*any)) + "\n"
				}
			}
		})
	}
	if strings.Contains(all, "s3cret") {
		t.Errorf("a secret of the channel is kept:\n%s", all)
	}
}

// A count that cannot be written neither fails the send nor has it sent again.
func TestSentCountNeverFailsTheSend(t *testing.T) {
	r := newRig(t)
	if _, err := r.st.Meta.ExecContext(r.ctx, `DROP TABLE alert_sent_hour`); err != nil {
		t.Fatal(err)
	}
	r.queue(PhaseStart, "warn", "a", 0)
	r.e.Deliver(r.ctx)
	r.e.Deliver(r.ctx)
	if got := r.sentCount(); got != 1 {
		t.Fatalf("sent %d, want 1", got)
	}
}
