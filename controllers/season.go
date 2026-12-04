package controllers

import (
	"errors"
	"net/http"
	"strconv"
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

// GetOngoingSeason retrieves the currently active season, or the next upcoming.
func APIGetOngoingSeasons(context *gin.Context) {
	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		context.Abort()
		return
	}

	// Verify user membership to group
	seasons, err := GetOngoingSeasonsFromDBForUserID(time.Now(), userID)
	if err != nil {
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get ongoing seasons for user."})
		context.Abort()
		return
	}

	seasonObjects, err := ConvertSeasonsToSeasonObjects(seasons)
	if err != nil {
		logger.Log.Info("Failed to convert season to season object. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to convert season to season object."})
		context.Abort()
		return
	}

	// Censor goals
	for i := 0; i < len(seasonObjects); i++ {
		for j := 0; j < len(seasonObjects[i].Goals); j++ {
			if seasonObjects[i].Goals[j].User.ID != userID {
				seasonObjects[i].Goals[j].ExerciseInterval = 0
			}
		}
	}

	// Return group with owner and success message
	context.JSON(http.StatusOK, gin.H{"seasons": seasonObjects, "message": "Seasons retrieved.", "timezone": files.ConfigFile.Timezone})
}

func GetOngoingSeasonsFromDB(givenTime time.Time) (currentSeasons []models.Season, err error) {
	currentTime := givenTime
	currentSeasons = []models.Season{}

	seasons, err := database.GetAllEnabledSeasons()
	if err != nil {
		return
	}

	for _, season := range seasons {
		if season.End.After(currentTime) && season.Start.Before(currentTime) {
			currentSeasons = append(currentSeasons, season)
		}
	}

	return
}

func GetOngoingSeasonsFromDBForUserID(givenTime time.Time, userID uuid.UUID) (currentSeasons []models.Season, err error) {
	currentTime := givenTime
	currentSeasons = []models.Season{}
	tempSeasons := []models.Season{}

	seasons, err := database.GetAllEnabledSeasons()
	if err != nil {
		return
	}

	for _, season := range seasons {
		if season.End.After(currentTime) && season.Start.Before(currentTime) {
			tempSeasons = append(tempSeasons, season)
		}
	}

	for _, season := range tempSeasons {
		goalFound, _, err := database.VerifyUserGoalInSeason(userID, season.ID)
		if err != nil {
			logger.Log.Info("Failed to verify if goal in season. Skipping...")
			continue
		} else if goalFound {
			currentSeasons = append(currentSeasons, season)
		}
	}

	return
}

func ConvertSeasonToSeasonObject(season models.Season) (models.SeasonObject, error) {
	seasonObject := models.SeasonObject{
		Goals: []models.GoalObject{},
	}

	goals, err := database.GetGoalsFromWithinSeason(season.ID)
	if err != nil {
		logger.Log.Info("Failed to get goals within season. Ignoring.")
		return models.SeasonObject{}, err
	}

	seasonObject.Goals = buildGoalObjects(goals)

	prize, _, err := database.GetPrizeByID(season.PrizeID)
	if err != nil {
		logger.Log.Info("Failed to find prize by ID. Error: " + err.Error() + ". Returning.")
		return models.SeasonObject{}, errors.New("Failed to find prize by ID.")
	}

	seasonObject.Prize = prize

	seasonObject.CreatedAt = season.CreatedAt
	seasonObject.DeletedAt = season.DeletedAt
	seasonObject.Description = season.Description
	seasonObject.Enabled = season.Enabled
	seasonObject.End = season.End
	seasonObject.ID = season.ID
	seasonObject.Name = season.Name
	seasonObject.Start = season.Start
	seasonObject.UpdatedAt = season.UpdatedAt
	seasonObject.Sickleave = season.Sickleave
	seasonObject.JoinAnytime = season.JoinAnytime
	seasonObject.CarryOverMax = season.CarryOverMax
	seasonObject.CarryOverWeeks = season.CarryOverWeeks

	return seasonObject, nil
}

func ConvertSeasonsToSeasonObjects(seasons []models.Season) (seasonObjects []models.SeasonObject, err error) {
	err = nil
	seasonObjects = []models.SeasonObject{}

	for _, season := range seasons {
		seasonObject, err := ConvertSeasonToSeasonObject(season)
		if err != nil {
			logger.Log.Info("Failed to convert season to season object. Returning. Error: " + err.Error())
			return []models.SeasonObject{}, err
		}
		seasonObjects = append(seasonObjects, seasonObject)
	}

	return
}

