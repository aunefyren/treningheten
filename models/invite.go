package models

import (
	"github.com/google/uuid"
)

type Invite struct {
	GormModel
	Code        string     `json:"code" gorm:"unique;not null"`
	Used        bool       `json:"used" gorm:"not null;default: false"`
	RecipientID *uuid.UUID `json:"" gorm:"type:varchar(100);"`
	// Never serialized: this is the GORM association, and rows like this one reach response
	// bodies embedded in other structures (models.Week carries []Goal, for one). It marshals
	// as an empty object today only because nothing preloads it — accidental safety. The
	// read path hands out models.PublicUser instead. See docs/security.md, S15.
	Recipient *User `json:"-" gorm:"default: null"`
	Enabled   bool  `json:"enabled" gorm:"not null;default: true"`
	// SeasonID is the season the invite asks its recipient to join, if any. Onboarding
	// preselects it (docs/onboarding.md). It is only a suggestion: nothing joins on its own.
	SeasonID *uuid.UUID `json:"-" gorm:"type:varchar(100);default: null"`
}

// InviteCreationRequest is the optional body of POST /admin/invites.
type InviteCreationRequest struct {
	SeasonID *uuid.UUID `json:"season_id"`
}

// InviteSeason is the season an invite suggests, as the admin invite list shows it.
type InviteSeason struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type InviteObject struct {
	GormModel
	Code      string      `json:"code"`
	Used      bool        `json:"used"`
	Recipient *PublicUser `json:"recipient"`
	Enabled   *bool       `json:"enabled"`
	// Season is the season the invite suggests, or null.
	Season *InviteSeason `json:"season"`
}
