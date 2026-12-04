package models

import (
	"time"

	"github.com/google/uuid"
)

// Media provider identifiers. The integration is built one provider at a time,
// each behind its own config flag (see MediaSettings); Plex is the first.
const (
	MediaProviderPlex           = "plex"
	MediaProviderSpotify        = "spotify"
	MediaProviderAudiobookshelf = "audiobookshelf"
)

// Media item types. Plex covers all three from its audio libraries, which is why
// it is the first provider — one connection exercises the full data model.
const (
	MediaTypeSong      = "song"
	MediaTypePodcast   = "podcast"
	MediaTypeAudiobook = "audiobook"
)

// MediaConnection is a per-(user, provider) account link. A dedicated table rather
// than piling provider columns onto User keeps User clean and makes "build each
// provider independently" literal. Credential fields are json:"-" (never serialised
// to API responses) and are stored encrypted with the Media.TokenKey at rest.
//
// ServerURL/RefreshToken/TokenExpiresAt/AccountID are nullable because providers
// differ: Plex needs ServerURL + AccountID (filters history to this user) and a
// long-lived token; Spotify needs RefreshToken + TokenExpiresAt and no ServerURL.
type MediaConnection struct {
	GormModel
	Enabled bool      `json:"enabled" gorm:"not null; default: true"`
	UserID  uuid.UUID `json:"" gorm:"type:varchar(100); not null; index"`
	// Never serialized: the GORM association, not part of any response shape. The read path
	// hands out models.PublicUser. See docs/security.md, S15.
	User           User       `json:"-" gorm:"foreignKey:UserID; references:ID"`
	Provider       string     `json:"provider" gorm:"type:varchar(50); not null; index"`
	ServerURL      *string    `json:"server_url" gorm:"type:varchar(255); default: null"`
	AccessToken    *string    `json:"-" gorm:"size:4294967295; default: null"`
	RefreshToken   *string    `json:"-" gorm:"size:4294967295; default: null"`
	TokenExpiresAt *time.Time `json:"token_expires_at" gorm:"default: null"`
	AccountID      *string    `json:"account_id" gorm:"type:varchar(191); default: null"`
	LastSyncedAt   *time.Time `json:"last_synced_at" gorm:"default: null"`
}

// MediaPlayback is one row per played item — the timeline plus the source for
// cross-activity stats ("most listened", "fastest songs"). A queryable table, not
// a JSON blob on the session, because those stats are trivial over rows and
// painful over JSON. StartedAt/EndedAt are absolute timestamps and are the source
// of truth for matching against the activity window and for stream-based stats.
//
// The soundtrack attaches to the Exercise (session), not an Operation: the match
// window is a session window (one start + one duration), so a multi-operation
// session shares one soundtrack rather than duplicating it per operation.
type MediaPlayback struct {
	GormModel
	ExerciseID uuid.UUID `json:"" gorm:"type:varchar(100); not null; index"`
	Exercise   Exercise  `json:"exercise" gorm:"foreignKey:ExerciseID; references:ID"`
	Provider   string    `json:"provider" gorm:"type:varchar(50); not null"`
	MediaType  string    `json:"media_type" gorm:"type:varchar(50); not null; default: song"`
	Title      string    `json:"title" gorm:"type:varchar(255); not null"`
	Artist     *string   `json:"artist" gorm:"type:varchar(255); default: null"`
	Album      *string   `json:"album" gorm:"type:varchar(255); default: null"`
	ArtworkURL *string   `json:"artwork_url" gorm:"type:varchar(512); default: null"`
	// ArtistArtworkURL is the artist's own image where the provider names one (Plex
	// grandparentThumb), for the "top artist" tile; ArtworkURL is the track/album cover.
	// Both hold a provider-relative reference that the read layer rewrites to a proxy.
	ArtistArtworkURL *string `json:"artist_artwork_url" gorm:"type:varchar(512); default: null"`

	// Provider identity. Every provider id it hands us is captured, even where nothing
	// reads it yet — they cost one nullable column each and are impossible to
	// backfill later (the history endpoints only reach back hours to days).
	//
	// ProviderItemID is the *most specific playable thing*: a podcast episode, not its
	// show. It is the key the overlap-merge groups on, so getting the granularity right
	// matters — see coalesceOverlappingEvents. ProviderParentID is the container the
	// item belongs to (show / album / library item), ProviderGUID the provider's stable
	// cross-install identifier (Plex agent GUID, Spotify URI), and ProviderSessionID the
	// provider's own record of *this play* where it keeps one (an Audiobookshelf listening
	// session). None are unique keys: the same item legitimately plays twice in a workout.
	ProviderItemID    *string `json:"provider_item_id" gorm:"type:varchar(191); default: null"`
	ProviderParentID  *string `json:"provider_parent_id" gorm:"type:varchar(191); default: null"`
	ProviderGUID      *string `json:"provider_guid" gorm:"type:varchar(255); default: null"`
	ProviderSessionID *string `json:"provider_session_id" gorm:"type:varchar(191); default: null"`

	StartedAt time.Time  `json:"started_at" gorm:"not null"`
	EndedAt   *time.Time `json:"ended_at" gorm:"default: null"`
	// StartedBefore marks a listen that was already playing when the session began.
	// StartedAt is clamped up to the session start for layout, so without this the
	// timeline would claim several such items all started at 00:00.
	StartedBefore bool `json:"started_before" gorm:"not null; default: false"`
	// TrackLength is in seconds (repo convention: duration-ish fields hold a plain
	// seconds count as int64), display-only. For a scrobbled track (Plex/Spotify) it is
	// the item's full length; for a listened-time item (Audiobookshelf) it is the time
	// listened *within this session's window*, not the whole listen.
	TrackLength *Seconds `json:"track_length" gorm:"default: null"`
}

