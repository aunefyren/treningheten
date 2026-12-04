package database

import (
	"errors"
	"strconv"
	"strings"

	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Get all exercise for exercise-day
func GetOperationsByExerciseID(exerciseID uuid.UUID) ([]models.Operation, error) {
	var operations []models.Operation

	exerciseRecord := Instance.Where("operations.enabled = ?", true).Where("operations.exercise_id = ?", exerciseID).Find(&operations)
	if exerciseRecord.Error != nil {
		return []models.Operation{}, exerciseRecord.Error
	}

	return operations, nil
}

func GetOperationSetsByOperationID(operationID uuid.UUID) (operationSets []models.OperationSet, err error) {
	operationSets = []models.OperationSet{}
	err = nil

	record := Instance.Where("operation_sets.enabled = ?", true).Where("operation_sets.operation_id = ?", operationID).Find(&operationSets)
	if record.Error != nil {
		return operationSets, record.Error
	}

	return
}

// Get all operations for user
func GetOperationsByUserID(userID uuid.UUID) ([]models.Operation, error) {
	var operations []models.Operation

	exerciseRecord := Instance.Where("operations.enabled = ?", true).
		Joins("JOIN exercises on operations.exercise_id = exercises.id").
		Where("exercises.enabled = ?", true).
		Joins("JOIN exercise_days on exercises.exercise_day_id = exercise_days.id").
		Where("exercise_days.enabled = ?", true).
		Joins("JOIN users on exercise_days.user_id = users.id").
		Where("users.enabled = ?", true).
		Where("users.id = ?", userID).
		Find(&operations)

	if exerciseRecord.Error != nil {
		return []models.Operation{}, exerciseRecord.Error
	}

	return operations, nil
}

func GetOperationByIDAndUserID(operationID uuid.UUID, userID uuid.UUID) (operation models.Operation, err error) {
	operation = models.Operation{}
	err = nil

	record := Instance.Where("operations.enabled = ?", true).
		Where("operations.id = ?", operationID).
		Joins("JOIN exercises on operations.exercise_id = exercises.id").
		Where("exercises.enabled = ?", true).
		Joins("JOIN exercise_days on exercises.exercise_day_id = exercise_days.id").
		Where("exercise_days.enabled = ?", true).
		Joins("JOIN users on exercise_days.user_id = users.id").
		Where("users.enabled = ?", true).
		Where("users.id = ?", userID).
		Find(&operation)

	if record.Error != nil {
		return operation, record.Error
	} else if record.RowsAffected != 1 {
		return operation, errors.New("Record not found.")
	}

	return
}

func GetOperationSetsByOperationIDAndUserID(operationID uuid.UUID, userID uuid.UUID) (operationSets []models.OperationSet, err error) {
	operationSets = []models.OperationSet{}
	err = nil

	record := Instance.Where("operation_sets.enabled = ?", true).
		Where("operation_sets.operation_id = ?", operationID).
		Joins("JOIN operations on operation_sets.operation_id = operations.id").
		Where("operations.enabled = ?", true).
		Joins("JOIN exercises on operations.exercise_id = exercises.id").
		Where("exercises.enabled = ?", true).
		Joins("JOIN exercise_days on exercises.exercise_day_id = exercise_days.id").
		Where("exercise_days.enabled = ?", true).
		Joins("JOIN users on exercise_days.user_id = users.id").
		Where("users.enabled = ?", true).
		Where("users.id = ?", userID).
		Find(&operationSets)

	if record.Error != nil {
		return operationSets, record.Error
	}

	return
}

// get enabled operation sets for user
func GetOperationSetsByUserID(userID uuid.UUID) (operationSets []models.OperationSet, err error) {
	operationSets = []models.OperationSet{}
	err = nil

	record := Instance.Where("operation_sets.enabled = ?", true).
		Joins("JOIN operations on operation_sets.operation_id = operations.id").
		Where("operations.enabled = ?", true).
		Joins("JOIN exercises on operations.exercise_id = exercises.id").
		Where("exercises.enabled = ?", true).
		Joins("JOIN exercise_days on exercises.exercise_day_id = exercise_days.id").
		Where("exercise_days.enabled = ?", true).
		Joins("JOIN users on exercise_days.user_id = users.id").
		Where("users.enabled = ?", true).
		Where("users.id = ?", userID).
		Find(&operationSets)

	if record.Error != nil {
		return operationSets, record.Error
	}

	return
}

func CreateOperationInDB(operation models.Operation) (models.Operation, error) {
	record := Instance.Create(&operation)
	if record.Error != nil {
		return operation, record.Error
	}
	return operation, nil
}

func CreateOperationSetInDB(operationSet models.OperationSet) (models.OperationSet, error) {
	record := Instance.Create(&operationSet)
	if record.Error != nil {
		return operationSet, record.Error
	}
	return operationSet, nil
}

func UpdateOperationInDB(operation models.Operation) (models.Operation, error) {
	record := Instance.Save(&operation)
	if record.Error != nil {
		return operation, record.Error
	}
	return operation, nil
}

// ErrOperationSetNotFound is returned when no enabled operation set with that id belongs
// to the user.
var ErrOperationSetNotFound = errors.New("Operation set not found.")

// GetOperationSetByIDAndUserID returns the user's enabled operation set, or
// ErrOperationSetNotFound. Callers save the result back, so a zero struct must never be
// returned as a hit: Save on a zero id inserts a new row.
func GetOperationSetByIDAndUserID(operationSetID uuid.UUID, userID uuid.UUID) (operationSet models.OperationSet, err error) {
	operationSet = models.OperationSet{}
	err = nil

	record := Instance.Where("operation_sets.enabled = ?", true).
		Where("operation_sets.id = ?", operationSetID).
		Joins("JOIN operations on operation_sets.operation_id = operations.id").
		Where("operations.enabled = ?", true).
		Joins("JOIN exercises on operations.exercise_id = exercises.id").
		Where("exercises.enabled = ?", true).
		Joins("JOIN exercise_days on exercises.exercise_day_id = exercise_days.id").
		Where("exercise_days.enabled = ?", true).
		Joins("JOIN users on exercise_days.user_id = users.id").
		Where("users.enabled = ?", true).
		Where("users.id = ?", userID).
		Find(&operationSet)

	if record.Error != nil {
		return operationSet, record.Error
	} else if record.RowsAffected == 0 {
		return models.OperationSet{}, ErrOperationSetNotFound
	}

	return
}

func UpdateOperationSetInDB(operationSet models.OperationSet) (models.OperationSet, error) {
	record := Instance.Save(&operationSet)
	if record.Error != nil {
		return operationSet, record.Error
	}
	return operationSet, nil
}

// GetGlobalEnabledActions returns the shared action catalog: every enabled action that no
// user owns. The seeders dedupe against it, so private actions never shadow a catalog entry.
func GetGlobalEnabledActions() (actions []models.Action, err error) {
	actions = []models.Action{}
	err = nil

	record := Instance.Where("actions.enabled = ?", true).
		Where("actions.user_id IS NULL").
		Find(&actions)

	if record.Error != nil {
		return actions, record.Error
	}

	return
}

// GetEnabledActionByName finds the one enabled catalog (global) action whose English or
// Norwegian name matches, ignoring case. It returns (nil, nil) on a miss and when several
// actions share the name, so a caller matching free text never picks one at random.
func GetEnabledActionByName(actionName string) (*models.Action, error) {
	actionName = strings.ToLower(strings.TrimSpace(actionName))

	var actions []models.Action
	record := Instance.Where("actions.enabled = ?", true).
		Where("actions.user_id IS NULL").
		Where("LOWER(actions.name) = ? OR LOWER(actions.norwegian_name) = ?", actionName, actionName).
		Limit(2).
		Find(&actions)
	if record.Error != nil {
		return nil, record.Error
	} else if len(actions) != 1 {
		return nil, nil
	}

	return &actions[0], nil
}

func GetActionByName(actionName string) (action models.Action, err error) {
	action = models.Action{}
	err = nil
	actionName = strings.ToLower(actionName)

	record := Instance.Where("actions.enabled = ?", true).
		Where("actions.user_id IS NULL").
		Where("LOWER(actions.name) = ? OR LOWER(actions.norwegian_name) = ?", actionName, actionName).
		Find(&action)

	if record.Error != nil {
		return action, record.Error
	} else if record.RowsAffected != 1 {
		return action, errors.New("Failed to find action.")
	}

	return
}

func GetActionByID(actionID uuid.UUID) (action models.Action, err error) {
	action = models.Action{}
	err = nil

	record := Instance.Where("actions.enabled = ?", true).
		Where("actions.id = ?", actionID).
		Find(&action)

	if record.Error != nil {
		return action, record.Error
	} else if record.RowsAffected != 1 {
		return action, errors.New("Record not found.")
	}

	return
}

// visibleToUser limits an actions query to the shared catalog plus the user's own private
// actions.
func visibleToUser(query *gorm.DB, userID uuid.UUID) *gorm.DB {
	return query.Where("actions.user_id IS NULL OR actions.user_id = ?", userID)
}

// GetEnabledActionsVisibleToUser returns the actions a user may pick: the shared catalog
// and their own private actions.
func GetEnabledActionsVisibleToUser(userID uuid.UUID) ([]models.Action, error) {
	actions := []models.Action{}
	record := visibleToUser(Instance.Where("actions.enabled = ?", true), userID).Find(&actions)
	if record.Error != nil {
		return []models.Action{}, record.Error
	}
	return actions, nil
}

// GetVisibleActionByID returns an enabled action the user may use or look at: a catalog
// action or one of their own. Another user's private action is "not found".
func GetVisibleActionByID(actionID uuid.UUID, userID uuid.UUID) (models.Action, error) {
	var actions []models.Action
	record := visibleToUser(Instance.Where("actions.enabled = ?", true).Where("actions.id = ?", actionID), userID).
		Limit(1).
		Find(&actions)
	if record.Error != nil {
		return models.Action{}, record.Error
	} else if len(actions) != 1 {
		return models.Action{}, errors.New("Record not found.")
	}
	return actions[0], nil
}

// GetVisibleActionByName resolves a name typed in the builder to one action the user may
// use, ignoring case and matching the English or Norwegian name. The user's own private
// action wins over a catalog namesake; otherwise exactly one catalog action must match.
func GetVisibleActionByName(actionName string, userID uuid.UUID) (models.Action, error) {
	actionName = strings.ToLower(strings.TrimSpace(actionName))

	var actions []models.Action
	record := visibleToUser(Instance.Where("actions.enabled = ?", true), userID).
		Where("LOWER(actions.name) = ? OR LOWER(actions.norwegian_name) = ?", actionName, actionName).
		Find(&actions)
	if record.Error != nil {
		return models.Action{}, record.Error
	}

	var own, global []models.Action
	for _, action := range actions {
		if action.UserID != nil {
			own = append(own, action)
		} else {
			global = append(global, action)
		}
	}
	if len(own) == 1 {
		return own[0], nil
	} else if len(own) == 0 && len(global) == 1 {
		return global[0], nil
	}
	return models.Action{}, errors.New("Failed to find action.")
}

// GetPrivateActionByHevyTemplateID returns the user's private action for one of their Hevy
// custom-exercise templates, or (nil, nil) when there is none.
func GetPrivateActionByHevyTemplateID(userID uuid.UUID, hevyTemplateID string) (*models.Action, error) {
	var actions []models.Action
	record := Instance.Where("actions.enabled = ?", true).
		Where("actions.user_id = ?", userID).
		Where("actions.hevy_template_id = ?", hevyTemplateID).
		Limit(1).
		Find(&actions)
	if record.Error != nil {
		return nil, record.Error
	} else if len(actions) == 0 {
		return nil, nil
	}
	return &actions[0], nil
}

// GetPrivateActionByNameWithoutTemplate returns the user's private action with this name
// (ignoring case) that is not yet tied to a Hevy template, or (nil, nil). The Hevy importer
// adopts it, so a private action made from an old import's title links to its template.
func GetPrivateActionByNameWithoutTemplate(userID uuid.UUID, actionName string) (*models.Action, error) {
	actionName = strings.ToLower(strings.TrimSpace(actionName))

	var actions []models.Action
	record := Instance.Where("actions.enabled = ?", true).
		Where("actions.user_id = ?", userID).
		Where("actions.hevy_template_id IS NULL OR actions.hevy_template_id = ?", "").
		Where("LOWER(actions.name) = ?", actionName).
		Limit(1).
		Find(&actions)
	if record.Error != nil {
		return nil, record.Error
	} else if len(actions) == 0 {
		return nil, nil
	}
	return &actions[0], nil
}

// ActionNameTakenForUser reports whether a name (English or Norwegian, ignoring case)
// already belongs to an enabled action the user can see. The builder picks actions by name,
// so a new action must not share one.
func ActionNameTakenForUser(userID uuid.UUID, names []string) (bool, error) {
	for _, name := range names {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			continue
		}
		var count int64
		record := visibleToUser(Instance.Model(&models.Action{}).Where("actions.enabled = ?", true), userID).
			Where("LOWER(actions.name) = ? OR LOWER(actions.norwegian_name) = ?", name, name).
			Count(&count)
		if record.Error != nil {
			return false, record.Error
		} else if count > 0 {
			return true, nil
		}
	}
	return false, nil
}

