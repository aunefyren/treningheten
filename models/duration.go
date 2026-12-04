package models

import "time"

// Durations carry their unit in their type, so a seconds count can't be read as nanoseconds
// (`time.Duration`) or milliseconds by accident. All three are plain numbers in the database
// (BIGINT / DOUBLE) and in JSON, so retyping a field is neither a migration nor an API change.
// See docs/data-conventions.md → "Durations carry their unit in their type".

// Seconds is a whole number of seconds: every stored and computed duration in Treningheten.
type Seconds int64

// FloatSeconds is a fractional seconds count, as some providers send it (Hevy, Audiobookshelf).
type FloatSeconds float64

// Milliseconds is a milliseconds count, as some providers send it (Plex, Spotify).
type Milliseconds int64

// Duration converts to a time.Duration.
func (s Seconds) Duration() time.Duration {
	return time.Duration(s) * time.Second
}

// SecondsFrom converts a time.Duration to whole seconds, truncating.
func SecondsFrom(d time.Duration) Seconds {
	return Seconds(d / time.Second)
}

// SecondsPtr returns a pointer to s, for the nullable duration fields.
func SecondsPtr(s Seconds) *Seconds {
	return &s
}

// ToSeconds converts to whole seconds, truncating the fraction.
func (s FloatSeconds) ToSeconds() Seconds {
	return Seconds(s)
}

// Duration converts to a time.Duration, keeping the fraction.
func (s FloatSeconds) Duration() time.Duration {
	return time.Duration(float64(s) * float64(time.Second))
}

// ToSeconds converts to whole seconds, truncating.
func (ms Milliseconds) ToSeconds() Seconds {
	return Seconds(ms / 1000)
}

// Duration converts to a time.Duration.
func (ms Milliseconds) Duration() time.Duration {
	return time.Duration(ms) * time.Millisecond
}
