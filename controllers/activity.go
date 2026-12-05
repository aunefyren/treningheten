package controllers

import (
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/logger"
	"github.com/aunefyren/treningheten/middlewares"
	"github.com/aunefyren/treningheten/models"
	"github.com/aunefyren/treningheten/utilities"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// activityFeedSorts is the whitelist of sort keys the feed accepts. Anything else is a 400,
// so the DB layer never sees an unmapped column.
var activityFeedSorts = map[string]bool{
	"date":     true,
	"distance": true,
	"duration": true,
	"weight":   true,
	"reps":     true,
}

// parseActivityFeedTime accepts either a full RFC3339 timestamp or a bare YYYY-MM-DD date
// (treated as that day at midnight), which is what the date-range inputs on the page send.
func parseActivityFeedTime(value string) (time.Time, error) {
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed, nil
	}
	return time.Parse("2006-01-02", value)
}

// parseActivityFeedFilter reads and validates the feed query parameters into an
// ActivityFeedFilter. A returned error carries a client-facing message and always maps to a
// 400. Limit is clamped to [1, 100] and an out-of-range offset falls back to 0, so the DB
// layer never sees a nonsensical page window.
func parseActivityFeedFilter(context *gin.Context) (models.ActivityFeedFilter, error) {
	filter := models.ActivityFeedFilter{
		Sort:   "date",
		Order:  "desc",
		Limit:  30,
		Offset: 0,
	}

	if value := strings.TrimSpace(context.Query("action_id")); value != "" {
		actionID, err := uuid.Parse(value)
		if err != nil {
			return filter, errors.New("Invalid action id.")
		}
		filter.ActionID = &actionID
	}

	if value := strings.TrimSpace(context.Query("exercise_day_id")); value != "" {
		exerciseDayID, err := uuid.Parse(value)
		if err != nil {
			return filter, errors.New("Invalid exercise day id.")
		}
		filter.ExerciseDayID = &exerciseDayID
	}

	if value := strings.TrimSpace(context.Query("start")); value != "" {
		parsed, err := parseActivityFeedTime(value)
		if err != nil {
			return filter, errors.New("Invalid start date.")
		}
		filter.Start = &parsed
	}

	if value := strings.TrimSpace(context.Query("end")); value != "" {
		parsed, err := parseActivityFeedTime(value)
		if err != nil {
			return filter, errors.New("Invalid end date.")
		}
		filter.End = &parsed
	}

	filter.Query = strings.TrimSpace(context.Query("q"))

	if strings.EqualFold(strings.TrimSpace(context.Query("has_distance")), "true") {
		filter.HasDistance = true
	}

	tag, err := models.ParseTagFilter(context.Query("tag"))
	if err != nil {
		return filter, err
	}
	filter.Tag = tag

	if value := strings.ToLower(strings.TrimSpace(context.Query("sort"))); value != "" {
		if !activityFeedSorts[value] {
			return filter, errors.New("Invalid sort.")
		}
		filter.Sort = value
	}

	if value := strings.ToLower(strings.TrimSpace(context.Query("order"))); value != "" {
		if value != "asc" && value != "desc" {
			return filter, errors.New("Invalid order.")
		}
		filter.Order = value
	}

	if value := strings.TrimSpace(context.Query("limit")); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil {
			filter.Limit = parsed
		}
	}
	if filter.Limit < 1 {
		filter.Limit = 1
	}
	if filter.Limit > 100 {
		filter.Limit = 100
	}

	if value := strings.TrimSpace(context.Query("offset")); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil && parsed >= 0 {
			filter.Offset = parsed
		}
	}

	return filter, nil
}

// APIGetActivityFeed powers the /exercises timeline: a filtered, sorted, paginated list of
// workout sessions, each carrying its own activities and the metrics rolled up across them.
// The unit is the session, so a workout logged with the front page's "+" button — which
// creates no activities at all — still appears. See database.GetSessionFeedForUser and
// docs/exercises.md.
func APIGetActivityFeed(context *gin.Context) {
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		context.Abort()
		return
	}

	filter, err := parseActivityFeedFilter(context)
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		context.Abort()
		return
	}

	sessions, total, err := database.GetSessionFeedForUser(userID, filter)
	if err != nil {
		logger.Log.Info("Failed to get activity feed. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get activities."})
		context.Abort()
		return
	}
	// The tag filter offers the tags used on the filtered type (all types without one).
	availableTags, err := database.GetUsedTagsForUser(userID, filter.ActionID)
	if err != nil {
		logger.Log.Info("Failed to get used tags. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get activities."})
		context.Abort()
		return
	}

	if sessions == nil {
		sessions = []models.SessionFeedItem{}
	}
	for i := range sessions {
		sessions[i].Headline = sessionHeadlineForFeedItem(sessions[i])
	}
	hasMore := int64(filter.Offset+len(sessions)) < total

	context.JSON(http.StatusOK, gin.H{
		"message":        "Activities retrieved.",
		"sessions":       sessions,
		"total":          total,
		"has_more":       hasMore,
		"available_tags": availableTags,
	})
}

