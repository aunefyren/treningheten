package database

import (
	"testing"
	"time"

	"github.com/aunefyren/treningheten/models"
)

// TestGetSeasonParticipants: everyone with a goal that isn't deleted counts, left (disabled)
// goals included; deleted goals, disabled users and disabled seasons don't.
func TestGetSeasonParticipants(t *testing.T) {
	newTestDB(t)

	stayed := makeTestUser(t, "stayed@example.com", nil)
	joined := makeTestUser(t, "joined@example.com", nil)
	left := makeTestUser(t, "left@example.com", nil)
	deleted := makeTestUser(t, "deleted@example.com", nil)
	disabled := makeTestUser(t, "disabled@example.com", nil)
	if err := Instance.Model(&models.User{}).Where("id = ?", disabled.ID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	hidden := makeTestUser(t, "hidden@example.com", nil)

	now := time.Now()
	spring := makeSeason(t, "Spring", now.AddDate(0, -6, 0), now.AddDate(0, -4, 0), true)
	autumn := makeSeason(t, "Autumn", now.AddDate(0, -2, 0), now, true)
	off := makeSeason(t, "Switched off", now.AddDate(0, -2, 0), now, false)

	makeGoal(t, stayed.ID, spring.ID, true)
	makeGoal(t, stayed.ID, autumn.ID, true)
	makeGoal(t, joined.ID, autumn.ID, true)
	makeGoal(t, left.ID, spring.ID, false)
	gone := makeGoal(t, deleted.ID, spring.ID, true)
	if err := Instance.Where("goals.id = ?", gone.ID).Delete(&models.Goal{}).Error; err != nil {
		t.Fatal(err)
	}
	makeGoal(t, disabled.ID, spring.ID, true)
	makeGoal(t, hidden.ID, off.ID, true)

	participants, err := GetSeasonParticipants()
	if err != nil {
		t.Fatalf("GetSeasonParticipants: %v", err)
	}
	want := map[models.SeasonParticipant]bool{
		{SeasonID: spring.ID, UserID: stayed.ID}: true,
		{SeasonID: autumn.ID, UserID: stayed.ID}: true,
		{SeasonID: autumn.ID, UserID: joined.ID}: true,
		{SeasonID: spring.ID, UserID: left.ID}:   true,
	}
	if len(participants) != len(want) {
		t.Errorf("got %d participants %v, want %d", len(participants), participants, len(want))
	}
	for _, participant := range participants {
		if !want[participant] {
			t.Errorf("unexpected participant %+v", participant)
		}
	}
}

// TestGetUserIDsWithSubscriptions lists each user with an enabled subscription once.
func TestGetUserIDsWithSubscriptions(t *testing.T) {
	newTestDB(t)

	twoPhones := makeTestUser(t, "two@example.com", nil)
	switchedOff := makeTestUser(t, "off@example.com", nil)
	makeTestUser(t, "none@example.com", nil)

	makeSubscription(t, twoPhones.ID, "https://push.example/1", false, false, false)
	makeSubscription(t, twoPhones.ID, "https://push.example/2", false, false, false)
	off := makeSubscription(t, switchedOff.ID, "https://push.example/3", false, false, false)
	if err := Instance.Model(&models.Subscription{}).Where("id = ?", off.ID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}

	userIDs, err := GetUserIDsWithSubscriptions()
	if err != nil {
		t.Fatalf("GetUserIDsWithSubscriptions: %v", err)
	}
	if len(userIDs) != 1 || userIDs[0] != twoPhones.ID {
		t.Errorf("got %v, want only the user with two phones", userIDs)
	}
}