// buildGoalObjects converts a season's goals to GoalObjects using two bulk queries (users
// + unused sick leave) instead of the two queries per goal that ConvertGoalToGoalObject
// issues. Disabled users are included (their past goals are history); goals whose user
// can't be found at all are skipped.
func buildGoalObjects(goals []models.Goal) []models.GoalObject {
	goalObjects := []models.GoalObject{}
	if len(goals) == 0 {
		return goalObjects
	}

	userIDs := make([]uuid.UUID, 0, len(goals))
	goalIDs := make([]uuid.UUID, 0, len(goals))
	for _, goal := range goals {
		userIDs = append(userIDs, goal.UserID)
		goalIDs = append(goalIDs, goal.ID)
	}

	users, err := database.GetUsersByIDs(userIDs)
	if err != nil {
		logger.Log.Info("Failed to bulk-load goal users. Error: " + err.Error())
		users = []models.PublicUser{}
	}
	usersByID := make(map[uuid.UUID]models.PublicUser, len(users))
	for _, user := range users {
		usersByID[user.ID] = user
	}

	sickleaves, err := database.GetUnusedSickleavesForGoalIDs(goalIDs)
	if err != nil {
		logger.Log.Info("Failed to bulk-load unused sick leave. Error: " + err.Error())
		sickleaves = []models.Sickleave{}
	}
	sickleaveCountByGoal := make(map[uuid.UUID]int, len(goalIDs))
	for _, sickleave := range sickleaves {
		sickleaveCountByGoal[sickleave.GoalID]++
	}

	for _, goal := range goals {
		user, found := usersByID[goal.UserID]
		if !found {
			logger.Log.Info("Failed to find user '" + goal.UserID.String() + "' for goal '" + goal.ID.String() + "'. Skipping goal.")
			continue
		}

		goalObject := models.GoalObject{
			SeasonID:         goal.SeasonID,
			ExerciseInterval: goal.ExerciseInterval,
			Competing:        goal.Competing,
			User:             user,
			Enabled:          goal.Enabled,
			SickleaveLeft:    sickleaveCountByGoal[goal.ID],
		}
		goalObject.ID = goal.ID
		goalObject.CreatedAt = goal.CreatedAt
		goalObject.DeletedAt = goal.DeletedAt
		goalObject.UpdatedAt = goal.UpdatedAt

		goalObjects = append(goalObjects, goalObject)
	}

	return goalObjects
}

// seasonBoundariesInServerZone pins a season to the calendar dates the admin picked, as
// midnight Monday to 23:59:59 Sunday in the server's configured zone (time.Local). Weekly
// processing builds its Monday–Sunday windows in that zone, so a season stored in any other
// zone (the admin's browser zone, say) put its final Sunday outside the last computed week
// and that week was never processed. The request's time zone is therefore ignored.
func seasonBoundariesInServerZone(start time.Time, end time.Time) (time.Time, time.Time) {
	return time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.Local),
		time.Date(end.Year(), end.Month(), end.Day(), 23, 59, 59, 0, time.Local)
}

func APIRegisterSeason(context *gin.Context) {

	// Create season request
	var season models.SeasonCreationRequest
	var seasonDB models.Season

	if err := bindJSON(context, &season); err != nil {
		logger.Log.Info("Failed to parse request. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse request."})
		context.Abort()
		return
	}

	season.Start, season.End = seasonBoundariesInServerZone(season.Start, season.End)

	// Verify season name
	if season.Name == "" || len(season.Name) < 5 {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Your season name must be above five chars."})
		context.Abort()
		return
	}

	// Verify season start. It may lie in the past: an admin can register a season that has
	// already started (or ended).
	if season.Start.Weekday() != time.Monday {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Your season must start on a monday."})
		context.Abort()
		return
	}

	// Verify season end. A sunday after the start monday makes the season at least one week.
	if season.End.Before(season.Start) || season.End.Weekday() != time.Sunday {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Your season must end on a sunday after the start."})
		context.Abort()
		return
	}

	// Verify season sickleave
	if season.Sickleave < 0 || season.Sickleave > 99 {
		context.JSON(http.StatusBadRequest, gin.H{"error": "The season sick leave must be between 0 and 99."})
		context.Abort()
		return
	}

	// Verify the saved-workouts rule. Off (0) needs no lifetime, so it is stored as 0 / 0
	// whatever was sent; on needs a lifetime of at least one week.
	if season.CarryOverMax < 0 || season.CarryOverMax > maxCarryOverMax {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Saved workouts per person must be between 0 and " + strconv.Itoa(maxCarryOverMax) + "."})
		context.Abort()
		return
	}
	if season.CarryOverMax == 0 {
		season.CarryOverWeeks = 0
	} else if season.CarryOverWeeks < 1 || season.CarryOverWeeks > maxCarryOverWeeks {
		context.JSON(http.StatusBadRequest, gin.H{"error": "A saved workout must last between 1 and " + strconv.Itoa(maxCarryOverWeeks) + " weeks."})
		context.Abort()
		return
	}

	// Verify unique season name
	uniqueSeasonName, err := database.VerifyUniqueSeasonName(season.Name)
	if err != nil {
		logger.Log.Info("Failed to verify unique season name. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify unique season name."})
		context.Abort()
		return
	} else if !uniqueSeasonName {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Season name already in use."})
		context.Abort()
		return
	}

	// Verify prize ID
	_, prizeFound, err := database.GetPrizeByID(season.Prize)
	if err != nil {
		logger.Log.Info("Failed to verify prize ID. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify prize ID."})
		context.Abort()
		return
	} else if !prizeFound {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find prize ID."})
		context.Abort()
		return
	}

	// Create DB object
	seasonDB.Description = season.Description
	seasonDB.Name = season.Name
	seasonDB.Start = season.Start
	seasonDB.End = season.End
	seasonDB.JoinAnytime = &season.JoinAnytime
	seasonDB.PrizeID = season.Prize
	seasonDB.Sickleave = season.Sickleave
	seasonDB.CarryOverMax = season.CarryOverMax
	seasonDB.CarryOverWeeks = season.CarryOverWeeks
	seasonDB.ID = uuid.New()

	// Register season in DB
	err = database.CreateSeasonInDB(seasonDB)
	if err != nil {
		logger.Log.Info("Failed to verify create season in database. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify create season in database."})
		context.Abort()
		return
	}

	context.JSON(http.StatusCreated, gin.H{"message": "Season created."})
}

