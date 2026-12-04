package database

import (
	"errors"
	"strings"

	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
	"github.com/thanhpk/randstr"
)

// Generate a random invite code an return ut
func GenerateRandomInvite() (string, error) {
	return GenerateRandomInviteForSeason(nil)
}

// GenerateRandomInviteForSeason creates an invite that suggests a season to join (nil for
// none) and returns its code.
func GenerateRandomInviteForSeason(seasonID *uuid.UUID) (string, error) {
	var invite models.Invite

	randomString := randstr.String(16)
	invite.Code = strings.ToUpper(randomString)
	invite.ID = uuid.New()
	invite.SeasonID = seasonID

	record := Instance.Create(&invite)
	if record.Error != nil {
		return "", record.Error
	}

	return invite.Code, nil
}

// Verify unused invite code exists
func VerifyUnusedUserInviteCode(providedCode string) (bool, error) {
	var invitestruct models.Invite
	inviterecords := Instance.Where("invites.enabled = ?", true).Where("invites.used = ?", false).Where("invites.code = ?", providedCode).Find(&invitestruct)
	if inviterecords.Error != nil {
		return false, inviterecords.Error
	}
	if inviterecords.RowsAffected != 1 {
		return false, nil
	}
	return true, nil
}

// Set invite code to used
func SetUsedUserInviteCode(providedCode string, userIDClaimer uuid.UUID) error {
	var invitestruct models.Invite
	inviterecords := Instance.Model(invitestruct).Where("invites.code = ?", providedCode).Update("used", true)
	if inviterecords.Error != nil {
		return inviterecords.Error
	}
	if inviterecords.RowsAffected != 1 {
		return errors.New("Code not changed in database.")
	}

	inviterecords = Instance.Model(invitestruct).Where("invites.code= ?", providedCode).Update("recipient_id", userIDClaimer)
	if inviterecords.Error != nil {
		return inviterecords.Error
	}
	if inviterecords.RowsAffected != 1 {
		return errors.New("Recipient not changed in database.")
	}

	return nil
}

// Set invite code to used
func GetAllEnabledInvites() ([]models.Invite, error) {
	var invitestruct []models.Invite
	inviterecords := Instance.Where("invites.enabled = ?", true).Find(&invitestruct)
	if inviterecords.Error != nil {
		return []models.Invite{}, inviterecords.Error
	}
	if inviterecords.RowsAffected == 0 {
		return []models.Invite{}, nil
	}
	return invitestruct, nil
}

// Get invite using ID
// ErrInviteNotFound is returned by GetInviteByID when no enabled invite has the id.
var ErrInviteNotFound = errors.New("Invite not found.")

func GetInviteByID(inviteID uuid.UUID) (models.Invite, error) {
	var invitestruct models.Invite
	inviterecords := Instance.Where("invites.enabled = ?", true).Where("invites.ID = ?", inviteID).Find(&invitestruct)
	if inviterecords.Error != nil {
		return models.Invite{}, inviterecords.Error
	}
	if inviterecords.RowsAffected != 1 {
		return models.Invite{}, ErrInviteNotFound
	}
	return invitestruct, nil
}

// Set invite to disabled by ID
func DeleteInviteByID(inviteID uuid.UUID) error {
	var invitestruct models.Invite
	inviterecords := Instance.Model(invitestruct).Where("invites.ID = ?", inviteID).Update("enabled", false)
	if inviterecords.Error != nil {
		return inviterecords.Error
	}
	if inviterecords.RowsAffected != 1 {
		return errors.New("Code not changed in database.")
	}

	return nil
}

// GetUsedInviteByRecipientID returns the invite the user registered with, or nil when there
// is none (the first user, or an invite since deleted).
func GetUsedInviteByRecipientID(userID uuid.UUID) (*models.Invite, error) {
	var invite models.Invite
	record := Instance.Where("invites.used = ?", true).Where("invites.recipient_id = ?", userID).Find(&invite)
	if record.Error != nil {
		return nil, record.Error
	}
	if record.RowsAffected == 0 {
		return nil, nil
	}
	return &invite, nil
}
