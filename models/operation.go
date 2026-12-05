package models

import (
	"time"

	"github.com/google/uuid"
)

type Operation struct {
	GormModel
	Enabled      bool       `json:"enabled" gorm:"not null; default: true"`
	ExerciseID   uuid.UUID  `json:"" gorm:"type:varchar(100);"`
	Exercise     Exercise   `json:"exercise" gorm:"not null;"`
	ActionID     *uuid.UUID `json:"" gorm:"type:varchar(100);"`
	Action       *Action    `json:"action" gorm:""`
	GearID       *uuid.UUID `json:"" gorm:"type:varchar(100);"`
	Gear         *Gear      `json:"gear" gorm:""`
	Type         string     `json:"type" gorm:"not null; default: lifting"`
	WeightUnit   string     `json:"weight_unit" gorm:"not null; default: kg"`
	DistanceUnit string     `json:"distance_unit" gorm:"not null; default: km"`
	Equipment    *string    `json:"equipment" gorm:""`
	Note         *string    `json:"note" gorm:"default: null;"`
	Description  *string    `json:"description" gorm:"size:4294967295;default: null;"`
	Tags         TagList    `json:"tags" gorm:"size:4294967295;default: null;"`
	Duration     *Seconds   `json:"duration"`
	// Position orders the activities of one session: the list sorts by (Position, CreatedAt),
	// so rows that predate the column (all 0) keep their creation order. Appends take max+1,
	// Hevy imports take Hevy's exercise index, and the builder rewrites 0..n-1 on reorder.
	Position int `json:"position" gorm:"not null; default: 0"`
	// Rollup columns precomputed from the activity's Strava stream at sync time, so the
	// activity list can show these scalars without loading the stream blob per row. NULL for
	// activities without streams (strength, manual) or a channel the device didn't record.
	// See models.ComputeStreamRollup; backfilled once for existing rows in database.Migrate.
	AvgHeartrate   *int     `json:"avg_heartrate" gorm:"default: null"`
	MaxHeartrate   *int     `json:"max_heartrate" gorm:"default: null"`
	AvgCadence     *int     `json:"avg_cadence" gorm:"default: null"`
	TempC          *int     `json:"temp_c" gorm:"default: null"`
	ElevationGainM *float64 `json:"elevation_gain_m" gorm:"default: null"`
	AvgWatts       *int     `json:"avg_watts" gorm:"default: null"`
	// StreamDerivedVersion is the models.StreamDerivedVersion the rollups and best efforts
	// above were computed with; 0 means never. The stream backfill reprocesses rows below
	// the current version.
	StreamDerivedVersion int `json:"-" gorm:"not null; default: 0"`
	// StravaSportType is the Strava sport_type this activity had at its last sync; empty for
	// activities that aren't from Strava and for rows synced before the column existed. The
	// sync keeps an activity type the user picked while this is unchanged, and applies
	// Strava's mapping again once the sport type changes on Strava (see
	// controllers.stravaSyncKeepsUserAction).
	StravaSportType string `json:"-" gorm:"not null; default: ''"`
}

type OperationCreationRequest struct {
	ExerciseID   uuid.UUID  `json:"exercise_id"`
	Action       *uuid.UUID `json:"action"`
	Type         string     `json:"type" sanitize:"trim"`
	WeightUnit   string     `json:"weight_unit" sanitize:"trim"`
	DistanceUnit string     `json:"distance_unit" sanitize:"trim"`
	Equipment    *string    `json:"equipment" sanitize:"trim"`
}

// OperationOrderRequest is the full, ordered list of a session's enabled activities.
type OperationOrderRequest struct {
	OperationIDs []uuid.UUID `json:"operation_ids"`
}

// OperationSetOrderRequest is the full, ordered list of an activity's enabled sets.
type OperationSetOrderRequest struct {
	OperationSetIDs []uuid.UUID `json:"operation_set_ids"`
}

type OperationUpdateRequest struct {
	Action       string `json:"action" sanitize:"trim"`
	Type         string `json:"type" sanitize:"trim"`
	WeightUnit   string `json:"weight_unit" sanitize:"trim"`
	DistanceUnit string `json:"distance_unit" sanitize:"trim"`
	// Equipment, Tags, Description and GearID are pointers so an omitted field (e.g. a
	// non-moving op card never sends gear) leaves the stored value untouched,
	// while an explicit value replaces it (an empty GearID string clears gear).
	// Equipment is legacy: the builder no longer sends it (equipment now lives on the
	// Action), so omitting it must not wipe what older sessions stored.
	Equipment   *string   `json:"equipment" sanitize:"trim"`
	Tags        *[]string `json:"tags" sanitize:"trim"`
	Description *string   `json:"description" sanitize:"trim"`
	GearID      *string   `json:"gear_id" sanitize:"trim"`
}

