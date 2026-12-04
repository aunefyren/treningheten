package database

import (
	"testing"
	"time"

	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

func loadAction(t *testing.T, id uuid.UUID) models.Action {
	t.Helper()
	var action models.Action
	if err := Instance.Where("id = ?", id).First(&action).Error; err != nil {
		t.Fatalf("load action: %v", err)
	}
	return action
}

func TestBackfillActionCategories(t *testing.T) {
	newTestDB(t)

	newAction := func(name string, actionType string, bodyPart string, hevyTemplateID *string, category string) uuid.UUID {
		action := models.Action{Enabled: true, Name: name, Type: actionType, BodyPart: bodyPart, HevyTemplateID: hevyTemplateID, Category: category}
		action.ID = uuid.New()
		insertRow(t, &action)
		return action.ID
	}
	hevyBench := newAction("Bench Press (Dumbbell)", "lifting", "chest", strPtr("H1"), "")
	hevySpin := newAction("Spinning", "timing", "cardio", strPtr("H2"), "")
	hevyStretch := newAction("Stretching", "timing", "other", strPtr("H3"), "")
	userLift := newAction("Garage Press", "lifting", "Arms", nil, "")
	userRide := newAction("Gravel Loop", "moving", "", nil, "")
	userTimed := newAction("Trampoline", "timing", "", nil, "")
	chosen := newAction("Kept", "lifting", "", nil, models.ActionCategoryMobility)

	backfillActionCategories()

	tests := []struct {
		name          string
		id            uuid.UUID
		wantCategory  string
		wantEquipment string
	}{
		{"hevy lift with equipment", hevyBench, models.ActionCategoryStrength, models.ActionEquipmentDumbbell},
		{"hevy cardio", hevySpin, models.ActionCategoryCardio, ""},
		{"hevy other is mobility", hevyStretch, models.ActionCategoryMobility, ""},
		{"user lifting", userLift, models.ActionCategoryStrength, ""},
		{"user moving", userRide, models.ActionCategoryCardio, ""},
		{"user timing", userTimed, models.ActionCategoryGeneral, ""},
		{"existing category kept", chosen, models.ActionCategoryMobility, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			action := loadAction(t, tc.id)
			if action.Category != tc.wantCategory || action.Equipment != tc.wantEquipment {
				t.Fatalf("category/equipment = %q/%q, want %q/%q", action.Category, action.Equipment, tc.wantCategory, tc.wantEquipment)
			}
		})
	}

	// Self-limiting: nothing is left without a category, so a second run is a no-op.
	var pending int64
	if err := Instance.Model(&models.Action{}).Where("category IS NULL OR category = ?", "").Count(&pending).Error; err != nil {
		t.Fatal(err)
	}
	if pending != 0 {
		t.Fatalf("%d actions still without a category", pending)
	}
	backfillActionCategories()
}

