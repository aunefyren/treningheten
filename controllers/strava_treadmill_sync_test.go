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

// Strava sport-type variants keep their parent type with a tag instead of falling back to
// Workout; e-bikes get their own type; sports with a Hevy catalog type land on it when the
// catalog is there and on Workout when it isn't. An activity that landed on Workout before the
// variants existed is fixed on its next sync.
func TestStravaSyncSportVariants(t *testing.T) {
	h := newAPIHarness(t)
	fake := withStrava(t)

	zwift := stravaActivity(3001, "VirtualRide", todayAt(1), nil, false)
	zwift.Trainer = true
	fake.activities = []models.StravaGetActivitiesRequestReply{
		zwift,
		stravaActivity(3002, "TrailRun", todayAt(3), nil, false),
		stravaActivity(3003, "EBikeRide", todayAt(5), nil, false),
		stravaActivity(3004, "EMountainBikeRide", todayAt(7), nil, false),
		stravaActivity(3005, "GravelRide", todayAt(9), nil, false),
		stravaActivity(3006, "VirtualRow", todayAt(10), nil, false),
		stravaActivity(3007, "HighIntensityIntervalTraining", todayAt(11), nil, false),
		stravaActivity(3008, "RockClimbing", todayAt(12), nil, false),
	}

	// The Hevy catalog's HIIT type is seeded; its Climbing type isn't.
	hiitTemplate := models.StravaHevyCatalogSports["HighIntensityIntervalTraining"]
	hiit := models.Action{Name: "HIIT", Type: "timing", Enabled: true, HevyTemplateID: &hiitTemplate}
	hiit.ID = uuid.New()
	if err := database.Instance.Create(&hiit).Error; err != nil {
		t.Fatal(err)
	}

	user, token := h.user("variants@strava.test", false)
	h.ok("POST", "/api/auth/users/"+user.ID.String()+"/strava", token, models.UserStravaCodeUpdateRequest{StravaCode: "one-time-code"})

	cases := []struct {
		stravaID  string
		wantSport string // the resolved type's StravaName
		wantTags  []string
	}{
		{"3001", "Ride", []string{models.TagIndoorTrainer, models.TagVirtual}},
		{"3002", "Run", []string{models.TagTrail}},
		{"3003", "EBikeRide", []string{}},
		{"3004", "EBikeRide", []string{models.TagMTB}},
		{"3005", "Ride", []string{models.TagGravel}},
		{"3006", "Rowing", []string{models.TagVirtual}},
		{"3008", "Workout", []string{}},
	}
	for _, tc := range cases {
		op := syncedOperation(t, user.ID, tc.stravaID)
		if op.Action == nil || op.Action.StravaName != tc.wantSport {
			t.Errorf("activity %s: type %v, want the %s type", tc.stravaID, op.Action, tc.wantSport)
		}
		if len(op.Tags) != len(tc.wantTags) || (len(tc.wantTags) > 0 && !slices.Equal([]string(op.Tags), tc.wantTags)) {
			t.Errorf("activity %s: tags %v, want %v", tc.stravaID, op.Tags, tc.wantTags)
		}
	}

	if op := syncedOperation(t, user.ID, "3007"); op.ActionID == nil || *op.ActionID != hiit.ID {
		t.Errorf("HIIT activity on %v, want the Hevy catalog's HIIT type", op.Action)
	}

	// A Zwift ride synced before the variants: on Workout, no sport type stored.
	workout := actionIDByStravaName(t, "Workout")
	zwiftOp := syncedOperation(t, user.ID, "3001")
	if err := database.Instance.Model(&models.Operation{}).Where("operations.id = ?", zwiftOp.ID).
		Updates(map[string]interface{}{"action_id": workout, "type": "moving", "strava_sport_type": ""}).Error; err != nil {
		t.Fatal(err)
	}
	stored, err := database.GetAllUserInformation(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := StravaSyncWeekForUser(stored, time.Now()); err != nil {
		t.Fatalf("resync: %v", err)
	}
	if op := syncedOperation(t, user.ID, "3001"); op.Action == nil || op.Action.StravaName != "Ride" {
		t.Errorf("legacy Workout after resync = %v, want Bicycling", op.Action)
	}
}