type OperationObject struct {
	GormModel
	Enabled       bool                 `json:"enabled"`
	Exercise      uuid.UUID            `json:"exercise"`
	OperationSets []OperationSetObject `json:"operation_sets"`
	Action        *Action              `json:"action"`
	Type          string               `json:"type"`
	WeightUnit    string               `json:"weight_unit"`
	DistanceUnit  string               `json:"distance_unit"`
	Equipment     *string              `json:"equipment"`
	Gear          *GearObject          `json:"gear"`
	StravaID      *string              `json:"strava_id"`
	Note          *string              `json:"note"`
	Description   *string              `json:"description"`
	Tags          []string             `json:"tags"`
	Duration      *Seconds             `json:"duration"`
	Position      int                  `json:"position"`
	// StreamSummary is the processed sensor summary (segments, route, HR zones, header
	// stats) for any activity, populated only where the operation carries Strava
	// streams. Same shape the MCP get_activity_streams tool returns; the detail page
	// renders it instead of re-deriving stats from the raw stream in JS.
	StreamSummary *StreamSummary `json:"stream_summary,omitempty"`
}

type OperationSet struct {
	GormModel
	Enabled     bool      `json:"enabled" gorm:"not null; default: true;"`
	OperationID uuid.UUID `json:"" gorm:"type:varchar(100);"`
	Operation   Operation `json:"operation" gorm:"not null"`
	Repetitions *float64  `json:"repetitions" gorm:"default: null"`
	Weight      *float64  `json:"weight" gorm:"default: null"`
	Distance    *float64  `json:"distance" gorm:"default: null"`
	Time        *Seconds  `json:"time" gorm:"default: null"`
	MovingTime  *Seconds  `json:"moving_time" gorm:"default: null"`
	// Position orders the sets of one activity, like Operation.Position.
	Position int `json:"position" gorm:"not null; default: 0"`
	// Floors and Steps are stair-machine counts (Hevy's floors_duration / steps_duration
	// exercises); NULL for everything else.
	Floors                *float64           `json:"floors" gorm:"default: null"`
	Steps                 *float64           `json:"steps" gorm:"default: null"`
	StravaID              *string            `json:"strava_id" gorm:"default: null;"`
	StravaStreams         *StravaStreamsJSON `json:"strava_streams" gorm:"size:4294967295;default: null;"`
	StravaDataRetrievedAt *time.Time         `json:"strava_data_retrieved_at" gorm:"default: null;"`
	// StravaDetailRetrievedAt guards the detailed-activity fetch (description), which
	// is not in the list-sync payload, so the hourly sync only re-fetches when stale.
	StravaDetailRetrievedAt *time.Time `json:"strava_detail_retrieved_at" gorm:"default: null;"`
}

type OperationSetCreationRequest struct {
	OperationID uuid.UUID `json:"operation_id"`
	Repetitions *float64  `json:"repetitions"`
	Weight      *float64  `json:"weight"`
	Distance    *float64  `json:"distance"`
	Time        *Seconds  `json:"time"`
}

type OperationSetUpdateRequest struct {
	Repetitions *float64 `json:"repetitions"`
	Weight      *float64 `json:"weight"`
	Distance    *float64 `json:"distance"`
	MovingTime  *Seconds `json:"moving_time"`
	// Floors and Steps are always sent by the builder (hidden inputs included), so a null
	// clears them like the other measurements.
	Floors *float64 `json:"floors"`
	Steps  *float64 `json:"steps"`
}

type OperationSetObject struct {
	GormModel
	Enabled               bool               `json:"enabled"`
	Operation             uuid.UUID          `json:"operation"`
	Repetitions           *float64           `json:"repetitions"`
	Weight                *float64           `json:"weight"`
	Distance              *float64           `json:"distance"`
	Time                  *Seconds           `json:"time"`
	MovingTime            *Seconds           `json:"moving_time"`
	Position              int                `json:"position"`
	Floors                *float64           `json:"floors"`
	Steps                 *float64           `json:"steps"`
	StravaID              *string            `json:"strava_id"`
	StravaStreams         *StravaStreamsJSON `json:"strava_streams"`
	StravaDataRetrievedAt *time.Time         `json:"strava_data_retrieved_at"`
}

