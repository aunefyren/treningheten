package controllers

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/files"
	"github.com/aunefyren/treningheten/logger"
	"github.com/aunefyren/treningheten/middlewares"
	"github.com/aunefyren/treningheten/models"
	"github.com/aunefyren/treningheten/utilities"
	"github.com/gin-gonic/gin"

	"github.com/google/uuid"
)

// Strava's endpoints. Vars, not consts, only so tests can point them at a stub server;
// nothing in the app reassigns them. The OAuth token endpoint is NOT under /api/v3.
var (
	stravaAPIBaseURL    = "https://www.strava.com/api/v3"
	stravaOAuthTokenURL = "https://www.strava.com/oauth/token"
)

// ErrStravaSessionInvalid signals that Strava rejected the stored credential as
// permanently invalid (an already-used authorization code or a revoked refresh
// token), as opposed to a transient failure (rate limiting, 5xx, network). It is
// always returned wrapped as an integration auth error, so the connection is kept and
// marked broken and the user is told to reconnect (see docs/integration-health.md).
var ErrStravaSessionInvalid = errors.New("Strava session invalid.")

// stravaStatusError maps a non-200 Strava reply onto an error: 400/401 is a dead
// credential, 429 is our own rate limit (not the connection's fault, so not a health
// signal), anything else means Strava isn't answering properly.
func stravaStatusError(what string, resp *http.Response) error {
	switch resp.StatusCode {
	case http.StatusBadRequest, http.StatusUnauthorized:
		return integrationAuthErrorFor(ErrStravaSessionInvalid, "")
	case http.StatusTooManyRequests:
		return errors.New(what + " was rate limited by Strava.")
	default:
		return integrationUnavailableError(what + " returned non-200 status: " + resp.Status)
	}
}

// Strava's default read rate limit is ~100 requests per 15-minute window (plus a
// daily cap). A flat per-minute ticker can exceed the 15-minute window under load, so
// we enforce the window directly with a sliding-window limiter, kept safely under the
// cap. stravaWait() blocks until a request slot is free.
const (
	stravaRateWindow = 15 * time.Minute
	stravaRateLimit  = 90
)

// The detailed-activity endpoint is the only source of an activity's description,
// so the hourly weekly sync only re-fetches it when missing or older than this.
const stravaDetailRefreshInterval = 7 * 24 * time.Hour

// stravaDerivedTags maps the Strava attributes Treningheten can read (commute,
// workout_type, and trainer on a foot sport) onto tag slugs. Strava's public API exposes
// nothing for the other tags (for-a-cause, recovery, with-pet, with-kid), so those stay
// user-managed. trainer is one flag for every sport — Strava labels it "Treadmill" on a run
// and "Indoor trainer" on a ride — so it becomes the treadmill tag on a foot sport and the
// indoor-trainer tag on a ride. A sport-type variant (a virtual ride, a trail run, see
// models.StravaSportVariants) adds its tag.
func stravaDerivedTags(activity models.StravaGetActivitiesRequestReply) []string {
	tags := []string{}
	if activity.Commute {
		tags = append(tags, models.TagCommute)
	}
	if activity.Trainer && isFootSport(activity.SportType) {
		tags = append(tags, models.TagTreadmill)
	}
	if activity.Trainer && models.IsRideSport(activity.SportType) {
		tags = append(tags, models.TagIndoorTrainer)
	}
	if variant, ok := models.StravaSportVariants[activity.SportType]; ok {
		tags = append(tags, variant.Tag)
	}
	if activity.WorkoutType != nil {
		switch *activity.WorkoutType {
		case 1, 11: // race (run / ride)
			tags = append(tags, models.TagRace)
		case 2: // long run (run)
			tags = append(tags, models.TagLongRun)
		case 3, 12: // workout (run / ride)
			tags = append(tags, models.TagWorkout)
		}
	}
	return tags
}

// mergeStravaTags refreshes the Strava-managed tags from a sync while preserving
// any user-managed tags already on the operation. Strava is the source of truth
// for its subset, so a user removing e.g. "commute" sees it re-added on the next
// sync if Strava still reports it. The treadmill tag is derived but not Strava-managed, so
// it is added when Strava flags the run and kept when it doesn't.
func mergeStravaTags(existing []string, derived []string) models.TagList {
	merged := []string{}
	// Keep still-valid user-managed tags.
	for _, tag := range existing {
		if !models.IsStravaManagedTag(tag) && models.IsValidTag(tag) {
			merged = append(merged, tag)
		}
	}
	// Add the freshly derived Strava-managed tags, avoiding duplicates.
	for _, tag := range derived {
		if !slices.Contains(merged, tag) {
			merged = append(merged, tag)
		}
	}
	return models.TagList(merged)
}

var (
	stravaRateMu    sync.Mutex
	stravaRateTimes []time.Time
)

func stravaWait() {
	for {
		stravaRateMu.Lock()
		now := time.Now()
		cutoff := now.Add(-stravaRateWindow)

		// Drop timestamps that have aged out of the window.
		kept := stravaRateTimes[:0]
		for _, t := range stravaRateTimes {
			if t.After(cutoff) {
				kept = append(kept, t)
			}
		}
		stravaRateTimes = kept

		if len(stravaRateTimes) < stravaRateLimit {
			stravaRateTimes = append(stravaRateTimes, now)
			stravaRateMu.Unlock()
			return
		}

		// Window is full; wait until the oldest request falls out of it.
		wait := stravaRateTimes[0].Add(stravaRateWindow).Sub(now)
		stravaRateMu.Unlock()
		if wait < 10*time.Millisecond {
			wait = 10 * time.Millisecond
		}
		time.Sleep(wait)
	}
}

func StravaAuthorize(code string) (authorization models.StravaAuthorizeRequestReply, err error) {
	err = nil
	authorization = models.StravaAuthorizeRequestReply{}
	url := stravaOAuthTokenURL

	var jsonStr = []byte(``)
	req, err := http.NewRequest("POST", url, bytes.NewBuffer(jsonStr))
	if err != nil {
		logger.Log.Error("URL request generation threw error. Error: " + err.Error())
		return authorization, errors.New("URL request generation threw error.")
	}

	// Headers
	req.Header.Set("Content-Type", "application/json")

	// Params
	q := req.URL.Query()
	q.Add("client_id", files.ConfigFile.StravaClientID)
	q.Add("client_secret", files.ConfigFile.StravaClientSecret)
	q.Add("code", code)
	q.Add("grant_type", "authorization_code")
	req.URL.RawQuery = q.Encode()

	client := &http.Client{}

	resp, err := client.Do(req)
	if err != nil {
		logger.Log.Error("URL request threw error. Error: " + err.Error())
		return authorization, integrationUnavailableError("URL request threw error.")
	}
	defer resp.Body.Close()

	logger.Log.Trace("Authorize gave HTTP code: " + resp.Status)

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		logger.Log.Error("Failed to read reply body. Error: " + err.Error())
		return authorization, integrationUnavailableError("Failed to read reply body.")
	}

	if resp.StatusCode != 200 {
		logger.Log.Error("Strava authorize returned non-200. Body: " + string(body))
		return authorization, stravaStatusError("Strava authorize", resp)
	}

	err = json.Unmarshal(body, &authorization)
	if err != nil {
		logger.Log.Error("Failed to parse reply body. Error: " + err.Error())
		return authorization, errors.New("Failed to parse reply body.")
	}

	return
}

