package controllers

import (
	"net/http"
	"time"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/files"
	"github.com/aunefyren/treningheten/logger"
	"github.com/aunefyren/treningheten/middlewares"
	"github.com/aunefyren/treningheten/models"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// OnboardingState is what the onboarding page needs to lay out its steps
// (docs/onboarding.md). Each step saves through its own existing endpoint; this only says
// where the user stands.
type OnboardingState struct {
	FirstName   string     `json:"first_name"`
	OnboardedAt *time.Time `json:"onboarded_at"`
	// InviteSeason is the season the user's invite suggested, while they can still join it.
	InviteSeason    *models.SeasonListItem  `json:"invite_season"`
	JoinableSeasons []models.SeasonListItem `json:"joinable_seasons"`
	// JoinedSeasons are the seasons the user is in that aren't over yet.
	JoinedSeasons   []models.SeasonListItem `json:"joined_seasons"`
	StravaEnabled   bool                    `json:"strava_enabled"`
	StravaConnected bool                    `json:"strava_connected"`
	HevyEnabled     bool                    `json:"hevy_enabled"`
	HevyConnected   bool                    `json:"hevy_connected"`
}

// APIGetOnboarding returns the caller's onboarding state.
func APIGetOnboarding(context *gin.Context) {
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse session details."})
		context.Abort()
		return
	}

	user, err := database.GetUserByIDIncludingDisabled(userID)
	if err != nil || user == nil {
		logger.Log.Info("Failed to get user for onboarding.")
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get your account."})
		context.Abort()
		return
	}

	seasons, err := database.GetAllEnabledSeasons()
	if err != nil {
		logger.Log.Info("Failed to get seasons. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get seasons."})
		context.Abort()
		return
	}

	joinable, err := joinableSeasons(seasons, userID)
	if err != nil {
		logger.Log.Info("Failed to get joinable seasons. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get seasons."})
		context.Abort()
		return
	}

	joined, err := joinedOpenSeasons(seasons, userID)
	if err != nil {
		logger.Log.Info("Failed to get joined seasons. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get seasons."})
		context.Abort()
		return
	}

	state := OnboardingState{
		FirstName:       user.FirstName,
		OnboardedAt:     user.OnboardedAt,
		JoinableSeasons: joinable,
		JoinedSeasons:   joined,
		StravaEnabled:   files.ConfigFile.StravaEnabled,
		StravaConnected: user.StravaCode != nil && *user.StravaCode != "",
		HevyEnabled:     files.ConfigFile.HevyEnabled,
		HevyConnected:   user.HevyAPIKey != nil && *user.HevyAPIKey != "",
	}

	// The invite's season is offered first, but only while it is still one to join.
	invite, err := database.GetUsedInviteByRecipientID(userID)
	if err != nil {
		logger.Log.Info("Failed to get the user's invite. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get your invite."})
		context.Abort()
		return
	}
	if invite != nil && invite.SeasonID != nil {
		for i := range joinable {
			if joinable[i].ID == *invite.SeasonID {
				state.InviteSeason = &joinable[i]
				break
			}
		}
	}

	context.JSON(http.StatusOK, gin.H{"message": "Onboarding retrieved.", "onboarding": state})
}

// APICompleteOnboarding ends the onboarding takeover for the caller. Every step is optional,
// so finishing never depends on what was filled in. Calling it again changes nothing.
func APICompleteOnboarding(context *gin.Context) {
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse session details."})
		context.Abort()
		return
	}

	if err := database.SetUserOnboarded(userID, time.Now()); err != nil {
		logger.Log.Info("Failed to finish onboarding. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to finish setting up your account."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "You're all set."})
}

// joinedOpenSeasons lists the seasons the user has a goal in that aren't over yet.
func joinedOpenSeasons(seasons []models.Season, userID uuid.UUID) ([]models.SeasonListItem, error) {
	items := []models.SeasonListItem{}
	now := time.Now()
	for _, season := range seasons {
		if now.After(season.End) {
			continue
		}
		goals, err := database.GetGoalsFromWithinSeason(season.ID)
		if err != nil {
			return nil, err
		}
		if findUserGoalID(goals, userID) == nil {
			continue
		}
		items = append(items, buildSeasonListItem(season, goals, userID))
	}
	return items, nil
}
