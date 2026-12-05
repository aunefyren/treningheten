package controllers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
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

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ollamaChatRequest struct {
	Model    string        `json:"model"`
	Messages []ChatMessage `json:"messages"`
	Stream   bool          `json:"stream"`
}

type ollamaChatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

type ollamaCacheEntry struct {
	hash    string
	message string
}

var (
	ollamaCache     = make(map[string]ollamaCacheEntry)
	ollamaCacheMu   sync.RWMutex
	ollamaCancelFns = make(map[string]context.CancelFunc)
	ollamaCancelSeq = make(map[string]uint64)
	ollamaCancelMu  sync.Mutex
)

func ollamaPayloadHash(payload string) string {
	sum := sha256.Sum256([]byte(payload))
	return fmt.Sprintf("%x", sum)
}

// ollamaRecentWorkout is a single day the user actually worked out. Provided for
// flavour only; the authoritative weekly count lives in the top-level payload.
type ollamaRecentWorkout struct {
	Date          string `json:"date"`
	DayOfWeek     string `json:"day_of_week"`
	ExerciseCount int    `json:"exercise_count"`
	Note          string `json:"note,omitempty"`
}

// ollamaLatestWorkout is a richer, summary-level view of the single most recent
// worked-out day, included only when it is recent enough to be worth a remark
// (see latestWorkoutMaxAgeDays). Unlike recent_workouts (bare day counts), this
// block carries enough detail for the model to comment on the session itself.
// Metrics are pre-rolled-up; the model never sums or converts anything.
type ollamaLatestWorkout struct {
	Date            string   `json:"date"`
	DayOfWeek       string   `json:"day_of_week"`
	DaysAgo         int      `json:"days_ago"`
	Activities      []string `json:"activities"`
	TotalDistanceKm float64  `json:"total_distance_km,omitempty"`
	DurationMinutes int      `json:"duration_minutes,omitempty"`
	Note            string   `json:"note,omitempty"`
}

// latestWorkoutMaxAgeDays bounds how old the most recent workout can be and still
// be offered to the model. Older than this and the block is omitted entirely, so
// the message never congratulates a stale session.
const latestWorkoutMaxAgeDays = 3

// ollamaSeasonPayload is one season the user is currently in. Every field is
// pre-computed so the model never has to derive goal progress, streaks or stakes.
// All values are derived from the single shared weekly workout count.
// A season on sick leave this week carries no goal progress, remaining count or prize entries:
// the week is paused and can't count against the user, so there is nothing for the model to
// push towards (see ollamaSeasonPayloadForWeek).
type ollamaSeasonPayload struct {
	Name                      string `json:"name"`
	WeeklyGoalWorkouts        int    `json:"weekly_goal_workouts"`
	WeeklyGoalMet             *bool  `json:"weekly_goal_met,omitempty"`
	WorkoutsRemaining         *int   `json:"workouts_remaining_to_meet_goal,omitempty"`
	CurrentStreakWeeks        int    `json:"current_streak_weeks"`
	Competing                 bool   `json:"competing"`
	PrizeEntriesIfYouMeetGoal int    `json:"prize_entries_to_win_if_a_rival_fails,omitempty"`
	OnSickLeaveThisWeek       bool   `json:"on_sick_leave_this_week"`
	SickLeaveWeeksLeft        int    `json:"sick_leave_weeks_left"`
	// Saved workouts (docs/flexible-workouts.md), only in a season that saves them.
	SavedWorkoutsRule          string `json:"saved_workouts_rule,omitempty"`
	SavedWorkouts              *int   `json:"saved_workouts,omitempty"`
	SavedWorkoutsUseBy         string `json:"saved_workouts_use_by,omitempty"`
	UsingSavedWorkoutsThisWeek *bool  `json:"using_saved_workouts_this_week,omitempty"`
	SavedWorkoutsFillingTheGap int    `json:"saved_workouts_filling_this_weeks_gap,omitempty"`
	ExtraWorkoutsSavedThisWeek int    `json:"extra_workouts_saved_this_week,omitempty"`
}