func TestBackfillHevyOperationNotes(t *testing.T) {
	newTestDB(t)
	user := makeTestUser(t, "hevy-notes@test.dev", nil)

	day := models.ExerciseDay{UserID: &user.ID, Enabled: true, Date: time.Now()}
	day.ID = uuid.New()
	insertRow(t, &day)
	newExercise := func(hevyWorkoutID *string) uuid.UUID {
		exercise := models.Exercise{ExerciseDayID: day.ID, Enabled: true, IsOn: true, HevyWorkoutID: hevyWorkoutID}
		exercise.ID = uuid.New()
		insertRow(t, &exercise)
		return exercise.ID
	}
	hevySession := newExercise(strPtr("workout-1"))
	stravaSession := newExercise(nil)

	action := models.Action{Enabled: true, Name: "Squat (Barbell)", Type: "lifting", Category: models.ActionCategoryStrength}
	action.ID = uuid.New()
	insertRow(t, &action)

	newOperation := func(exerciseID uuid.UUID, actionID *uuid.UUID, note *string, description *string) uuid.UUID {
		operation := models.Operation{ExerciseID: exerciseID, ActionID: actionID, Enabled: true, Type: "lifting", WeightUnit: "kg", DistanceUnit: "km", Note: note, Description: description}
		operation.ID = uuid.New()
		insertRow(t, &operation)
		return operation.ID
	}
	catalogNote := newOperation(hevySession, &action.ID, strPtr("deep"), nil)
	customTitle := newOperation(hevySession, nil, strPtr("My Secret Move"), strPtr("slow"))
	bothSet := newOperation(hevySession, &action.ID, strPtr("keep"), strPtr("already described"))
	stravaTitle := newOperation(stravaSession, &action.ID, strPtr("Morning Lift"), nil)

	backfillHevyOperationNotes()

	tests := []struct {
		name            string
		id              uuid.UUID
		wantNote        *string
		wantDescription *string
	}{
		{"catalog note moves to description", catalogNote, nil, strPtr("deep")},
		{"custom exercise keeps its title", customTitle, strPtr("My Secret Move"), strPtr("slow")},
		{"existing description is not overwritten", bothSet, strPtr("keep"), strPtr("already described")},
		{"non-Hevy session untouched", stravaTitle, strPtr("Morning Lift"), nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			operation := loadOperation(t, tc.id)
			if !equalStringPtr(operation.Note, tc.wantNote) || !equalStringPtr(operation.Description, tc.wantDescription) {
				t.Fatalf("note/description = %v/%v, want %v/%v", deref(operation.Note), deref(operation.Description), deref(tc.wantNote), deref(tc.wantDescription))
			}
		})
	}

	// Self-limiting: a second run changes nothing.
	backfillHevyOperationNotes()
	if operation := loadOperation(t, catalogNote); operation.Note != nil || deref(operation.Description) != "deep" {
		t.Fatalf("second run changed the moved row: %v/%v", deref(operation.Note), deref(operation.Description))
	}
}

func equalStringPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func deref(value *string) string {
	if value == nil {
		return "<nil>"
	}
	return *value
}

func TestActionBackfillsScanFailure(t *testing.T) {
	newTestDB(t)
	sqlDB, err := Instance.DB()
	if err != nil {
		t.Fatalf("failed to get sql db: %v", err)
	}
	sqlDB.Close()

	// A failed scan or update is logged and skipped, never a panic during startup.
	backfillActionCategories()
	backfillHevyOperationNotes()
}

func TestBackfillHevyStairActionTypes(t *testing.T) {
	newTestDB(t)
	user := makeTestUser(t, "hevy-stairs@test.dev", nil)

	day := models.ExerciseDay{UserID: &user.ID, Enabled: true, Date: time.Now()}
	day.ID = uuid.New()
	insertRow(t, &day)
	exercise := models.Exercise{ExerciseDayID: day.ID, Enabled: true, IsOn: true, HevyWorkoutID: strPtr("workout-1")}
	exercise.ID = uuid.New()
	insertRow(t, &exercise)

	newAction := func(name string, templateID string) models.Action {
		action := models.Action{Enabled: true, Name: name, Type: "lifting", HevyTemplateID: strPtr(templateID)}
		action.ID = uuid.New()
		insertRow(t, &action)
		return action
	}
	floors := newAction("Stair Machine (Floors)", "4377A52B")
	steps := newAction("Stair Machine (Steps)", "4377A52C")
	squat := newAction("Squat (Barbell)", "D04AC939")

	newOperation := func(actionID uuid.UUID) uuid.UUID {
		operation := models.Operation{ExerciseID: exercise.ID, ActionID: &actionID, Enabled: true, Type: "lifting", WeightUnit: "kg", DistanceUnit: "km"}
		operation.ID = uuid.New()
		insertRow(t, &operation)
		return operation.ID
	}
	floorsOperation := newOperation(floors.ID)
	stepsOperation := newOperation(steps.ID)
	squatOperation := newOperation(squat.ID)

	backfillHevyStairActionTypes()
	backfillHevyStairActionTypes() // self-limiting: a second run changes nothing

	for id, want := range map[uuid.UUID]string{floors.ID: "timing", steps.ID: "timing", squat.ID: "lifting"} {
		if action := loadAction(t, id); action.Type != want {
			t.Errorf("action %s type = %q, want %q", action.Name, action.Type, want)
		}
	}
	for id, want := range map[uuid.UUID]string{floorsOperation: "timing", stepsOperation: "timing", squatOperation: "lifting"} {
		if got := loadOperation(t, id).Type; got != want {
			t.Errorf("operation %s type = %q, want %q", id, got, want)
		}
	}
}

