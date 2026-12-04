package controllers

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/files"
	"github.com/aunefyren/treningheten/logger"
	"github.com/aunefyren/treningheten/middlewares"
	"github.com/aunefyren/treningheten/models"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const (
	// partnerMinOverlapShare is how much of the shorter of two sessions must overlap the
	// other for them to look like one workout.
	partnerMinOverlapShare = 0.5
	// partnerSamePlaceMeters is how close two GPS tracks must start to count as the same
	// place.
	partnerSamePlaceMeters = 250.0
)

// exercisePartnerUsers returns the users tagged on a session, in tag order.
func exercisePartnerUsers(exerciseID uuid.UUID) ([]models.PublicUser, error) {
	userIDs, err := database.GetExercisePartnerUserIDs(exerciseID)
	if err != nil {
		return []models.PublicUser{}, err
	}
	users, err := database.GetUsersByIDs(userIDs)
	if err != nil {
		return []models.PublicUser{}, err
	}
	byID := map[uuid.UUID]models.PublicUser{}
	for _, user := range users {
		byID[user.ID] = user
	}
	ordered := make([]models.PublicUser, 0, len(userIDs))
	for _, userID := range userIDs {
		if user, found := byID[userID]; found {
			ordered = append(ordered, user)
		}
	}
	return ordered, nil
}

// seasonPeerSet is the users someone shares or shared a season with, themselves excluded.
func seasonPeerSet(userID uuid.UUID) (map[uuid.UUID]bool, error) {
	peerIDs, err := database.GetSeasonPeerUserIDsForUser(userID)
	if err != nil {
		return nil, err
	}
	peers := map[uuid.UUID]bool{}
	for _, peerID := range peerIDs {
		if peerID != userID {
			peers[peerID] = true
		}
	}
	return peers, nil
}

// APISetExercisePartners replaces the partner list of the caller's session. Only season
// peers can be tagged. Newly tagged users get a push, unless the session is private.
func APISetExercisePartners(context *gin.Context) {
	var request models.ExercisePartnersRequest

	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify user ID."})
		context.Abort()
		return
	}

	exerciseID, err := uuid.Parse(context.Param("exercise_id"))
	if err != nil {
		logger.Log.Info("Failed to verify exercise ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify exercise ID."})
		context.Abort()
		return
	}

	if err := bindJSON(context, &request); err != nil {
		logger.Log.Info("Failed to parse request. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse request."})
		context.Abort()
		return
	}

	exercise, err := database.GetExerciseByIDAndUserID(exerciseID, userID)
	if err != nil {
		logger.Log.Error("Failed to get exercise. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get exercise."})
		context.Abort()
		return
	} else if exercise == nil {
		context.JSON(http.StatusNotFound, gin.H{"error": "Exercise not found."})
		context.Abort()
		return
	}

	peers, err := seasonPeerSet(userID)
	if err != nil {
		logger.Log.Error("Failed to get season peers. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get season peers."})
		context.Abort()
		return
	}
	for _, partnerID := range request.UserIDs {
		if partnerID == userID {
			context.JSON(http.StatusBadRequest, gin.H{"error": "You can't tag yourself."})
			context.Abort()
			return
		}
		if !peers[partnerID] {
			context.JSON(http.StatusBadRequest, gin.H{"error": "You can only tag people you share a season with."})
			context.Abort()
			return
		}
	}

	// A disabled account is still a peer on paper, but can't be tagged.
	if len(request.UserIDs) > 0 {
		live, err := database.GetEnabledUsersByIDs(request.UserIDs)
		if err != nil {
			logger.Log.Error("Failed to get users. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get users."})
			context.Abort()
			return
		}
		liveIDs := map[uuid.UUID]bool{}
		for _, user := range live {
			liveIDs[user.ID] = true
		}
		for _, partnerID := range request.UserIDs {
			if !liveIDs[partnerID] {
				context.JSON(http.StatusBadRequest, gin.H{"error": "You can only tag people you share a season with."})
				context.Abort()
				return
			}
		}
	}

	added, err := database.SetExercisePartners(exerciseID, userID, request.UserIDs)
	if err != nil {
		logger.Log.Error("Failed to save partners. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save partners."})
		context.Abort()
		return
	}

	if len(added) > 0 && !exercise.Private {
		goSafely("partner push", func() { notifyTaggedPartners(userID, exerciseID, added) })
	}

	partners, err := exercisePartnerUsers(exerciseID)
	if err != nil {
		logger.Log.Error("Failed to get partners. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get partners."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "Partners saved.", "partners": partners})
}