// Get current leaderboard from ongoing season
func APIGetCurrentSeasonLeaderboard(context *gin.Context) {
	// Create user request
	var seasonID = context.Param("season_id")
	seasonIDParsed, err := uuid.Parse(seasonID)
	if err != nil {
		logger.Log.Info("Failed to parse season ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse season ID."})
		context.Abort()
		return
	}

	// Get current time
	now := time.Now()

	// Verify user membership to group
	season, err := database.GetSeasonByID(seasonIDParsed)
	if err != nil {
		logger.Log.Info("Failed to check ongoing season. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		context.Abort()
		return
	} else if season == nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Season not found."})
		context.Abort()
		return
	}

	seasonObject, err := ConvertSeasonToSeasonObject(*season)
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		context.Abort()
		return
	}

	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		context.Abort()
		return
	}

	var goalObject *models.GoalObject
	// Verify goal exists within season
	goal, err := database.GetGoalFromUserWithinSeason(season.ID, userID)
	if err != nil {
		logger.Log.Info("Failed to verify goal status. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify goal status."})
		context.Abort()
		return
	} else if goal != nil {
		// Convert goal to GoalObject
		newGoalObject, err := ConvertGoalToGoalObject(*goal)
		if err != nil {
			logger.Log.Info("Failed to verify goal status. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify goal status."})
			context.Abort()
			return
		}
		goalObject = &newGoalObject
	}

	seasonLeaderboard := models.SeasonLeaderboard{
		UserGoal: goalObject,
		Season:   seasonObject,
	}

	// Compute every week once (newest first). When the season is ongoing, the newest week
	// is the current week and the rest are past weeks; otherwise they are all past weeks.
	// (Previously this walked the whole season twice — once for past weeks, once for the
	// current week — each rebuilding the season's week data.)
	allWeeks, err := RetrieveWeekResultsFromSeasonWithinTimeframe(seasonObject.Start, now, seasonObject)
	if err != nil {
		logger.Log.Info("Failed to retrieve weeks for season. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to retrieve weeks for season."})
		context.Abort()
		return
	}

	if now.Before(season.End) && now.After(season.Start) && len(allWeeks) > 0 {
		currentWeek := allWeeks[0]
		seasonLeaderboard.CurrentWeek = &currentWeek
		seasonLeaderboard.PastWeeks = allWeeks[1:]
	} else {
		seasonLeaderboard.PastWeeks = allWeeks
	}

	// Return group with owner and success message
	context.JSON(http.StatusOK, gin.H{"leaderboard": seasonLeaderboard, "message": "Season leaderboard retrieved."})

}

// weekKey identifies a competition week by its ISO year and week number. ISO weeks run
// Monday–Sunday, exactly how a season's weeks are bucketed, so a row's ISO week (from its
// date) maps directly to the week it belongs to.
type weekKey struct {
	year int
	week int
}

func isoWeekKey(pointInTime time.Time) weekKey {
	year, week := pointInTime.ISOWeek()
	return weekKey{year: year, week: week}
}

// seasonWeekData holds a season's completion, debt and sick-leave inputs pre-fetched in a
// few bulk queries and bucketed by (user/goal, ISO week), so the week-by-week result walk
// needs no per-week database round-trips. It replaces the previous ~3 queries per
// (week, user) with a constant handful per season.
type seasonWeekData struct {
	exerciseCounts map[uuid.UUID]map[weekKey]int                // userID  -> week -> valid exercise count
	debts          map[uuid.UUID]map[weekKey][]models.Debt      // loserID -> week -> debts
	sickleave      map[uuid.UUID]map[weekKey][]models.Sickleave // goalID  -> week -> sick leave
	carryOptIns    map[uuid.UUID]map[weekKey]bool               // goalID  -> week -> "Use saved workouts" chosen
}