func StravaReauthorize(code string) (authorization models.StravaReauthorizationRequestReply, err error) {
	err = nil
	authorization = models.StravaReauthorizationRequestReply{}
	url := stravaOAuthTokenURL

	var jsonStr = []byte(``)
	req, err := http.NewRequest("POST", url, bytes.NewBuffer(jsonStr))
	if err != nil {
		logger.Log.Error("URL request generation threw error. Error: " + err.Error())
		return authorization, errors.New("URL request generation threw error.")
	}

	// Headers
	req.Header.Set("Content-Type", "application/json")

	// Params
	q := req.URL.Query()
	q.Add("client_id", files.ConfigFile.StravaClientID)
	q.Add("client_secret", files.ConfigFile.StravaClientSecret)
	q.Add("refresh_token", code)
	q.Add("grant_type", "refresh_token")
	req.URL.RawQuery = q.Encode()

	client := &http.Client{}

	resp, err := client.Do(req)
	if err != nil {
		logger.Log.Error("URL request threw error. Error: " + err.Error())
		return authorization, integrationUnavailableError("URL request threw error.")
	}
	defer resp.Body.Close()

	logger.Log.Trace("Reauthorize gave HTTP code: " + resp.Status)

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		logger.Log.Error("Failed to read reply body. Error: " + err.Error())
		return authorization, integrationUnavailableError("Failed to read reply body.")
	}

	if resp.StatusCode != 200 {
		logger.Log.Error("Strava reauthorize returned non-200. Body: " + string(body))
		return authorization, stravaStatusError("Strava reauthorize", resp)
	}

	err = json.Unmarshal(body, &authorization)
	if err != nil {
		logger.Log.Error("Failed to parse reply body. Error: " + err.Error())
		return authorization, errors.New("Failed to parse reply body.")
	}

	return
}

func StravaGetActivities(token string, before int, after int) (activities []models.StravaGetActivitiesRequestReply, err error) {
	stravaWait() // wait until a slot is available

	err = nil
	activities = []models.StravaGetActivitiesRequestReply{}
	url := stravaAPIBaseURL + "/athlete/activities"

	var jsonStr = []byte(``)
	req, err := http.NewRequest("GET", url, bytes.NewBuffer(jsonStr))
	if err != nil {
		logger.Log.Info("URL request generation threw error. Error: " + err.Error())
		return activities, errors.New("URL request generation threw error.")
	}

	// Debug lines
	// logger.Log.Info(strconv.Itoa(before))
	// logger.Log.Info(strconv.Itoa(after))

	// Headers
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	// Params
	q := req.URL.Query()
	q.Add("before", strconv.Itoa(before))
	q.Add("after", strconv.Itoa(after))
	q.Add("page", "1")
	q.Add("per_page", "30")
	req.URL.RawQuery = q.Encode()

	client := &http.Client{}

	resp, err := client.Do(req)
	if err != nil {
		logger.Log.Info("URL request threw error. Error: " + err.Error())
		return activities, integrationUnavailableError("URL request threw error.")
	}
	defer resp.Body.Close()

	logger.Log.Info("Get activities gave HTTP code: " + resp.Status)

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		logger.Log.Info("Failed to read reply body. Error: " + err.Error())
		return activities, integrationUnavailableError("Failed to read reply body.")
	}

	if resp.StatusCode != 200 {
		logger.Log.Info("Get activities returned non-200. Body: " + string(body))
		return activities, stravaStatusError("Strava activities", resp)
	}

	err = json.Unmarshal(body, &activities)
	if err != nil {
		logger.Log.Info("Failed to parse reply body. Error: " + err.Error())
		return activities, integrationUnavailableError("Failed to parse reply body.")
	}

	return
}

func StravaSyncWeekForAllUsers() {
	users, err := database.GetStravaUsers()
	if err != nil {
		logger.Log.Error("Failed to get Strava users.")
		return
	}

	logger.Log.Debug("Got '" + strconv.Itoa(len(users)) + "' users.")

	for _, user := range users {
		err = StravaSyncWeekForUser(user, time.Now())
		if err != nil {
			logger.Log.Error("Sync Strava for user returned error. Error: " + err.Error())
		}
	}

	logger.Log.Info("Strava sync task finished.")
}

func StravaSyncWeekForUser(user models.User, pointInTime time.Time) (err error) {
	err = nil
	logger.Log.Debug("Strava sync for user '" + user.FirstName + " " + user.LastName + "'.")

	monday, err := utilities.FindEarlierMonday(pointInTime)
	if err != nil {
		logger.Log.Error("Failed to find monday. ID: " + user.ID.String())
		return errors.New("Failed to find monday.")
	}

	sunday, err := utilities.FindNextSunday(pointInTime)
	if err != nil {
		logger.Log.Error("Failed to find sunday. ID: " + user.ID.String())
		return errors.New("Failed to find sunday.")
	}

	token, err := StravaGetAuthorizationForUser(user)
	if err != nil {
		logger.Log.Error("failed to find authorize user toward Strava. error: " + err.Error())
		recordIntegrationFailure(user.ID, models.IntegrationProviderStrava, err)
		return fmt.Errorf("failed to find authorize user toward Strava: %w", err)
	}

	activities, err := StravaGetActivities(token, int(sunday.Unix()), int(monday.Unix()))
	recordIntegrationOutcome(user.ID, models.IntegrationProviderStrava, err)
	if err != nil {
		logger.Log.Error("Failed to get activities. ID: " + user.ID.String())
		return fmt.Errorf("Failed to get activities: %w", err)
	}

	logger.Log.Debug("Got '" + strconv.Itoa((len(activities))) + "' activities for user.")

	// Give user achievement for connecting Strava, ignore outcome
	goSafely("achievement grant", func() {
		GiveUserAnAchievement(user.ID, uuid.MustParse("fb4f6c1f-dfad-4df7-8007-4cfd6f351b17"), time.Now(), 5)
	})

	for _, activity := range activities {
		err = StravaSyncActivityForUser(activity, user, token, false)
		if err != nil {
			logger.Log.Errorf("failed to sync activity '%d' for user '%s %s'. error: %s", activity.ID, user.FirstName, user.LastName, err.Error())
		}
	}

	goSafely("ollama cache refresh", func() { OllamaAsyncRefreshCacheForUser(user.ID) })

	return
}

