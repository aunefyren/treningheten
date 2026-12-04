package database

import (
	"time"

	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

// Queries for the year-in-review (docs/wrapped.md). Start and end are inclusive calendar days
// in the server zone, bounded as strings like the statistics queries.

// GetMediaPlaybackForUserBetweenDates returns the playback matched to the user's visible
// workouts on days between start and end, oldest first. Playback belongs to one workout, so
// each workout's soundtrack is counted once.
func GetMediaPlaybackForUserBetweenDates(userID uuid.UUID, start time.Time, end time.Time) ([]models.MediaPlayback, error) {
	playback := []models.MediaPlayback{}
	query := Instance.
		Joins("JOIN exercises AS e ON e.id = media_playbacks.exercise_id AND e.enabled = true AND e.is_on = true").
		Joins("JOIN exercise_days AS d ON d.id = e.exercise_day_id AND d.enabled = true").
		Where("d.user_id = ?", userID).
		Order("media_playbacks.started_at ASC")
	record := applyStatisticsDates(query, StatisticsFilter{Start: &start, End: &end}).Find(&playback)
	if record.Error != nil {
		return []models.MediaPlayback{}, record.Error
	}
	return playback, nil
}

// GetWorkoutDaysForAllUsersBetweenDates returns every enabled user's exercise days between
// start and end that hold visible workouts counting toward the goal, with the number of such
// workouts on each, so the group comparison is like for like with the leaderboard. Days are
// stamped at local or UTC midnight depending on where they came from, so callers group them
// by local calendar day rather than comparing the stored dates.
func GetWorkoutDaysForAllUsersBetweenDates(start time.Time, end time.Time) ([]models.UserWorkoutDay, error) {
	rows := []models.UserWorkoutDay{}
	query := Instance.Table("exercise_days AS d").
		Select("d.user_id AS user_id, d.date AS date, COUNT(e.id) AS workouts").
		Joins("JOIN exercises AS e ON e.exercise_day_id = d.id AND e.enabled = true AND e.is_on = true AND e.counts_toward_goal = ?", true).
		Joins("JOIN users AS u ON u.id = d.user_id AND u.enabled = true AND u.deleted_at IS NULL").
		Where("d.enabled = true").
		Group("d.id, d.user_id, d.date").
		Order("d.date ASC")
	record := applyStatisticsDates(query, StatisticsFilter{Start: &start, End: &end}).Scan(&rows)
	if record.Error != nil {
		return []models.UserWorkoutDay{}, record.Error
	}
	return rows, nil
}