func CreateActionInDB(action models.Action) (models.Action, error) {
	record := Instance.Create(&action)
	if record.Error != nil {
		return action, record.Error
	}
	return action, nil
}

func UpdateActionInDB(action models.Action) (models.Action, error) {
	record := Instance.Save(&action)
	if record.Error != nil {
		return action, record.Error
	}
	return action, nil
}

func GetActionByStravaName(stravaName string) (action *models.Action, err error) {
	action = nil
	err = nil
	stravaName = strings.ToLower(stravaName)

	record := Instance.Where("actions.enabled = ?", true).
		Where("actions.user_id IS NULL").
		Where("LOWER(actions.strava_name) = ?", stravaName).
		Find(&action)

	if record.Error != nil {
		return action, record.Error
	} else if record.RowsAffected != 1 {
		return nil, err
	}

	return
}

func GetActionByHevyTemplateID(hevyTemplateID string) (action *models.Action, err error) {
	action = nil
	err = nil

	record := Instance.Where("actions.enabled = ?", true).
		Where("actions.user_id IS NULL").
		Where("actions.hevy_template_id = ?", hevyTemplateID).
		Find(&action)

	if record.Error != nil {
		return action, record.Error
	} else if record.RowsAffected != 1 {
		return nil, err
	}

	return
}

