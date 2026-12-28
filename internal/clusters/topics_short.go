package clusters

import (
	"strconv"

	"koncierge/internal/diag"
)

// topicShort is a row of rows=short: what a drawing of all the topics reads, the rates to 3 significant digits. A count of
// partitions at fault or of readers is left out when 0.
type topicShort struct {
	Name            string                 `json:"name"`
	Family          string                 `json:"family,omitempty"`
	Team            string                 `json:"team,omitempty"`
	Nature          string                 `json:"nature,omitempty"`
	Critical        bool                   `json:"critical,omitempty"`
	Partitions      int                    `json:"partitions"`
	Offline         int                    `json:"offline,omitempty"`
	UnderReplicated int                    `json:"under_replicated,omitempty"`
	UnderMinISR     int                    `json:"under_min_isr,omitempty"`
	Bytes           *int64                 `json:"bytes,omitempty"`
	SizePartial     bool                   `json:"size_partial,omitempty"`
	Rate            *float64               `json:"rate,omitempty"`
	RatePartial     bool                   `json:"rate_partial,omitempty"`
	BytesRate       *float64               `json:"bytes_rate,omitempty"`
	Read            *float64               `json:"read,omitempty"`
	PurgeRate       *float64               `json:"purge_rate,omitempty"`
	State           string                 `json:"state"`
	Lag             int64                  `json:"lag,omitempty"`
	LagUnreadable   bool                   `json:"lag_unreadable,omitempty"`
	Reader          *diag.TopicReaderWorst `json:"reader,omitempty"`
	LiveReaders     *int                   `json:"live_readers,omitempty"`
	Readers         int                    `json:"readers,omitempty"`
	NoReader        *bool                  `json:"no_reader,omitempty"`
	ReadPartial     bool                   `json:"read_partial,omitempty"`
	ErasedInMs      *int64                 `json:"erased_in_ms,omitempty"`
	Erased          bool                   `json:"erased,omitempty"`
	AtRisk          bool                   `json:"at_risk,omitempty"`
	RetentionSetMs  *int64                 `json:"retention_set_ms,omitempty"`
	RetentionKeptMs *int64                 `json:"retention_kept_ms,omitempty"`
	RetentionBy     string                 `json:"retention_by,omitempty"`
}

func shortOf(o *topicOut) topicShort {
	return topicShort{Name: o.Name, Family: o.Family, Team: o.Team, Nature: o.Nature, Critical: o.Critical, Partitions: o.Partitions,
		Offline: o.Offline, UnderReplicated: o.UnderReplicated, UnderMinISR: o.UnderMinISR, Bytes: o.Bytes, SizePartial: o.SizePartial,
		Rate: threeDigits(o.Rate), RatePartial: o.RatePartial, BytesRate: threeDigits(o.BytesRate), Read: threeDigits(o.Read), PurgeRate: threeDigits(o.PurgeRate),
		State: o.State, Lag: o.Lag, LagUnreadable: o.LagUnreadable, Reader: o.Reader, LiveReaders: o.LiveReaders, Readers: o.Readers, NoReader: o.NoReader, ReadPartial: o.ReadPartial,
		ErasedInMs: o.ErasedInMs, Erased: o.Erased, AtRisk: o.AtRisk, RetentionSetMs: o.RetentionSetMs, RetentionKeptMs: o.RetentionKeptMs, RetentionBy: o.RetentionBy}
}

// threeDigits keeps 3 significant digits of a rate, nil staying nil.
func threeDigits(v *float64) *float64 {
	if v == nil {
		return nil
	}
	r, err := strconv.ParseFloat(strconv.FormatFloat(*v, 'g', 3, 64), 64)
	if err != nil {
		return v
	}
	return &r
}