// APIRemoveSelfFromExercisePartners lets a tagged user remove their own tag from someone
// else's session.
func APIRemoveSelfFromExercisePartners(context *gin.Context) {
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify user ID."})
		context.Abort()
		return
	}

	exerciseID, err := uuid.Parse(context.Param("exercise_id"))
	if err != nil {
		logger.Log.Info("Failed to verify exercise ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify exercise ID."})
		context.Abort()
		return
	}

	removed, err := database.RemoveExercisePartner(exerciseID, userID)
	if err != nil {
		logger.Log.Error("Failed to remove partner tag. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to remove the tag."})
		context.Abort()
		return
	} else if !removed {
		context.JSON(http.StatusNotFound, gin.H{"error": "You aren't tagged on this workout."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "Tag removed."})
}

// APIGetExercisePartnerOptions returns, for the caller's session, the season peers who can
// be tagged and the ones whose own sessions suggest they trained along.
func APIGetExercisePartnerOptions(context *gin.Context) {
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify user ID."})
		context.Abort()
		return
	}

	exerciseID, err := uuid.Parse(context.Param("exercise_id"))
	if err != nil {
		logger.Log.Info("Failed to verify exercise ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify exercise ID."})
		context.Abort()
		return
	}

	exercise, err := database.GetExerciseByIDAndUserID(exerciseID, userID)
	if err != nil {
		logger.Log.Error("Failed to get exercise. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get exercise."})
		context.Abort()
		return
	} else if exercise == nil {
		context.JSON(http.StatusNotFound, gin.H{"error": "Exercise not found."})
		context.Abort()
		return
	}

	options, err := exercisePartnerOptions(*exercise, userID)
	if err != nil {
		logger.Log.Error("Failed to get partner options. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get partner options."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "Partner options retrieved.", "options": options})
}

func exercisePartnerOptions(exercise models.Exercise, ownerID uuid.UUID) (models.ExercisePartnerOptions, error) {
	options := models.ExercisePartnerOptions{Peers: []models.PublicUser{}, Suggestions: []models.PartnerSuggestion{}}

	peers, err := seasonPeerSet(ownerID)
	if err != nil {
		return options, err
	}
	peerIDs := make([]uuid.UUID, 0, len(peers))
	for peerID := range peers {
		peerIDs = append(peerIDs, peerID)
	}
	peerUsers, err := database.GetEnabledUsersByIDs(peerIDs)
	if err != nil {
		return options, err
	}
	users := map[uuid.UUID]models.PublicUser{}
	for _, user := range peerUsers {
		users[user.ID] = user
		options.Peers = append(options.Peers, user)
	}
	sort.Slice(options.Peers, func(i, j int) bool {
		return strings.ToLower(options.Peers[i].FirstName+" "+options.Peers[i].LastName) < strings.ToLower(options.Peers[j].FirstName+" "+options.Peers[j].LastName)
	})

	tagged, err := database.GetExercisePartnerUserIDs(exercise.ID)
	if err != nil {
		return options, err
	}
	reasons, err := suggestPartners(exercise, ownerID, peerIDs, tagged)
	if err != nil {
		return options, err
	}
	for _, user := range options.Peers {
		if reason, found := reasons[user.ID]; found {
			options.Suggestions = append(options.Suggestions, models.PartnerSuggestion{User: users[user.ID], Reason: reason})
		}
	}
	return options, nil
}

