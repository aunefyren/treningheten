package database

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/aunefyren/treningheten/logger"
	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

// backfillActionCategories is a one-time backfill for the Action.Category and Action.Equipment
// columns. Self-limiting: it only reads actions whose category is still empty, and gives every
// one of them a category, so the scan finds nothing on later boots. Hevy catalog actions get
// the category from their stored muscle group (BodyPart) and the equipment from the bracket in
// their title, exactly as models.HevyExerciseTemplate.ToAction does for new ones; every other
// action gets the default for its measurement type. Curated actions are then overwritten with
// their hand-picked values by SeedActions, which runs after Migrate.
func backfillActionCategories() {
	var actions []models.Action
	if err := Instance.Where("category IS NULL OR category = ?", "").Find(&actions).Error; err != nil {
		logger.Log.Warn("Failed to load actions needing a category. Error: " + err.Error())
		return
	}
	if len(actions) == 0 {
		return
	}

	updated := 0
	for _, action := range actions {
		fields := map[string]interface{}{"category": models.DefaultActionCategory(action.Type)}
		if action.HevyTemplateID != nil && *action.HevyTemplateID != "" {
			fields["category"] = models.HevyActionCategory(action.BodyPart)
			if action.Equipment == "" {
				fields["equipment"] = models.HevyTitleEquipment(action.Name)
			}
		}
		if err := Instance.Model(&models.Action{}).Where("id = ?", action.ID).Updates(fields).Error; err != nil {
			logger.Log.Warn("Failed to backfill category for action " + action.ID.String() + ". Error: " + err.Error())
			continue
		}
		updated++
	}
	logger.Log.Info("Backfilled categories for " + strconv.Itoa(updated) + " actions.")
}

// backfillActionGearTypes gives actions with a gear-bearing Strava sport type (runs, rides,
// walks, hikes — models.ActionGearTypeForStravaName) their Action.GearType. Self-limiting:
// only actions whose gear type is still empty match, so a set value is never overwritten.
// Actions with another sport type stay empty and are never matched.
func backfillActionGearTypes() {
	for gearType, stravaNames := range models.ActionGearStravaNames() {
		result := Instance.Model(&models.Action{}).
			Where("LOWER(actions.strava_name) IN ?", stravaNames).
			Where("actions.gear_type IS NULL OR actions.gear_type = ?", "").
			Update("gear_type", gearType)
		if result.Error != nil {
			logger.Log.Warn("Failed to backfill gear type '" + gearType + "' on actions. Error: " + result.Error.Error())
			continue
		}
		if result.RowsAffected > 0 {
			logger.Log.Info("Backfilled gear type '" + gearType + "' on " + strconv.FormatInt(result.RowsAffected, 10) + " actions.")
		}
	}
}

// backfillHevyOperationNotes moves a Hevy catalog exercise's per-exercise note out of
// Operation.Note (the activity's title slot) into Operation.Description, where the importer now
// writes it. Only imports set Operation.Note, and custom Hevy exercises (no action) keep their
// title there, so the update is limited to catalog operations of Hevy sessions. Self-limiting:
// a moved row has a NULL note and no longer matches.
func backfillHevyOperationNotes() {
	result := Instance.Exec("UPDATE operations SET description = note, note = NULL " +
		"WHERE action_id IS NOT NULL AND note IS NOT NULL AND note <> '' " +
		"AND (description IS NULL OR description = '') " +
		"AND exercise_id IN (SELECT id FROM exercises WHERE hevy_workout_id IS NOT NULL)")
	if result.Error != nil {
		logger.Log.Warn("Failed to move Hevy exercise notes into descriptions. Error: " + result.Error.Error())
		return
	}
	if result.RowsAffected > 0 {
		logger.Log.Info("Moved " + strconv.FormatInt(result.RowsAffected, 10) + " Hevy exercise notes into descriptions.")
	}
}

// backfillHevyStairActionTypes moves the Hevy stair machines (floors_duration and
// steps_duration templates) from "lifting" to "timing". They were imported as lifting
// before the mapping knew those types, which hid their duration behind an empty
// weight×reps card. The actions are found through the embedded catalog, and their
// operations follow. Self-limiting: only rows still typed lifting match.
func backfillHevyStairActionTypes() {
	var templates []models.HevyExerciseTemplate
	if err := json.Unmarshal(hevyTemplatesJSON, &templates); err != nil {
		logger.Log.Warn("Failed to parse embedded Hevy templates for the stair backfill. Error: " + err.Error())
		return
	}

	templateIDs := []string{}
	for _, template := range templates {
		if models.HevyStairMetric(template.Type) != "" {
			templateIDs = append(templateIDs, template.ID)
		}
	}
	if len(templateIDs) == 0 {
		return
	}

	stairActions := Instance.Model(&models.Action{}).Select("id").Where("actions.hevy_template_id IN ?", templateIDs)
	operations := Instance.Model(&models.Operation{}).
		Where("operations.type = ?", "lifting").
		Where("operations.action_id IN (?)", stairActions).
		Update("type", "timing")
	if operations.Error != nil {
		logger.Log.Warn("Failed to retype Hevy stair machine operations. Error: " + operations.Error.Error())
		return
	}

	actions := Instance.Model(&models.Action{}).
		Where("actions.type = ?", "lifting").
		Where("actions.hevy_template_id IN ?", templateIDs).
		Update("type", "timing")
	if actions.Error != nil {
		logger.Log.Warn("Failed to retype Hevy stair machine actions. Error: " + actions.Error.Error())
		return
	}

	if operations.RowsAffected > 0 || actions.RowsAffected > 0 {
		logger.Log.Info("Retyped " + strconv.FormatInt(actions.RowsAffected, 10) + " Hevy stair machine actions and " +
			strconv.FormatInt(operations.RowsAffected, 10) + " of their operations as timing.")
	}
}