// buildSeasonWeekData fetches and buckets a season's week inputs once. The fetch window
// runs from the Monday of the season's first week to the Sunday of the last week in range,
// so partial first/last weeks are fully covered (matching the per-week Monday–Sunday
// windows the logic queried previously).
func buildSeasonWeekData(season models.SeasonObject, lastPointInTime time.Time) (*seasonWeekData, error) {
	data := &seasonWeekData{
		exerciseCounts: map[uuid.UUID]map[weekKey]int{},
		debts:          map[uuid.UUID]map[weekKey][]models.Debt{},
		sickleave:      map[uuid.UUID]map[weekKey][]models.Sickleave{},
		carryOptIns:    map[uuid.UUID]map[weekKey]bool{},
	}

	userIDs := make([]uuid.UUID, 0, len(season.Goals))
	goalIDs := make([]uuid.UUID, 0, len(season.Goals))
	for _, goal := range season.Goals {
		userIDs = append(userIDs, goal.User.ID)
		goalIDs = append(goalIDs, goal.ID)
	}
	if len(userIDs) == 0 {
		return data, nil
	}

	rangeStart, err := utilities.FindEarlierMonday(season.Start)
	if err != nil {
		logger.Log.Info("Failed to find start of season week data window. Error: " + err.Error())
		return nil, errors.New("Failed to find start of season week data window.")
	}

	rangeEnd := lastPointInTime
	if season.End.Before(rangeEnd) {
		rangeEnd = season.End
	}
	rangeEnd, err = utilities.FindNextSunday(rangeEnd)
	if err != nil {
		logger.Log.Info("Failed to find end of season week data window. Error: " + err.Error())
		return nil, errors.New("Failed to find end of season week data window.")
	}

	// Exercises -> per-user weekly completion count.
	exercises, err := database.GetValidExercisesForUserIDsBetweenDates(userIDs, rangeStart, rangeEnd)
	if err != nil {
		return nil, err
	}
	for _, exercise := range exercises {
		day := exercise.ExerciseDay
		if day.UserID == nil {
			continue
		}
		key := isoWeekKey(day.Date)
		if data.exerciseCounts[*day.UserID] == nil {
			data.exerciseCounts[*day.UserID] = map[weekKey]int{}
		}
		data.exerciseCounts[*day.UserID][key]++
	}

	// Debts -> per-loser weekly debt.
	debts, err := database.GetDebtsForUserIDsBetweenDates(userIDs, rangeStart, rangeEnd)
	if err != nil {
		return nil, err
	}
	for _, debt := range debts {
		key := isoWeekKey(debt.Date)
		if data.debts[debt.LoserID] == nil {
			data.debts[debt.LoserID] = map[weekKey][]models.Debt{}
		}
		data.debts[debt.LoserID][key] = append(data.debts[debt.LoserID][key], debt)
	}

	// Sick leave -> per-goal weekly sick leave (only used rows carry a date).
	sickleaves, err := database.GetSickleavesForGoalIDsBetweenDates(goalIDs, rangeStart, rangeEnd)
	if err != nil {
		return nil, err
	}
	for _, sickleave := range sickleaves {
		key := isoWeekKey(sickleave.Date)
		if data.sickleave[sickleave.GoalID] == nil {
			data.sickleave[sickleave.GoalID] = map[weekKey][]models.Sickleave{}
		}
		data.sickleave[sickleave.GoalID][key] = append(data.sickleave[sickleave.GoalID][key], sickleave)
	}

	// "Use saved workouts" opt-ins -> per-goal week flag. Only seasons with the feature on
	// can have any, so the others skip the query.
	if season.CarryOverMax > 0 {
		uses, err := database.GetCarryOverUsesForGoalIDsBetweenDates(goalIDs, rangeStart, rangeEnd)
		if err != nil {
			return nil, err
		}
		for _, use := range uses {
			if data.carryOptIns[use.GoalID] == nil {
				data.carryOptIns[use.GoalID] = map[weekKey]bool{}
			}
			data.carryOptIns[use.GoalID][isoWeekKey(use.Date)] = true
		}
	}

	return data, nil
}

// carryOptIn reports whether the goal chose "Use saved workouts" for the given week.
func (data *seasonWeekData) carryOptIn(goalID uuid.UUID, key weekKey) bool {
	if weeks, ok := data.carryOptIns[goalID]; ok {
		return weeks[key]
	}
	return false
}

// exerciseCount returns the number of valid exercises a user logged in the given week.
func (data *seasonWeekData) exerciseCount(userID uuid.UUID, key weekKey) int {
	if weeks, ok := data.exerciseCounts[userID]; ok {
		return weeks[key]
	}
	return 0
}

// debtForWeek mirrors database.GetDebtForWeekForUser: a debt is returned only when exactly
// one matches the (user, week), matching the previous RowsAffected == 1 rule.
func (data *seasonWeekData) debtForWeek(userID uuid.UUID, key weekKey) (models.Debt, bool) {
	if weeks, ok := data.debts[userID]; ok {
		if list := weeks[key]; len(list) == 1 {
			return list[0], true
		}
	}
	return models.Debt{}, false
}

// sickleaveForWeek mirrors database.GetUsedSickleaveForGoalWithinWeek: a row is returned
// only when exactly one matches the (goal, week). The caller inspects .Used.
func (data *seasonWeekData) sickleaveForWeek(goalID uuid.UUID, key weekKey) *models.Sickleave {
	if weeks, ok := data.sickleave[goalID]; ok {
		if list := weeks[key]; len(list) == 1 {
			return &list[0]
		}
	}
	return nil
}