// sharedActivityFeedLimit caps the front-page feed. It is a glanceable weekly digest, not a
// browsable archive — /exercises is the searchable feed for that. Without a cap the module
// grows with every season a user has ever played.
const sharedActivityFeedLimit = 50

// buildActivitiesFromExerciseDays flattens exercise days into the front-page activity shape,
// newest first. Only enabled, switched-on, non-private sessions become activities. Strava
// links are included per the session owner's StravaPublic setting, not the viewer's; a
// session whose operations resolve no Action falls back to the general "Workout" action so
// an activity is never actionless.
//
// Private sessions are dropped unconditionally, including for the owner's own view of their
// own feed: this builder backs three endpoints and every one of them is a social surface, so
// one rule beats a viewer-aware branch. Your private sessions stay in the /exercises timeline
// and the builder. A private session's partner tags therefore never show either.
//
// Partners (docs/partners.md) are the one viewer-aware part: an entry names only the tagged
// users who are the viewer's own season peers (or the viewer), and counts the rest in
// HiddenPartners. Sessions tagging each other on the same day merge into one joint entry
// (see mergeJointActivities).
func buildActivitiesFromExerciseDays(exerciseDays []models.ExerciseDay, viewerID uuid.UUID) ([]models.Activity, error) {
	exerciseDayObjects, err := ConvertExerciseDaysToExerciseDayObjects(exerciseDays)
	if err != nil {
		return nil, errors.New("Failed to convert exercise day to exercise day objects.")
	}

	generalAction, err := database.GetActionByStravaName("Workout")
	if err != nil {
		return nil, errors.New("Failed to get general action object.")
	} else if generalAction == nil {
		return nil, errors.New("Failed to find general action object.")
	}

	entries := []feedEntry{}
	for _, exerciseDayObject := range exerciseDayObjects {
		for _, exercise := range exerciseDayObject.Exercises {
			if !exercise.IsOn || !exercise.Enabled || exercise.Private {
				continue
			}

			activity := models.Activity{}
			activity.ExerciseID = exercise.ID
			activity.User = exerciseDayObject.User
			activity.Time = exercise.Time
			activity.Actions = []models.Action{}

			if exerciseDayObject.User.StravaPublic != nil && *exerciseDayObject.User.StravaPublic {
				activity.StravaIDs = exercise.StravaID
			} else {
				activity.StravaIDs = []string{}
			}

			activity.HevyWorkoutID = exercise.HevyWorkoutID
			activity.Headline = exercise.Headline

			if len(exercise.Operations) > 0 {
				for _, operation := range exercise.Operations {
					if operation.Action != nil {
						activity.Actions = append(activity.Actions, *operation.Action)
					} else {
						activity.Actions = append(activity.Actions, *generalAction)
					}
				}
			} else {
				activity.Actions = append(activity.Actions, *generalAction)
			}

			entries = append(entries, feedEntry{
				activity: activity,
				day:      exerciseDayObject.Date.Format("2006-01-02"),
				partners: exercise.Partners,
			})
		}
	}

	activities, err := mergeJointActivities(entries, viewerID)
	if err != nil {
		return nil, err
	}

	sort.Slice(activities, func(i, j int) bool {
		return activities[j].Time.Before(activities[i].Time)
	})

	return activities, nil
}

// feedEntry is one session on its way into the feed, with what the partner merge needs.
type feedEntry struct {
	activity models.Activity
	day      string // the session's exercise day, YYYY-MM-DD
	partners []models.PublicUser
}

func (entry feedEntry) tags(userID uuid.UUID) bool {
	for _, partner := range entry.partners {
		if partner.ID == userID {
			return true
		}
	}
	return false
}