// hevyCustomExercisePlaceholder is the title the Hevy importer wrote when a custom exercise
// had none; it names nothing, so the custom-action backfill leaves it alone.
const hevyCustomExercisePlaceholder = "Custom exercise"

// backfillHevyCustomActions is a one-time backfill for custom Hevy exercises imported before
// they got actions: those operations carry the exercise title in Operation.Note and no action.
// Per user and title (ignoring case; the earliest logged spelling names a new action), the operations move onto the one global action of that
// name if there is one, else onto the user's private action of that name, created on first
// sight. The note is cleared, as the action now names the activity. The importer later links
// such a private action to its Hevy template by name (getOrCreateHevyCustomAction).
// Self-limiting: a moved row has an action and no longer matches.
func backfillHevyCustomActions() {
	type customRow struct {
		ID     string
		Note   string
		Type   string
		UserID string
	}
	var rows []customRow
	record := Instance.Table("operations").
		Select("operations.id AS id, operations.note AS note, operations.type AS type, exercise_days.user_id AS user_id").
		Joins("JOIN exercises ON operations.exercise_id = exercises.id").
		Joins("JOIN exercise_days ON exercises.exercise_day_id = exercise_days.id").
		Where("operations.enabled = ?", true).
		Where("operations.action_id IS NULL").
		Where("operations.note IS NOT NULL AND operations.note <> ?", "").
		Where("exercises.hevy_workout_id IS NOT NULL").
		Where("exercise_days.user_id IS NOT NULL").
		// Oldest first, so the earliest logged spelling of a title names the action. Without an
		// order the rows come back in whatever order the database likes — on MySQL that is the
		// random-UUID primary key — and "Kettlebell Flow" vs "kettlebell flow" was a coin toss.
		Order("exercise_days.date ASC, operations.created_at ASC, operations.id ASC").
		Scan(&rows)
	if record.Error != nil {
		logger.Log.Warn("Failed to load Hevy custom-exercise operations. Error: " + record.Error.Error())
		return
	}
	if len(rows) == 0 {
		return
	}

	type groupKey struct{ userID, name string }
	groups := map[groupKey][]customRow{}
	order := []groupKey{}
	for _, row := range rows {
		name := strings.TrimSpace(row.Note)
		if name == "" || strings.EqualFold(name, hevyCustomExercisePlaceholder) {
			continue
		}
		key := groupKey{userID: row.UserID, name: strings.ToLower(name)}
		if _, seen := groups[key]; !seen {
			order = append(order, key)
		}
		groups[key] = append(groups[key], row)
	}

	moved := 0
	for _, key := range order {
		group := groups[key]
		userID, err := uuid.Parse(group[0].UserID)
		if err != nil {
			logger.Log.Warn("Skipping Hevy custom exercises with an invalid user ID. Error: " + err.Error())
			continue
		}
		name := strings.TrimSpace(group[0].Note)

		actionID, err := hevyCustomActionForBackfill(userID, name, group[0].Type)
		if err != nil {
			logger.Log.Warn("Failed to resolve an action for Hevy custom exercise '" + name + "'. Error: " + err.Error())
			continue
		}

		operationIDs := make([]string, 0, len(group))
		for _, row := range group {
			operationIDs = append(operationIDs, row.ID)
		}
		result := Instance.Model(&models.Operation{}).
			Where("operations.id IN ?", operationIDs).
			Updates(map[string]interface{}{"action_id": actionID, "note": nil})
		if result.Error != nil {
			logger.Log.Warn("Failed to move Hevy custom exercise '" + name + "' onto its action. Error: " + result.Error.Error())
			continue
		}
		moved += int(result.RowsAffected)
	}
	if moved > 0 {
		logger.Log.Info("Moved " + strconv.Itoa(moved) + " Hevy custom-exercise activities onto actions.")
	}
}

// hevyCustomActionForBackfill picks the action for one user's custom exercise title: the one
// global namesake, else the user's own private action of that name, else a new private one.
func hevyCustomActionForBackfill(userID uuid.UUID, name string, operationType string) (uuid.UUID, error) {
	global, err := GetEnabledActionByName(name)
	if err != nil {
		return uuid.Nil, err
	} else if global != nil {
		return global.ID, nil
	}

	var own []models.Action
	record := Instance.Where("actions.enabled = ?", true).
		Where("actions.user_id = ?", userID).
		Where("LOWER(actions.name) = ?", strings.ToLower(name)).
		Limit(1).
		Find(&own)
	if record.Error != nil {
		return uuid.Nil, record.Error
	} else if len(own) == 1 {
		return own[0].ID, nil
	}

	if operationType != "lifting" && operationType != "moving" && operationType != "timing" {
		operationType = "lifting"
	}
	action := models.Action{
		Enabled:       true,
		Name:          name,
		NorwegianName: name,
		Type:          operationType,
		Category:      models.DefaultActionCategory(operationType),
		UserID:        &userID,
	}
	action.ID = uuid.New()
	if err := Instance.Create(&action).Error; err != nil {
		return uuid.Nil, err
	}
	return action.ID, nil
}