func RetrieveWeekResultsFromSeasonWithinTimeframe(firstPointInTime time.Time, lastPointInTime time.Time, season models.SeasonObject) ([]models.WeekResults, error) {
	var weeksResults []models.WeekResults
	logger.Log.Debug("Retrieving week results from season within timeframe.")
	logger.Log.Debug("First point in time: " + firstPointInTime.String())
	logger.Log.Debug("Last point in time: " + lastPointInTime.String())

	// Season has not started, return zero weeks
	if lastPointInTime.Before(firstPointInTime) {
		logger.Log.Info("lastPointInTime is before firstPointInTime. Returning nothing.")
		return []models.WeekResults{}, nil
	}

	// Fetch and bucket every week's completion / debt / sick-leave input up front, so the
	// week-by-week walk below does no per-week database queries.
	data, err := buildSeasonWeekData(season, lastPointInTime)
	if err != nil {
		logger.Log.Info("Failed to build season week data. Error: " + err.Error())
		return []models.WeekResults{}, err
	}

	currentTime := season.Start
	finished := false
	walk := newSeasonWalk(season)
	for weekIndex := 0; !finished; weekIndex++ {
		// New week
		weekResult := models.WeekResults{
			UserWeekResults: []models.UserWeekResults{},
		}

		// Add week details
		weekResult.WeekYear, weekResult.WeekNumber = currentTime.ISOWeek()
		weekResult.WeekDate = currentTime

		logger.Log.Debug("Processing new week: " + currentTime.String())
		logger.Log.Debug("Starting on goals...")

		// Go through all goals
		for _, goal := range season.Goals {
			logger.Log.Debug("Processing new goal '" + goal.ID.String() + "' for user '" + goal.User.FirstName + " " + goal.User.LastName + "'")

			// Get Week result for goal, advancing its running streak and saved workouts.
			weekResultForGoal := GetWeekResultForGoal(goal, currentTime, weekIndex, walk, data)

			// Append to array
			weekResult.UserWeekResults = append(weekResult.UserWeekResults, weekResultForGoal)
		}

		weeksResults = append(weeksResults, weekResult)

		currentTime = currentTime.AddDate(0, 0, 7)

		if currentTime.After(season.End) || currentTime.After(lastPointInTime) {
			finished = true
		}
	}

	// Remove weeks from before selected starting point
	logger.Log.Debug("Removing weeks outside of given time frame.")
	newWeeksResults := []models.WeekResults{}
	for _, weeksResult := range weeksResults {
		if weeksResult.WeekDate.Before(firstPointInTime) || weeksResult.WeekDate.After(lastPointInTime) {
			logger.Log.Trace("Removing week: " + weeksResult.WeekDate.String())
			continue
		}

		newWeeksResults = append(newWeeksResults, weeksResult)
	}

	// Reverse array
	newWeeksResults = ReverseWeeksArray(newWeeksResults)

	logger.Log.Info("Returning week results from season within timeframe.")

	return newWeeksResults, nil
}

// seasonWalk is what the week-by-week season walk carries from one week to the next for
// every goal: the running season streak and the saved workouts. Neither is stored; both are
// rebuilt from the first week every time (docs/streaks.md, docs/flexible-workouts.md).
type seasonWalk struct {
	seasonStart time.Time
	carryOver   carryOverSettings
	goals       map[uuid.UUID]*goalWalkState
}

type goalWalkState struct {
	streak int
	bank   carryBank
}

func newSeasonWalk(season models.SeasonObject) *seasonWalk {
	return &seasonWalk{
		seasonStart: season.Start,
		carryOver:   carryOverSettingsForSeason(season),
		goals:       map[uuid.UUID]*goalWalkState{},
	}
}

func (walk *seasonWalk) stateFor(goalID uuid.UUID) *goalWalkState {
	state, found := walk.goals[goalID]
	if !found {
		state = &goalWalkState{}
		walk.goals[goalID] = state
	}
	return state
}

// weekEndDate is the Sunday of the season's week with the given index, the day a saved
// workout expiring that week must be used by.
func (walk *seasonWalk) weekEndDate(weekIndex int) time.Time {
	return walk.seasonStart.AddDate(0, 0, 7*weekIndex+6)
}

// GetWeekResultForGoal judges one goal's week (the season's week weekIndex, starting at
// currentTime) and advances the goal's running streak and saved workouts in walk. Weeks must
// be fed in order from the season's first; RetrieveWeekResultsFromSeasonWithinTimeframe does.
func GetWeekResultForGoal(goal models.GoalObject, currentTime time.Time, weekIndex int, walk *seasonWalk, data *seasonWeekData) models.UserWeekResults {
	newResult := models.UserWeekResults{}

	// Identify the week and read its completion / debt / sick-leave from the pre-bucketed
	// season data instead of querying per week.
	key := isoWeekKey(currentTime)

	// Define exercise sum
	exerciseSum := data.exerciseCount(goal.User.ID, key)

	logger.Log.Trace("processing exercises for point in time: " + currentTime.String() + ". Exercises: " + strconv.Itoa(exerciseSum) + ". Goal exercise: " + strconv.Itoa(goal.ExerciseInterval))

	// Add details to week result for goal
	newResult.UserID = goal.User.ID
	newResult.WeekCompletion = (float64(exerciseSum) / float64(goal.ExerciseInterval))
	newResult.CurrentStreak = 0
	newResult.Competing = goal.Competing
	newResult.GoalID = goal.ID
	newResult.FullWeekParticipation = true
	newResult.CarryExpiries = []time.Time{}

	logger.Log.Trace("week completion: " + strconv.FormatFloat(newResult.WeekCompletion, 'f', -1, 64))

	currentTimeYear, currentTimeWeek := currentTime.ISOWeek()
	joinYear, joinWeek := goal.CreatedAt.ISOWeek()

	if joinYear == currentTimeYear && joinWeek >= currentTimeWeek || joinYear > currentTimeYear {
		newResult.FullWeekParticipation = false
	}

	// Check for debt for week
	if debt, debtFound := data.debtForWeek(goal.User.ID, key); debtFound {
		debtObject, err := ConvertDebtToDebtObject(debt)
		if err != nil {
			logger.Log.Info("Failed to convert debt to debt object for user '" + goal.User.ID.String() + "'. Debt will be null.")
		} else {
			newResult.Debt = &debtObject
		}
	}

	sickLeave := data.sickleaveForWeek(goal.ID, key)
	newResult.SickLeave = sickLeave != nil && sickLeave.Used

	state := walk.stateFor(goal.ID)

	// Saved workouts first, so GoalMet below already counts any the week spends.
	if walk.carryOver.enabled() {
		live := state.bank.live(weekIndex)
		newResult.CarriedIn = len(live)
		for _, expiresInWeek := range live {
			newResult.CarryExpiries = append(newResult.CarryExpiries, walk.weekEndDate(expiresInWeek))
		}
		newResult.CarryOptIn = data.carryOptIn(goal.ID, key)
		newResult.CarryUsed, newResult.CarryEarned, state.bank = nextCarryBank(live, exerciseSum, goal.ExerciseInterval, newResult.CarryOptIn, newResult.SickLeave, weekIndex, walk.carryOver)
	}

	// The week reports the streak as it stood entering the week; the running streak then
	// advances by the shared rule.
	newResult.CurrentStreak = state.streak
	state.streak = nextSeasonStreak(state.streak, newResult.GoalMet(), newResult.SickLeave)

	logger.Log.Trace("streak is now: " + strconv.Itoa(state.streak))
	logger.Log.Trace("streak is now on week results: " + strconv.Itoa(newResult.CurrentStreak))

	return newResult
}

