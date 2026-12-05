package database

import (
	"slices"
	"testing"

	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

// GetUsedTagsForUser merges the tags of the user's visible activities in vocabulary order,
// optionally for one type, leaving out disabled activities and other users.
func TestGetUsedTagsForUser(t *testing.T) {
	newTestDB(t)
	user := makeTestUser(t, "used-tags@test.dev", nil)
	other := makeTestUser(t, "other-tags@test.dev", nil)
	runID := seedRunAction(t)
	rideID := uuid.New()
	insertRow(t, &models.Action{GormModel: models.GormModel{ID: rideID}, Name: "Ride", StravaName: "Ride", Type: "moving", Enabled: true})

	tag := func(id uuid.UUID, tags models.TagList) {
		t.Helper()
		if err := Instance.Model(&models.Operation{}).Where("operations.id = ?", id).Update("tags", tags).Error; err != nil {
			t.Fatal(err)
		}
	}
	tag(seedStreamOperation(t, user.ID, &runID, models.StravaActivityStreams{}), models.TagList{models.TagTrail, models.TagRace})
	tag(seedStreamOperation(t, user.ID, &runID, models.StravaActivityStreams{}), models.TagList{models.TagTreadmill})
	tag(seedStreamOperation(t, user.ID, &rideID, models.StravaActivityStreams{}), models.TagList{models.TagCommute})
	seedStreamOperation(t, user.ID, &runID, models.StravaActivityStreams{}) // untagged
	disabled := seedStreamOperation(t, user.ID, &runID, models.StravaActivityStreams{})
	tag(disabled, models.TagList{models.TagWithKid})
	if err := Instance.Model(&models.Operation{}).Where("operations.id = ?", disabled).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	tag(seedStreamOperation(t, other.ID, &runID, models.StravaActivityStreams{}), models.TagList{models.TagWithPet})

	all, err := GetUsedTagsForUser(user.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{models.TagRace, models.TagCommute, models.TagTreadmill, models.TagTrail}; !slices.Equal(all, want) {
		t.Errorf("all tags = %v, want %v", all, want)
	}
	runs, _ := GetUsedTagsForUser(user.ID, &runID)
	if want := []string{models.TagRace, models.TagTreadmill, models.TagTrail}; !slices.Equal(runs, want) {
		t.Errorf("Run tags = %v, want %v", runs, want)
	}
	none, _ := GetUsedTagsForUser(uuid.New(), nil)
	if none == nil || len(none) != 0 {
		t.Errorf("tags for an unknown user = %#v, want an empty list", none)
	}
}

// The tag pattern keeps a slug from matching inside another ("run" in "long-run").
func TestTagPatternMatchesWholeSlugs(t *testing.T) {
	newTestDB(t)
	user := makeTestUser(t, "pattern@test.dev", nil)
	runID := seedRunAction(t)
	long := seedStreamOperation(t, user.ID, &runID, models.StravaActivityStreams{})
	if err := Instance.Model(&models.Operation{}).Where("operations.id = ?", long).Update("tags", models.TagList{models.TagLongRun}).Error; err != nil {
		t.Fatal(err)
	}

	var count int64
	whereTag(Instance.Table("operations AS o"), "o.tags", "run").Count(&count)
	if count != 0 {
		t.Errorf(`"run" matched %d long-run rows`, count)
	}
	whereTag(Instance.Table("operations AS o"), "o.tags", models.TagLongRun).Count(&count)
	if count != 1 {
		t.Errorf("long-run matched %d rows, want 1", count)
	}
	whereTag(Instance.Table("operations AS o"), "o.tags", "").Count(&count)
	if count != 1 {
		t.Errorf("no tag matched %d rows, want every row", count)
	}
}
