package controllers

import (
	"errors"
	"net/http"
	"sort"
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

// errPartnerTagNotOpen is returned when an action targets a tag that has no open prompt:
// not tagged, already tagged back, dismissed, private, or outside the current week.
var errPartnerTagNotOpen = errors.New("This tag no longer needs an answer.")

// openPartnerTags returns the tagged user's open prompts, oldest first. A tag is open while
// it is on and not dismissed, the workout is visible (on, not private) and in the current
// week, and the user has no workout that day tagging the owner back. See docs/partners.md.
func openPartnerTags(userID uuid.UUID, now time.Time) ([]models.PartnerTagPrompt, error) {
	prompts := []models.PartnerTagPrompt{}

	monday, err := utilities.FindEarlierMonday(now)
	if err != nil {
		return prompts, err
	}
	tags, err := database.GetActivePartnerTagsForUser(userID, monday)
	if err != nil {
		return prompts, err
	}

	for _, tag := range tags {
		prompt, open, err := partnerTagPrompt(userID, tag.ExerciseID, now)
		if err != nil {
			return prompts, err
		}
		if open {
			prompts = append(prompts, prompt)
		}
	}
	return prompts, nil
}

// partnerTagPrompt builds the prompt for one session the user is tagged on, reporting
// whether it is open.
func partnerTagPrompt(userID uuid.UUID, exerciseID uuid.UUID, now time.Time) (models.PartnerTagPrompt, bool, error) {
	prompt := models.PartnerTagPrompt{ExerciseID: exerciseID}

	session, err := database.GetSessionWithOwner(exerciseID)
	if err != nil {
		return prompt, false, err
	} else if session == nil || !session.IsOn || session.Private || session.OwnerID == userID {
		return prompt, false, nil
	}

	tagged, err := database.GetExercisePartnerUserIDs(exerciseID)
	if err != nil {
		return prompt, false, err
	}
	isTagged := false
	for _, partnerID := range tagged {
		if partnerID == userID {
			isTagged = true
		}
	}
	if !isTagged {
		return prompt, false, nil
	}

	day, err := database.GetExerciseDayByID(session.ExerciseDayID)
	if err != nil || day == nil {
		return prompt, false, err
	}
	if dayLoggableError(day.Date, now) != nil {
		return prompt, false, nil
	}

	mine, err := ownSessionsOnDay(userID, day.Date)
	if err != nil {
		return prompt, false, err
	}
	for _, own := range mine {
		ownPartners, err := database.GetExercisePartnerUserIDs(own.ID)
		if err != nil {
			return prompt, false, err
		}
		for _, partnerID := range ownPartners {
			if partnerID == session.OwnerID {
				return prompt, false, nil // already tagged back: the entries merge
			}
		}
	}

	owner, err := database.GetUserInformation(session.OwnerID)
	if err != nil {
		return prompt, false, err
	}
	object, err := ConvertExerciseToExerciseObject(session.Exercise)
	if err != nil {
		return prompt, false, err
	}

	prompt.Owner = owner
	prompt.Date = object.Time
	prompt.Headline = object.Headline
	if target := tagBackTarget(session.Exercise, mine); target != nil {
		prompt.MyExerciseID = &target.ID
	} else {
		prompt.CanCopy = true
	}
	return prompt, true, nil
}

// ownSessionsOnDay is the user's own workouts (enabled, on) on a calendar day.
func ownSessionsOnDay(userID uuid.UUID, date time.Time) ([]models.Exercise, error) {
	day, err := database.GetExerciseDayByDateAndUserID(userID, date)
	if err != nil || day == nil {
		return []models.Exercise{}, err
	}
	sessions, err := database.GetExerciseByExerciseDayID(day.ID)
	if err != nil {
		return []models.Exercise{}, err
	}
	on := []models.Exercise{}
	for _, session := range sessions {
		if session.IsOn {
			on = append(on, session)
		}
	}
	return on, nil
}

// tagBackTarget picks which of the user's own workouts that day to tag the owner on: the one
// overlapping theirs the most, else the earliest. Nil when the user logged nothing.
func tagBackTarget(theirs models.Exercise, mine []models.Exercise) *models.Exercise {
	if len(mine) == 0 {
		return nil
	}
	sort.SliceStable(mine, func(i, j int) bool {
		if mine[i].Time == nil || mine[j].Time == nil {
			return mine[i].Time != nil
		}
		return mine[i].Time.Before(*mine[j].Time)
	})

	best := &mine[0]
	start, end, ok := resolveSessionWindow(theirs, sessionFallbackSeconds(theirs))
	if !ok {
		return best
	}
	var bestOverlap time.Duration
	for i := range mine {
		ownStart, ownEnd, ok := resolveSessionWindow(mine[i], sessionFallbackSeconds(mine[i]))
		if !ok {
			continue
		}
		if overlap := windowOverlap(start, end, ownStart, ownEnd); overlap > bestOverlap {
			bestOverlap = overlap
			best = &mine[i]
		}
	}
	return best
}

// APIGetOpenPartnerTags lists the caller's open tag prompts for the front page.
func APIGetOpenPartnerTags(context *gin.Context) {
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify user ID."})
		context.Abort()
		return
	}

	prompts, err := openPartnerTags(userID, time.Now())
	if err != nil {
		logger.Log.Error("Failed to get open partner tags. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get your tags."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "Tags retrieved.", "tags": prompts})
}