// mergeJointActivities folds sessions that tag each other on the same day into one entry: A's
// session tags B and B's session that day tags A. Groups merge transitively. The entry is the
// group's earliest session (its headline and logos), with the others' owners as Participants
// and every member's Strava links. A one-sided tag merges nothing; it shows as a partner.
// Partners are then limited to people the viewer may see: their season peers and themself.
func mergeJointActivities(entries []feedEntry, viewerID uuid.UUID) ([]models.Activity, error) {
	parent := make([]int, len(entries))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		if parent[i] != i {
			parent[i] = find(parent[i])
		}
		return parent[i]
	}

	type ownerDay struct {
		owner uuid.UUID
		day   string
	}
	byOwnerDay := map[ownerDay][]int{}
	anyPartners := false
	for i, entry := range entries {
		key := ownerDay{entry.activity.User.ID, entry.day}
		byOwnerDay[key] = append(byOwnerDay[key], i)
		if len(entry.partners) > 0 {
			anyPartners = true
		}
	}
	for i, entry := range entries {
		for _, partner := range entry.partners {
			for _, j := range byOwnerDay[ownerDay{partner.ID, entry.day}] {
				if entries[j].tags(entry.activity.User.ID) {
					parent[find(i)] = find(j)
				}
			}
		}
	}

	visible := map[uuid.UUID]bool{viewerID: true}
	if anyPartners && viewerID != uuid.Nil {
		peers, err := seasonPeerSet(viewerID)
		if err != nil {
			return nil, errors.New("Failed to get season peers.")
		}
		for peerID := range peers {
			visible[peerID] = true
		}
	}

	groups := map[int][]int{}
	order := []int{}
	for i := range entries {
		root := find(i)
		if _, found := groups[root]; !found {
			order = append(order, root)
		}
		groups[root] = append(groups[root], i)
	}

	activities := make([]models.Activity, 0, len(order))
	for _, root := range order {
		members := groups[root]
		primary := members[0]
		for _, member := range members[1:] {
			if entries[member].activity.Time.Before(entries[primary].activity.Time) {
				primary = member
			}
		}

		activity := entries[primary].activity
		activity.Participants = []models.PublicUser{}
		activity.Partners = []models.PublicUser{}
		inEntry := map[uuid.UUID]bool{activity.User.ID: true}
		for _, member := range members {
			if member == primary {
				continue
			}
			other := entries[member].activity
			if !inEntry[other.User.ID] {
				inEntry[other.User.ID] = true
				activity.Participants = append(activity.Participants, other.User)
			}
			activity.StravaIDs = append(activity.StravaIDs, other.StravaIDs...)
		}

		listed := map[uuid.UUID]bool{}
		for _, member := range members {
			for _, partner := range entries[member].partners {
				if inEntry[partner.ID] || listed[partner.ID] {
					continue
				}
				listed[partner.ID] = true
				if visible[partner.ID] {
					activity.Partners = append(activity.Partners, partner)
				} else {
					activity.HiddenPartners++
				}
			}
		}
		activities = append(activities, activity)
	}
	return activities, nil
}

// APIGetSharedActivities returns this week's activities from everyone the authenticated user
// has ever shared a season with (plus their own). Co-membership of a season is the app's
// implicit social relation — there is no friend-request system — and the season need not be
// ongoing, so the feed keeps working between seasons. Appearing here still requires the
// session owner's `share_activities` opt-in.
func APIGetSharedActivities(context *gin.Context) {
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	now := time.Now()
	mondayStart, err := utilities.FindEarlierMonday(now)
	if err != nil {
		logger.Log.Info("Failed to find Monday. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to find Monday."})
		context.Abort()
		return
	}

	sundayEnd, err := utilities.FindNextSunday(now)
	if err != nil {
		logger.Log.Info("Failed to find Sunday. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to find Sunday."})
		context.Abort()
		return
	}

	peerIDs, err := database.GetSeasonPeerUserIDsForUser(userID)
	if err != nil {
		logger.Log.Info("Failed to get season peers. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get season peers."})
		context.Abort()
		return
	}

	exerciseDays, err := database.GetExerciseDaysForSharingUsersInListUsingDates(peerIDs, mondayStart, sundayEnd)
	if err != nil {
		logger.Log.Info("Failed to get exercise days from time frame. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get exercise days from time frame."})
		context.Abort()
		return
	}

	activities, err := buildActivitiesFromExerciseDays(exerciseDays, userID)
	if err != nil {
		logger.Log.Info("Failed to build activities. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		context.Abort()
		return
	}

	if len(activities) > sharedActivityFeedLimit {
		activities = activities[:sharedActivityFeedLimit]
	}

	context.JSON(http.StatusOK, gin.H{"message": "Activities retrieved.", "activities": activities})
}
