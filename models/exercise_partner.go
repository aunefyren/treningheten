package models

import (
	"time"

	"github.com/google/uuid"
)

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
	// DismissedAt is set when the tagged user hides the front-page prompt for this tag
	// ("Dismiss"). The tag itself stays. Re-tagging after a removal clears it.
	DismissedAt *time.Time `json:"dismissed_at" gorm:"default: null"`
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

// PartnerTagPrompt is an open tag on the tagged user's front page: someone says you trained
// together this week, and you haven't tagged them back, removed the tag or dismissed it.
// MyExerciseID is your own workout that day to tag them back on; CanCopy is set when you
// logged nothing that day and may add a copy of theirs. See docs/partners.md.
type PartnerTagPrompt struct {
	ExerciseID   uuid.UUID       `json:"exercise_id"`
	Owner        PublicUser      `json:"owner"`
	Date         time.Time       `json:"date"`
	Headline     SessionHeadline `json:"headline"`
	MyExerciseID *uuid.UUID      `json:"my_exercise_id"`
	CanCopy      bool            `json:"can_copy"`
}

// PartnerCandidateSession is a season peer's session that could be the same workout.
type PartnerCandidateSession struct {
	Exercise
	OwnerID uuid.UUID `gorm:"column:owner_id"`
}