// partnerPromptRequest reads the caller and the tagged session from a prompt route and
// returns the open prompt, or writes the error response and returns false.
func partnerPromptRequest(context *gin.Context) (uuid.UUID, models.PartnerTagPrompt, bool) {
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify user ID."})
		context.Abort()
		return uuid.Nil, models.PartnerTagPrompt{}, false
	}
	exerciseID, err := uuid.Parse(context.Param("exercise_id"))
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify exercise ID."})
		context.Abort()
		return uuid.Nil, models.PartnerTagPrompt{}, false
	}
	prompt, open, err := partnerTagPrompt(userID, exerciseID, time.Now())
	if err != nil {
		logger.Log.Error("Failed to resolve partner tag. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get the tag."})
		context.Abort()
		return uuid.Nil, models.PartnerTagPrompt{}, false
	} else if !open {
		context.JSON(http.StatusNotFound, gin.H{"error": errPartnerTagNotOpen.Error()})
		context.Abort()
		return uuid.Nil, models.PartnerTagPrompt{}, false
	}
	return userID, prompt, true
}

// tagOwnerOnSession adds the tag's owner to the partners of one of the caller's sessions and
// notifies them when the tag is new and the session isn't private.
func tagOwnerOnSession(userID uuid.UUID, session models.Exercise, ownerID uuid.UUID) error {
	current, err := database.GetExercisePartnerUserIDs(session.ID)
	if err != nil {
		return err
	}
	added, err := database.SetExercisePartners(session.ID, userID, append(current, ownerID))
	if err != nil {
		return err
	}
	if len(added) > 0 && !session.Private {
		goSafely("partner push", func() { notifyTaggedPartners(userID, session.ID, added) })
	}
	return nil
}

// APITagBackPartner tags the owner back on the caller's own workout that day.
func APITagBackPartner(context *gin.Context) {
	userID, prompt, ok := partnerPromptRequest(context)
	if !ok {
		return
	}
	if prompt.MyExerciseID == nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You have no workout that day to tag them on."})
		context.Abort()
		return
	}
	session, err := database.GetExerciseByIDAndUserID(*prompt.MyExerciseID, userID)
	if err != nil || session == nil {
		logger.Log.Error("Failed to get own exercise for tag-back.")
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get your workout."})
		context.Abort()
		return
	}
	if err := tagOwnerOnSession(userID, *session, prompt.Owner.ID); err != nil {
		logger.Log.Error("Failed to tag back. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to tag them back."})
		context.Abort()
		return
	}
	context.JSON(http.StatusOK, gin.H{"message": "Tagged back.", "exercise_id": session.ID})
}

// APIDismissPartnerTag hides the prompt for a tag and keeps the tag.
func APIDismissPartnerTag(context *gin.Context) {
	userID, prompt, ok := partnerPromptRequest(context)
	if !ok {
		return
	}
	if _, err := database.DismissPartnerTag(prompt.ExerciseID, userID); err != nil {
		logger.Log.Error("Failed to dismiss tag. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to dismiss the tag."})
		context.Abort()
		return
	}
	context.JSON(http.StatusOK, gin.H{"message": "Dismissed."})
}

