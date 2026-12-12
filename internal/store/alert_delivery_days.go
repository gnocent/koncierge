package store

import (
	"context"
	"database/sql"
)

// DeliveryDayCount is the number of days that DeliveryDays covers.
const DeliveryDayCount = 7

// DeliveryDay is one day of a channel: how many alerts it notified, and whether a failure in progress covers the day.
type DeliveryDay struct {
	Sent    int  `json:"sent"`    // alerts whose first notification went out that day (reminders are not counted)
	Failing bool `json:"failing"` // a run of failures, not yet cleared, covers the day
}

// DeliveryDays gives, by channel, the 7 days of 24 hours that end at now (ms), the oldest first: the alerts
// notified each day (by the date of their first send) and the days covered by a failure in progress (from its
// start to now). It reads what alert_delivery holds, for the episodes of the clusters (all when none is named); a
// channel with nothing to say is absent. The clock is the caller's: now is never read here.
func (s *Store) DeliveryDays(ctx context.Context, now int64, clusters []string) (map[string][]DeliveryDay, error) {
	const day = 24 * 3600 * 1000
	start := now - DeliveryDayCount*day
	idx := func(ms int64) int { // the day of a date inside the window; the instant now closes the last day
		return min(int((ms-start)/day), DeliveryDayCount-1)
	}
	out := map[string][]DeliveryDay{}
	days := func(ch string) []DeliveryDay {
		if out[ch] == nil {
			out[ch] = make([]DeliveryDay, DeliveryDayCount)
		}
		return out[ch]
	}
	f, args := clusterFilter(clusters)
	err := queryRows(ctx, s.rdb, `SELECT d.channel, d.first_ms, d.error_class, d.error_ms FROM alert_delivery d
		JOIN alert_episode e ON e.id = d.episode WHERE `+f, args, func(r *sql.Rows) error {
		var ch, class string
		var first, since int64
		if err := r.Scan(&ch, &first, &class, &since); err != nil {
			return err
		}
		if first >= start && first <= now {
			days(ch)[idx(first)].Sent++
		}
		if class != "" && since != 0 && since <= now {
			d := days(ch)
			for i := max(idx(max(since, start)), 0); i < DeliveryDayCount; i++ {
				d[i].Failing = true
			}
		}
		return nil
	})
	return out, err
}
