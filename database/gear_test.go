package database

import (
	"testing"
	"time"

	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

// seedExerciseWithID inserts an exercise under a day and returns its ID.
func seedExerciseWithID(t *testing.T, dayID uuid.UUID) uuid.UUID {
	t.Helper()
	exercise := models.Exercise{Enabled: true, IsOn: true, ExerciseDayID: dayID}
	exercise.ID = uuid.New()
	if err := Instance.Omit("ExerciseDay").Create(&exercise).Error; err != nil {
		t.Fatalf("failed to seed exercise: %v", err)
	}
	return exercise.ID
}

// seedOperationWithGear inserts an operation (optionally linked to gear) and returns its ID.
func seedOperationWithGear(t *testing.T, exerciseID uuid.UUID, gearID *uuid.UUID) uuid.UUID {
	t.Helper()
	operation := models.Operation{Enabled: true, ExerciseID: exerciseID, GearID: gearID, Type: "running"}
	operation.ID = uuid.New()
	if err := Instance.Omit("Exercise", "Action", "Gear").Create(&operation).Error; err != nil {
		t.Fatalf("failed to seed operation: %v", err)
	}
	return operation.ID
}

// seedOperationSetWithDistance inserts an operation set carrying a distance (km).
func seedOperationSetWithDistance(t *testing.T, operationID uuid.UUID, distance float64) {
	t.Helper()
	d := distance
	seedOperationSet(t, models.OperationSet{Enabled: true, OperationID: operationID, Distance: &d})
}

// seedOperationSetWithTime inserts an operation set carrying only a time (seconds), like a
// padel session: hours of use and no distance.
func seedOperationSetWithTime(t *testing.T, operationID uuid.UUID, seconds int64) {
	t.Helper()
	s := models.Seconds(seconds)
	seedOperationSet(t, models.OperationSet{Enabled: true, OperationID: operationID, Time: &s})
}

func seedOperationSet(t *testing.T, set models.OperationSet) {
	t.Helper()
	set.ID = uuid.New()
	if err := Instance.Omit("Operation").Create(&set).Error; err != nil {
		t.Fatalf("failed to seed operation set: %v", err)
	}
}

func TestGetGearUsageTotalsForUser(t *testing.T) {
	newTestDB(t)
	user := makeTestUser(t, "gear@example.com", nil)

	shoe, err := CreateGearInDB(models.Gear{GormModel: models.GormModel{ID: uuid.New()}, Enabled: true, UserID: user.ID, Name: "Pegasus", Type: "shoe"})
	if err != nil {
		t.Fatalf("failed to create shoe gear: %v", err)
	}
	bike, err := CreateGearInDB(models.Gear{GormModel: models.GormModel{ID: uuid.New()}, Enabled: true, UserID: user.ID, Name: "Roadie", Type: "bike"})
	if err != nil {
		t.Fatalf("failed to create bike gear: %v", err)
	}
	unused, err := CreateGearInDB(models.Gear{GormModel: models.GormModel{ID: uuid.New()}, Enabled: true, UserID: user.ID, Name: "Spare", Type: "shoe"})
	if err != nil {
		t.Fatalf("failed to create unused gear: %v", err)
	}

	dayID := seedDay(t, user.ID, time.Now(), true)
	exerciseID := seedExerciseWithID(t, dayID)

	// Shoe: two operations summing to 8.0 km.
	op1 := seedOperationWithGear(t, exerciseID, &shoe.ID)
	seedOperationSetWithDistance(t, op1, 5.0)
	op2 := seedOperationWithGear(t, exerciseID, &shoe.ID)
	seedOperationSetWithDistance(t, op2, 3.0)

	// Bike: one operation with two sets summing to 12.5 km.
	op3 := seedOperationWithGear(t, exerciseID, &bike.ID)
	seedOperationSetWithDistance(t, op3, 10.0)
	seedOperationSetWithDistance(t, op3, 2.5)

	// An operation with no gear must not be counted toward any gear.
	op4 := seedOperationWithGear(t, exerciseID, nil)
	seedOperationSetWithDistance(t, op4, 4.0)

	// Time: the shoe also played padel for 90 minutes (no distance), on top of a set that
	// has both; the bike has no time recorded.
	op5 := seedOperationWithGear(t, exerciseID, &shoe.ID)
	seedOperationSetWithTime(t, op5, 5400)
	seedOperationSetWithTime(t, op1, 1800)

	totals, err := GetGearUsageTotalsForUser(user.ID)
	if err != nil {
		t.Fatalf("GetGearUsageTotalsForUser returned error: %v", err)
	}

	if got := totals[shoe.ID]; got.Distance != 8.0 || got.DurationSeconds != 7200 {
		t.Errorf("shoe usage: got %+v, want 8.0 km / 7200 s", got)
	}
	if got := totals[bike.ID]; got.Distance != 12.5 || got.DurationSeconds != 0 {
		t.Errorf("bike usage: got %+v, want 12.5 km / 0 s", got)
	}
	if _, ok := totals[unused.ID]; ok {
		t.Errorf("unused gear should not appear in totals, got %v", totals[unused.ID])
	}
}

func TestGetGearByStravaGearIDAndUserID(t *testing.T) {
	newTestDB(t)
	user := makeTestUser(t, "stravagear@example.com", nil)

	stravaID := "g12345"
	_, err := CreateGearInDB(models.Gear{GormModel: models.GormModel{ID: uuid.New()}, Enabled: true, UserID: user.ID, Name: "Synced", Type: "shoe", StravaGearID: &stravaID})
	if err != nil {
		t.Fatalf("failed to create strava gear: %v", err)
	}

	found, err := GetGearByStravaGearIDAndUserID(stravaID, user.ID)
	if err != nil {
		t.Fatalf("lookup returned error: %v", err)
	}
	if found == nil {
		t.Fatalf("expected to find gear by strava id, got nil")
	}

	missing, err := GetGearByStravaGearIDAndUserID("b99999", user.ID)
	if err != nil {
		t.Fatalf("lookup returned error: %v", err)
	}
	if missing != nil {
		t.Errorf("expected nil for unknown strava gear id, got %v", missing)
	}
}

func TestUnsetPrimaryGearForUserAndType(t *testing.T) {
	newTestDB(t)
	user := makeTestUser(t, "primarygear@example.com", nil)

	newGear := func(name string, gearType string) models.Gear {
		gear, err := CreateGearInDB(models.Gear{GormModel: models.GormModel{ID: uuid.New()}, Enabled: true, UserID: user.ID, Name: name, Type: gearType, IsPrimary: true})
		if err != nil {
			t.Fatalf("failed to create %s: %v", name, err)
		}
		return gear
	}
	old := newGear("Old", "shoe")
	newPrimary := newGear("New", "shoe")
	bike := newGear("Bike", "bike")

	if err := UnsetPrimaryGearForUserAndType(user.ID, "shoe", newPrimary.ID); err != nil {
		t.Fatalf("UnsetPrimaryGearForUserAndType returned error: %v", err)
	}

	want := map[uuid.UUID]bool{old.ID: false, newPrimary.ID: true, bike.ID: true}
	for id, wantPrimary := range want {
		reloaded, err := GetGearByIDAndUserID(id, user.ID)
		if err != nil || reloaded == nil {
			t.Fatalf("failed to reload gear: %v", err)
		}
		if reloaded.IsPrimary != wantPrimary {
			t.Errorf("%s: primary %v, want %v (only the same type is demoted)", reloaded.Name, reloaded.IsPrimary, wantPrimary)
		}
	}
}

func TestCreateGearWithPrimary(t *testing.T) {
	newTestDB(t)
	user := makeTestUser(t, "createprimary@example.com", nil)

	create := func(name string, gearType string, primary bool, retired bool) models.Gear {
		gear, err := CreateGearWithPrimary(models.Gear{GormModel: models.GormModel{ID: uuid.New()}, Enabled: true, UserID: user.ID, Name: name, Type: gearType, IsPrimary: primary, Retired: retired})
		if err != nil {
			t.Fatalf("failed to create %s: %v", name, err)
		}
		return gear
	}
	reload := func(id uuid.UUID) models.Gear {
		gear, err := GetGearByIDAndUserID(id, user.ID)
		if err != nil || gear == nil {
			t.Fatalf("failed to reload gear: %v", err)
		}
		return *gear
	}

	oldShoe := create("Retired shoe", "shoe", true, true)
	if oldShoe.IsPrimary {
		t.Errorf("retired gear must not become primary")
	}
	firstShoe := create("First shoe", "shoe", false, false)
	if !firstShoe.IsPrimary {
		t.Errorf("the first active shoe should become the primary shoe")
	}
	secondShoe := create("Second shoe", "shoe", false, false)
	if secondShoe.IsPrimary {
		t.Errorf("a second shoe should not take over the primary")
	}
	firstBike := create("First bike", "bike", false, false)
	if !firstBike.IsPrimary {
		t.Errorf("the first bike is primary for bikes, independent of shoes")
	}
	newShoe := create("New shoe", "shoe", true, false)
	if !newShoe.IsPrimary || reload(firstShoe.ID).IsPrimary {
		t.Errorf("a shoe created as primary should demote the previous primary shoe")
	}
	if !reload(firstBike.ID).IsPrimary {
		t.Errorf("a new primary shoe must not demote the primary bike")
	}

	primary, err := GetPrimaryGearForUserAndType(user.ID, "shoe")
	if err != nil || primary == nil || primary.ID != newShoe.ID {
		t.Errorf("GetPrimaryGearForUserAndType: got %v (err %v), want the new shoe", primary, err)
	}
	if none, err := GetPrimaryGearForUserAndType(user.ID, "other"); err != nil || none != nil {
		t.Errorf("no primary 'other' gear expected, got %v (err %v)", none, err)
	}
}

func TestSaveGearWithPrimary(t *testing.T) {
	newTestDB(t)
	user := makeTestUser(t, "saveprimary@example.com", nil)

	shoe, _ := CreateGearWithPrimary(models.Gear{GormModel: models.GormModel{ID: uuid.New()}, Enabled: true, UserID: user.ID, Name: "Shoe", Type: "shoe"})
	bike, _ := CreateGearWithPrimary(models.Gear{GormModel: models.GormModel{ID: uuid.New()}, Enabled: true, UserID: user.ID, Name: "Bike", Type: "bike"})

	// Changing a primary bike's type to shoe makes it the primary shoe, demoting the old one.
	bike.Type = "shoe"
	if _, err := SaveGearWithPrimary(bike); err != nil {
		t.Fatalf("save: %v", err)
	}
	if reloaded, _ := GetGearByIDAndUserID(shoe.ID, user.ID); reloaded.IsPrimary {
		t.Errorf("the old primary shoe should be demoted after the type change")
	}

	// Retiring clears the flag.
	bike.Retired = true
	saved, err := SaveGearWithPrimary(bike)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if saved.IsPrimary {
		t.Errorf("retired gear must not stay primary")
	}

	// Un-marking is honoured: saving never promotes.
	shoe.IsPrimary = false
	if saved, _ := SaveGearWithPrimary(shoe); saved.IsPrimary {
		t.Errorf("saving should not promote gear to primary")
	}
}