// APICopyPartnerWorkout adds a copy of the tagged workout to the caller's own workouts and
// tags the owner on it, so the two entries merge.
func APICopyPartnerWorkout(context *gin.Context) {
	userID, prompt, ok := partnerPromptRequest(context)
	if !ok {
		return
	}
	if !prompt.CanCopy {
		context.JSON(http.StatusBadRequest, gin.H{"error": "You already logged a workout that day; tag them back on it instead."})
		context.Abort()
		return
	}

	copied, status, err := copyPartnerWorkout(userID, prompt.ExerciseID, time.Now())
	if err != nil {
		if status == http.StatusInternalServerError {
			logger.Log.Error("Failed to copy workout. Error: " + err.Error())
		}
		context.JSON(status, gin.H{"error": err.Error()})
		context.Abort()
		return
	}
	if err := tagOwnerOnSession(userID, copied, prompt.Owner.ID); err != nil {
		logger.Log.Error("Failed to tag the owner on the copy. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to tag them on your copy."})
		context.Abort()
		return
	}

	context.JSON(http.StatusCreated, gin.H{"message": "Workout added.", "exercise_id": copied.ID, "exercise_day_id": copied.ExerciseDayID})
}

// copyPartnerWorkout copies someone's workout into the user's own day: time, duration,
// note, activities and sets. Not copied: Strava/Hevy links, streams and their rollups,
// soundtrack, gear. It follows the normal logging rules (current week, three counting
// workouts a day) and counts toward the goal like a manually logged workout. The HTTP status
// travels with the error.
func copyPartnerWorkout(userID uuid.UUID, exerciseID uuid.UUID, now time.Time) (models.Exercise, int, error) {
	failed := func(err error) (models.Exercise, int, error) {
		return models.Exercise{}, http.StatusInternalServerError, err
	}

	source, err := database.GetSessionWithOwner(exerciseID)
	if err != nil {
		return failed(err)
	} else if source == nil {
		return models.Exercise{}, http.StatusNotFound, errors.New("Workout not found.")
	}
	sourceDay, err := database.GetExerciseDayByID(source.ExerciseDayID)
	if err != nil {
		return failed(err)
	} else if sourceDay == nil {
		return models.Exercise{}, http.StatusNotFound, errors.New("Workout not found.")
	}
	if err := dayLoggableError(sourceDay.Date, now); err != nil {
		return models.Exercise{}, http.StatusBadRequest, err
	}

	day, err := database.GetExerciseDayByDateAndUserID(userID, sourceDay.Date)
	if err != nil {
		return failed(err)
	}
	if day == nil {
		day = &models.ExerciseDay{Enabled: true, UserID: &userID, Date: sourceDay.Date}
		day.ID = uuid.New()
		if err := database.CreateExerciseDayInDB(*day); err != nil {
			return failed(err)
		}
	} else {
		dayObject, err := ConvertExerciseDayToExerciseDayObject(*day)
		if err != nil {
			return failed(err)
		}
		if dayObject.ExerciseInterval >= maxWorkoutsPerDay {
			return models.Exercise{}, http.StatusBadRequest, errors.New(dayWorkoutLimitMessage)
		}
	}

	exercise := models.Exercise{
		Note:             source.Note,
		Duration:         source.Duration,
		Enabled:          true,
		IsOn:             true,
		CountsTowardGoal: true,
		ExerciseDayID:    day.ID,
		Time:             source.Time,
	}
	if exercise.Time == nil {
		exercise.Time = &sourceDay.Date
	}
	exercise.ID = uuid.New()
	exercise, err = database.CreateExerciseInDB(exercise)
	if err != nil {
		return failed(err)
	}

	operations, err := database.GetOperationsByExerciseID(source.ID)
	if err != nil {
		return failed(err)
	}
	for _, sourceOperation := range operations {
		operation := models.Operation{
			Enabled:      true,
			ExerciseID:   exercise.ID,
			Type:         sourceOperation.Type,
			WeightUnit:   sourceOperation.WeightUnit,
			DistanceUnit: sourceOperation.DistanceUnit,
			Equipment:    sourceOperation.Equipment,
			Note:         sourceOperation.Note,
			Description:  sourceOperation.Description,
			Tags:         sourceOperation.Tags,
			Duration:     sourceOperation.Duration,
			Position:     sourceOperation.Position,
		}
		if sourceOperation.ActionID != nil {
			actionID, name, err := copyableActionID(*sourceOperation.ActionID, userID)
			if err != nil {
				return failed(err)
			}
			operation.ActionID = actionID
			if actionID == nil && name != "" && (operation.Note == nil || strings.TrimSpace(*operation.Note) == "") {
				operation.Note = &name // shown as the activity's title when it has no type
			}
		}
		operation.ID = uuid.New()
		operation, err = database.CreateOperationInDB(operation)
		if err != nil {
			return failed(err)
		}

		sets, err := database.GetOperationSetsByOperationID(sourceOperation.ID)
		if err != nil {
			return failed(err)
		}
		for _, sourceSet := range sets {
			set := models.OperationSet{
				Enabled:     true,
				OperationID: operation.ID,
				Repetitions: sourceSet.Repetitions,
				Weight:      sourceSet.Weight,
				Distance:    sourceSet.Distance,
				Time:        sourceSet.Time,
				MovingTime:  sourceSet.MovingTime,
				Position:    sourceSet.Position,
				Floors:      sourceSet.Floors,
				Steps:       sourceSet.Steps,
			}
			set.ID = uuid.New()
			if _, err := database.CreateOperationSetInDB(set); err != nil {
				return failed(err)
			}
		}
	}

	return exercise, http.StatusCreated, nil
}