func StravaGetAuthorizationForUser(user models.User) (token string, err error) {
	token = ""
	err = nil

	if user.StravaCode == nil {
		logger.Log.Error("no Strava code")
		return token, errors.New("no Strava code")
	}

	// The code field is "<prefix>:<value>"; split only on the first colon so the
	// value (an encrypted, base64 token) is preserved intact.
	stravaCodeData := strings.SplitN(*user.StravaCode, ":", 2)
	if len(stravaCodeData) != 2 {
		logger.Log.Error("Invalid Strava code format for user. ID: " + user.ID.String())
		return token, errors.New("Invalid Strava code format for user.")
	}

	switch strings.ToLower(stravaCodeData[0]) {
	case "c":
		// Fresh one-time authorization code from the OAuth callback.
		authorization, err := StravaAuthorize(stravaCodeData[1])
		if err != nil {
			// The connection is kept either way. An explicitly invalid session
			// (already-used code / revoked access) comes back as an integration auth
			// error, which the sync records so the user is told to reconnect; the
			// connection stays visible as broken rather than silently vanishing.
			logger.Log.Error("Failed to authorize user. ID: " + user.ID.String() + ". Error: " + err.Error())
			return token, fmt.Errorf("Failed to authorize user: %w", err)
		}
		if authorization.AccessToken == "" || authorization.RefreshToken == "" {
			return token, errors.New("Strava authorize returned empty tokens.")
		}

		// The authorization-code exchange is the only Strava response that carries the
		// athlete object, so this is where the user's Strava ID is captured. Persist it
		// in the same write as the refresh token so a connection always records the ID,
		// regardless of whether the user has any activities to sync.
		var stravaID *string
		if user.StravaID == nil && authorization.Athlete.ID != 0 {
			athleteID := strconv.Itoa(authorization.Athlete.ID)
			stravaID = &athleteID
		}

		if err := storeStravaRefreshToken(user.ID, authorization.RefreshToken, stravaID); err != nil {
			logger.Log.Error("Failed to store Strava refresh token. ID: " + user.ID.String() + ". Error: " + err.Error())
			return token, errors.New("Failed to store Strava refresh token.")
		}

		token = authorization.AccessToken
	case "r":
		// Stored refresh token (encrypted; legacy values may still be plaintext).
		refreshToken := decryptStravaRefreshToken(stravaCodeData[1])

		authorization, err := StravaReauthorize(refreshToken)
		if err != nil {
			// Same policy as the "c" branch: keep the connection, pass the
			// classification on.
			logger.Log.Error("Failed to re-authorize user. ID: " + user.ID.String() + ". Error: " + err.Error())
			return token, fmt.Errorf("Failed to re-authorize user: %w", err)
		}
		if authorization.AccessToken == "" || authorization.RefreshToken == "" {
			return token, errors.New("Strava reauthorize returned empty tokens.")
		}

		if err := storeStravaRefreshToken(user.ID, authorization.RefreshToken, nil); err != nil {
			logger.Log.Error("Failed to store Strava refresh token. ID: " + user.ID.String() + ". Error: " + err.Error())
			return token, errors.New("Failed to store Strava refresh token.")
		}

		token = authorization.AccessToken
	default:
		logger.Log.Error("Invalid Strava code format for user. ID: " + user.ID.String())
		return token, errors.New("Invalid Strava code format for user.")
	}

	return
}

// storeStravaRefreshToken encrypts the refresh token at rest and persists it on the
// user as "r:<ciphertext>", together with the athlete id when one was just captured (nil
// keeps the stored id). It refuses to store an empty token. Only those columns are
// written — see database.SetStravaCredentialsForUser.
func storeStravaRefreshToken(userID uuid.UUID, refreshToken string, stravaID *string) error {
	if refreshToken == "" {
		return errors.New("empty Strava refresh token")
	}

	encrypted, err := utilities.EncryptString(refreshToken, files.ConfigFile.StravaTokenKey)
	if err != nil {
		return errors.New("failed to encrypt Strava refresh token: " + err.Error())
	}

	if err := database.SetStravaCredentialsForUser(userID, "r:"+encrypted, stravaID); err != nil {
		return errors.New("failed to update user: " + err.Error())
	}

	return nil
}

// APIDeleteStravaConnection disconnects Strava by clearing the stored authorization
// code / refresh token and athlete id for the requesting user.
func APIDeleteStravaConnection(context *gin.Context) {
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	if err := database.ClearStravaConnectionForUser(userID); err != nil {
		logger.Log.Info("Failed to clear Strava connection. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to disconnect Strava."})
		context.Abort()
		return
	}

	clearIntegrationStatus(userID, models.IntegrationProviderStrava)

	context.JSON(http.StatusOK, gin.H{"message": "Strava disconnected."})
}

// decryptStravaRefreshToken returns the plaintext refresh token. Values stored before
// encryption was introduced are plaintext and fail to decrypt — those are returned
// as-is and get re-encrypted on the next successful exchange.
func decryptStravaRefreshToken(stored string) string {
	plaintext, err := utilities.DecryptString(stored, files.ConfigFile.StravaTokenKey)
	if err != nil {
		return stored
	}
	return plaintext
}

// stravaActivityCountsTowardGoal returns whether a newly imported session of the given Strava
// sport type should count toward the user's goal, per their per-activity-type settings. It
// fails open (counts) on any lookup error or an unresolved sport type — silently excluding a
// real workout is more surprising than a missed opt-out.
func stravaActivityCountsTowardGoal(userID uuid.UUID, sportType string) bool {
	offActions, err := loadOffCountActions(userID)
	if err != nil {
		logger.Log.Warn("Failed to load activity goal settings for Strava import. Error: " + err.Error())
		return true
	}
	action, err := database.GetActionByStravaName(sportType)
	if err != nil || action == nil {
		return true
	}
	return countsTowardGoalForActions([]uuid.UUID{action.ID}, offActions)
}

// reevaluateStravaSessionGoalCounting re-snapshots a re-synced session's CountsTowardGoal
// when its sport type changed on Strava, so a walk edited into a hike stops being excluded
// as a walk. Best effort: a lookup failure leaves the stored flag alone. The rules live in
// stravaGoalCountingAfterActionChange.
func reevaluateStravaSessionGoalCounting(userID uuid.UUID, exercise models.Exercise, previousActionID *uuid.UUID, actionID *uuid.UUID, activityDate time.Time) {
	if previousActionID == nil || actionID == nil || *previousActionID == *actionID {
		return
	}

	offActions, err := loadOffCountActions(userID)
	if err != nil {
		logger.Log.Warn("Failed to load activity goal settings for Strava re-sync. Error: " + err.Error())
		return
	}

	stravaActivityCount, err := database.CountStravaActivitiesInExercise(exercise.ID)
	if err != nil {
		logger.Log.Warn("Failed to count Strava activities in session for goal re-evaluation. Error: " + err.Error())
		return
	}

	countsTowardGoal, changed := stravaGoalCountingAfterActionChange(stravaGoalCountingChange{
		stored:              exercise.CountsTowardGoal,
		previousActionID:    *previousActionID,
		actionID:            *actionID,
		offActions:          offActions,
		stravaActivityCount: stravaActivityCount,
		weekIsCurrent:       isCurrentISOWeek(activityDate, time.Now()),
	})
	if !changed {
		return
	}

	if err := database.SetExerciseCountsTowardGoal(exercise.ID, countsTowardGoal); err != nil {
		logger.Log.Warn("Failed to update Strava session goal-counting flag. Error: " + err.Error())
	}
}

