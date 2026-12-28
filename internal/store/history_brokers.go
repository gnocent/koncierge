package store

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
)

// BrokerConfigRow is the configuration that the history keeps of a broker from a date (ms) on.
type BrokerConfigRow struct {
	Broker int32
	From   int64
	Config map[string]string
}

// BrokerConfigs gives the rows of the brokers that the weeks from `from` to `to` hold, up to `to`, by broker and date. A row
// written again (a new week, a broker back) repeats the one before: the reader compares the values.
func (h *History) BrokerConfigs(ctx context.Context, from, to int64) ([]BrokerConfigRow, error) {
	weeks, err := h.weeksBetween(ctx, from, to)
	if err != nil {
		return nil, err
	}
	var out []BrokerConfigRow
	for _, d := range weeks {
		err := queryRows(ctx, d.r, `SELECT id, valid_from, config_json FROM broker_iv WHERE valid_from <= ?`, []any{to}, func(r *sql.Rows) error {
			var row BrokerConfigRow
			var config string
			if err := r.Scan(&row.Broker, &row.From, &config); err != nil {
				return err
			}
			row.Config = parseMap(config)
			out = append(out, row)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.SortStableFunc(out, func(a, b BrokerConfigRow) int {
		return cmp.Or(cmp.Compare(a.Broker, b.Broker), cmp.Compare(a.From, b.From))
	})
	return out, nil
}
