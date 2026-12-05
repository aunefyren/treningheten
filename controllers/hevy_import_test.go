package controllers

import (
	"fmt"
	"testing"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

// importHevyWorkout imports one workout for a fresh user and returns its activities as the
// builder reads them (through the Convert layer, so in display order).
func importHevyWorkout(t *testing.T, workout models.HevyWorkout, templates map[string]models.HevyExerciseTemplate) []models.OperationObject {
	t.Helper()
	user := createTestUser(t, "import@hevy.test", "Hevy")
	if err := HevySyncWorkoutForUser(user, workout, templates); err != nil {
		t.Fatalf("import: %v", err)
	}
	exercise, err := database.GetExerciseForUserWithHevyWorkoutID(user.ID, workout.ID)
	if err != nil || exercise == nil {
		t.Fatalf("imported session not found: %v", err)
	}
	operations, err := database.GetOperationsByExerciseID(exercise.ID)
	if err != nil {
		t.Fatalf("GetOperationsByExerciseID: %v", err)
	}
	operationObjects, err := ConvertOperationsToOperationObjects(operations)
	if err != nil {
		t.Fatalf("ConvertOperationsToOperationObjects: %v", err)
	}
	return operationObjects
}

func operationSetObjects(t *testing.T, operation models.OperationObject) []models.OperationSetObject {
	t.Helper()
	sets, err := database.GetOperationSetsByOperationID(operation.ID)
	if err != nil {
		t.Fatalf("GetOperationSetsByOperationID: %v", err)
	}
	setObjects, err := ConvertOperationSetsToOperationSetObjects(sets)
	if err != nil {
		t.Fatalf("ConvertOperationSetsToOperationSetObjects: %v", err)
	}
	return setObjects
}

// TestHevyImportKeepsHevyOrder pins that activities and their sets come back in the order
// of Hevy's index fields, which the importer stores as Position. Every row shares one
// CreatedAt, and the indexes run against the list order, so only Position can produce the
// expected order.
func TestHevyImportKeepsHevyOrder(t *testing.T) {
	newControllerTestDB(t)
	database.SeedActions()

	const exerciseCount, setCount = 20, 20
	workout := hevyWorkout("hevy-order", todayAt(60), "Long session")
	workout.Exercises = nil
	templates := map[string]models.HevyExerciseTemplate{}
	for i := 0; i < exerciseCount; i++ {
		templateID := fmt.Sprintf("tmpl-custom-%02d", i)
		title := fmt.Sprintf("Custom move %02d", i)
		templates[templateID] = models.HevyExerciseTemplate{ID: templateID, Title: title, Type: "reps_only", IsCustom: true}
		// Listed last-first: exercise "Custom move 19" comes first in the payload.
		exercise := models.HevyWorkoutExercise{Index: i, Title: title, ExerciseTemplateID: templateID}
		for j := setCount - 1; j >= 0; j-- {
			reps := float64(j + 1)
			exercise.Sets = append(exercise.Sets, models.HevyWorkoutSet{Index: j, Type: "normal", Reps: &reps})
		}
		workout.Exercises = append([]models.HevyWorkoutExercise{exercise}, workout.Exercises...)
	}

	operations := importHevyWorkout(t, workout, templates)
	if len(operations) != exerciseCount {
		t.Fatalf("got %d activities, want %d", len(operations), exerciseCount)
	}
	for i, operation := range operations {
		want := fmt.Sprintf("Custom move %02d", i)
		if operation.Action == nil || operation.Action.Name != want {
			t.Fatalf("activity %d = %v, want %q", i, operation.Action, want)
		}
		if operation.Position != i {
			t.Errorf("activity %d position = %d, want %d", i, operation.Position, i)
		}
		for j, set := range operationSetObjects(t, operation) {
			if set.Repetitions == nil || *set.Repetitions != float64(j+1) {
				t.Fatalf("activity %d set %d has %v reps, want %d", i, j, set.Repetitions, j+1)
			}
		}
	}
}

// TestHevyImportStairMachines covers Hevy's floors_duration and steps_duration exercises:
// they are timed activities, and the set's custom_metric is the floor or step count.
func TestHevyImportStairMachines(t *testing.T) {
	newControllerTestDB(t)
	database.SeedActions()

	floors, steps := 42.0, 1800.0
	duration := models.FloatSeconds(900)
	templates := map[string]models.HevyExerciseTemplate{
		"4377A52B": {ID: "4377A52B", Title: "Stair Machine (Floors)", Type: "floors_duration", PrimaryMuscleGroup: "cardio"},
		"4377A52C": {ID: "4377A52C", Title: "Stair Machine (Steps)", Type: "steps_duration", PrimaryMuscleGroup: "cardio"},
	}
	workout := hevyWorkout("hevy-stairs", todayAt(60), "Stairs")
	workout.Exercises = []models.HevyWorkoutExercise{
		{Index: 0, Title: "Stair Machine (Floors)", ExerciseTemplateID: "4377A52B", Sets: []models.HevyWorkoutSet{
			{Index: 0, Type: "normal", DurationSeconds: &duration, CustomMetric: &floors},
		}},
		{Index: 1, Title: "Stair Machine (Steps)", ExerciseTemplateID: "4377A52C", Sets: []models.HevyWorkoutSet{
			{Index: 0, Type: "normal", DurationSeconds: &duration, CustomMetric: &steps},
		}},
	}

	operations := importHevyWorkout(t, workout, templates)
	if len(operations) != 2 {
		t.Fatalf("got %d activities, want 2", len(operations))
	}
	cases := []struct{ wantFloors, wantSteps *float64 }{{&floors, nil}, {nil, &steps}}
	for i, tc := range cases {
		operation := operations[i]
		if operation.Type != "timing" || operation.Action == nil || operation.Action.Type != "timing" {
			t.Errorf("activity %d type = %q (action %v), want timing", i, operation.Type, operation.Action)
		}
		sets := operationSetObjects(t, operation)
		if len(sets) != 1 {
			t.Fatalf("activity %d has %d sets, want 1", i, len(sets))
		}
		set := sets[0]
		if set.Time == nil || *set.Time != duration.ToSeconds() {
			t.Errorf("activity %d time = %v, want %v", i, set.Time, duration)
		}
		if !equalFloatPtr(set.Floors, tc.wantFloors) || !equalFloatPtr(set.Steps, tc.wantSteps) {
			t.Errorf("activity %d floors/steps = %v/%v, want %v/%v", i, set.Floors, set.Steps, tc.wantFloors, tc.wantSteps)
		}
	}
}

// TestHevyImportMatchesCustomExerciseByName covers a custom Hevy exercise named like an
// existing catalog action: it becomes that action. One with no namesake becomes the user's
// private action, keyed by its template.
func TestHevyImportMatchesCustomExerciseByName(t *testing.T) {
	newControllerTestDB(t)
	database.SeedActions()

	padel, err := database.GetEnabledActionByName("Padel")
	if err != nil || padel == nil {
		t.Fatalf("curated Padel action not seeded: %v", err)
	}

	duration := models.FloatSeconds(3600)
	templates := map[string]models.HevyExerciseTemplate{
		"tmpl-padel":  {ID: "tmpl-padel", Title: "padel", Type: "duration", IsCustom: true},
		"tmpl-custom": {ID: "tmpl-custom", Title: "My Secret Move", Type: "duration", IsCustom: true},
	}
	workout := hevyWorkout("hevy-custom", todayAt(60), "Padel night")
	workout.Exercises = []models.HevyWorkoutExercise{
		{Index: 0, Title: "padel", ExerciseTemplateID: "tmpl-padel", Notes: "won", Sets: []models.HevyWorkoutSet{
			{Index: 0, Type: "normal", DurationSeconds: &duration},
		}},
		{Index: 1, Title: "My Secret Move", ExerciseTemplateID: "tmpl-custom", Sets: []models.HevyWorkoutSet{
			{Index: 0, Type: "normal", DurationSeconds: &duration},
		}},
	}

	operations := importHevyWorkout(t, workout, templates)
	if len(operations) != 2 {
		t.Fatalf("got %d activities, want 2", len(operations))
	}

	matched := operations[0]
	if matched.Action == nil || matched.Action.ID != padel.ID {
		t.Errorf("custom \"padel\" action = %v, want the curated Padel", matched.Action)
	}
	if matched.Note != nil || matched.Description == nil || *matched.Description != "won" {
		t.Errorf("matched activity note/description = %v/%v, want nil/\"won\"", matched.Note, matched.Description)
	}
	if matched.Type != padel.Type {
		t.Errorf("matched activity type = %q, want the action's %q", matched.Type, padel.Type)
	}

	private := operations[1]
	if private.Action == nil || private.Action.Name != "My Secret Move" || private.Action.UserID == nil {
		t.Fatalf("custom \"My Secret Move\" action = %+v, want a private action of that name", private.Action)
	}
	if private.Action.HevyTemplateID == nil || *private.Action.HevyTemplateID != "tmpl-custom" {
		t.Errorf("private action template = %v, want tmpl-custom", private.Action.HevyTemplateID)
	}
	if private.Action.Type != "timing" || private.Action.Category != models.ActionCategoryGeneral {
		t.Errorf("private action type/category = %q/%q, want timing/general", private.Action.Type, private.Action.Category)
	}
	if private.Note != nil || private.Type != "timing" {
		t.Errorf("private activity note/type = %v/%q, want nil/timing", private.Note, private.Type)
	}
	if catalog, _ := database.GetEnabledActionByName("My Secret Move"); catalog != nil {
		t.Error("a custom Hevy exercise leaked into the shared catalog")
	}
}

// TestHevyImportCustomActionIsPerUser covers the life of a private Hevy action: a re-sync
// reuses it, another user importing a same-named custom exercise gets their own, and an
// action the backfill made from an old import's title is adopted by its template.
func TestHevyImportCustomActionIsPerUser(t *testing.T) {
	newControllerTestDB(t)
	database.SeedActions()

	reps := 10.0
	templates := map[string]models.HevyExerciseTemplate{
		"tmpl-a": {ID: "tmpl-a", Title: "Kettlebell Flow", Type: "reps_only", IsCustom: true},
	}
	workout := hevyWorkout("hevy-flow", todayAt(60), "Flow")
	workout.Exercises = []models.HevyWorkoutExercise{
		{Index: 0, Title: "Kettlebell Flow", ExerciseTemplateID: "tmpl-a", Sets: []models.HevyWorkoutSet{
			{Index: 0, Type: "normal", Reps: &reps},
		}},
	}

	first := createTestUser(t, "first@hevy.test", "First")
	if err := HevySyncWorkoutForUser(first, workout, templates); err != nil {
		t.Fatalf("import: %v", err)
	}
	if err := HevySyncWorkoutForUser(first, workout, templates); err != nil {
		t.Fatalf("re-sync: %v", err)
	}
	firstAction, err := database.GetPrivateActionByHevyTemplateID(first.ID, "tmpl-a")
	if err != nil || firstAction == nil {
		t.Fatalf("first user's private action not found: %v", err)
	}
	visible, err := database.GetEnabledActionsVisibleToUser(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, action := range visible {
		if action.Name == "Kettlebell Flow" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("first user sees %d \"Kettlebell Flow\" actions after a re-sync, want 1", count)
	}

	// A second user with a custom exercise of the same name (Hevy gives it another template
	// id) gets a private action of their own.
	second := createTestUser(t, "second@hevy.test", "Second")
	secondTemplates := map[string]models.HevyExerciseTemplate{
		"tmpl-b": {ID: "tmpl-b", Title: "Kettlebell Flow", Type: "reps_only", IsCustom: true},
	}
	secondWorkout := workout
	secondWorkout.ID = "hevy-flow-2"
	secondWorkout.Exercises = []models.HevyWorkoutExercise{
		{Index: 0, Title: "Kettlebell Flow", ExerciseTemplateID: "tmpl-b", Sets: []models.HevyWorkoutSet{
			{Index: 0, Type: "normal", Reps: &reps},
		}},
	}
	if err := HevySyncWorkoutForUser(second, secondWorkout, secondTemplates); err != nil {
		t.Fatalf("second import: %v", err)
	}
	secondAction, err := database.GetPrivateActionByHevyTemplateID(second.ID, "tmpl-b")
	if err != nil || secondAction == nil {
		t.Fatalf("second user's private action not found: %v", err)
	}
	if secondAction.ID == firstAction.ID {
		t.Error("two users share one private action")
	}

	// An action with no template (as the backfill makes them) is adopted by name.
	third := createTestUser(t, "third@hevy.test", "Third")
	adopted := models.Action{Enabled: true, Name: "Kettlebell Flow", NorwegianName: "Kettlebell Flow", Type: "lifting", Category: "strength", UserID: &third.ID}
	adopted.ID = uuid.New()
	if _, err := database.CreateActionInDB(adopted); err != nil {
		t.Fatal(err)
	}
	thirdWorkout := workout
	thirdWorkout.ID = "hevy-flow-3"
	thirdWorkout.Exercises = []models.HevyWorkoutExercise{
		{Index: 0, Title: "Kettlebell Flow", ExerciseTemplateID: "tmpl-c", Sets: []models.HevyWorkoutSet{
			{Index: 0, Type: "normal", Reps: &reps},
		}},
	}
	thirdTemplates := map[string]models.HevyExerciseTemplate{
		"tmpl-c": {ID: "tmpl-c", Title: "Kettlebell Flow", Type: "reps_only", IsCustom: true},
	}
	if err := HevySyncWorkoutForUser(third, thirdWorkout, thirdTemplates); err != nil {
		t.Fatalf("third import: %v", err)
	}
	thirdAction, err := database.GetPrivateActionByHevyTemplateID(third.ID, "tmpl-c")
	if err != nil || thirdAction == nil || thirdAction.ID != adopted.ID {
		t.Errorf("template tmpl-c resolved to %v, want the adopted action %s", thirdAction, adopted.ID)
	}
}

// TestHevyImportTreadmillIsATaggedRun covers the retired Treadmill type: Hevy's "Treadmill"
// exercise imports as the curated Run tagged treadmill, and no Treadmill action is created,
// not even when the retired one is already there, disabled.
func TestHevyImportTreadmillIsATaggedRun(t *testing.T) {
	newControllerTestDB(t)
	database.SeedActions()
	templateID := models.HevyTreadmillTemplateID
	retired := models.Action{Name: "Treadmill", Type: "moving", HevyTemplateID: &templateID}
	retired.ID = uuid.New()
	if err := database.Instance.Create(&retired).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Instance.Model(&models.Action{}).Where("actions.id = ?", retired.ID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}

	distance, duration := 5000.0, models.FloatSeconds(1800)
	templates := map[string]models.HevyExerciseTemplate{
		templateID: {ID: templateID, Title: "Treadmill", Type: "distance_duration", PrimaryMuscleGroup: "cardio"},
	}
	workout := hevyWorkout("hevy-treadmill", todayAt(60), "Gym")
	workout.Exercises = []models.HevyWorkoutExercise{
		{Index: 0, Title: "Treadmill", ExerciseTemplateID: templateID, Sets: []models.HevyWorkoutSet{
			{Index: 0, Type: "normal", DistanceMeters: &distance, DurationSeconds: &duration},
		}},
	}

	operations := importHevyWorkout(t, workout, templates)
	if len(operations) != 1 {
		t.Fatalf("got %d activities, want 1", len(operations))
	}
	run := operations[0]
	if run.Action == nil || run.Action.StravaName != "Run" || run.Type != "moving" {
		t.Errorf("treadmill imported as %v (type %q), want the curated Run", run.Action, run.Type)
	}
	if len(run.Tags) != 1 || run.Tags[0] != models.TagTreadmill {
		t.Errorf("tags = %v, want [treadmill]", run.Tags)
	}
	if sets := operationSetObjects(t, run); len(sets) != 1 || sets[0].Distance == nil || *sets[0].Distance != 5 {
		t.Errorf("sets = %v, want one 5 km set", sets)
	}
	var count int64
	database.Instance.Model(&models.Action{}).Where("actions.hevy_template_id = ?", templateID).Count(&count)
	if count != 1 {
		t.Errorf("%d Treadmill actions, want only the retired one", count)
	}
}

func equalFloatPtr(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
