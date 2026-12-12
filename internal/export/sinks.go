package export

import (
	"log/slog"

	"koncierge/internal/config"
)

// Sinks makes the sinks that the export section declares, in the order otlp,
// elastic. This is where each sink is registered, from its own file, when it
// exists: the section is already validated and its secrets are read.
func Sinks(cfg *config.Export, log *slog.Logger) ([]Sink, error) {
	var sinks []Sink
	if cfg.OTLP != nil {
		s, err := newOTLP(*cfg.OTLP, log)
		if err != nil {
			return nil, err
		}
		sinks = append(sinks, s)
	}
	if cfg.Elastic != nil {
		s, err := newElastic(*cfg.Elastic, log)
		if err != nil {
			return nil, err
		}
		sinks = append(sinks, s)
	}
	return sinks, nil
}