// stravaGoalCountingChange is the input to stravaGoalCountingAfterActionChange.
type stravaGoalCountingChange struct {
	stored              bool
	previousActionID    uuid.UUID
	actionID            uuid.UUID
	offActions          map[uuid.UUID]bool
	stravaActivityCount int64
	weekIsCurrent       bool
}

// stravaGoalCountingAfterActionChange decides whether a session whose Strava sport type
// changed should have its goal-counting flag re-snapshotted, and to what. It only does so
// when all of these hold:
//   - the session holds a single Strava activity (a combined session's flag is not this
//     activity's alone to decide);
//   - the week is still current (the same freeze as the builder toggle, so a backfill can't
//     rewrite a settled week);
//   - the stored flag still equals what the previous sport type would have snapshotted, i.e.
//     the user never toggled it by hand — a manual choice always wins.
func stravaGoalCountingAfterActionChange(change stravaGoalCountingChange) (countsTowardGoal bool, changed bool) {
	if change.previousActionID == change.actionID || change.stravaActivityCount > 1 || !change.weekIsCurrent {
		return change.stored, false
	}
	if change.stored != countsTowardGoalForActions([]uuid.UUID{change.previousActionID}, change.offActions) {
		return change.stored, false
	}
	countsTowardGoal = countsTowardGoalForActions([]uuid.UUID{change.actionID}, change.offActions)
	return countsTowardGoal, countsTowardGoal != change.stored
}

// isCurrentISOWeek reports whether date falls in the same ISO week as now.
func isCurrentISOWeek(date time.Time, now time.Time) bool {
	dateYear, dateWeek := date.ISOWeek()
	nowYear, nowWeek := now.ISOWeek()
	return dateYear == nowYear && dateWeek == nowWeek
}

// stravaVisibilityOnlyMe is the Strava `visibility` value for "Only you".
const stravaVisibilityOnlyMe = "only_me"

// stravaActivityIsPrivate maps Strava's own privacy setting onto the session's Private
// flag. Strava exposes two overlapping fields on the summary payload: the legacy `private`
// bool and the newer three-way `visibility` (`everyone` / `followers_only` / `only_me`);
// either saying "only me" is enough.
//
// `followers_only` is deliberately *not* private here. Treningheten's audience is the
// people you have shared a season with — the same trusted circle Strava followers are —
// so hiding those would surprise a user who uses followers-only as their normal default.
func stravaActivityIsPrivate(activity models.StravaGetActivitiesRequestReply) bool {
	return activity.Private || strings.EqualFold(strings.TrimSpace(activity.Visibility), stravaVisibilityOnlyMe)
}

