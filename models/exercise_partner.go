package models

import "github.com/google/uuid"

// ExercisePartner tags a user as having trained with the owner of a session ("trained
// with"). Only the session owner adds tags, and only season peers can be tagged; the tagged
// user can remove themself. Removing a tag disables the row, and tagging again re-enables
// it, so there is at most one row per (session, user). See docs/partners.md.
type ExercisePartner struct {
	GormModel
	ExerciseID uuid.UUID `json:"exercise_id" gorm:"type:varchar(100); index; not null"`
	UserID     uuid.UUID `json:"user_id" gorm:"type:varchar(100); index; not null"`
	TaggedByID uuid.UUID `json:"tagged_by_id" gorm:"type:varchar(100); not null"`
	Enabled    bool      `json:"enabled" gorm:"not null; default: true"`
}

// ExercisePartnersRequest replaces a session's partner list.
type ExercisePartnersRequest struct {
	UserIDs []uuid.UUID `json:"user_ids"`
}

// Partner suggestion reasons: why a season peer's session looks like the same workout.
const (
	PartnerReasonSameTime         = "same time"
	PartnerReasonSameTimeAndPlace = "same time and place"
)

// PartnerSuggestion is a season peer whose own session overlapped this one. Only the reason
// is returned, never the peer's session, times or coordinates.
type PartnerSuggestion struct {
	User   PublicUser `json:"user"`
	Reason string     `json:"reason"`
}

// ExercisePartnerOptions is what the builder needs to edit a session's partners: the
// season peers who can be tagged, and the ones that look like they trained along.
type ExercisePartnerOptions struct {
	Peers       []PublicUser        `json:"peers"`
	Suggestions []PartnerSuggestion `json:"suggestions"`
}

// PartnerCandidateSession is a season peer's session that could be the same workout.
type PartnerCandidateSession struct {
	Exercise
	OwnerID uuid.UUID `gorm:"column:owner_id"`
}