func TestGetEnabledActionByName(t *testing.T) {
	newTestDB(t)
	padel := makeAction(t, "Padel Tennis", "timing")
	makeAction(t, "Twin", "lifting")
	makeAction(t, "twin", "lifting")

	found, err := GetEnabledActionByName("  padel TENNIS ")
	if err != nil || found == nil || found.ID != padel.ID {
		t.Fatalf("GetEnabledActionByName(padel tennis) = %v, %v; want %s", found, err, padel.ID)
	}
	for _, name := range []string{"Twin", "Nothing like it", ""} {
		if found, err := GetEnabledActionByName(name); err != nil || found != nil {
			t.Errorf("GetEnabledActionByName(%q) = %v, %v; want nil, nil", name, found, err)
		}
	}
}

func TestBackfillHevyCustomActions(t *testing.T) {
	newTestDB(t)
	alice := makeTestUser(t, "alice-custom@test.dev", nil)
	bob := makeTestUser(t, "bob-custom@test.dev", nil)

	// Each session gets its own day, a day apart in creation order, so "the earliest logged
	// spelling names the action" has one answer on every database.
	firstDay := time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)
	sessions := 0
	newSession := func(userID uuid.UUID, hevyWorkoutID *string) uuid.UUID {
		day := models.ExerciseDay{UserID: &userID, Enabled: true, Date: firstDay.AddDate(0, 0, sessions)}
		sessions++
		day.ID = uuid.New()
		insertRow(t, &day)
		exercise := models.Exercise{ExerciseDayID: day.ID, Enabled: true, IsOn: true, HevyWorkoutID: hevyWorkoutID}
		exercise.ID = uuid.New()
		insertRow(t, &exercise)
		return exercise.ID
	}
	aliceHevy := newSession(alice.ID, strPtr("workout-a"))
	aliceHevy2 := newSession(alice.ID, strPtr("workout-a2"))
	bobHevy := newSession(bob.ID, strPtr("workout-b"))
	aliceManual := newSession(alice.ID, nil)

	padel := models.Action{Enabled: true, Name: "Padel", NorwegianName: "Padel", Type: "timing", Category: models.ActionCategorySport}
	padel.ID = uuid.New()
	insertRow(t, &padel)

	newOperation := func(exerciseID uuid.UUID, note string, operationType string) uuid.UUID {
		operation := models.Operation{ExerciseID: exerciseID, Enabled: true, Type: operationType, WeightUnit: "kg", DistanceUnit: "km", Note: strPtr(note)}
		operation.ID = uuid.New()
		insertRow(t, &operation)
		return operation.ID
	}
	aliceFlow := newOperation(aliceHevy, "Kettlebell Flow", "lifting")
	aliceFlowAgain := newOperation(aliceHevy2, " kettlebell flow ", "lifting")
	bobFlow := newOperation(bobHevy, "Kettlebell Flow", "timing")
	alicePadel := newOperation(aliceHevy, "padel", "timing")
	placeholder := newOperation(aliceHevy, "Custom exercise", "lifting")
	manual := newOperation(aliceManual, "Kettlebell Flow", "lifting")

	backfillHevyCustomActions()

	aliceAction := loadOperation(t, aliceFlow)
	if aliceAction.ActionID == nil || aliceAction.Note != nil {
		t.Fatalf("alice's custom exercise = action %v note %v, want an action and no note", aliceAction.ActionID, deref(aliceAction.Note))
	}
	private := loadAction(t, *aliceAction.ActionID)
	if private.UserID == nil || *private.UserID != alice.ID || private.Name != "Kettlebell Flow" || private.Type != "lifting" || private.Category != models.ActionCategoryStrength {
		t.Errorf("alice's private action = %+v, want hers, named Kettlebell Flow, lifting/strength", private)
	}
	if again := loadOperation(t, aliceFlowAgain); again.ActionID == nil || *again.ActionID != private.ID {
		t.Errorf("the same title in another session got action %v, want %s", again.ActionID, private.ID)
	}
	bobOperation := loadOperation(t, bobFlow)
	if bobOperation.ActionID == nil || *bobOperation.ActionID == private.ID {
		t.Fatalf("bob's custom exercise got action %v, want his own", bobOperation.ActionID)
	}
	if bobAction := loadAction(t, *bobOperation.ActionID); bobAction.UserID == nil || *bobAction.UserID != bob.ID || bobAction.Type != "timing" {
		t.Errorf("bob's private action = %+v, want his, timing", bobAction)
	}
	if padelOperation := loadOperation(t, alicePadel); padelOperation.ActionID == nil || *padelOperation.ActionID != padel.ID {
		t.Errorf("a title matching a catalog action got %v, want Padel", padelOperation.ActionID)
	}
	if untouched := loadOperation(t, placeholder); untouched.ActionID != nil || deref(untouched.Note) != "Custom exercise" {
		t.Errorf("the placeholder title was backfilled: %v/%v", untouched.ActionID, deref(untouched.Note))
	}
	if untouched := loadOperation(t, manual); untouched.ActionID != nil {
		t.Errorf("a non-Hevy activity was backfilled: %v", untouched.ActionID)
	}

	// Self-limiting: a second run creates nothing.
	var before, after int64
	Instance.Model(&models.Action{}).Count(&before)
	backfillHevyCustomActions()
	Instance.Model(&models.Action{}).Count(&after)
	if before != after {
		t.Errorf("second run created %d actions", after-before)
	}
}