type Action struct {
	GormModel
	Enabled        bool    `json:"enabled" gorm:"not null; default: true;"`
	Name           string  `json:"name"`
	NorwegianName  string  `json:"norwegian_name"`
	Description    string  `json:"description"`
	Type           string  `json:"type"`
	BodyPart       string  `json:"body_part"`
	StravaName     string  `json:"strava_name"`
	HevyTemplateID *string `json:"hevy_template_id" gorm:"default: null"`
	// UserID owns a private action; NULL means the action is in the shared catalog. A
	// private action is only offered to its owner (picker, statistics, records), though its
	// name shows to everyone on the owner's activities. Catalog lookups (Strava sport, Hevy
	// template, name matching, seeds) match global actions only. For a private action,
	// HevyTemplateID is the owner's Hevy custom-exercise template.
	UserID        *uuid.UUID `json:"user_id" gorm:"type:varchar(100);index;default: null"`
	PastTenseVerb *string    `json:"past_tense_verb"`
	HasLogo       bool       `json:"has_logo" gorm:"not null; default: false;"`
	// Category is what kind of training this is (strength/cardio/sport/mobility/general —
	// see action_category.go); Equipment is what it is performed with ("" when unknown).
	Category  string `json:"category"`
	Equipment string `json:"equipment"`
	// GearType is the kind of gear the action is done in (shoe/bike/other, "" for none). The
	// builder pre-fills that type's primary gear on a new activity (see docs/gear.md).
	GearType string `json:"gear_type" gorm:"not null; default: ''"`
}

type ActionCreationRequest struct {
	Name          string `json:"name" sanitize:"trim,collapse"`
	NorwegianName string `json:"norwegian_name" sanitize:"trim,collapse"`
	Description   string `json:"description" sanitize:"trim"`
	Type          string `json:"type" sanitize:"trim"`
	BodyPart      string `json:"body_part" sanitize:"trim,collapse"`
	// Category defaults from Type when empty; Equipment is optional.
	Category  string `json:"category" sanitize:"trim"`
	Equipment string `json:"equipment" sanitize:"trim"`
	// GearType is optional: "" (none), shoe, bike or other.
	GearType string `json:"gear_type" sanitize:"trim,lower"`
	// Shared puts the action in the global catalog; only admins may set it. Otherwise
	// the action is private to its creator.
	Shared bool `json:"shared"`
}

// ActionMediaStatistics is the aggregated soundtrack overlay for an action's
// statistics period. It is nil unless media is enabled and at least one matched
// session had playback rows, so the frontend renders the block only when relevant.
// The soundtrack is a session-level fact (keyed to the Exercise, not the operation),
// so these figures aggregate over the distinct sessions the matched operations belong
// to — a session's tracks are counted once regardless of how many of its operations
// matched. Spoken audio (podcasts/audiobooks) is folded into SpokenTime rather than
// the song-centric track/artist tallies. The time fields hold a plain seconds count
// (int64), per the repo duration convention.
type ActionMediaStatistics struct {
	Songs         int             `json:"songs"`
	UniqueArtists int             `json:"unique_artists"`
	ListeningTime Seconds         `json:"listening_time"`
	SpokenTime    Seconds         `json:"spoken_time"`
	TopTrack      *MediaCountItem `json:"top_track"`
	TopArtist     *MediaCountItem `json:"top_artist"`
	// Spoken-audio detail, split so podcasts and audiobooks each get their own figures
	// rather than being folded into the single SpokenTime lump. PodcastEpisodes counts
	// distinct episodes and Audiobooks counts distinct books; TopPodcast is grouped by
	// show (its Count is that show's episode count) and TopAudiobook by book (Artist is
	// the author). Any of these may be nil/zero when no such media was matched.
	PodcastTime     Seconds         `json:"podcast_time"`
	AudiobookTime   Seconds         `json:"audiobook_time"`
	PodcastEpisodes int             `json:"podcast_episodes"`
	Audiobooks      int             `json:"audiobooks"`
	TopPodcast      *MediaCountItem `json:"top_podcast"`
	TopAudiobook    *MediaCountItem `json:"top_audiobook"`
}

// MediaCountItem is a most-played tally (a track, artist, podcast, or audiobook) with
// its play count. Artwork is the cover image when the provider supplied one (songs from
// Spotify/Plex usually do; ABS spoken items usually do not), and is empty otherwise.
type MediaCountItem struct {
	Title   string `json:"title"`
	Artist  string `json:"artist"`
	Count   int    `json:"count"`
	Artwork string `json:"artwork,omitempty"`
}