// StravaSyncActivityForUser imports one Strava activity. hasDetail tells whether
// activity already came from the detailed endpoint (so its Description is
// authoritative); when false, the activity is a list-sync summary and the detailed
// activity is fetched lazily behind the StravaDetailRetrievedAt staleness guard.
func StravaSyncActivityForUser(activity models.StravaGetActivitiesRequestReply, user models.User, token string, hasDetail bool) (err error) {
	err = nil
	now := time.Now()

	logger.Log.Tracef("strava activity action: %s", activity.SportType)

	// Walks (and every other sport type) are always imported now — whether they count toward
	// the goal is decided per-activity-type from the user's goal settings and snapshotted onto
	// the new exercise below, rather than dropping the activity and losing its streams/media.
	logger.Log.Trace("Sport type is: " + activity.SportType)

	// An activity already hidden as a duplicate of a higher-priority source is left alone, so
	// the hourly sync neither imports it again nor spends rate-limited calls refreshing it.
	// Duplicates themselves are resolved after the import below (resolveImportedDuplicates).
	hiddenExercise, err := database.GetSupersededExerciseForUserWithStravaID(user.ID, strconv.FormatInt(activity.ID, 10))
	if err != nil {
		logger.Log.Error("Failed to check for a hidden duplicate of Strava activity. Error: " + err.Error())
		return errors.New("Failed to check for a hidden duplicate.")
	} else if hiddenExercise != nil {
		logger.Log.Trace("Skipping Strava activity hidden as a duplicate.")
		return nil
	}

	// The user's Strava ID is captured at authorization time (see
	// StravaGetAuthorizationForUser), not here — deriving it in the activity loop
	// coupled it to having activities and risked clobbering strava_code by saving a
	// stale user struct.

	// check for data streams
	var stravaStreams *models.StravaActivityStreams
	stravaActivityStreams, err := StravaGetActivityStreams(token, strconv.FormatInt(activity.ID, 10))
	if err != nil {
		logger.Log.Warn("Failed to get activity streams. Error: " + err.Error())
	} else {
		stravaStreams = &stravaActivityStreams
	}

	// The description is only available from the detailed-activity endpoint, which
	// the list-sync payload does not include. When the caller already has detail,
	// use it directly; otherwise fetch it lazily, but only when missing or stale so
	// the hourly sync doesn't make an extra rate-limited call every run.
	detailRetrieved := hasDetail
	if !hasDetail {
		existingSet, setErr := database.GetOperationSetByStravaIDAndUserID(user.ID, int(activity.ID))
		if setErr != nil {
			logger.Log.Warn("Failed to look up operation set for detail guard. Error: " + setErr.Error())
		}
		needDetail := existingSet == nil ||
			existingSet.StravaDetailRetrievedAt == nil ||
			time.Since(*existingSet.StravaDetailRetrievedAt) > stravaDetailRefreshInterval
		if needDetail {
			detailedActivity, detailErr := StravaGetActivity(token, strconv.FormatInt(activity.ID, 10))
			if detailErr != nil {
				logger.Log.Warn("Failed to fetch detailed activity for description. Error: " + detailErr.Error())
			} else {
				activity.Description = detailedActivity.Description
				detailRetrieved = true
			}
		}
	}

	isNewExercise := false
	exercise, err := database.GetExerciseForUserWithStravaID(user.ID, strconv.Itoa(int(activity.ID)))
	if err != nil {
		logger.Log.Error("Failed to get exercise. ID: " + user.ID.String())
		return errors.New("Failed to get exercise.")
	} else if exercise == nil {
		isNewExercise = true
		// Get exercise day
		exerciseDay, err := database.GetExerciseDayByDateAndUserID(user.ID, activity.StartDateLocal)
		if err != nil {
			logger.Log.Error("Failed to get exercise day. ID: " + user.ID.String())
			return errors.New("Failed to get exercise day.")
		} else if exerciseDay == nil {
			logger.Log.Trace("Creating new exercise day.")

			exerciseDay = &models.ExerciseDay{}
			exerciseDay.ID = uuid.New()
			exerciseDay.Enabled = true
			exerciseDay.CreatedAt = now
			exerciseDay.UpdatedAt = now
			exerciseDay.UserID = &user.ID

			logger.Log.Trace("activity start: " + activity.StartDateLocal.String())

			// StartDateLocal carries the athlete's local wall-clock date. Stamp the day
			// at midnight UTC (not the server's zone) so it is deterministic and matches
			// the date-string lookups regardless of where the server runs.
			dateObject := time.Date(activity.StartDateLocal.Year(), activity.StartDateLocal.Month(), activity.StartDateLocal.Day(), 0, 0, 0, 0, time.UTC)
			exerciseDay.Date = dateObject

			logger.Log.Trace("exercise day date: " + dateObject.String())

			err = database.CreateExerciseDayInDB(*exerciseDay)
			if err != nil {
				logger.Log.Error("Failed to create exercise day. ID: " + user.ID.String())
				return errors.New("Failed to create exercise day.")
			}
		}
		logger.Log.Trace("Creating new exercise.")

		exercise = &models.Exercise{}
		exercise.ID = uuid.New()
		exercise.CreatedAt = now
		exercise.UpdatedAt = now
		exercise.ExerciseDayID = exerciseDay.ID
	}

	// Note and Duration are derived from the operations by
	// SyncStravaOperationsToExerciseSession below, so they are not set here. On/off is the
	// user's decision: only a fresh import is switched on, so a session deleted in the
	// builder (is_on=false) stays deleted through later syncs and can still be restored.
	if isNewExercise {
		exercise.Enabled = true
		exercise.IsOn = true
	}
	exercise.Time = &activity.StartDate

	// Strava owns the privacy of the activities it exports, so this is mirrored on every
	// sync rather than snapshotted like CountsTowardGoal below — making an activity private
	// on Strava has to propagate here. The builder toggle is disabled for Strava-sourced
	// sessions to match (see docs/strava.md).
	wasPrivate := exercise.Private
	exercise.Private = stravaActivityIsPrivate(activity)

	// One exception to the mirroring: a *combined* session holds several Strava activities,
	// and this sync only speaks for one of them. Un-hiding there would expose the private
	// activity it was merged with, so privacy only ratchets up on a combined session — it is
	// cleared by splitting it or by making every part public and re-combining.
	if wasPrivate && !exercise.Private && !isNewExercise {
		stravaActivityCount, err := database.CountStravaActivitiesInExercise(exercise.ID)
		if err != nil {
			logger.Log.Warn("Failed to count Strava activities in session, keeping it private. Error: " + err.Error())
			exercise.Private = true
		} else if stravaActivityCount > 1 {
			exercise.Private = true
		}
	}

	// Snapshot whether this counts toward the goal from the user's per-activity-type settings —
	// but only for a fresh import, so a manual builder toggle survives later re-syncs.
	countsTowardGoal := exercise.CountsTowardGoal
	if isNewExercise {
		countsTowardGoal = stravaActivityCountsTowardGoal(user.ID, activity.SportType)
		exercise.CountsTowardGoal = countsTowardGoal
	}

	logger.Log.Tracef("Strava activity start time %s for Strava ID %d", activity.StartDate, activity.ID)
	logger.Log.Tracef("Strava activity local start time %s for Strava ID %d", activity.StartDateLocal, activity.ID)

	finalExercise, err := database.UpdateExerciseInDB(*exercise)
	if err != nil {
		logger.Log.Error("Failed to get exercise. ID: " + user.ID.String())
		return errors.New("Failed to get exercise.")
	}

	logger.Log.Trace("Updated exercise.")

	// The Save above INSERTs a fresh session, and GORM drops a false zero value for a field
	// tagged `default:true` — so the opt-out has to be written as an explicit column update
	// or an excluded activity type (e.g. a walk) would come back counting.
	if isNewExercise {
		if err := database.SetExerciseCountsTowardGoal(finalExercise.ID, countsTowardGoal); err != nil {
			logger.Log.Warn("Failed to persist Strava session goal-counting flag. Error: " + err.Error())
		} else {
			finalExercise.CountsTowardGoal = countsTowardGoal
		}
	}

	// Remember the activity's previous action, so a sport type changed on Strava (a walk
	// edited into a hike) can re-evaluate the goal-counting snapshot once the operation has
	// been re-synced.
	var previousActionID *uuid.UUID
	if !isNewExercise {
		previousOperation, err := database.GetOperationByStravaIDAndUserIDAndExerciseID(user.ID, int(activity.ID), finalExercise.ID)
		if err != nil {
			logger.Log.Warn("Failed to look up previous Strava operation. Error: " + err.Error())
		} else if previousOperation != nil {
			previousActionID = previousOperation.ActionID
		}
	}

	operation, err := StravaSyncOperationForActivity(activity, user, finalExercise, stravaStreams, detailRetrieved, token)
	if err != nil {
		logger.Log.Error("Failed to sync operation. Error: " + err.Error())
		logger.Log.Error("Sport type was: " + activity.SportType)
	} else if operation == nil {
		logger.Log.Error("Failed to sync operation. No error.")
		logger.Log.Error("Sport type was: " + activity.SportType)
	} else {
		reevaluateStravaSessionGoalCounting(user.ID, finalExercise, previousActionID, operation.ActionID, activity.StartDateLocal)

		// Resolved once the operation exists, since that is what marks the session as
		// Strava-sourced.
		hidden, err := resolveImportedDuplicates(user, finalExercise)
		if err != nil {
			logger.Log.Warn("Failed to resolve duplicates for Strava activity. Error: " + err.Error())
		}

		// A Strava activity carries a fully known time window, so this is the prime
		// trigger to overlay listening history (async; appears on next load). The
		// soundtrack attaches to the session, and each Strava activity is its own
		// session, so trigger once per exercise — unless it was just hidden as a duplicate.
		if !hidden {
			TriggerMediaSyncForExercise(user, finalExercise.ID)
		}
	}

	logger.Log.Trace("Synced operations.")
	return nil
}