// nextSeasonStreak is the season-streak rule for one week, given the streak entering it. Sick
// leave comes first: a sick-leave week freezes the streak — kept, but never grown, even when
// the goal was met that week. Otherwise a met goal adds one and anything else resets it
// (a missed full week, or joining mid-week without meeting the goal). goalMet is
// UserWeekResults.GoalMet, so a week made up with saved workouts grows the streak. Shared by
// the week results and the achievement pass so the two can't drift.
func nextSeasonStreak(streak int, goalMet bool, sickLeave bool) int {
	switch {
	case sickLeave:
		return streak
	case goalMet:
		return streak + 1
	default:
		return 0
	}
}

func ReverseWeeksArray(input []models.WeekResults) []models.WeekResults {
	if len(input) == 0 {
		return input
	}
	return append(ReverseWeeksArray(input[1:]), input[0])
}

// Get all enabled seasons
func APIGetSeasons(context *gin.Context) {
	seasonObjects := []models.SeasonObject{}

	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	potentialSeasons, err := database.GetAllEnabledSeasons()
	if err != nil {
		logger.Log.Info("Failed to get seasons from database. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get seasons from database."})
		context.Abort()
		return
	}

	potentialBoolean, okay := context.GetQuery("potential")
	countdownBoolean, okayTwo := context.GetQuery("countdown")

	// The potential and countdown lists are lightweight: they only need identity, dates,
	// participant count and the caller's own goal, so they return SeasonListItems built
	// from a single goals query per season — no full per-goal SeasonObject conversion.
	if okay && potentialBoolean == "true" {
		items, err := joinableSeasons(potentialSeasons, userID)
		if err != nil {
			logger.Log.Info("Failed to get goals within season. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to check for goal within seasons."})
			context.Abort()
			return
		}

		context.JSON(http.StatusOK, gin.H{"seasons": items, "message": "Seasons retrieved."})
		return
	}

	if okayTwo && countdownBoolean == "true" {
		items := []models.SeasonListItem{}
		now := time.Now()

		for _, season := range potentialSeasons {
			goals, err := database.GetGoalsFromWithinSeason(season.ID)
			if err != nil {
				logger.Log.Info("Failed to get goals within season. Error: " + err.Error())
				context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to check for goal within seasons."})
				context.Abort()
				return
			}

			// Countdown shows seasons the user has joined that have not started yet.
			if findUserGoalID(goals, userID) == nil {
				continue
			}
			if now.After(season.Start) {
				continue
			}

			items = append(items, buildSeasonListItem(season, goals, userID))
		}

		context.JSON(http.StatusOK, gin.H{"seasons": items, "message": "Seasons retrieved."})
		return
	}

	// Bare list: full season objects (consumed by the seasons and statistics pages).
	for _, season := range potentialSeasons {
		seasonObject, err := ConvertSeasonToSeasonObject(season)
		if err != nil {
			logger.Log.Info("Failed process season. Error: " + err.Error())
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed process season."})
			context.Abort()
			return
		}
		seasonObjects = append(seasonObjects, seasonObject)
	}

	context.JSON(http.StatusOK, gin.H{"seasons": seasonObjects, "message": "Seasons retrieved."})

}

// findUserGoalID returns the user's goal ID from a season's goals, or nil if the user has
// no goal in that season.
// joinableSeasons narrows seasons to the ones the user can still join: not joined yet, not
// over, and not started unless the season lets people join any time. It backs
// GET /seasons?potential=true and the onboarding season step.
func joinableSeasons(seasons []models.Season, userID uuid.UUID) ([]models.SeasonListItem, error) {
	items := []models.SeasonListItem{}
	now := time.Now()

	for _, season := range seasons {
		if now.After(season.End) {
			continue
		}
		if now.After(season.Start) && (season.JoinAnytime == nil || !*season.JoinAnytime) {
			continue
		}

		goals, err := database.GetGoalsFromWithinSeason(season.ID)
		if err != nil {
			return nil, err
		}
		// A season the user already joined is not one to join.
		if findUserGoalID(goals, userID) != nil {
			continue
		}

		items = append(items, buildSeasonListItem(season, goals, userID))
	}

	return items, nil
}

func findUserGoalID(goals []models.Goal, userID uuid.UUID) *uuid.UUID {
	for _, goal := range goals {
		if goal.UserID == userID {
			goalID := goal.ID
			return &goalID
		}
	}
	return nil
}

