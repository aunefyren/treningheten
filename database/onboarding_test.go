package database

import (
	"testing"

	"github.com/aunefyren/treningheten/models"
	"github.com/google/uuid"
)

func onboardedAtOf(t *testing.T, userID uuid.UUID) *models.User {
	t.Helper()
	user, err := GetUserByIDIncludingDisabled(userID)
	if err != nil || user == nil {
		t.Fatalf("failed to read user: %v", err)
	}
	return user
}

// The onboarded_at backfill marks the users who existed before the column did, and only
// them: a later boot never marks a user who is still in onboarding.
func TestOnboardedAtBackfillRunsOnce(t *testing.T) {
	newTestDB(t)

	existing := makeTestUser(t, "existing@onboard.test", nil)
	if err := Instance.Migrator().DropColumn(&models.User{}, "onboarded_at"); err != nil {
		t.Fatalf("failed to drop the column: %v", err)
	}

	// The boot that adds the column backfills.
	Migrate()
	user := onboardedAtOf(t, existing.ID)
	if user.OnboardedAt == nil || !user.OnboardedAt.Equal(user.CreatedAt) {
		t.Errorf("existing user onboarded_at = %v, want their created_at %v", user.OnboardedAt, user.CreatedAt)
	}

	// A user registered since is in onboarding; the next boot leaves them there.
	fresh := makeTestUser(t, "fresh@onboard.test", nil)
	Migrate()
	if user := onboardedAtOf(t, fresh.ID); user.OnboardedAt != nil {
		t.Errorf("new user onboarded_at = %v after a restart, want still pending", user.OnboardedAt)
	}
}

func TestInviteSeasonAndRecipient(t *testing.T) {
	newTestDB(t)

	seasonID := uuid.New()
	code, err := GenerateRandomInviteForSeason(&seasonID)
	if err != nil {
		t.Fatal(err)
	}
	member := makeTestUser(t, "member@invite.test", nil)
	if invite, err := GetUsedInviteByRecipientID(member.ID); err != nil || invite != nil {
		t.Errorf("before registering: %v, %v; want no invite", invite, err)
	}
	if err := SetUsedUserInviteCode(code, member.ID); err != nil {
		t.Fatal(err)
	}
	invite, err := GetUsedInviteByRecipientID(member.ID)
	if err != nil || invite == nil || invite.SeasonID == nil || *invite.SeasonID != seasonID {
		t.Errorf("invite = %+v, %v; want the season it suggests", invite, err)
	}

	if err := SetUserOnboarded(member.ID, member.CreatedAt); err != nil {
		t.Fatal(err)
	}
	if user := onboardedAtOf(t, member.ID); user.OnboardedAt == nil {
		t.Error("SetUserOnboarded did not set onboarded_at")
	}
}
