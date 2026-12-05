package models

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Activity tag slugs. Treningheten owns this vocabulary, and tags come in three kinds:
//   - Strava-managed (StravaManagedTags): derived from `commute`, `workout_type` and the
//     sport-type variants (see StravaSportVariants) and owned by Strava, so every sync adds
//     or removes them.
//   - Strava-added (TagTreadmill, TagIndoorTrainer): the sync adds them from `trainer` (on a
//     foot sport, on a ride) but never removes them, so a user can also set one on an
//     activity Strava doesn't flag.
//   - User-only: the rest exist only in Strava's internal app, so the user sets them inside
//     Treningheten.
const (
	TagRace      = "race"
	TagLongRun   = "long-run"
	TagWorkout   = "workout"
	TagCommute   = "commute"
	TagTreadmill = "treadmill"
	// TagIndoorTrainer is `trainer` on a ride: a bike on a smart trainer or rollers.
	TagIndoorTrainer = "indoor-trainer"
	// The sport-type variants: the activity keeps its parent type (Run, Bicycling) and the
	// variant becomes a tag (see StravaSportVariants).
	TagVirtual   = "virtual"
	TagTrail     = "trail"
	TagGravel    = "gravel"
	TagMTB       = "mtb"
	TagForACause = "for-a-cause"
	TagRecovery  = "recovery"
	TagWithPet   = "with-pet"
	TagWithKid   = "with-kid"
)

// ValidTags is the full controlled vocabulary, in display order.
var ValidTags = []string{
	TagRace, TagLongRun, TagWorkout, TagCommute, TagTreadmill, TagIndoorTrainer,
	TagVirtual, TagTrail, TagGravel, TagMTB,
	TagForACause, TagRecovery, TagWithPet, TagWithKid,
}

// StravaManagedTags are the tags Strava can derive and therefore owns on each
// sync. Tags outside this set are user-controlled and preserved across syncs; TagTreadmill
// and TagIndoorTrainer are deliberately outside it (Strava adds them, only the user removes
// them).
var StravaManagedTags = []string{TagRace, TagLongRun, TagWorkout, TagCommute, TagVirtual, TagTrail, TagGravel, TagMTB}

// WithTag returns tags with tag appended, unless it is already there.
func WithTag(tags TagList, tag string) TagList {
	for _, existing := range tags {
		if existing == tag {
			return tags
		}
	}
	return append(append(TagList{}, tags...), tag)
}

// IsValidTag reports whether tag is part of the controlled vocabulary.
func IsValidTag(tag string) bool {
	for _, t := range ValidTags {
		if t == tag {
			return true
		}
	}
	return false
}

// IsStravaManagedTag reports whether tag is one Strava derives (and thus owns).
func IsStravaManagedTag(tag string) bool {
	for _, t := range StravaManagedTags {
		if t == tag {
			return true
		}
	}
	return false
}

// TagList is a string slice persisted as a JSON column (mirrors StravaStreamsJSON).
type TagList []string

// GormDataType stores the list as a string column, so its size tag picks the column type.
func (TagList) GormDataType() string { return "string" }

// Value returns the JSON as a string: Postgres would read []byte as bytea, not text.
func (t TagList) Value() (driver.Value, error) {
	if t == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(t)
	if err != nil {
		return nil, err
	}
	return string(encoded), nil
}

func (t *TagList) Scan(value interface{}) error {
	if value == nil {
		*t = nil
		return nil
	}

	var b []byte
	switch v := value.(type) {
	case []byte:
		b = v
	case string:
		b = []byte(v)
	default:
		return errors.New("failed to cast tags value to []byte")
	}

	if len(b) == 0 || string(b) == "null" {
		*t = nil
		return nil
	}

	return json.Unmarshal(b, t)
}

// ParseTagFilter validates a tag filter from a query string or a tool argument: trimmed and
// lowercased, "" for no filter, and an error naming the vocabulary for an unknown slug.
func ParseTagFilter(value string) (string, error) {
	tag := strings.ToLower(strings.TrimSpace(value))
	if tag == "" || IsValidTag(tag) {
		return tag, nil
	}
	return "", fmt.Errorf("unknown tag %q; valid tags: %s", value, strings.Join(ValidTags, ", "))
}