// MediaSyncForUsersRequest is the admin bulk media re-sync payload. Both filters are
// optional: an empty UserIDs re-syncs every user with a media connection, and an empty
// ExerciseIDs re-syncs all of each user's sessions. To re-sync just your own history,
// pass your user id in UserIDs (mirrors the Strava sync-activities-for-users endpoint).
type MediaSyncForUsersRequest struct {
	UserIDs     []string `json:"user_ids" sanitize:"trim"`
	ExerciseIDs []string `json:"exercise_ids" sanitize:"trim"`
}

// MediaConnectionObject is the enriched/safe read shape for a connection: identity
// and status without the credential fields, so it is safe to hand to the API.
type MediaConnectionObject struct {
	GormModel
	Enabled      bool       `json:"enabled"`
	User         uuid.UUID  `json:"user"`
	Provider     string     `json:"provider"`
	ServerURL    *string    `json:"server_url"`
	Connected    bool       `json:"connected"`
	LastSyncedAt *time.Time `json:"last_synced_at"`
	// Status is the connection's health: "ok", "auth_failed" or "unavailable" (see
	// models.IntegrationStatus). FailingSince is set when it isn't ok.
	Status       string     `json:"status"`
	StatusReason string     `json:"status_reason"`
	FailingSince *time.Time `json:"failing_since"`
}

// MediaPlaybackObject is the flattened read shape attached to OperationObject.
type MediaPlaybackObject struct {
	ID                uuid.UUID  `json:"id"`
	Provider          string     `json:"provider"`
	MediaType         string     `json:"media_type"`
	Title             string     `json:"title"`
	Artist            *string    `json:"artist"`
	Album             *string    `json:"album"`
	ProviderItemID    *string    `json:"provider_item_id"`
	ProviderParentID  *string    `json:"provider_parent_id"`
	ProviderGUID      *string    `json:"provider_guid"`
	ProviderSessionID *string    `json:"provider_session_id"`
	ArtworkURL        *string    `json:"artwork_url"`
	ArtistArtworkURL  *string    `json:"artist_artwork_url"`
	StartedAt         time.Time  `json:"started_at"`
	EndedAt           *time.Time `json:"ended_at"`
	StartedBefore     bool       `json:"started_before"`
	TrackLength       *Seconds   `json:"track_length"`
}
