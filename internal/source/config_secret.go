package source

import "strings"

// ConfigKind says what may be done with the value of a setting.
type ConfigKind int

const (
	// KindOrdinary is kept and told everywhere.
	KindOrdinary ConfigKind = iota
	// KindPath is the path of a key store: shown on the screen of the configuration, never kept nor passed on.
	KindPath
	// KindSecret has no value anywhere, not even in memory.
	KindSecret
)

// Kind classes a setting by its name and by what Kafka says of it.
func Kind(key string, sensitive bool) ConfigKind {
	switch {
	case sensitive:
		return KindSecret
	case strings.HasSuffix(key, ".keystore.location"), strings.HasSuffix(key, ".truststore.location"):
		return KindPath
	}
	return KindOrdinary
}

// Hot says whether the setting can change without a restart: Kafka does not say it is read only, or it holds a value set on
// the fly (what Kafka says of read only is not always right).
func (e ConfigEntry) Hot() bool {
	return !e.ReadOnly || strings.HasPrefix(e.Source, "DYNAMIC_")
}
