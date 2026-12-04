package database

import (
	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func GetGearForUser(userID uuid.UUID) (gear []models.Gear, err error) {
	gear = []models.Gear{}
	err = nil

	record := Instance.Where("gear.enabled = ?", true).
		Where("gear.user_id = ?", userID).
		Order("gear.retired asc, gear.name asc").
		Find(&gear)

	if record.Error != nil {
		return gear, record.Error
	}

	return
}

func GetGearByIDAndUserID(gearID uuid.UUID, userID uuid.UUID) (gear *models.Gear, err error) {
	gear = nil
	err = nil

	found := models.Gear{}
	record := Instance.Where("gear.enabled = ?", true).
		Where("gear.id = ?", gearID).
		Where("gear.user_id = ?", userID).
		Find(&found)

	if record.Error != nil {
		return nil, record.Error
	} else if record.RowsAffected == 0 {
		return nil, nil
	}

	return &found, nil
}

// GetGearByID fetches a gear row by id without user scoping — used when
// flattening an operation that already belongs to the requesting user.
func GetGearByID(gearID uuid.UUID) (gear *models.Gear, err error) {
	gear = nil
	err = nil

	found := models.Gear{}
	record := Instance.Where("gear.id = ?", gearID).
		Find(&found)

	if record.Error != nil {
		return nil, record.Error
	} else if record.RowsAffected == 0 {
		return nil, nil
	}

	return &found, nil
}

func GetGearByStravaGearIDAndUserID(stravaGearID string, userID uuid.UUID) (gear *models.Gear, err error) {
	gear = nil
	err = nil

	found := models.Gear{}
	record := Instance.Where("gear.enabled = ?", true).
		Where("gear.user_id = ?", userID).
		Where("gear.strava_gear_id = ?", stravaGearID).
		Find(&found)

	if record.Error != nil {
		return nil, record.Error
	} else if record.RowsAffected == 0 {
		return nil, nil
	}

	return &found, nil
}

func CreateGearInDB(gear models.Gear) (models.Gear, error) {
	record := Instance.Create(&gear)
	if record.Error != nil {
		return gear, record.Error
	}
	return gear, nil
}

func UpdateGearInDB(gear models.Gear) (models.Gear, error) {
	record := Instance.Save(&gear)
	if record.Error != nil {
		return gear, record.Error
	}
	return gear, nil
}

// Primary gear is per type: a user has at most one primary shoe, one primary bike and one
// primary "other" (see docs/gear.md). Retired gear is never primary. The rules live here, in
// the write helpers, so every path (the API, the Strava import) keeps them.

// UnsetPrimaryGearForUserAndType clears the is_primary flag on every gear of one type
// belonging to a user except exceptID, so a single gear can be that type's primary.
func UnsetPrimaryGearForUserAndType(userID uuid.UUID, gearType string, exceptID uuid.UUID) error {
	return unsetPrimaryGear(Instance, userID, gearType, exceptID)
}

func unsetPrimaryGear(db *gorm.DB, userID uuid.UUID, gearType string, exceptID uuid.UUID) error {
	record := db.Model(&models.Gear{}).
		Where("gear.user_id = ?", userID).
		Where("gear.type = ?", gearType).
		Where("gear.id != ?", exceptID).
		Update("is_primary", false)
	return record.Error
}

// GetPrimaryGearForUserAndType returns the user's primary gear of one type, or nil when
// there is none. Only enabled, non-retired gear counts.
func GetPrimaryGearForUserAndType(userID uuid.UUID, gearType string) (*models.Gear, error) {
	return getPrimaryGear(Instance, userID, gearType)
}

func getPrimaryGear(db *gorm.DB, userID uuid.UUID, gearType string) (*models.Gear, error) {
	found := []models.Gear{}
	record := db.Where("gear.enabled = ?", true).
		Where("gear.user_id = ?", userID).
		Where("gear.type = ?", gearType).
		Where("gear.retired = ?", false).
		Where("gear.is_primary = ?", true).
		Order("gear.updated_at desc").
		Limit(1).
		Find(&found)
	if record.Error != nil {
		return nil, record.Error
	} else if len(found) == 0 {
		return nil, nil
	}
	return &found[0], nil
}

// CreateGearWithPrimary inserts gear and applies the primary rules in one transaction:
// retired gear is never primary; the first active gear of a type becomes that type's
// primary; and gear created as primary demotes the type's previous primary.
func CreateGearWithPrimary(gear models.Gear) (models.Gear, error) {
	err := Instance.Transaction(func(tx *gorm.DB) error {
		if gear.Retired {
			gear.IsPrimary = false
		} else if !gear.IsPrimary {
			current, err := getPrimaryGear(tx, gear.UserID, gear.Type)
			if err != nil {
				return err
			}
			gear.IsPrimary = current == nil
		}
		if err := tx.Create(&gear).Error; err != nil {
			return err
		}
		if gear.IsPrimary {
			return unsetPrimaryGear(tx, gear.UserID, gear.Type, gear.ID)
		}
		return nil
	})
	return gear, err
}

// SaveGearWithPrimary saves gear and, when it is primary, demotes the user's other primary
// gear of the same type, in one transaction. Retired gear is saved as not primary. Unlike
// creation it never promotes: un-marking a type's only primary is honoured.
func SaveGearWithPrimary(gear models.Gear) (models.Gear, error) {
	if gear.Retired {
		gear.IsPrimary = false
	}
	err := Instance.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&gear).Error; err != nil {
			return err
		}
		if gear.IsPrimary {
			return unsetPrimaryGear(tx, gear.UserID, gear.Type, gear.ID)
		}
		return nil
	})
	return gear, err
}

// GetGearUsageTotalsForUser returns each gear's total logged distance (km) and time
// (seconds), summed from the operation sets of the operations linked to it. Usage is not
// stored on the gear — this is the single source of truth (see docs/gear.md). Time sums
// the sets' recorded time, the same source as the /exercises feed's duration.
func GetGearUsageTotalsForUser(userID uuid.UUID) (map[uuid.UUID]models.GearUsage, error) {
	type gearUsageRow struct {
		GearID          uuid.UUID
		Distance        float64
		DurationSeconds models.Seconds
	}

	rows := []gearUsageRow{}
	record := Instance.Model(&models.OperationSet{}).
		Select("operations.gear_id as gear_id, COALESCE(SUM(operation_sets.distance), 0) as distance, "+
			"COALESCE(SUM(operation_sets.time), 0) as duration_seconds").
		Joins("JOIN operations on operation_sets.operation_id = operations.id").
		Joins("JOIN exercises on operations.exercise_id = exercises.id").
		Joins("JOIN exercise_days on exercises.exercise_day_id = exercise_days.id").
		Where("operation_sets.enabled = ?", true).
		Where("operations.enabled = ?", true).
		Where("exercises.enabled = ?", true).
		Where("exercise_days.enabled = ?", true).
		Where("exercise_days.user_id = ?", userID).
		Where("operations.gear_id IS NOT NULL").
		Group("operations.gear_id").
		Scan(&rows)

	if record.Error != nil {
		return nil, record.Error
	}

	totals := map[uuid.UUID]models.GearUsage{}
	for _, row := range rows {
		totals[row.GearID] = models.GearUsage{Distance: row.Distance, DurationSeconds: row.DurationSeconds}
	}

	return totals, nil
}