func GetOperationByStravaIDAndUserIDAndExerciseID(userID uuid.UUID, stravaID int, exerciseID uuid.UUID) (operation *models.Operation, err error) {
	operation = nil
	err = nil

	record := Instance.
		Where("operations.enabled = ?", true).
		Joins("JOIN operation_sets on operation_sets.operation_id = operations.id").
		Where("operation_sets.enabled = ?", true).
		Where("operation_sets.strava_id = ?", strconv.Itoa(stravaID)).
		Joins("JOIN exercises on operations.exercise_id = exercises.id").
		Where("exercises.enabled = ?", true).
		Where("exercises.id = ?", exerciseID).
		Joins("JOIN exercise_days on exercises.exercise_day_id = exercise_days.id").
		Where("exercise_days.enabled = ?", true).
		Joins("JOIN users on exercise_days.user_id = users.id").
		Where("users.enabled = ?", true).
		Where("users.id = ?", userID).
		Find(&operation)

	if record.Error != nil {
		return nil, record.Error
	} else if record.RowsAffected != 1 {
		return nil, err
	}

	return
}

func GetOperationSetByStravaIDAndUserIDAndOperationID(userID uuid.UUID, stravaID int, operationID uuid.UUID) (operationSet *models.OperationSet, err error) {
	operationSet = nil
	err = nil

	record := Instance.Where("operation_sets.enabled = ?", true).
		Where("operation_sets.strava_id = ?", strconv.Itoa(stravaID)).
		Joins("JOIN operations on operation_sets.operation_id = operations.id").
		Where("operations.enabled = ?", true).
		Where("operations.id = ?", operationID).
		Joins("JOIN exercises on operations.exercise_id = exercises.id").
		Where("exercises.enabled = ?", true).
		Joins("JOIN exercise_days on exercises.exercise_day_id = exercise_days.id").
		Where("exercise_days.enabled = ?", true).
		Joins("JOIN users on exercise_days.user_id = users.id").
		Where("users.enabled = ?", true).
		Where("users.id = ?", userID).
		Find(&operationSet)

	if record.Error != nil {
		return nil, record.Error
	} else if record.RowsAffected != 1 {
		return nil, err
	}

	return
}