type ollamaPromptPayload struct {
	Today                  string                `json:"today"`
	DaysLeftInWeek         int                   `json:"days_left_in_week_including_today"`
	UserFirstName          string                `json:"user_first_name"`
	WorkoutsLoggedThisWeek int                   `json:"workouts_logged_this_week"`
	RecentWorkouts         []ollamaRecentWorkout `json:"recent_workouts"`
	LatestWorkout          *ollamaLatestWorkout  `json:"latest_workout,omitempty"`
	InAnySeason            bool                  `json:"in_any_season"`
	Seasons                []ollamaSeasonPayload `json:"seasons"`
}

// buildOllamaPayload gathers everything the model needs for one user and flattens
// it into pre-computed data points. The model only reads these values; it never
// has to count workouts, filter by week, or reason about season rules.
func buildOllamaPayload(userID uuid.UUID, pointInTime time.Time) (string, error) {
	user, err := database.GetUserInformation(userID)
	if err != nil {
		return "", errors.New("failed to get user: " + err.Error())
	}

	// Shared weekly workout count, scored in the same unit as the goal
	// (number of valid exercises logged this week, Monday-Sunday).
	weekExercises, err := GetExercisesForWeekUsingUserID(pointInTime, userID)
	if err != nil {
		return "", errors.New("failed to get exercises for week: " + err.Error())
	}
	workoutsThisWeek := len(weekExercises)

	// Recent workouts (last 31 days) purely for flavour. Only days actually
	// worked out appear here.
	oneMonthAgo := pointInTime.AddDate(0, 0, -31)
	toNight := utilities.SetClockToMaximum(pointInTime)

	exerciseDays, err := database.GetExerciseDaysBetweenDatesUsingDatesAndUserID(userID, oneMonthAgo, toNight)
	if err != nil {
		return "", errors.New("failed to get exercise days: " + err.Error())
	}

	exerciseDayObjects, err := ConvertExerciseDaysToExerciseDayObjects(exerciseDays)
	if err != nil {
		return "", errors.New("failed to convert exercise days: " + err.Error())
	}

	recentWorkouts := buildRecentWorkouts(exerciseDayObjects, 5)
	latestWorkout := buildLatestWorkout(exerciseDayObjects, pointInTime)

	// Seasons the user is currently in, each flattened to its own pre-computed
	// progress and stakes.
	seasons, err := GetOngoingSeasonsFromDBForUserID(pointInTime, userID)
	if err != nil {
		return "", errors.New("failed to get seasons: " + err.Error())
	}

	seasonObjects, err := ConvertSeasonsToSeasonObjects(seasons)
	if err != nil {
		return "", errors.New("failed to convert seasons: " + err.Error())
	}

	seasonPayloads := buildSeasonPayloads(userID, seasonObjects, workoutsThisWeek, pointInTime)

	payload := ollamaPromptPayload{
		Today:                  pointInTime.Format("Monday 2006-01-02"),
		DaysLeftInWeek:         daysLeftInWeekIncludingToday(pointInTime),
		UserFirstName:          user.FirstName,
		WorkoutsLoggedThisWeek: workoutsThisWeek,
		RecentWorkouts:         recentWorkouts,
		LatestWorkout:          latestWorkout,
		InAnySeason:            len(seasonPayloads) > 0,
		Seasons:                seasonPayloads,
	}

	b, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// daysLeftInWeekIncludingToday returns how many days remain in the current
// Monday-Sunday week, counting today (Monday=7, Sunday=1).
func daysLeftInWeekIncludingToday(pointInTime time.Time) int {
	weekday := int(pointInTime.Weekday())
	if weekday == 0 {
		weekday = 7 // Sunday is 7 in ISO week numbering
	}
	return 8 - weekday
}

// buildRecentWorkouts returns the most recent worked-out days (newest first),
// counting only enabled, active exercises.
func buildRecentWorkouts(exerciseDayObjects []models.ExerciseDayObject, limit int) []ollamaRecentWorkout {
	recent := make([]ollamaRecentWorkout, 0, len(exerciseDayObjects))
	for _, day := range exerciseDayObjects {
		count := 0
		for _, exercise := range day.Exercises {
			if exercise.Enabled && exercise.IsOn {
				count++
			}
		}
		if count == 0 {
			continue
		}
		recent = append(recent, ollamaRecentWorkout{
			Date:          day.Date.Format("2006-01-02"),
			DayOfWeek:     day.Date.Format("Monday"),
			ExerciseCount: count,
			Note:          day.Note,
		})
	}

	// Newest first. ISO date strings sort chronologically.
	sort.Slice(recent, func(i, j int) bool {
		return recent[i].Date > recent[j].Date
	})

	if len(recent) > limit {
		recent = recent[:limit]
	}
	return recent
}

// buildLatestWorkout rolls the single most recent worked-out day up into a
// summary the model may comment on. It returns nil when there is no workout
// within latestWorkoutMaxAgeDays, so a stale session is never offered. Metrics
// reuse the MCP flattening helpers (distance→km, duration seconds) so units stay
// consistent with the rest of the app.
func buildLatestWorkout(exerciseDayObjects []models.ExerciseDayObject, pointInTime time.Time) *ollamaLatestWorkout {
	// Pick the most recent day that has at least one enabled, active exercise.
	var latest *models.ExerciseDayObject
	for i := range exerciseDayObjects {
		day := &exerciseDayObjects[i]
		hasWorkout := false
		for _, exercise := range day.Exercises {
			if exercise.Enabled && exercise.IsOn {
				hasWorkout = true
				break
			}
		}
		if !hasWorkout {
			continue
		}
		if latest == nil || day.Date.After(latest.Date) {
			latest = day
		}
	}
	if latest == nil {
		return nil
	}

	// Bound by age, counting calendar days from the workout date to today.
	daysAgo := int(utilities.SetClockToMinimum(pointInTime).Sub(utilities.SetClockToMinimum(latest.Date)).Hours() / 24)
	if daysAgo < 0 || daysAgo > latestWorkoutMaxAgeDays {
		return nil
	}

	// Flatten the day's activities and aggregate summary metrics, reusing the same
	// helpers the MCP layer uses (action-name + Hevy fallback, km conversion,
	// seconds-as-int64 duration).
	activities := flattenActivities([]models.ExerciseDayObject{*latest}, "", 0)

	seen := make(map[string]bool)
	names := make([]string, 0, len(activities))
	totalDistanceKm := 0.0
	var totalSeconds models.Seconds
	for _, a := range activities {
		if a.Action != "" && !seen[a.Action] {
			seen[a.Action] = true
			names = append(names, a.Action)
		}
		for _, s := range a.Sets {
			if s.Distance != nil {
				totalDistanceKm += models.DistanceToKm(*s.Distance, s.DistanceUnit)
			}
		}
		// Count time once per activity (activity duration, else summed set times),
		// matching the statistics roll-up so Strava's duplicated values aren't doubled.
		if a.DurationSeconds != nil {
			totalSeconds += *a.DurationSeconds
		} else {
			for _, s := range a.Sets {
				if s.TimeSeconds != nil {
					totalSeconds += *s.TimeSeconds
				}
			}
		}
	}

	return &ollamaLatestWorkout{
		Date:            latest.Date.Format("2006-01-02"),
		DayOfWeek:       latest.Date.Format("Monday"),
		DaysAgo:         daysAgo,
		Activities:      names,
		TotalDistanceKm: round2(totalDistanceKm),
		DurationMinutes: int(totalSeconds / 60),
		Note:            latest.Note,
	}
}

// buildSeasonPayloads flattens each active season into pre-computed progress and
// stakes for this user, reusing the same week-result logic the rest of the app
// uses (so streaks, sick leave and wheel tickets stay consistent).
func buildSeasonPayloads(userID uuid.UUID, seasonObjects []models.SeasonObject, workoutsThisWeek int, pointInTime time.Time) []ollamaSeasonPayload {
	monday, err := utilities.FindEarlierMonday(pointInTime)
	if err != nil {
		logger.Log.Info("Ollama payload: failed to find earlier Monday. Error: " + err.Error())
		return []ollamaSeasonPayload{}
	}
	sunday, err := utilities.FindNextSunday(pointInTime)
	if err != nil {
		logger.Log.Info("Ollama payload: failed to find next Sunday. Error: " + err.Error())
		return []ollamaSeasonPayload{}
	}

	seasonPayloads := make([]ollamaSeasonPayload, 0, len(seasonObjects))
	for _, season := range seasonObjects {
		// Find this user's goal in the season (one goal per user per season).
		goalFound := false
		goalInterval := 0
		sickleaveLeft := 0
		var goalID uuid.UUID
		for _, goal := range season.Goals {
			if goal.User.ID == userID {
				goalFound = true
				goalInterval = goal.ExerciseInterval
				sickleaveLeft = goal.SickleaveLeft
				goalID = goal.ID
				break
			}
		}
		if !goalFound {
			continue
		}

		// Reuse the season week-result engine so the streak reflects the whole
		// season history, not just this week.
		weeks, err := RetrieveWeekResultsFromSeasonWithinTimeframe(monday, sunday, season)
		if err != nil || len(weeks) != 1 {
			logger.Log.Info("Ollama payload: could not resolve current week for season '" + season.Name + "'. Skipping.")
			continue
		}

		result := userWeekResult(weeks[0], goalID)
		if result == nil {
			continue
		}

		seasonPayload := ollamaSeasonPayloadForWeek(season.Name, goalInterval, sickleaveLeft, workoutsThisWeek, *result)
		addSavedWorkoutsToPayload(&seasonPayload, season, *result)
		seasonPayloads = append(seasonPayloads, seasonPayload)
	}

	return seasonPayloads
}

// ollamaSeasonPayloadForWeek flattens one season's current week for the model. A sick-leave
// week keeps the streak and the sick-leave balance but drops the goal figures and prize
// entries, since the week is paused and none of them apply.
func ollamaSeasonPayloadForWeek(name string, goalInterval int, sickleaveLeft int, workoutsThisWeek int, result models.UserWeekResults) ollamaSeasonPayload {
	payload := ollamaSeasonPayload{
		Name:                name,
		WeeklyGoalWorkouts:  goalInterval,
		CurrentStreakWeeks:  result.CurrentStreak,
		Competing:           result.Competing,
		OnSickLeaveThisWeek: result.SickLeave,
		SickLeaveWeeksLeft:  sickleaveLeft,
	}
	if result.SickLeave {
		return payload
	}

	// A week made up with saved workouts counts as met, with nothing left to do.
	met := result.GoalMet()
	remaining := goalInterval - workoutsThisWeek - result.CarryUsed
	if remaining < 0 {
		remaining = 0
	}
	payload.WeeklyGoalMet = &met
	payload.WorkoutsRemaining = &remaining

	// Meeting the goal while competing earns streak+1 entries on the wheel.
	// These only pay off if a rival fails and has to spin.
	if result.Competing {
		payload.PrizeEntriesIfYouMeetGoal = result.WheelTickets()
	}
	return payload
}

// addSavedWorkoutsToPayload tells the model about the season's saved workouts, so a week
// made up with them is never described as missed. Nothing is added in a season that doesn't
// save workouts, and a sick-leave week only keeps the count (it can't use or earn any).
func addSavedWorkoutsToPayload(payload *ollamaSeasonPayload, season models.SeasonObject, result models.UserWeekResults) {
	rule := savedWorkoutsRule(season.CarryOverMax, season.CarryOverWeeks)
	if rule == "" {
		return
	}

	payload.SavedWorkoutsRule = rule
	saved := result.CarriedIn
	payload.SavedWorkouts = &saved
	if len(result.CarryExpiries) > 0 {
		payload.SavedWorkoutsUseBy = result.CarryExpiries[0].Format("Monday 2 January")
	}
	if result.SickLeave {
		return
	}

	usingThem := result.CarryOptIn
	payload.UsingSavedWorkoutsThisWeek = &usingThem
	payload.SavedWorkoutsFillingTheGap = result.CarryUsed
	payload.ExtraWorkoutsSavedThisWeek = result.CarryEarned
}

// frontPageSystemPrompt tells the model how to read buildOllamaPayload's JSON.
const frontPageSystemPrompt = `You are a fitness coach for Treningheten, a workout tracking app. You are given a JSON object of already-computed facts about one user. Every number and status in it is final: never recompute, infer, or invent anything that is not in the JSON.

READING THE DATA:
- "workouts_logged_this_week" is the exact number of workouts the user has logged since Monday. Use it as-is; do not count anything yourself.
- "recent_workouts" lists only days the user actually worked out. A day not in the list means no workout. Never claim a workout that is not listed.
- "latest_workout" (when present) summarizes the single most recent session: which activities, total distance in km, duration in minutes, and how many days ago. You MAY work a brief, natural remark about it into the greeting when it adds something (e.g. acknowledging a recent run), but it is optional — skip it if a personal or season point fits better, and never force it. If the block is absent, do not mention any specific recent session. Use only the numbers given; never invent pace, splits, or details that are not there.
- "seasons" lists the competitions the user is in right now. If "in_any_season" is false, the user is in no season: write a purely personal message and do not mention seasons, goals, season streaks, or the wheel.
- Each season is independent with its own goal and streak, all measured against the same shared workout count. When there is more than one season, address them separately by name.

PER-SEASON RULES (read carefully — the wheel is easy to get backwards):
- "weekly_goal_met" says whether this week's goal is already reached; "workouts_remaining_to_meet_goal" is how many more workouts are needed.
- The wheel only applies when "competing" is true. The user spins the wheel ONLY as a penalty for FAILING to meet their goal. Meeting the goal NEVER makes the user spin — do not tell the user to spin when they hit their goal.
- When the user meets their goal, they instead receive "prize_entries_to_win_if_a_rival_fails" entries on the wheel. These pay off only if a DIFFERENT competitor fails their own goal and is forced to spin; that spin might land on the user and win them the prize. It is conditional and not guaranteed — it depends on someone else failing.
- A higher "current_streak_weeks" means more entries and better odds of winning the prize when a rival fails.
- If "competing" is false, the user never spins and is simply participating.

SICK LEAVE:
- When a season has "on_sick_leave_this_week": true, the user is ill or resting and has paused that season for this week. Their streak there is kept and the week cannot count against them, so that season has no goal progress, no remaining workouts and no wheel this week.
- For that season, never encourage training or mention its weekly goal. Acknowledge the rest week kindly, say their streak is safe, and wish them a good recovery.
- Other seasons without sick leave still have a normal week. You may state their progress, but say it gently and never pressure someone who is unwell to train.
- If every season is on sick leave, the whole greeting is about resting and recovering; do not mention workouts remaining or the wheel at all.
- "sick_leave_weeks_left" is how many more sick-leave weeks they have in that season. Mention it only when it is useful, for example when it is 0.

SAVED WORKOUTS (only in seasons that have "saved_workouts_rule"):
- Workouts beyond the weekly goal are saved, and saved workouts can make up a later week that falls short, but only if they cover everything that is missing. "saved_workouts" is how many the user has now and "saved_workouts_use_by" when the first one runs out.
- "using_saved_workouts_this_week": true means the user chose to let saved workouts make up this week. "saved_workouts_filling_this_weeks_gap" above 0 means saved workouts already make up the rest of this week: the goal counts as met, so never call the week missed or tell the user they still need workouts there.
- "extra_workouts_saved_this_week" above 0 means the user is beyond their goal and that many extra workouts will be saved. You may mention it as a small bonus.
- If the user is short and has enough saved workouts to cover the gap but "using_saved_workouts_this_week" is false, you may mention that they can use their saved workouts on the front page. Never invent saved workouts that are not in the data. Call them "saved workouts", nothing else.

OUTPUT: Write a short front-page greeting, 2 sentences normally, 4 maximum. Reference today's weekday and the user's progress this week, plus season standing when relevant. Friendly tone, light humor welcome. Plain text only: no markdown, no headings, no bullet points, no emojis. Reply in English.`

// ollamaConfigError says why Ollama can't be called, or nil when it can.
func ollamaConfigError() error {
	config := files.ConfigFile.Ollama
	if !config.Enabled {
		return errors.New("Ollama is not enabled")
	}
	if config.URL == "" {
		return errors.New("Ollama URL is not configured")
	}
	if config.Model == "" {
		return errors.New("Ollama model is not configured")
	}
	return nil
}

// ollamaChat sends one system prompt and one user message to the configured model and returns
// its reply, trimmed. Callers do their own caching.
func ollamaChat(ctx context.Context, systemPrompt string, userMessage string) (string, error) {
	if err := ollamaConfigError(); err != nil {
		return "", err
	}
	config := files.ConfigFile.Ollama

	reqBody := ollamaChatRequest{
		Model: config.Model,
		Messages: []ChatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userMessage},
		},
		Stream: false,
	}

	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return "", errors.New("failed to marshal Ollama request: " + err.Error())
	}

	req, err := http.NewRequestWithContext(ctx, "POST", config.URL+"/v1/chat/completions", bytes.NewBuffer(bodyBytes))
	if err != nil {
		return "", errors.New("failed to create Ollama request: " + err.Error())
	}
	req.Header.Set("Content-Type", "application/json")
	if config.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+config.APIKey)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", errors.New("failed to reach Ollama: " + err.Error())
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Ollama returned status %d", resp.StatusCode)
	}

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", errors.New("failed to read Ollama response: " + err.Error())
	}

	var chatResp ollamaChatResponse
	if err := json.Unmarshal(respBytes, &chatResp); err != nil {
		return "", errors.New("failed to parse Ollama response: " + err.Error())
	}

	if len(chatResp.Choices) == 0 {
		return "", errors.New("Ollama returned no choices")
	}

	return strings.TrimSpace(chatResp.Choices[0].Message.Content), nil
}

