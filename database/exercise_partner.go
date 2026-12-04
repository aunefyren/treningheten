package database

import (
	"time"

	"github.com/aunefyren/treningheten/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// GetExercisePartnerUserIDs returns the users tagged on a session, oldest tag first.
func GetExercisePartnerUserIDs(exerciseID uuid.UUID) ([]uuid.UUID, error) {
	userIDs := []uuid.UUID{}
	record := Instance.Model(&models.ExercisePartner{}).
		Where("exercise_partners.exercise_id = ?", exerciseID).
		Where("exercise_partners.enabled = ?", true).
		Order("exercise_partners.created_at").
		Pluck("exercise_partners.user_id", &userIDs)
	if record.Error != nil {
		return []uuid.UUID{}, record.Error
	}
	return userIDs, nil
}

// SetExercisePartners makes userIDs the session's partner list: tags not in it are disabled,
// earlier tags in it are re-enabled, and new ones are inserted. It returns the users who were
// not tagged before the call, so the caller can notify only them.
func SetExercisePartners(exerciseID uuid.UUID, taggedByID uuid.UUID, userIDs []uuid.UUID) ([]uuid.UUID, error) {
	added := []uuid.UUID{}
	err := Instance.Transaction(func(tx *gorm.DB) error {
		existing := []models.ExercisePartner{}
		if err := tx.Where("exercise_partners.exercise_id = ?", exerciseID).Find(&existing).Error; err != nil {
			return err
		}
		byUser := map[uuid.UUID]models.ExercisePartner{}
		for _, row := range existing {
			byUser[row.UserID] = row
		}

		wanted := map[uuid.UUID]bool{}
		for _, userID := range userIDs {
			if wanted[userID] {
				continue
			}
			wanted[userID] = true
			row, found := byUser[userID]
			switch {
			case !found:
				partner := models.ExercisePartner{ExerciseID: exerciseID, UserID: userID, TaggedByID: taggedByID, Enabled: true}
				partner.ID = uuid.New()
				if err := tx.Create(&partner).Error; err != nil {
					return err
				}
				added = append(added, userID)
			case !row.Enabled:
				if err := tx.Model(&models.ExercisePartner{}).Where("exercise_partners.id = ?", row.ID).
					Updates(map[string]interface{}{"enabled": true, "tagged_by_id": taggedByID, "dismissed_at": nil}).Error; err != nil {
					return err
				}
				added = append(added, userID)
			}
		}

		for _, row := range existing {
			if row.Enabled && !wanted[row.UserID] {
				if err := tx.Model(&models.ExercisePartner{}).Where("exercise_partners.id = ?", row.ID).
					Update("enabled", false).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return []uuid.UUID{}, err
	}
	return added, nil
}

// RemoveExercisePartner untags one user from a session. It reports whether the user was
// tagged.
func RemoveExercisePartner(exerciseID uuid.UUID, userID uuid.UUID) (bool, error) {
	record := Instance.Model(&models.ExercisePartner{}).
		Where("exercise_partners.exercise_id = ?", exerciseID).
		Where("exercise_partners.user_id = ?", userID).
		Where("exercise_partners.enabled = ?", true).
		Update("enabled", false)
	if record.Error != nil {
		return false, record.Error
	}
	return record.RowsAffected > 0, nil
}

// GetPartnerCandidateSessions returns the visible sessions of the given users on one day:
// enabled, switched on, not private, from users who share their activities. These are the
// sessions a partner suggestion may be drawn from.
func GetPartnerCandidateSessions(userIDs []uuid.UUID, day time.Time) ([]models.PartnerCandidateSession, error) {
	sessions := []models.PartnerCandidateSession{}
	if len(userIDs) == 0 {
		return sessions, nil
	}

	dayString := day.Format("2006-01-02")
	record := Instance.Table("exercises").
		Select("exercises.*, exercise_days.user_id AS owner_id").
		Joins("JOIN exercise_days ON exercises.exercise_day_id = exercise_days.id").
		Joins("JOIN users ON exercise_days.user_id = users.id").
		Where("exercises.enabled = ?", true).
		Where("exercises.is_on = ?", true).
		Where("exercises.private = ?", false).
		Where("exercises.deleted_at IS NULL").
		Where("exercise_days.enabled = ?", true).
		Where("exercise_days.date >= ?", dayString+" 00:00:00").
		Where("exercise_days.date <= ?", dayString+" 23:59:59").
		Where("exercise_days.user_id IN ?", userIDs).
		Where("users.enabled = ?", true).
		Where("users.share_activities = ?", true).
		Scan(&sessions)
	if record.Error != nil {
		return []models.PartnerCandidateSession{}, record.Error
	}
	return sessions, nil
}

// GetExerciseStartLatLng returns where a session's GPS track starts: the first point of the
// first stream-backed set. ok is false when the session has no GPS stream.
func GetExerciseStartLatLng(exerciseID uuid.UUID) (lat float64, lng float64, ok bool, err error) {
	sets := []models.OperationSet{}
	record := Instance.Model(&models.OperationSet{}).
		Joins("JOIN operations ON operation_sets.operation_id = operations.id").
		Where("operations.exercise_id = ?", exerciseID).
		Where("operations.enabled = ?", true).
		Where("operation_sets.enabled = ?", true).
		Where("operation_sets.strava_streams IS NOT NULL").
		Order("operations.position, operation_sets.position, operation_sets.created_at").
		Find(&sets)
	if record.Error != nil {
		return 0, 0, false, record.Error
	}
	for _, set := range sets {
		if set.StravaStreams == nil || set.StravaStreams.LatLng == nil {
			continue
		}
		for _, point := range set.StravaStreams.LatLng.Data {
			if len(point) == 2 {
				return point[0], point[1], true, nil
			}
		}
	}
	return 0, 0, false, nil
}

// GetActivePartnerTagsForUser returns the tags addressed to a user that are still on and not
// dismissed, created since the given day (YYYY-MM-DD bound, like the other date ranges).
func GetActivePartnerTagsForUser(userID uuid.UUID, since time.Time) ([]models.ExercisePartner, error) {
	tags := []models.ExercisePartner{}
	record := Instance.
		Where("exercise_partners.user_id = ?", userID).
		Where("exercise_partners.enabled = ?", true).
		Where("exercise_partners.dismissed_at IS NULL").
		Where("exercise_partners.created_at >= ?", since.Format("2006-01-02")+" 00:00:00").
		Order("exercise_partners.created_at").
		Find(&tags)
	if record.Error != nil {
		return []models.ExercisePartner{}, record.Error
	}
	return tags, nil
}

// DismissPartnerTag hides the front-page prompt for one tag; the tag stays. It reports
// whether there was an active tag to dismiss.
func DismissPartnerTag(exerciseID uuid.UUID, userID uuid.UUID) (bool, error) {
	record := Instance.Model(&models.ExercisePartner{}).
		Where("exercise_partners.exercise_id = ?", exerciseID).
		Where("exercise_partners.user_id = ?", userID).
		Where("exercise_partners.enabled = ?", true).
		Update("dismissed_at", time.Now())
	if record.Error != nil {
		return false, record.Error
	}
	return record.RowsAffected > 0, nil
}

// GetSessionWithOwner returns an enabled session with its owner's id, whoever owns it. For
// the partner prompt, where the caller is the tagged user, not the owner.
func GetSessionWithOwner(exerciseID uuid.UUID) (*models.PartnerCandidateSession, error) {
	sessions := []models.PartnerCandidateSession{}
	record := Instance.Table("exercises").
		Select("exercises.*, exercise_days.user_id AS owner_id").
		Joins("JOIN exercise_days ON exercises.exercise_day_id = exercise_days.id").
		Joins("JOIN users ON exercise_days.user_id = users.id").
		Where("exercises.id = ?", exerciseID).
		Where("exercises.enabled = ?", true).
		Where("exercises.deleted_at IS NULL").
		Where("exercise_days.enabled = ?", true).
		Where("users.enabled = ?", true).
		Limit(1).
		Scan(&sessions)
	if record.Error != nil {
		return nil, record.Error
	} else if len(sessions) == 0 {
		return nil, nil
	}
	return &sessions[0], nil
}