// stravaSyncKeepsUserAction reports whether a Strava sync should keep the activity type an
// existing operation already has instead of applying mappedID, the type Strava's sport_type
// maps to. It does when the user picked another type (the stored one differs from the mapping)
// and the sport type hasn't changed on Strava since the last sync. An empty stored sport type
// is a row synced before the column existed: the sync always wrote the mapped type until then,
// so a different type there can only be the user's choice. Once the sport type changes on
// Strava, Strava's new type wins. The generic Workout type (workoutID) is the fallback for
// sport types Treningheten doesn't know, so a stored Workout is never taken for the user's
// choice: an activity that landed there before its sport type got a mapping (a Zwift ride
// before the variants) is fixed on its next sync.
func stravaSyncKeepsUserAction(old *models.Operation, mappedID uuid.UUID, workoutID *uuid.UUID, sportType string) bool {
	if old == nil || old.ActionID == nil || *old.ActionID == mappedID {
		return false
	}
	if workoutID != nil && *old.ActionID == *workoutID {
		return false
	}
	return old.StravaSportType == "" || old.StravaSportType == sportType
}

// workoutActionID is the id of the generic Workout type, or nil when it isn't there.
func workoutActionID(workout *models.Action) *uuid.UUID {
	if workout == nil {
		return nil
	}
	return &workout.ID
}

// stravaActionForSport resolves the activity type for a Strava sport type: the type whose
// StravaName matches, else the parent of a sport-type variant (a virtual ride is a ride, see
// models.StravaSportVariants), else the Hevy catalog type for the same activity
// (models.StravaHevyCatalogSports; only there when the catalog is seeded), else the generic
// Workout type.
func stravaActionForSport(sportType string) (*models.Action, error) {
	action, err := database.GetActionByStravaName(sportType)
	if err != nil || action != nil {
		return action, err
	}
	if variant, ok := models.StravaSportVariants[sportType]; ok {
		action, err = database.GetActionByStravaName(variant.Parent)
		if err != nil || action != nil {
			return action, err
		}
	}
	if templateID, ok := models.StravaHevyCatalogSports[sportType]; ok {
		action, err = database.GetActionByHevyTemplateID(templateID)
		if err != nil || action != nil {
			return action, err
		}
	}
	return database.GetActionByStravaName("Workout")
}

func StravaSyncOperationForActivity(activity models.StravaGetActivitiesRequestReply, user models.User, exercise models.Exercise, streams *models.StravaActivityStreams, detailRetrieved bool, token string) (finalOperation *models.Operation, err error) {
	err = nil
	finalOperation = nil

	action, err := stravaActionForSport(activity.SportType)
	if err != nil {
		return finalOperation, err
	}
	workout, err := database.GetActionByStravaName("Workout")
	if err != nil {
		return finalOperation, err
	}

	// Get or create operation
	var operation models.Operation = models.Operation{}
	oldOperation, err := database.GetOperationByStravaIDAndUserIDAndExerciseID(user.ID, int(activity.ID), exercise.ID)
	if err != nil {
		return finalOperation, err
	} else if oldOperation == nil {
		logger.Log.Info("Creating new operation.")
		operation = models.Operation{}
		operation.ID = uuid.New()
		// A new activity goes to the end of the session.
		operation.Position, err = database.GetNextOperationPosition(exercise.ID)
		if err != nil {
			return finalOperation, err
		}
	} else {
		logger.Log.Info("Updating operation.")
		operation = *oldOperation
	}

	operation.ExerciseID = exercise.ID
	// The activity type follows Strava's sport type, unless the user picked another one since
	// and the sport type hasn't changed on Strava (see stravaSyncKeepsUserAction).
	if stravaSyncKeepsUserAction(oldOperation, action.ID, workoutActionID(workout), activity.SportType) {
		if kept, err := database.GetActionByID(*oldOperation.ActionID); err != nil {
			logger.Log.Warn("Failed to load the kept activity type for best efforts; using Strava's. Error: " + err.Error())
		} else {
			action = &kept
		}
	} else {
		operation.ActionID = &action.ID
		operation.Type = action.Type
	}
	operation.StravaSportType = activity.SportType

	// Map the activity's Strava gear onto a local gear row. Only re-link when the
	// activity actually carries a gear id, so a user-set gear on an activity with
	// no Strava gear is preserved.
	gear, err := resolveStravaGearForUser(activity.GearID, user.ID, token)
	if err != nil {
		logger.Log.Warn("Failed to resolve Strava gear, leaving operation gear unchanged. Error: " + err.Error())
	} else if gear != nil {
		operation.GearID = &gear.ID
	}

	stravaID := strconv.Itoa(int(activity.ID))
	durationTime := activity.ElapsedTime
	operation.Duration = &durationTime
	operation.Note = &activity.Name

	// Refresh the Strava-derived tags while preserving user-managed ones.
	operation.Tags = mergeStravaTags(operation.Tags, stravaDerivedTags(activity))

	// Only overwrite the description when we actually fetched detail this run; a
	// list-only sync carries no description and must not blank an existing one.
	if detailRetrieved {
		if activity.Description != nil && strings.TrimSpace(*activity.Description) != "" {
			operation.Description = activity.Description
		} else {
			operation.Description = nil
		}
	}

	// Precompute the list-row scalars from the stream so the activity feed can show HR,
	// cadence, temperature and elevation gain without loading the blob per row. Only when
	// streams are present this run; a list-only sync leaves any existing rollup untouched.
	if streams != nil {
		rollup := models.ComputeStreamRollup(streams)
		operation.AvgHeartrate = rollup.AvgHeartrate
		operation.MaxHeartrate = rollup.MaxHeartrate
		operation.AvgCadence = rollup.AvgCadence
		operation.TempC = rollup.TempC
		operation.ElevationGainM = rollup.ElevationGainM
		operation.AvgWatts = rollup.AvgWatts
		operation.StreamDerivedVersion = models.StreamDerivedVersion
	}

	newOperation, err := database.UpdateOperationInDB(operation)
	if err != nil {
		return finalOperation, err
	}

	logger.Log.Info("Updated operation.")

	finalOperation = &newOperation

	// Get or create operation set
	var operationSet models.OperationSet = models.OperationSet{}
	oldOperationSet, err := database.GetOperationSetByStravaIDAndUserIDAndOperationID(user.ID, int(activity.ID), operation.ID)
	if err != nil {
		return finalOperation, err
	} else if oldOperationSet == nil {
		logger.Log.Info("Creating new operation set.")
		operationSet = models.OperationSet{}
		operationSet.ID = uuid.New()
		operationSet.Position, err = database.GetNextOperationSetPosition(operation.ID)
		if err != nil {
			return finalOperation, err
		}
	} else {
		logger.Log.Info("Updating operation set.")
		operationSet = *oldOperationSet
	}

	operationSet.StravaID = &stravaID
	operationSet.OperationID = operation.ID
	movingTime := activity.MovingTime
	operationSet.MovingTime = &movingTime
	totalTime := activity.ElapsedTime
	operationSet.Time = &totalTime

	now := time.Now()
	operationSet.StravaDataRetrievedAt = &now

	// Record when detail (description) was last fetched so the guard can throttle it.
	if detailRetrieved {
		operationSet.StravaDetailRetrievedAt = &now
	}

	if streams != nil {
		operationSet.StravaStreams = &models.StravaStreamsJSON{StravaActivityStreams: *streams}
		// Keep the user's all-time observed max heart rate current so HR zones stay well
		// anchored even without an explicit max. Only bumps when this activity is higher.
		if peak := models.ObservedMaxHeartrate(streams); peak > 0 {
			if err := database.BumpObservedMaxHeartrate(user.ID, peak); err != nil {
				logger.Log.Warn("Failed to update observed max heart rate for user " + user.ID.String() + ". Error: " + err.Error())
			}
		}
	}

	if activity.Distance != 0.0 {
		var newFloat float64
		var newDistance float64
		newFloat = activity.Distance
		newDistance = (newFloat / 1000)
		operationSet.Distance = &newDistance
	}

	_, err = database.UpdateOperationSetInDB(operationSet)
	if err != nil {
		return finalOperation, err
	}

	logger.Log.Info("Updated operation set.")

	// Best efforts come from the same stream, so they are rewritten whenever it is.
	if streams != nil {
		if err := database.ReplaceBestEffortsForOperation(operation.ID, user.ID, models.ComputeBestEfforts(streams, action.StravaName, models.RecordedDistanceKm(operationSet.Distance, operation.DistanceUnit))); err != nil {
			logger.Log.Warn("Failed to store best efforts for operation " + operation.ID.String() + ". Error: " + err.Error())
		}
	}

	// Sync duration of operations to exercise
	err = SyncStravaOperationsToExerciseSession(exercise.ID, user.ID)
	if err != nil {
		return finalOperation, err
	}

	return
}

