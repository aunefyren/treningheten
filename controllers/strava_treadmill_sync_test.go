package controllers

import (
	"slices"
	"testing"
	"time"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

// syncedOperation loads the operation a Strava activity was synced into, with its action.
func syncedOperation(t *testing.T, userID uuid.UUID, stravaID string) models.Operation {
	t.Helper()
	var operation models.Operation
	err := database.Instance.Preload("Action").
		Joins("JOIN operation_sets ON operation_sets.operation_id = operations.id").
		Joins("JOIN exercises ON exercises.id = operations.exercise_id").
		Joins("JOIN exercise_days ON exercise_days.id = exercises.exercise_day_id").
		Where("operation_sets.strava_id = ?", stravaID).
		Where("exercise_days.user_id = ?", userID).
		Where("operations.enabled = ?", true).
		First(&operation).Error
	if err != nil {
		t.Fatalf("load operation for Strava activity %s: %v", stravaID, err)
	}
	return operation
}

// A Garmin treadmill run arrives as a Run with trainer set: it stays a Run and gets the
// treadmill tag. An activity type the user picks survives later syncs until the sport type
// changes on Strava, and a treadmill tag set by hand is never stripped.
func TestStravaSyncTreadmillTagAndKeptActivityType(t *testing.T) {
	h := newAPIHarness(t)
	fake := withStrava(t)

	treadmill := stravaActivity(2001, "Run", todayAt(1), nil, false)
	treadmill.Trainer = true
	outdoor := stravaActivity(2002, "Run", todayAt(3), nil, false)
	fake.activities = []models.StravaGetActivitiesRequestReply{treadmill, outdoor}

	user, token := h.user("treadmill@strava.test", false)
	h.ok("POST", "/api/auth/users/"+user.ID.String()+"/strava", token, models.UserStravaCodeUpdateRequest{StravaCode: "one-time-code"})
	stored, err := database.GetAllUserInformation(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	resync := func() {
		t.Helper()
		if err := StravaSyncWeekForUser(stored, time.Now()); err != nil {
			t.Fatalf("resync: %v", err)
		}
	}

	run := syncedOperation(t, user.ID, "2001")
	if run.Action == nil || run.Action.StravaName != "Run" || !slices.Contains(run.Tags, models.TagTreadmill) || run.StravaSportType != "Run" {
		t.Fatalf("treadmill run = action %v, tags %v, sport type %q; want Run tagged treadmill, sport type Run", run.Action, run.Tags, run.StravaSportType)
	}
	if other := syncedOperation(t, user.ID, "2002"); slices.Contains(other.Tags, models.TagTreadmill) {
		t.Errorf("outdoor run tagged treadmill: %v", other.Tags)
	}

	// The user calls it a walk; the next sync keeps that.
	h.ok("PUT", "/api/auth/operations/"+run.ID.String(), token, map[string]any{"action": "Walking", "type": "moving", "distance_unit": "km", "weight_unit": "kg"})
	resync()
	run = syncedOperation(t, user.ID, "2001")
	if run.Action == nil || run.Action.StravaName != "Walk" || run.Type != "moving" || !slices.Contains(run.Tags, models.TagTreadmill) {
		t.Errorf("after resync = action %v, type %q, tags %v; want the user's Walking, still tagged treadmill", run.Action, run.Type, run.Tags)
	}

	// The sport type changes on Strava: Strava's new type wins.
	fake.activities[0].SportType, fake.activities[0].Type = "Hike", "Hike"
	resync()
	run = syncedOperation(t, user.ID, "2001")
	if run.Action == nil || run.Action.StravaName != "Hike" || run.StravaSportType != "Hike" {
		t.Errorf("after the sport type changed = action %v, sport type %q; want Hike", run.Action, run.StravaSportType)
	}

	// A treadmill tag set by hand on a run Strava doesn't flag survives a sync.
	other := syncedOperation(t, user.ID, "2002")
	h.ok("PUT", "/api/auth/operations/"+other.ID.String(), token, map[string]any{"action": "Run", "type": "moving", "distance_unit": "km", "weight_unit": "kg", "tags": []string{models.TagTreadmill}})
	resync()
	if other = syncedOperation(t, user.ID, "2002"); !slices.Contains(other.Tags, models.TagTreadmill) {
		t.Errorf("hand-set treadmill tag after resync = %v, want kept", other.Tags)
	}
}
