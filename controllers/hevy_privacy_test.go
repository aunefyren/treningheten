package controllers

import (
	"testing"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/models"
)

func hevyPrivacyTemplates() map[string]models.HevyExerciseTemplate {
	return map[string]models.HevyExerciseTemplate{
		"tmpl-squat":  {ID: "tmpl-squat", Title: "Squat (Barbell)", Type: "weight_reps", PrimaryMuscleGroup: "quadriceps"},
		"tmpl-custom": {ID: "tmpl-custom", Title: "My Secret Move", Type: "duration", IsCustom: true},
	}
}

func importedHevySession(t *testing.T, user models.User, workoutID string) models.Exercise {
	t.Helper()
	exercise, err := database.GetExerciseForUserWithHevyWorkoutID(user.ID, workoutID)
	if err != nil || exercise == nil {
		t.Fatalf("imported session %s not found: %v", workoutID, err)
	}
	return *exercise
}

// Hevy has no per-workout visibility, so HevyImportPrivate decides whether a new import is
// private. A re-sync never touches the flag: the builder toggle wins.
func TestHevyImportPrivateDefault(t *testing.T) {
	newControllerTestDB(t)
	database.SeedActions()
	templates := hevyPrivacyTemplates()

	public := createTestUser(t, "public@hevy.test", "Public")
	if err := HevySyncWorkoutForUser(public, hevyWorkout("hevy-public", todayAt(30), "Legs"), templates); err != nil {
		t.Fatal(err)
	}
	if importedHevySession(t, public, "hevy-public").Private {
		t.Errorf("a user without the setting got a private import")
	}

	private := createTestUser(t, "private@hevy.test", "Private")
	on := true
	private.HevyImportPrivate = &on
	workout := hevyWorkout("hevy-private", todayAt(60), "Legs")
	if err := HevySyncWorkoutForUser(private, workout, templates); err != nil {
		t.Fatal(err)
	}
	session := importedHevySession(t, private, "hevy-private")
	if !session.Private {
		t.Fatalf("HevyImportPrivate on: import is not private")
	}

	// The user makes it public in the builder, then Hevy re-sends the workout.
	session.Private = false
	if _, err := database.UpdateExerciseInDB(session); err != nil {
		t.Fatal(err)
	}
	workout.Title = "Legs, edited in Hevy"
	if err := HevySyncWorkoutForUser(private, workout, templates); err != nil {
		t.Fatal(err)
	}
	if importedHevySession(t, private, "hevy-private").Private {
		t.Errorf("a re-sync made the session private again; the builder choice must stick")
	}
}

// MCP is owner-scoped, so it reports private sessions, flagged, on both the workout list
// and a single activity.
func TestMCPReportsPrivate(t *testing.T) {
	newControllerTestDB(t)
	database.SeedActions()

	user := createTestUser(t, "mcp-private@hevy.test", "Private")
	on := true
	user.HevyImportPrivate = &on
	if err := HevySyncWorkoutForUser(user, hevyWorkout("hevy-mcp", todayAt(30), "Legs"), hevyPrivacyTemplates()); err != nil {
		t.Fatal(err)
	}

	workouts, _, _, err := assembleWorkoutSearch(user.ID, models.ActivityFeedFilter{Sort: "date", Order: "desc", Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(workouts) != 1 || !workouts[0].Private {
		t.Fatalf("list_workouts = %+v, want one private workout", workouts)
	}
	if len(workouts[0].Activities) == 0 || !workouts[0].Activities[0].Private {
		t.Errorf("list_workouts activities don't carry private: %+v", workouts[0].Activities)
	}

	session := importedHevySession(t, user, "hevy-mcp")
	operations, err := database.GetOperationsByExerciseID(session.ID)
	if err != nil || len(operations) == 0 {
		t.Fatalf("no operations: %v", err)
	}
	activity, err := assembleSingleActivity(user.ID, operations[0].ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !activity.Private {
		t.Errorf("get_activity private = false, want true")
	}
}