// buildSeasonListItem assembles the lightweight list view from a season and its goals.
func buildSeasonListItem(season models.Season, goals []models.Goal, userID uuid.UUID) models.SeasonListItem {
	return models.SeasonListItem{
		ID:               season.ID,
		Name:             season.Name,
		Start:            season.Start,
		End:              season.End,
		JoinAnytime:      season.JoinAnytime,
		ParticipantCount: len(goals),
		UserGoalID:       findUserGoalID(goals, userID),
	}
}

// Get one enabled seasons
func APIGetSeason(context *gin.Context) {
	var seasonID = context.Param("season_id")

	seasonIDUUIID, err := uuid.Parse(seasonID)
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse ID."})
		context.Abort()
		return
	}

	season, err := database.GetSeasonByID(seasonIDUUIID)
	if err != nil {
		logger.Log.Info("Failed to get season from database. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get season from database."})
		context.Abort()
		return
	} else if season == nil {
		logger.Log.Info("Failed to find season.")
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find season."})
		context.Abort()
		return
	}

	seasonObject, err := ConvertSeasonToSeasonObject(*season)
	if err != nil {
		logger.Log.Info("Failed process season. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed process season."})
		context.Abort()
		return
	}

	// Censor goals
	for i := 0; i < len(seasonObject.Goals); i++ {
		seasonObject.Goals[i].ExerciseInterval = 0
	}

	// Return season
	context.JSON(http.StatusOK, gin.H{"season": seasonObject, "message": "Season retrieved."})

}

// Get weeks from season
func APIGetSeasonWeeks(context *gin.Context) {

	// Create user request
	var seasonID = context.Param("season_id")

	// Parse group id
	seasonIDInt, err := uuid.Parse(seasonID)
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		context.Abort()
		return
	}

	season, err := database.GetSeasonByID(seasonIDInt)
	if err != nil {
		logger.Log.Info("Failed to get season from database. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get season from database."})
		context.Abort()
		return
	} else if season == nil {
		logger.Log.Info("Failed to find season.")
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find season."})
		context.Abort()
		return
	}

	seasonObject, err := ConvertSeasonToSeasonObject(*season)
	if err != nil {
		logger.Log.Info("Failed process season. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed process season."})
		context.Abort()
		return
	}

	now := time.Now()

	weekResults, err := RetrieveWeekResultsFromSeasonWithinTimeframe(season.Start, now, seasonObject)
	if err != nil {
		logger.Log.Info("Failed to retrieve results. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to retrieve results."})
		context.Abort()
		return
	}

	// Return season weeks
	context.JSON(http.StatusOK, gin.H{"leaderboard": weekResults, "message": "Season leaderboard retrieved."})
}

// Get all weeks from within season with actual exercise intervals
func APIGetSeasonWeeksPersonal(context *gin.Context) {

	// Create user request
	var seasonID = context.Param("season_id")

	// Parse group id
	seasonIDInt, err := uuid.Parse(seasonID)
	if err != nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		context.Abort()
		return
	}

	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to get user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get user ID."})
		context.Abort()
		return
	}

	// Verify goal exists within season
	goal, err := database.GetGoalFromUserWithinSeason(seasonIDInt, userID)
	if err != nil {
		logger.Log.Info("Failed to verify goal status. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify goal status."})
		context.Abort()
		return
	}

	season, err := database.GetSeasonByID(seasonIDInt)
	if err != nil {
		logger.Log.Info("Failed to get season from database. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get season from database."})
		context.Abort()
		return
	} else if season == nil {
		logger.Log.Info("Failed to find season.")
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to find season."})
		context.Abort()
		return
	}

	seasonObject, err := ConvertSeasonToSeasonObject(*season)
	if err != nil {
		logger.Log.Info("Failed process season. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed process season."})
		context.Abort()
		return
	}

	now := time.Now()

	weekResults, err := RetrieveWeekResultsFromSeasonWithinTimeframe(season.Start, now, seasonObject)
	if err != nil {
		logger.Log.Info("Failed get week results. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed get week results."})
		context.Abort()
		return
	}

	weekResultsPersonal := []models.WeekResultsPersonal{}
	weekDaysPersonal := models.WeekFrequency{}

	for _, weekResult := range weekResults {

		weekResultPersonal := models.WeekResultsPersonal{
			WeekNumber: weekResult.WeekNumber,
			WeekDate:   weekResult.WeekDate,
			WeekYear:   weekResult.WeekYear,
		}

		userFound := false

		for _, result := range weekResult.UserWeekResults {

			if result.UserID == userID {
				userWeekResultPersonal := models.UserWeekResultPersonal{
					CurrentStreak: result.CurrentStreak,
					UserID:        result.UserID,
					SickLeave:     result.SickLeave,
					Competing:     result.Competing,
					Debt:          result.Debt,
					ExerciseGoal:  goal.ExerciseInterval,
					CarryUsed:     result.CarryUsed,
					GoalMet:       result.GoalMet(),
				}

				userWeekResultPersonal.WeekCompletionInterval = int(float64(result.WeekCompletion) * float64(goal.ExerciseInterval))

				// Get the exercises from the week
				week, err := GetExerciseDaysForWeekUsingUserID(weekResult.WeekDate, goal.UserID)
				if err != nil {
					logger.Log.Info("Failed to get exercise. Using empty week.")
					week = models.Week{
						Days: []models.ExerciseDayObject{},
					}
				}

				for _, day := range week.Days {
					weekday := day.Date.Weekday()

					if weekday == 0 {
						weekDaysPersonal.Sunday = weekDaysPersonal.Sunday + day.ExerciseInterval
					} else if weekday == 1 {
						weekDaysPersonal.Monday = weekDaysPersonal.Monday + day.ExerciseInterval
					} else if weekday == 2 {
						weekDaysPersonal.Tuesday = weekDaysPersonal.Tuesday + day.ExerciseInterval
					} else if weekday == 3 {
						weekDaysPersonal.Wednesday = weekDaysPersonal.Wednesday + day.ExerciseInterval
					} else if weekday == 4 {
						weekDaysPersonal.Thursday = weekDaysPersonal.Thursday + day.ExerciseInterval
					} else if weekday == 5 {
						weekDaysPersonal.Friday = weekDaysPersonal.Friday + day.ExerciseInterval
					} else if weekday == 6 {
						weekDaysPersonal.Saturday = weekDaysPersonal.Saturday + day.ExerciseInterval
					}
				}

				weekResultPersonal.UserWeekResults = userWeekResultPersonal
				userFound = true
				break

			}

		}

		if !userFound {
			context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create statistics for user."})
			context.Abort()
			return
		}

		weekResultsPersonal = append(weekResultsPersonal, weekResultPersonal)

	}

	wheelSpins := 0
	wheelsWon := 0

	debts, _, err := database.GetDebtInSeasonLostByUserID(seasonIDInt, userID)
	if err != nil {
		logger.Log.Info("Failed process wheel spins. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed process wheel spins."})
		context.Abort()
		return
	} else {
		wheelSpins = len(debts)
	}

	wins, _, err := database.GetDebtInSeasonWonByUserID(seasonIDInt, userID)
	if err != nil {
		logger.Log.Info("Failed process wheel spin wins. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed process wheel spin wins."})
		context.Abort()
		return
	} else {
		wheelsWon = len(wins)
	}

	type wheelStatistics struct {
		WheelSpins int `json:"wheel_spins"`
		WheelWon   int `json:"wheels_won"`
	}

	wheelStatisticsStruct := wheelStatistics{
		WheelSpins: wheelSpins,
		WheelWon:   wheelsWon,
	}

	// Return seasons
	context.JSON(http.StatusOK, gin.H{"leaderboard": weekResultsPersonal, "weekdays": weekDaysPersonal, "message": "Season weeks retrieved.", "wheel_statistics": wheelStatisticsStruct})
}