// suggestPartners finds season peers whose own visible session on the same day overlaps
// this one by at least partnerMinOverlapShare of the shorter session. A peer is "same time
// and place" when both sessions have GPS tracks that start within partnerSamePlaceMeters.
// Already-tagged peers are left out. Only the reason leaves this function: never the peer's
// session, times or coordinates.
func suggestPartners(exercise models.Exercise, ownerID uuid.UUID, peerIDs []uuid.UUID, tagged []uuid.UUID) (map[uuid.UUID]string, error) {
	reasons := map[uuid.UUID]string{}

	start, end, ok := resolveSessionWindow(exercise, sessionFallbackSeconds(exercise))
	if !ok || len(peerIDs) == 0 {
		return reasons, nil
	}

	day, err := database.GetExerciseDayByID(exercise.ExerciseDayID)
	if err != nil || day == nil {
		return reasons, err
	}

	alreadyTagged := map[uuid.UUID]bool{ownerID: true}
	for _, userID := range tagged {
		alreadyTagged[userID] = true
	}

	candidates, err := database.GetPartnerCandidateSessions(peerIDs, day.Date)
	if err != nil {
		return reasons, err
	}

	ownLat, ownLng, ownGPS := 0.0, 0.0, false
	gpsLoaded := false
	for _, candidate := range candidates {
		if alreadyTagged[candidate.OwnerID] || reasons[candidate.OwnerID] == models.PartnerReasonSameTimeAndPlace {
			continue
		}
		otherStart, otherEnd, ok := resolveSessionWindow(candidate.Exercise, sessionFallbackSeconds(candidate.Exercise))
		if !ok || !windowsOverlapEnough(start, end, otherStart, otherEnd) {
			continue
		}

		reason := models.PartnerReasonSameTime
		if !gpsLoaded {
			ownLat, ownLng, ownGPS, err = database.GetExerciseStartLatLng(exercise.ID)
			if err != nil {
				return reasons, err
			}
			gpsLoaded = true
		}
		if ownGPS {
			lat, lng, otherGPS, err := database.GetExerciseStartLatLng(candidate.ID)
			if err != nil {
				return reasons, err
			}
			if otherGPS && models.HaversineMeters(ownLat, ownLng, lat, lng) <= partnerSamePlaceMeters {
				reason = models.PartnerReasonSameTimeAndPlace
			}
		}
		reasons[candidate.OwnerID] = reason
	}
	return reasons, nil
}

// windowsOverlapEnough reports whether two sessions overlap by at least
// partnerMinOverlapShare of the shorter one.
func windowsOverlapEnough(startA, endA, startB, endB time.Time) bool {
	shorter := endA.Sub(startA)
	if other := endB.Sub(startB); other < shorter {
		shorter = other
	}
	if shorter <= 0 {
		return false
	}
	overlap := windowOverlap(startA, endA, startB, endB)
	return overlap.Seconds() >= shorter.Seconds()*partnerMinOverlapShare
}

// notifyTaggedPartners tells each newly tagged user who tagged them. It reuses the account
// alerts opt-in; there is no separate subscription flag.
func notifyTaggedPartners(taggerID uuid.UUID, exerciseID uuid.UUID, partnerIDs []uuid.UUID) {
	if strings.ToLower(files.ConfigFile.TreninghetenEnvironment) == "test" {
		return
	}
	tagger, err := database.GetUserInformation(taggerID)
	if err != nil {
		logger.Log.Info("Failed to get tagger for partner push. Error: " + err.Error())
		return
	}
	for _, partnerID := range partnerIDs {
		body, highlight, err := partnerPushMessage(partnerID, tagger, exerciseID, time.Now())
		if err != nil {
			logger.Log.Info("Failed to build partner push. Error: " + err.Error())
			continue
		}
		subscriptions, err := database.GetAllSubscriptionsForAccountAlertsForUserID(partnerID)
		if err != nil {
			logger.Log.Info("Failed to get subscriptions for partner push. Error: " + err.Error())
			continue
		} else if len(subscriptions) == 0 {
			continue
		}
		if _, err := PushNotificationToSubscriptions("partner", body, "Treningheten", subscriptions, highlight, pushTTLDefault); err != nil {
			logger.Log.Info("Failed to push partner notification. Error: " + err.Error())
		}
	}
}
