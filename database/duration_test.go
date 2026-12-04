package database

import (
	"testing"

	"github.com/aunefyren/treningheten/models"
	"github.com/google/uuid"
)

// models.Seconds maps to the same BIGINT column as the int64 it replaced: a value written
// through GORM reads back unchanged, and NULL stays nil.
func TestSecondsRoundTripsThroughGORM(t *testing.T) {
	newTestDB(t)

	withTime := models.OperationSet{Enabled: true, OperationID: uuid.New(), Time: models.SecondsPtr(5400), MovingTime: models.SecondsPtr(5000)}
	withoutTime := models.OperationSet{Enabled: true, OperationID: uuid.New()}
	seedOperationSet(t, withTime)
	seedOperationSet(t, withoutTime)

	sets := []models.OperationSet{}
	if err := Instance.Where("operation_sets.operation_id = ?", withTime.OperationID).Find(&sets).Error; err != nil {
		t.Fatal(err)
	}
	if len(sets) != 1 || sets[0].Time == nil || *sets[0].Time != 5400 || sets[0].MovingTime == nil || *sets[0].MovingTime != 5000 {
		t.Fatalf("round trip = %+v, want time 5400 and moving time 5000", sets)
	}

	sets = nil
	if err := Instance.Where("operation_sets.operation_id = ?", withoutTime.OperationID).Find(&sets).Error; err != nil {
		t.Fatal(err)
	}
	if len(sets) != 1 || sets[0].Time != nil || sets[0].MovingTime != nil {
		t.Fatalf("NULL round trip = %+v, want nil times", sets)
	}
}