func APIGetCurrentSeasonActivities(context *gin.Context) {
	// Create user request
	var seasonID = context.Param("season_id")
	seasonIDParsed, err := uuid.Parse(seasonID)
	if err != nil {
		logger.Log.Info("Failed to parse season ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to parse season ID."})
		context.Abort()
		return
	}

	// Get current time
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

	// Verify user membership to group
	season, err := database.GetSeasonByID(seasonIDParsed)
	if err != nil {
		logger.Log.Info("Failed to check ongoing season. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to check ongoing season."})
		context.Abort()
		return
	} else if season == nil {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Season not found."})
		context.Abort()
		return
	}

	// Get user ID
	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to be user from header. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to be user from header."})
		context.Abort()
		return
	}

	// Verify goal exists within season
	goal, err := database.GetGoalFromUserWithinSeason(season.ID, userID)
	if err != nil {
		logger.Log.Info("Failed to verify goal status. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify goal status."})
		context.Abort()
		return
	} else if goal == nil {
		context.JSON(http.StatusInternalServerError, gin.H{"error": "You must be a part of the season to see the activities."})
		context.Abort()
		return
	}

	allExerciseDays, err := database.GetExerciseDaysForSharingUsersUsingDates(mondayStart, sundayEnd)
	if err != nil {
		logger.Log.Info("Failed to get exercise days from time frame. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to get exercise days from time frame."})
		context.Abort()
		return
	}

	filteredExerciseDays := []models.ExerciseDay{}
	validatedUsers := []uuid.UUID{}
	for _, exerciseDay := range allExerciseDays {
		if exerciseDay.UserID == nil {
			continue
		}

		foundInCache := false
		for _, validatedUserID := range validatedUsers {
			if validatedUserID == *exerciseDay.UserID {
				foundInCache = true
				break
			}
		}

		if foundInCache {
			filteredExerciseDays = append(filteredExerciseDays, exerciseDay)
			continue
		} else {
			// Verify goal exists within season
			goal, err := database.GetGoalFromUserWithinSeason(season.ID, *exerciseDay.UserID)
			if err != nil {
				logger.Log.Info("Failed to verify goal status for '" + exerciseDay.UserID.String() + "'. Error: " + err.Error())
				context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify goal status."})
				context.Abort()
				return
			}

			if goal != nil {
				filteredExerciseDays = append(filteredExerciseDays, exerciseDay)
				validatedUsers = append(validatedUsers, *exerciseDay.UserID)
				continue
			}
		}
	}

	// The viewer only decides which partner names show; an unreadable token names none.
	viewerID, _ := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	allActivities, err := buildActivitiesFromExerciseDays(filteredExerciseDays, viewerID)
	if err != nil {
		logger.Log.Info("Failed to build activities. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		context.Abort()
		return
	}

	// Return activities
	context.JSON(http.StatusOK, gin.H{"activities": allActivities})
}
