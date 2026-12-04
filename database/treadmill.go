package database

import (
	"strconv"

	"github.com/aunefyren/treningheten/logger"
	"github.com/aunefyren/treningheten/models"
)

// retireTreadmillAction retires the Hevy catalog "Treadmill" activity type: a treadmill is where
// a run happened, not what it was, so it is a Run tagged treadmill (see
// models.HevyTreadmillTemplateID). Every activity still on the old type moves to the curated
// Run with the treadmill tag added, and is queued for the stream backfill (which must run after
// this) so a moved activity with a stream gets running best efforts. The type is then disabled
// rather than deleted, so it leaves the pickers without breaking anything that still points at
// it. Activities carrying the legacy per-activity equipment "treadmill" get the tag too.
// Self-limiting: once nothing is on the type and every legacy row has the tag, it only reads.
func retireTreadmillAction() {
	var treadmills []models.Action
	if err := Instance.Where("actions.user_id IS NULL").
		Where("actions.hevy_template_id = ?", models.HevyTreadmillTemplateID).
		Find(&treadmills).Error; err != nil {
		logger.Log.Warn("Failed to look up the Treadmill activity type to retire. Error: " + err.Error())
		return
	}

	moved := 0
	if len(treadmills) > 0 {
		run, err := GetActionByStravaName("Run")
		if err != nil || run == nil {
			logger.Log.Warn("Can't retire the Treadmill activity type: no Run activity type to move it to.")
			return
		}
		for _, treadmill := range treadmills {
			var operations []models.Operation
			if err := Instance.Where("operations.action_id = ?", treadmill.ID).Find(&operations).Error; err != nil {
				logger.Log.Warn("Failed to load activities on the Treadmill activity type. Error: " + err.Error())
				return
			}
			for _, operation := range operations {
				fields := map[string]interface{}{
					"action_id": run.ID,
					"type":      run.Type,
					"tags":      models.WithTag(operation.Tags, models.TagTreadmill),
					// Recomputed by backfillStreamDerivedData as a Run (best efforts follow the
					// type). Harmless for an activity without a stream, which the backfill skips.
					"stream_derived_version": 0,
				}
				if err := Instance.Model(&models.Operation{}).Where("operations.id = ?", operation.ID).Updates(fields).Error; err != nil {
					logger.Log.Warn("Failed to move activity " + operation.ID.String() + " off the Treadmill activity type. Error: " + err.Error())
					return
				}
				moved++
			}
			if treadmill.Enabled {
				if err := Instance.Model(&models.Action{}).Where("actions.id = ?", treadmill.ID).Update("enabled", false).Error; err != nil {
					logger.Log.Warn("Failed to disable the Treadmill activity type. Error: " + err.Error())
					return
				}
				logger.Log.Info("Retired the Treadmill activity type: treadmill sessions are a Run tagged treadmill.")
			}
		}
	}

	var legacy []models.Operation
	if err := Instance.Where("operations.equipment = ?", "treadmill").Find(&legacy).Error; err != nil {
		logger.Log.Warn("Failed to look up activities with the legacy treadmill equipment. Error: " + err.Error())
		return
	}
	tagged := 0
	for _, operation := range legacy {
		tags := models.WithTag(operation.Tags, models.TagTreadmill)
		if len(tags) == len(operation.Tags) {
			continue
		}
		if err := Instance.Model(&models.Operation{}).Where("operations.id = ?", operation.ID).Update("tags", tags).Error; err != nil {
			logger.Log.Warn("Failed to tag activity " + operation.ID.String() + " treadmill. Error: " + err.Error())
			return
		}
		tagged++
	}

	if moved > 0 || tagged > 0 {
		logger.Log.Info("Treadmill: moved " + strconv.Itoa(moved) + " activities to Run, tagged " + strconv.Itoa(tagged) + " with the legacy treadmill equipment.")
	}
}