func SyncStravaOperationsToExerciseSession(exerciseID uuid.UUID, userID uuid.UUID) (err error) {
	err = nil

	logger.Log.Info("Syncing Strava operations to exercise.")

	exercise, err := database.GetExerciseByIDAndUserID(exerciseID, userID)
	if err != nil {
		logger.Log.Info("Failed to get exercise object. Error: " + err.Error())
		return errors.New("Failed to get exercise object.")
	} else if exercise == nil {
		logger.Log.Info("Failed to find exercise object.")
		return errors.New("Failed to find exercise object.")
	}

	exerciseObject, err := ConvertExerciseToExerciseObject(*exercise)
	if err != nil {
		logger.Log.Info("Failed to convert exercise to exercise object. Error: " + err.Error())
		return errors.New("Failed to convert exercise to exercise object.")
	}

	var newDuration models.Seconds = 0
	for _, operation := range exerciseObject.Operations {
		if operation.Duration != nil {
			newDuration += *operation.Duration
		}
	}

	var newNote string = ""
	for index, operation := range exerciseObject.Operations {
		if operation.Note != nil {
			if index != 0 {
				newNote += " + "
			}
			newNote += *operation.Note
		}
	}

	exercise.Duration = &newDuration
	exercise.Note = newNote

	_, err = database.UpdateExerciseInDB(*exercise)
	if err != nil {
		logger.Log.Info("Failed to update exercise. Error: " + err.Error())
		return errors.New("Failed to update exercise.")
	}

	logger.Log.Info("Updated exercise with operations.")

	return
}

func StravaGetActivityStreams(token string, activityID string) (streams models.StravaActivityStreams, err error) {
	stravaWait() // wait until a slot is available

	err = nil
	streams = models.StravaActivityStreams{}

	url := stravaAPIBaseURL + "/activities/" + activityID + "/streams"
	var jsonStr = []byte(``)

	req, err := http.NewRequest("GET", url, bytes.NewBuffer(jsonStr))
	if err != nil {
		logger.Log.Info("URL request generation threw error. Error: " + err.Error())
		return streams, errors.New("URL request generation threw error.")
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	q := req.URL.Query()
	q.Add("keys", "time,latlng,altitude,heartrate,cadence,watts,temp,velocity_smooth")
	q.Add("key_by_type", "true")

	req.URL.RawQuery = q.Encode()
	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		logger.Log.Info("URL request threw error. Error: " + err.Error())
		return streams, errors.New("URL request threw error.")
	}

	defer resp.Body.Close()

	logger.Log.Info("Get activity streams gave HTTP code: " + resp.Status)

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		logger.Log.Info("Failed to read reply body. Error: " + err.Error())
		return streams, errors.New("Failed to read reply body.")
	}

	if resp.StatusCode != 200 {
		logger.Log.Info("HTTP code was not 200. Body:")
		logger.Log.Info(string(body))
		return streams, errors.New("Strava returned non-200 status: " + resp.Status)
	}

	err = json.Unmarshal(body, &streams)
	if err != nil {
		logger.Log.Info("Failed to parse reply body. Error: " + err.Error())
		return streams, errors.New("Failed to parse reply body.")
	}

	return
}

func APISyncStravaActivitiesForUsers(context *gin.Context) {
	var syncRequest models.StravaSyncActivitiesForUsersRequest

	if !files.ConfigFile.StravaEnabled {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Strava is not enabled"})
		context.Abort()
		return
	}

	if err := bindJSON(context, &syncRequest); err != nil {
		logger.Log.Error("failed to parse request. error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "failed to parse request"})
		context.Abort()
		return
	}

	usersToSync := []models.User{}
	if len(syncRequest.UserIDs) > 0 {
		for _, userID := range syncRequest.UserIDs {
			parsedID, err := uuid.Parse(userID)
			if err != nil {
				context.JSON(http.StatusBadRequest, gin.H{"error": "failed to parse user ID"})
				context.Abort()
				return
			}

			user, err := database.GetAllUserInformation(parsedID)
			if err != nil {
				context.JSON(http.StatusNotFound, gin.H{"error": "failed to find user by ID"})
				context.Abort()
				return
			}

			if user.Enabled && user.StravaCode != nil && *user.StravaCode != "" {
				logger.Log.Debugf("adding to sync queue %s", user.ID.String())
				usersToSync = append(usersToSync, user)
			} else {
				context.JSON(http.StatusBadRequest, gin.H{"error": "invalid user to sync " + user.ID.String()})
				context.Abort()
				return
			}
		}
	} else {
		// Uncensored: the sync selects on StravaCode and hands the user object to
		// StravaGetAuthorizationForUser, which needs the credential.
		users, err := database.GetAllUsersUncensored()
		if err != nil {
			logger.Log.Info("Failed to get user objects. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get user objects."})
			context.Abort()
			return
		}

		for _, user := range users {
			if user.Enabled && user.StravaCode != nil && *user.StravaCode != "" {
				usersToSync = append(usersToSync, user)
			}
		}
	}

	goSafely("strava sync for users", func() { SyncStravaActivitiesForUsers(usersToSync, syncRequest.StravaIDs) })

	context.JSON(http.StatusAccepted, gin.H{"message": "Strava sync started!"})
}