// GetOperationSetByStravaIDAndUserID finds an enabled Strava-linked operation set
// for a user by Strava activity id, without needing the operation id. Used by the
// sync to read the detail-fetch guard timestamp before the operation is resolved.
func GetOperationSetByStravaIDAndUserID(userID uuid.UUID, stravaID int) (operationSet *models.OperationSet, err error) {
	operationSet = nil
	err = nil

	record := Instance.Where("operation_sets.enabled = ?", true).
		Where("operation_sets.strava_id = ?", strconv.Itoa(stravaID)).
		Joins("JOIN operations on operation_sets.operation_id = operations.id").
		Where("operations.enabled = ?", true).
		Joins("JOIN exercises on operations.exercise_id = exercises.id").
		Where("exercises.enabled = ?", true).
		Joins("JOIN exercise_days on exercises.exercise_day_id = exercise_days.id").
		Where("exercise_days.enabled = ?", true).
		Joins("JOIN users on exercise_days.user_id = users.id").
		Where("users.enabled = ?", true).
		Where("users.id = ?", userID).
		Find(&operationSet)

	if record.Error != nil {
		return nil, record.Error
	} else if record.RowsAffected != 1 {
		return nil, err
	}

	return
}

func GetActionsDoneUsingUserID(userID uuid.UUID) (actions []models.Action, err error) {
	actions = []models.Action{}
	err = nil

	record := Instance.Distinct().
		Where("actions.enabled = ?", true).
		Joins("JOIN operations on operations.action_id = actions.id").
		Where("operations.enabled = ?", true).
		Joins("JOIN exercises on operations.exercise_id = exercises.id").
		Where("exercises.enabled = ?", true).
		Where("exercises.is_on = ?", true).
		Joins("JOIN exercise_days on exercises.exercise_day_id = exercise_days.id").
		Where("exercise_days.enabled = ?", true).
		Joins("JOIN users on exercise_days.user_id = users.id").
		Where("users.enabled = ?", true).
		Where("users.id = ?", userID).
		Find(&actions)

	if record.Error != nil {
		return actions, record.Error
	}

	return
}