func OllamaGenerateFrontPageMessage(ctx context.Context, userID uuid.UUID, pointInTime time.Time) (string, error) {
	if err := ollamaConfigError(); err != nil {
		return "", err
	}

	userPayload, err := buildOllamaPayload(userID, pointInTime)
	if err != nil {
		return "", errors.New("failed to build Ollama payload: " + err.Error())
	}

	hash := ollamaPayloadHash(userPayload)
	userKey := userID.String()

	ollamaCacheMu.RLock()
	entry, found := ollamaCache[userKey]
	ollamaCacheMu.RUnlock()

	if found && entry.hash == hash {
		logger.Log.Debug(("returning cached Ollama response"))
		return entry.message, nil
	}

	message, err := ollamaChat(ctx, frontPageSystemPrompt, userPayload)
	if err != nil {
		return "", err
	}

	ollamaCacheMu.Lock()
	ollamaCache[userKey] = ollamaCacheEntry{hash: hash, message: message}
	ollamaCacheMu.Unlock()

	return message, nil
}

func APIGetOllamaFrontPageMessageForUser(context *gin.Context) {
	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + "Failed to verify user ID.")
		context.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		context.Abort()
		return
	}

	// The request's own context, not the *gin.Context: gin recycles that for the next
	// request once this handler returns, while the HTTP transport may still touch the
	// context of the model call it carried.
	ollamaMessage, err := OllamaGenerateFrontPageMessage(context.Request.Context(), userID, time.Now())
	if err != nil {
		logger.Log.Info("Failed to get Ollama message. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get Ollama message."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"message": "Ollama message retrieved.", "data": ollamaMessage})
}