func SyncStravaActivitiesForUsers(usersToSync []models.User, stravaIDs []string) {
	for _, user := range usersToSync {
		userExercises, err := database.GetStravaExercisesByUserID(user.ID)
		if err != nil {
			logger.Log.Info("failed to get user operation sets. error: " + err.Error())
			continue
		}

		if len(userExercises) < 1 {
			continue
		}

		userExerciseObjects, err := ConvertExercisesToExerciseObjects(userExercises)
		if err != nil {
			logger.Log.Error("Failed to convert user exercises to exercise objects. error: " + err.Error())
			continue
		}

		stravaToken, err := StravaGetAuthorizationForUser(user)
		if err != nil {
			logger.Log.Info("failed to authorize user toward Strava. error: " + err.Error())
			continue
		}

		logger.Log.Debugf("syncing activities for user '%s %s'", user.FirstName, user.LastName)

		sort.Slice(userExercises, func(i, j int) bool {
			return userExercises[i].CreatedAt.After(userExercises[j].CreatedAt)
		})

		for _, userExercise := range userExerciseObjects {
			for _, operation := range userExercise.Operations {
				for _, operationSet := range operation.OperationSets {
					if len(stravaIDs) > 0 && operationSet.StravaID != nil && !slices.Contains(stravaIDs, *operationSet.StravaID) {
						continue
					}

					logger.Log.Debugf("getting activity from Strava '%s'", *operationSet.StravaID)

					if operationSet.StravaDataRetrievedAt != nil && time.Since(*operationSet.StravaDataRetrievedAt) < time.Duration(time.Hour*24*7) {
						logger.Log.Debugf("Strava activity '%s' data is too new for full refresh", *operationSet.StravaID)
						continue
					}

					stravaActivity, err := StravaGetActivity(stravaToken, *operationSet.StravaID)
					if err != nil {
						logger.Log.Info("failed to authorize user toward Strava. error: " + err.Error())
						continue
					}

					err = StravaSyncActivityForUser(stravaActivity, user, stravaToken, true)
					if err != nil {
						logger.Log.Info("failed to update Strava activity. error: " + err.Error())
						continue
					}

					logger.Log.Infof("updated Strava activity '%d' for user '%s %s'", stravaActivity.ID, user.FirstName, user.LastName)
				}
			}
		}
	}

	logger.Log.Infof("Strava activities synced for %d users", len(usersToSync))
}

// StravaGetGear fetches the detail for one piece of equipment (GET /gear/{id}),
// used to name gear the first time it is seen during sync.
func StravaGetGear(token string, gearID string) (gear models.StravaGear, err error) {
	stravaWait()
	err = nil
	gear = models.StravaGear{}
	url := stravaAPIBaseURL + "/gear/" + gearID

	var jsonStr = []byte(``)
	req, err := http.NewRequest("GET", url, bytes.NewBuffer(jsonStr))
	if err != nil {
		logger.Log.Info("URL request generation threw error. Error: " + err.Error())
		return gear, errors.New("URL request generation threw error.")
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		logger.Log.Info("URL request threw error. Error: " + err.Error())
		return gear, errors.New("URL request threw error.")
	}
	defer resp.Body.Close()

	logger.Log.Info("Get gear gave HTTP code: " + resp.Status)

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		logger.Log.Info("Failed to read reply body. Error: " + err.Error())
		return gear, errors.New("Failed to read reply body.")
	}

	if resp.StatusCode != 200 {
		logger.Log.Info("HTTP code was not 200. Body:")
		logger.Log.Info(string(body))
		return gear, errors.New("Strava returned non-200 status: " + resp.Status)
	}

	err = json.Unmarshal(body, &gear)
	if err != nil {
		logger.Log.Info("Failed to parse reply body. Error: " + err.Error())
		return gear, errors.New("Failed to parse reply body.")
	}

	return
}

func StravaGetActivity(token string, activityID string) (activity models.StravaGetActivitiesRequestReply, err error) {
	stravaWait()
	err = nil
	activity = models.StravaGetActivitiesRequestReply{}
	url := stravaAPIBaseURL + "/activities/" + activityID

	var jsonStr = []byte(``)
	req, err := http.NewRequest("GET", url, bytes.NewBuffer(jsonStr))
	if err != nil {
		logger.Log.Info("URL request generation threw error. Error: " + err.Error())
		return activity, errors.New("URL request generation threw error.")
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		logger.Log.Info("URL request threw error. Error: " + err.Error())
		return activity, errors.New("URL request threw error.")
	}
	defer resp.Body.Close()

	logger.Log.Info("Get activity gave HTTP code: " + resp.Status)

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		logger.Log.Info("Failed to read reply body. Error: " + err.Error())
		return activity, errors.New("Failed to read reply body.")
	}

	if resp.StatusCode != 200 {
		logger.Log.Info("HTTP code was not 200. Body:")
		logger.Log.Info(string(body))
		return activity, errors.New("Strava returned non-200 status: " + resp.Status)
	}

	err = json.Unmarshal(body, &activity)
	if err != nil {
		logger.Log.Info("Failed to parse reply body. Error: " + err.Error())
		return activity, errors.New("Failed to parse reply body.")
	}

	return
}

// stravaBackfillSince re-syncs every week from the start of a Strava breakage up to the
// current one. The hourly sync only looks at the current week, so without this a
// connection broken for longer than that would never re-import the weeks in between.
// The shared rate limiter paces it; it runs in the background.
//
// If Strava fails again part-way, the backfill stops and the gap's start is kept, so the
// next recovery picks up where this one left off.
func stravaBackfillSince(user models.User, since time.Time) {
	currentMonday, err := utilities.FindEarlierMonday(time.Now())
	if err != nil {
		logger.Log.Warn("Strava backfill could not find the current week. Error: " + err.Error())
		return
	}

	synced := 0
	for week := since; ; week = week.AddDate(0, 0, 7) {
		monday, err := utilities.FindEarlierMonday(week)
		if err != nil || !monday.Before(currentMonday) {
			// The current week is the hourly sync's job (and the one that just recovered).
			break
		}

		if err := StravaSyncWeekForUser(user, week); err != nil {
			if integrationErrorStatus(err) != "" {
				recordIntegrationFailureSince(user.ID, models.IntegrationProviderStrava, err, since)
				logger.Log.Warn("Strava backfill stopped after " + strconv.Itoa(synced) + " weeks. Error: " + err.Error())
				return
			}
			logger.Log.Warn("Strava backfill skipped the week of " + monday.Format("2006-01-02") + ". Error: " + err.Error())
			continue
		}
		synced++
	}

	logger.Log.Info("Strava backfill re-synced " + strconv.Itoa(synced) + " weeks for user " + user.ID.String() + ".")
}