func TestActionVisibility(t *testing.T) {
	newTestDB(t)
	owner := makeTestUser(t, "owner-visibility@test.dev", nil)
	other := makeTestUser(t, "other-visibility@test.dev", nil)

	global := models.Action{Enabled: true, Name: "Run", NorwegianName: "Løp", Type: "moving", StravaName: "Run", Category: models.ActionCategoryCardio}
	global.ID = uuid.New()
	insertRow(t, &global)
	templateID := "tmpl-private"
	private := models.Action{Enabled: true, Name: "Secret Run", NorwegianName: "Hemmelig løp", Type: "moving", StravaName: "SecretRun", HevyTemplateID: &templateID, Category: models.ActionCategoryCardio, UserID: &owner.ID}
	private.ID = uuid.New()
	insertRow(t, &private)
	shadow := models.Action{Enabled: true, Name: "Run", Type: "moving", Category: models.ActionCategoryCardio, UserID: &owner.ID}
	shadow.ID = uuid.New()
	insertRow(t, &shadow)

	// Catalog lookups see global actions only.
	if globals, _ := GetGlobalEnabledActions(); len(globals) != 1 || globals[0].ID != global.ID {
		t.Errorf("GetGlobalEnabledActions = %v, want only the catalog action", globals)
	}
	if action, _ := GetActionByStravaName("SecretRun"); action != nil {
		t.Error("a private action matched a Strava sport lookup")
	}
	if action, _ := GetActionByHevyTemplateID(templateID); action != nil {
		t.Error("a private action matched a catalog Hevy template lookup")
	}
	if action, _ := GetEnabledActionByName("Run"); action == nil || action.ID != global.ID {
		t.Errorf("GetEnabledActionByName(Run) = %v, want the catalog action despite a private namesake", action)
	}
	if types, _ := GetActivityTypeActions(); len(types) != 1 {
		t.Errorf("GetActivityTypeActions returned %d actions, want only the catalog one", len(types))
	}

	// Visible lookups add the user's own.
	if visible, _ := GetEnabledActionsVisibleToUser(owner.ID); len(visible) != 3 {
		t.Errorf("owner sees %d actions, want 3", len(visible))
	}
	if visible, _ := GetEnabledActionsVisibleToUser(other.ID); len(visible) != 1 {
		t.Errorf("other user sees %d actions, want 1", len(visible))
	}
	if _, err := GetVisibleActionByID(private.ID, owner.ID); err != nil {
		t.Errorf("owner can't see their action: %v", err)
	}
	if _, err := GetVisibleActionByID(private.ID, other.ID); err == nil {
		t.Error("another user sees a private action by id")
	}
	if action, err := GetVisibleActionByName("run", owner.ID); err != nil || action.ID != shadow.ID {
		t.Errorf("owner's \"run\" = %v (%v), want their own action first", action.ID, err)
	}
	if action, err := GetVisibleActionByName("RUN", other.ID); err != nil || action.ID != global.ID {
		t.Errorf("other's \"RUN\" = %v (%v), want the catalog action", action.ID, err)
	}
	if action, _ := GetPrivateActionByHevyTemplateID(other.ID, templateID); action != nil {
		t.Error("a private Hevy template matched for another user")
	}
	if taken, _ := ActionNameTakenForUser(other.ID, []string{"hemmelig løp"}); taken {
		t.Error("another user's private name counts as taken")
	}
	if taken, _ := ActionNameTakenForUser(owner.ID, []string{"", "HEMMELIG LØP"}); !taken {
		t.Error("the owner's own Norwegian name is not taken")
	}
}