// copyableActionID maps the owner's activity type to one the user may use: a catalog type
// or the user's own as it is; a type private to the owner becomes a namesake the user can
// see, else none. The name is returned so a typeless copy can keep it as its title.
func copyableActionID(actionID uuid.UUID, userID uuid.UUID) (*uuid.UUID, string, error) {
	action, err := database.GetActionByID(actionID)
	if err != nil {
		return nil, "", err
	}
	if action.UserID == nil || *action.UserID == userID {
		return &action.ID, action.Name, nil
	}
	namesake, err := database.GetVisibleActionByName(action.Name, userID)
	if err != nil {
		return nil, action.Name, nil // no usable namesake: the copy keeps the name instead
	}
	return &namesake.ID, action.Name, nil
}

// partnerPushMessage is the push a newly tagged user gets, worded like their front-page prompt
// ("Kari says you played some football together today. Tag them back?"). When the tag opens a
// prompt, highlight is the session's id: the push opens the front page on that prompt. A
// tag-back (the recipient already tagged the tagger that day) says so instead and opens the
// feed. See docs/partners.md, "Notification".
func partnerPushMessage(recipientID uuid.UUID, tagger models.PublicUser, exerciseID uuid.UUID, now time.Time) (body string, highlight *string, err error) {
	prompt, open, err := partnerTagPrompt(recipientID, exerciseID, now)
	if err != nil {
		return "", nil, err
	}
	if open {
		body = tagger.FirstName + " says you " + partnerVerb(prompt.Headline) + " together " + partnerDayPhrase(prompt.Date, now) + "."
		if prompt.MyExerciseID != nil {
			body += " Tag them back?"
		} else {
			body += " Add it to your workouts?"
		}
		id := exerciseID.String()
		return body, &id, nil
	}

	session, err := database.GetSessionWithOwner(exerciseID)
	if err != nil || session == nil {
		return tagger.FirstName + " says you trained together.", nil, err
	}
	object, err := ConvertExerciseToExerciseObject(session.Exercise)
	if err != nil {
		return "", nil, err
	}
	activity := "you " + partnerVerb(object.Headline) + " together " + partnerDayPhrase(object.Time, now)

	day, err := database.GetExerciseDayByID(session.ExerciseDayID)
	if err != nil || day == nil {
		return tagger.FirstName + " says " + activity + ".", nil, err
	}
	mine, err := ownSessionsOnDay(recipientID, day.Date)
	if err != nil {
		return "", nil, err
	}
	for _, own := range mine {
		partners, err := database.GetExercisePartnerUserIDs(own.ID)
		if err != nil {
			return "", nil, err
		}
		for _, partnerID := range partners {
			if partnerID == tagger.ID {
				return tagger.FirstName + " tagged you back: " + activity + ".", nil, nil
			}
		}
	}
	return tagger.FirstName + " says " + activity + ".", nil, nil
}

// partnerVerb is the session headline's past-tense verb ("played some football"), or
// "worked out" for a session without one.
func partnerVerb(headline models.SessionHeadline) string {
	if headline.PastTenseVerb == "" {
		return "worked out"
	}
	return headline.PastTenseVerb
}

// partnerDayPhrase is "today", "yesterday" or "on Tuesday", like the front-page prompt. Older
// dates get the date itself, since only the current week asks for an answer.
func partnerDayPhrase(date time.Time, now time.Time) string {
	date = date.In(now.Location())
	day := utilities.SetClockToMinimum(date)
	today := utilities.SetClockToMinimum(now)
	switch days := int(today.Sub(day).Hours()/24 + 0.5); {
	case days == 0:
		return "today"
	case days == 1:
		return "yesterday"
	case days > 1 && days < 7:
		return "on " + date.Weekday().String()
	default:
		return "on " + date.Format("2 January")
	}
}