// get enabled operation sets for user where strava is attached
func GetStravaOperationSetsByUserID(userID uuid.UUID) (operationSets []models.OperationSet, err error) {
	operationSets = []models.OperationSet{}
	err = nil

	record := Instance.Where("operation_sets.enabled = ?", true).
		Where("operation_sets.strava_id IS NOT NULL").
		Joins("JOIN operations on operation_sets.operation_id = operations.id").
		Where("operations.enabled = ?", true).
		Joins("JOIN exercises on operations.exercise_id = exercises.id").
		Where("exercises.enabled = ?", true).
		Joins("JOIN exercise_days on exercises.exercise_day_id = exercise_days.id").
		Where("exercise_days.enabled = ?", true).
		Joins("JOIN users on exercise_days.user_id = users.id").
		Where("users.enabled = ?", true).
		Where("users.id = ?", userID).
		Find(&operationSets)

	if record.Error != nil {
		return operationSets, record.Error
	}

	return
}

// GetNextOperationPosition returns the position that appends an activity to a session:
// one past the highest among its enabled activities, or 0 for the first.
func GetNextOperationPosition(exerciseID uuid.UUID) (int, error) {
	var maxPosition *int
	record := Instance.Model(&models.Operation{}).
		Where("operations.enabled = ?", true).
		Where("operations.exercise_id = ?", exerciseID).
		Select("MAX(operations.position)").
		Scan(&maxPosition)
	if record.Error != nil {
		return 0, record.Error
	} else if maxPosition == nil {
		return 0, nil
	}
	return *maxPosition + 1, nil
}

// GetNextOperationSetPosition returns the position that appends a set to an activity.
func GetNextOperationSetPosition(operationID uuid.UUID) (int, error) {
	var maxPosition *int
	record := Instance.Model(&models.OperationSet{}).
		Where("operation_sets.enabled = ?", true).
		Where("operation_sets.operation_id = ?", operationID).
		Select("MAX(operation_sets.position)").
		Scan(&maxPosition)
	if record.Error != nil {
		return 0, record.Error
	} else if maxPosition == nil {
		return 0, nil
	}
	return *maxPosition + 1, nil
}

// SetOperationPositions gives the session's activities the positions 0..n-1 in the given
// order, in one transaction. The caller has checked the IDs are exactly the session's
// enabled activities.
func SetOperationPositions(exerciseID uuid.UUID, operationIDs []uuid.UUID) error {
	return Instance.Transaction(func(tx *gorm.DB) error {
		for position, operationID := range operationIDs {
			record := tx.Model(&models.Operation{}).
				Where("operations.id = ?", operationID).
				Where("operations.exercise_id = ?", exerciseID).
				Update("position", position)
			if record.Error != nil {
				return record.Error
			}
		}
		return nil
	})
}

// SetOperationSetPositions gives the activity's sets the positions 0..n-1 in the given
// order, in one transaction. The caller has checked the IDs are exactly the activity's
// enabled sets.
func SetOperationSetPositions(operationID uuid.UUID, operationSetIDs []uuid.UUID) error {
	return Instance.Transaction(func(tx *gorm.DB) error {
		for position, operationSetID := range operationSetIDs {
			record := tx.Model(&models.OperationSet{}).
				Where("operation_sets.id = ?", operationSetID).
				Where("operation_sets.operation_id = ?", operationID).
				Update("position", position)
			if record.Error != nil {
				return record.Error
			}
		}
		return nil
	})
}