func TestOperationPositions(t *testing.T) {
	newTestDB(t)
	user := makeTestUser(t, "positions@test.dev", nil)
	day := models.ExerciseDay{UserID: &user.ID, Enabled: true, Date: time.Now()}
	day.ID = uuid.New()
	insertRow(t, &day)
	exercise := models.Exercise{ExerciseDayID: day.ID, Enabled: true, IsOn: true}
	exercise.ID = uuid.New()
	insertRow(t, &exercise)

	if next, err := GetNextOperationPosition(exercise.ID); err != nil || next != 0 {
		t.Fatalf("first position = %d (%v), want 0", next, err)
	}
	ids := []uuid.UUID{}
	for i := 0; i < 3; i++ {
		operation := models.Operation{ExerciseID: exercise.ID, Enabled: true, Type: "lifting", WeightUnit: "kg", DistanceUnit: "km", Position: i * 5}
		operation.ID = uuid.New()
		insertRow(t, &operation)
		ids = append(ids, operation.ID)
	}
	if next, _ := GetNextOperationPosition(exercise.ID); next != 11 {
		t.Errorf("next position = %d, want 11", next)
	}
	if err := SetOperationPositions(exercise.ID, []uuid.UUID{ids[2], ids[0], ids[1]}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[uuid.UUID]int{ids[2]: 0, ids[0]: 1, ids[1]: 2} {
		if got := loadOperation(t, id).Position; got != want {
			t.Errorf("position of %s = %d, want %d", id, got, want)
		}
	}

	if next, err := GetNextOperationSetPosition(ids[0]); err != nil || next != 0 {
		t.Fatalf("first set position = %d (%v), want 0", next, err)
	}
	setIDs := []uuid.UUID{}
	for i := 0; i < 2; i++ {
		set := models.OperationSet{OperationID: ids[0], Enabled: true, Position: i}
		set.ID = uuid.New()
		insertRow(t, &set)
		setIDs = append(setIDs, set.ID)
	}
	if next, _ := GetNextOperationSetPosition(ids[0]); next != 2 {
		t.Errorf("next set position = %d, want 2", next)
	}
	if err := SetOperationSetPositions(ids[0], []uuid.UUID{setIDs[1], setIDs[0]}); err != nil {
		t.Fatal(err)
	}
	var reordered models.OperationSet
	Instance.Where("operation_sets.id = ?", setIDs[1]).First(&reordered)
	if reordered.Position != 0 {
		t.Errorf("reordered set position = %d, want 0", reordered.Position)
	}
}

func TestBackfillActionGearTypes(t *testing.T) {
	newTestDB(t)

	newAction := func(name string, stravaName string, gearType string) uuid.UUID {
		action := models.Action{Enabled: true, Name: name, Type: "moving", StravaName: stravaName, GearType: gearType}
		action.ID = uuid.New()
		insertRow(t, &action)
		return action.ID
	}
	run := newAction("Run", "Run", "")
	gravel := newAction("Gravel", "GravelRide", "")
	hike := newAction("Hike", "hike", "")
	padel := newAction("Padel", "Padel", "")
	custom := newAction("Garage Loop", "", "")
	kept := newAction("Spin Ride", "Ride", models.GearTypeOther)

	backfillActionGearTypes()
	backfillActionGearTypes() // idempotent

	tests := []struct {
		name string
		id   uuid.UUID
		want string
	}{
		{"run is done in shoes", run, models.GearTypeShoe},
		{"gravel ride is done on a bike", gravel, models.GearTypeBike},
		{"strava names match case-insensitively", hike, models.GearTypeShoe},
		{"padel carries no gear type", padel, ""},
		{"actions without a strava name stay empty", custom, ""},
		{"a set gear type is never overwritten", kept, models.GearTypeOther},
	}
	for _, tc := range tests {
		if got := loadAction(t, tc.id).GearType; got != tc.want {
			t.Errorf("%s: gear type %q, want %q", tc.name, got, tc.want)
		}
	}
}
