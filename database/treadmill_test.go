package database

import (
	"slices"
	"testing"

	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

// TestRetireTreadmillAction: activities on the retired Treadmill type become a Run tagged
// treadmill (keeping their other tags), a stream-bearing one gets running best efforts from the
// stream backfill that follows, legacy treadmill-equipment activities get the tag, the type is
// disabled, and a second run changes nothing.
func TestRetireTreadmillAction(t *testing.T) {
	newTestDB(t)
	user := makeTestUser(t, "treadmill@test.dev", nil)
	runID := seedRunAction(t)

	templateID := models.HevyTreadmillTemplateID
	treadmill := models.Action{Name: "Treadmill", Type: "moving", Enabled: true, HevyTemplateID: &templateID}
	treadmill.ID = uuid.New()
	insertRow(t, &treadmill)

	// A Strava treadmill run the user had moved to the Treadmill type: no GPS, 50 minutes at
	// 2.94 m/s, recorded as 10 km. Already processed at the current stream version.
	withStream := seedStreamOperation(t, user.ID, &treadmill.ID, treadmillStreams(3000, 2.94))
	distance := 10.0
	if err := Instance.Model(&models.OperationSet{}).Where("operation_id = ?", withStream).Update("distance", &distance).Error; err != nil {
		t.Fatal(err)
	}
	if err := Instance.Model(&models.Operation{}).Where("id = ?", withStream).Update("stream_derived_version", models.StreamDerivedVersion).Error; err != nil {
		t.Fatal(err)
	}

	// A manual treadmill session with a tag of its own, and an old one with the legacy
	// per-activity equipment.
	manual := seedStreamOperation(t, user.ID, &treadmill.ID, models.StravaActivityStreams{})
	if err := Instance.Model(&models.Operation{}).Where("id = ?", manual).Updates(map[string]interface{}{"tags": models.TagList{models.TagRecovery}, "type": "lifting"}).Error; err != nil {
		t.Fatal(err)
	}
	legacy := seedStreamOperation(t, user.ID, &runID, models.StravaActivityStreams{})
	if err := Instance.Model(&models.Operation{}).Where("id = ?", legacy).Update("equipment", "treadmill").Error; err != nil {
		t.Fatal(err)
	}

	retireTreadmillAction()
	backfillStreamDerivedData()

	for name, id := range map[string]uuid.UUID{"with stream": withStream, "manual": manual, "legacy equipment": legacy} {
		op := loadOperation(t, id)
		if op.ActionID == nil || *op.ActionID != runID || op.Type != "moving" {
			t.Errorf("%s: action %v type %q, want Run (moving)", name, op.ActionID, op.Type)
		}
		if !slices.Contains(op.Tags, models.TagTreadmill) {
			t.Errorf("%s: tags %v, want treadmill", name, op.Tags)
		}
	}
	if tags := loadOperation(t, manual).Tags; !slices.Contains(tags, models.TagRecovery) || len(tags) != 2 {
		t.Errorf("manual tags = %v, want recovery kept plus treadmill", tags)
	}
	if equipment := loadOperation(t, legacy).Equipment; equipment == nil || *equipment != "treadmill" {
		t.Errorf("legacy equipment = %v, want kept", equipment)
	}

	var retired models.Action
	if err := Instance.Where("id = ?", treadmill.ID).First(&retired).Error; err != nil || retired.Enabled {
		t.Errorf("Treadmill type enabled = %v (%v), want disabled", retired.Enabled, err)
	}

	efforts, err := GetBestEffortRowsForUser(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	fiveK := 0
	for _, effort := range efforts {
		if effort.OperationID == withStream && effort.DistanceM == 5000 {
			fiveK = int(effort.ElapsedSeconds)
		}
	}
	if fiveK < 1499 || fiveK > 1501 {
		t.Errorf("5 km effort = %d s, want ~1500 (a Run, calibrated to 10 km)", fiveK)
	}

	// Self-limiting: a second run finds nothing to move or tag.
	before := loadOperation(t, manual).Tags
	retireTreadmillAction()
	if after := loadOperation(t, manual).Tags; len(after) != len(before) {
		t.Errorf("second run changed tags: %v → %v", before, after)
	}
}

// TestSeedHevyActionsSkipsTreadmill: the retired Treadmill template is never seeded.
func TestSeedHevyActionsSkipsTreadmill(t *testing.T) {
	newTestDB(t)
	SeedActions()
	SeedHevyActions()
	var count int64
	Instance.Model(&models.Action{}).Where("actions.hevy_template_id = ?", models.HevyTreadmillTemplateID).Count(&count)
	if count != 0 {
		t.Errorf("%d Treadmill actions seeded, want none", count)
	}
}