func OllamaAsyncRefreshCacheForUser(userID uuid.UUID) {
	if !files.ConfigFile.Ollama.Enabled {
		return
	}

	// Cancel any in-flight request for this user and replace it with a new one
	userKey := userID.String()
	ctx, cancel := context.WithCancel(context.Background())

	ollamaCancelMu.Lock()
	if prev, ok := ollamaCancelFns[userKey]; ok {
		prev()
	}
	ollamaCancelFns[userKey] = cancel
	ollamaCancelSeq[userKey]++
	seq := ollamaCancelSeq[userKey]
	ollamaCancelMu.Unlock()

	defer func() {
		ollamaCancelMu.Lock()
		if ollamaCancelSeq[userKey] == seq {
			delete(ollamaCancelFns, userKey)
			delete(ollamaCancelSeq, userKey)
		}
		ollamaCancelMu.Unlock()
		cancel()
	}()

	logger.Log.Info("Ollama cache refresh: starting for user " + userID.String())

	_, err := OllamaGenerateFrontPageMessage(ctx, userID, time.Now())
	if err != nil {
		if ctx.Err() != nil {
			logger.Log.Debug("Ollama cache refresh: request cancelled for user " + userID.String() + ".")
		} else {
			logger.Log.Error("Ollama cache refresh: failed to generate message for user " + userID.String() + ". Error: " + err.Error())
		}
		return
	}

	logger.Log.Debug("Ollama cache refresh: cached message for user " + userID.String() + ".")
}

func OllamaPreCacheForAllUsers() {
	if !files.ConfigFile.Ollama.Enabled {
		return
	}

	users, err := database.GetUsersInformation()
	if err != nil {
		logger.Log.Error("Ollama pre-cache: failed to get users. Error: " + err.Error())
		return
	}

	logger.Log.Info("Ollama pre-cache: warming cache for " + fmt.Sprintf("%d", len(users)) + " users.")

	for _, user := range users {
		OllamaAsyncRefreshCacheForUser(user.ID)
	}

	logger.Log.Info("Ollama pre-cache: finished.")
}
