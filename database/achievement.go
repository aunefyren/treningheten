package database

import (
	"errors"

	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

// Get all the achievements
func GetAllEnabledAchievements() ([]models.Achievement, error) {

	var achievementStruct []models.Achievement

	achievementRecord := Instance.Order("category DESC, achievement_order ASC").Where("achievements.enabled = ?", true).Find(&achievementStruct)
	if achievementRecord.Error != nil {
		return []models.Achievement{}, achievementRecord.Error
	} else if achievementRecord.RowsAffected == 0 {
		return []models.Achievement{}, nil
	}

	return achievementStruct, nil

}

// Get all achievement delegations for userID
func GetDelegatedAchievementsByUserID(userID uuid.UUID) ([]models.AchievementDelegation, bool, error) {
	var achievementStruct = []models.AchievementDelegation{}

	achievementRecord := Instance.Order("achievement_delegations.created_at desc").Where("achievement_delegations.enabled = ?", true).Where("achievement_delegations.user_id = ?", userID).Joins("JOIN users on achievement_delegations.user_id = users.ID").Where("users.enabled = ?", true).Joins("JOIN achievements on achievement_delegations.achievement_id = achievements.ID").Where("achievements.enabled = ?", true).Find(&achievementStruct)
	if achievementRecord.Error != nil {
		return []models.AchievementDelegation{}, false, achievementRecord.Error
	} else if achievementRecord.RowsAffected == 0 {
		return []models.AchievementDelegation{}, false, nil
	}

	return achievementStruct, true, nil
}

// Get all unique achievement delegations for userID
func GetDistinctDelegatedAchievementsByUserID(userID uuid.UUID) ([]models.AchievementDelegation, bool, error) {
	var finalAchievementDelegations = []models.AchievementDelegation{}
	var achievementStruct = []models.AchievementDelegation{}

	achievementRecord := Instance.Order("achievement_delegations.created_at desc").
		Where("achievement_delegations.enabled = ?", true).
		Where("achievement_delegations.user_id = ?", userID).
		Joins("JOIN users on achievement_delegations.user_id = users.ID").
		Where("users.enabled = ?", true).
		Joins("JOIN achievements on achievement_delegations.achievement_id = achievements.ID").
		Where("achievements.enabled = ?", true).
		Find(&achievementStruct)

	if achievementRecord.Error != nil {
		return []models.AchievementDelegation{}, false, achievementRecord.Error
	} else if achievementRecord.RowsAffected == 0 {
		return []models.AchievementDelegation{}, false, nil
	}

	// Remove duplicate achievements
	for _, achievementDelegation := range achievementStruct {
		added := false
		for _, finalAchievementDelegation := range finalAchievementDelegations {
			if achievementDelegation.AchievementID == finalAchievementDelegation.AchievementID {
				added = true
				break
			}
		}
		if !added {
			finalAchievementDelegations = append(finalAchievementDelegations, achievementDelegation)
		}
	}

	return finalAchievementDelegations, true, nil
}

func CheckIfAchievementsExistsInDB() (bool, error) {

	var achievementStruct []models.Achievement

	achievementRecord := Instance.Find(&achievementStruct)
	if achievementRecord.Error != nil {
		return false, achievementRecord.Error
	} else if achievementRecord.RowsAffected == 0 {
		return false, nil
	}

	return true, nil

}

func RegisterAchievementInDB(achievement models.Achievement) (models.Achievement, error) {

	dbRecord := Instance.Create(&achievement)

	if dbRecord.Error != nil {
		return models.Achievement{}, dbRecord.Error
	} else if dbRecord.RowsAffected != 1 {
		return models.Achievement{}, errors.New("Failed to update DB.")
	}

	return achievement, nil
}

func SaveAchievementInDB(achievement models.Achievement) (models.Achievement, error) {
	dbRecord := Instance.Save(&achievement)

	if dbRecord.Error != nil {
		return models.Achievement{}, dbRecord.Error
	} else if dbRecord.RowsAffected != 1 {
		return models.Achievement{}, errors.New("Failed to update DB.")
	}

	return achievement, nil
}

// Get achievement by ID
func GetAchievementByID(achievementID uuid.UUID) (models.Achievement, error) {

	var achievementStruct models.Achievement

	achievementRecord := Instance.Where("achievements.enabled = ?", true).Where("achievements.ID = ?", achievementID).Find(&achievementStruct)
	if achievementRecord.Error != nil {
		return models.Achievement{}, achievementRecord.Error
	} else if achievementRecord.RowsAffected == 0 {
		return models.Achievement{}, nil
	}

	return achievementStruct, nil

}

// Get all achievements, enabled or disabled
func GetAllAchievements() ([]models.Achievement, error) {
	var achievementStruct = []models.Achievement{}

	achievementRecord := Instance.Find(&achievementStruct)
	if achievementRecord.Error != nil {
		return achievementStruct, achievementRecord.Error
	}

	return achievementStruct, nil
}

func RegisterAchievementDelegationInDB(achievementDelegation models.AchievementDelegation) (models.AchievementDelegation, error) {

	dbRecord := Instance.Create(&achievementDelegation)

	if dbRecord.Error != nil {
		return models.AchievementDelegation{}, dbRecord.Error
	} else if dbRecord.RowsAffected != 1 {
		return models.AchievementDelegation{}, errors.New("Failed to update DB.")
	}

	return achievementDelegation, nil
}

func GetAchievementDelegationByAchievementIDAndUserID(userID uuid.UUID, achievementID uuid.UUID) (achievementDelegations []models.AchievementDelegation, err error) {
	achievementDelegations = []models.AchievementDelegation{}

	achievementRecord := Instance.Where("achievement_delegations.enabled = ?", true).
		Where("achievement_delegations.user_id = ?", userID).
		Joins("JOIN users on achievement_delegations.user_id = users.ID").
		Where("users.enabled = ?", true).
		Joins("JOIN achievements on achievement_delegations.achievement_id = achievements.ID").
		Where("achievements.enabled = ?", true).
		Where("achievements.ID = ?", achievementID).
		Find(&achievementDelegations)

	if achievementRecord.Error != nil {
		return achievementDelegations, achievementRecord.Error
	}

	return
}

// GetAchievementDelegationByIDAndUserID fetches a single delegation owned by the
// user. found is false when no enabled delegation with that id belongs to the user.
func GetAchievementDelegationByIDAndUserID(delegationID uuid.UUID, userID uuid.UUID) (delegation models.AchievementDelegation, found bool, err error) {
	achievementRecord := Instance.Where("achievement_delegations.enabled = ?", true).
		Where("achievement_delegations.id = ?", delegationID).
		Where("achievement_delegations.user_id = ?", userID).
		Find(&delegation)

	if achievementRecord.Error != nil {
		return models.AchievementDelegation{}, false, achievementRecord.Error
	} else if achievementRecord.RowsAffected == 0 {
		return models.AchievementDelegation{}, false, nil
	}

	return delegation, true, nil
}

// DisableAchievementDelegationByID revokes one delegation: it stays in the table, switched off,
// so every read (which filters on enabled) stops showing it. Returns false when no enabled
// delegation with that ID exists.
func DisableAchievementDelegationByID(delegationID uuid.UUID) (bool, error) {
	record := Instance.Model(&models.AchievementDelegation{}).
		Where("achievement_delegations.id = ?", delegationID).
		Where("achievement_delegations.enabled = ?", true).
		Update("enabled", false)
	if record.Error != nil {
		return false, record.Error
	}
	return record.RowsAffected == 1, nil
}

// SetAchievementDelegationsSeenForUser marks the given delegations seen, only those that
// belong to the user. It takes the ids /achievements actually showed, so an achievement
// granted while the page was open stays new. Returns how many rows changed.
func SetAchievementDelegationsSeenForUser(userID uuid.UUID, delegationIDs []uuid.UUID) (updates int64, err error) {
	if len(delegationIDs) == 0 {
		return 0, nil
	}

	record := Instance.Model(&models.AchievementDelegation{}).
		Where("achievement_delegations.enabled = ?", true).
		Where("achievement_delegations.user_id = ?", userID).
		Where("achievement_delegations.seen = ?", false).
		Where("achievement_delegations.id IN ?", delegationIDs).
		Update("seen", true)
	if record.Error != nil {
		return 0, record.Error
	}

	return record.RowsAffected, nil
}

func VerifyIfAchievedByUser(achievementID uuid.UUID, userID uuid.UUID) (bool, error) {
	achievementDelegations := []models.AchievementDelegation{}

	achievementRecord := Instance.
		Where("achievement_delegations.enabled = ?", true).
		Where("achievement_delegations.user_id = ?", userID).
		Joins("JOIN users on achievement_delegations.user_id = users.ID").
		Where("users.enabled = ?", true).
		Where("users.id = ?", userID).
		Joins("JOIN achievements on achievement_delegations.achievement_id = achievements.ID").
		Where("achievements.enabled = ?", true).
		Where("achievements.ID = ?", achievementID).
		Find(&achievementDelegations)

	if achievementRecord.Error != nil {
		return false, achievementRecord.Error
	}

	return (len(achievementDelegations) > 0), nil
}
