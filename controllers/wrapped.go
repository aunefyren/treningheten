package controllers

import (
	"net/http"
	"sort"
	"strconv"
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

// Wrapped: the year-in-review story. APIGetWrapped gathers the inputs and buildWrapped, which
// touches no database, turns them into the sections. A section is left nil when the data does
// not support it; the thresholds below decide that. See docs/wrapped.md.

const (
	// wrappedMinYear is the earliest year that can be asked for.
	wrappedMinYear = 2000
	// wrappedMinDurationShare is the share of workouts that must carry a duration before the
	// total time is shown; below it the total would undercount badly.
	wrappedMinDurationShare = 0.5
	// wrappedMinDistanceActivities is how many activities with a distance the distance slide needs.
	wrappedMinDistanceActivities = 3
	// wrappedMinStrengthSets is how many lifting sets the strength slide needs.
	wrappedMinStrengthSets = 10
	// wrappedComparisonMinWorkouts is how many workouts last year needs before the
	// comparison with it is shown.
	wrappedComparisonMinWorkouts = 10
	// wrappedMixTop caps the activity types listed on the mix slide.
	wrappedMixTop = 5
	// wrappedRecordsTop caps the records listed on the records slide.
	wrappedRecordsTop = 3
	// wrappedMinTimedWorkouts is how many workouts with a start time the earliest/latest
	// workout facts need.
	wrappedMinTimedWorkouts = 5
	// wrappedWeekdayPersonMinWorkouts and wrappedWeekdayPersonMinShare decide when one
	// weekday stands out enough to call the user a "Monday person".
	wrappedWeekdayPersonMinWorkouts = 10
	wrappedWeekdayPersonMinShare    = 30
	// wrappedMaxFunFacts caps the fun facts.
	wrappedMaxFunFacts = 4
	// wrappedGroupMinUsers is how many active users the group slide needs, so the
	// comparison stays anonymous.
	wrappedGroupMinUsers = 3
	// wrappedTwinMinSharedDays is how many shared workout days make a training twin.
	wrappedTwinMinSharedDays = 3
)

// wrappedSeasonWeek is the user's result for one week of a season.
type wrappedSeasonWeek struct {
	date   time.Time
	result models.UserWeekResults
}

// wrappedSeasonInput is one season the user had a goal in, with their weeks and the wheel
// spins they lost (had to take) and won.
type wrappedSeasonInput struct {
	name  string
	weeks []wrappedSeasonWeek
	lost  []models.Debt
	won   []models.Debt
}

// wrappedInputs is everything buildWrapped reads. The workout rows cover all time, so the
// previous year and "first time this year" can be read from them.
type wrappedInputs struct {
	userID       uuid.UUID
	sessions     []models.StatisticsSessionRow
	activities   []models.StatisticsActivityRow
	sets         []models.StatisticsSetRow
	efforts      []models.BestEffortRow
	seasons      []wrappedSeasonInput
	delegations  []models.AchievementDelegation
	achievements map[uuid.UUID]models.Achievement
	// playback is nil when media is disabled.
	playback []models.MediaPlaybackObject
	// workoutDays are every enabled user's workout days in the year.
	workoutDays []models.UserWorkoutDay
	lookupUser  func(uuid.UUID) (models.PublicUser, bool)
}

// wrappedYearBounds are midnight on January 1 and December 31 of the year, in the server zone.
func wrappedYearBounds(year int) (time.Time, time.Time) {
	return time.Date(year, 1, 1, 0, 0, 0, 0, time.Local), time.Date(year, 12, 31, 0, 0, 0, 0, time.Local)
}

// buildWrapped assembles the year in review for one user.
func buildWrapped(year int, now time.Time, in wrappedInputs) models.WrappedYear {
	start, end := wrappedYearBounds(year)
	today := localDay(now)
	wrapped := models.WrappedYear{
		Year:           year,
		Start:          start,
		End:            end,
		SoFar:          year == today.Year(),
		AvailableYears: wrappedAvailableYears(in.sessions),
		Totals:         models.WrappedTotals{Distances: []models.UnitAmount{}},
		FunFacts:       []models.WrappedFunFact{},
	}

	yearSessions := []models.StatisticsSessionRow{}
	for _, session := range in.sessions {
		if inDays(session.Date, start, end) {
			yearSessions = append(yearSessions, session)
		}
	}
	if len(yearSessions) == 0 {
		wrapped.Empty = true
		return wrapped
	}
	yearActivities := []models.StatisticsActivityRow{}
	for _, row := range in.activities {
		if inDays(row.Date, start, end) {
			yearActivities = append(yearActivities, row)
		}
	}
	actionNames := map[uuid.UUID]string{}
	for _, row := range in.activities {
		if row.ActionID != nil {
			actionNames[*row.ActionID] = row.ActionName
		}
	}

	// The story is told from the workouts the user counts toward their goal; the rest are
	// "on the side" (docs/wrapped.md#what-counts). Records, effort, seasons, achievements
	// and the soundtrack still read every workout.
	counted := wrappedSplitCounted(in)
	countedYear, sideYear := splitSessionsByCounted(yearSessions)
	countedYearActivities, sideYearActivities := counted.splitActivities(yearActivities)

	wrapped.Totals = wrappedTotals(counted.sessions, counted.activities, start, end)
	wrapped.DataQuality.HasDurations = wrapped.Totals.DurationSeconds != nil
	wrapped.DataQuality.HasDistance = len(wrapped.Totals.Distances) > 0
	wrapped.Side = wrappedSide(sideYear, sideYearActivities)

	// Compare with the same span of last year: the whole year, or up to today's date while
	// this year is still running.
	previousEnd := end.AddDate(-1, 0, 0)
	if wrapped.SoFar {
		previousEnd = today.AddDate(-1, 0, 0)
	}
	if previous := wrappedTotals(counted.sessions, counted.activities, start.AddDate(-1, 0, 0), previousEnd); previous.Workouts >= wrappedComparisonMinWorkouts {
		if wrapped.Totals.DurationSeconds == nil {
			previous.DurationSeconds = nil
		}
		wrapped.Previous = &previous
	}

	wrapped.Calendar = wrappedCalendar(year, countedYear, sideYear)

	hadEarlierWorkouts := false
	for _, session := range counted.sessions {
		if localDay(session.Date).Before(start) {
			hadEarlierWorkouts = true
			break
		}
	}
	wrapped.Mix = wrappedMix(countedYearActivities, counted.activities, start, end, hadEarlierWorkouts)
	wrapped.Distance = wrappedDistance(countedYearActivities)

	sets := []models.StatisticsSetRow{}
	for _, set := range counted.sets {
		if set.Type == "lifting" && inDays(set.Date, start, end) {
			sets = append(sets, set)
		}
	}
	wrapped.DataQuality.HasSets = len(sets) > 0
	wrapped.Strength = wrappedStrength(sets, actionNames)

	wrapped.Records = wrappedRecords(collectRecordSeries(in.activities, in.sets, in.efforts), in.activities, start, end)

	wrapped.Effort, wrapped.DataQuality.HasHeartrate = wrappedEffort(yearActivities)
	wrapped.Seasons = wrappedSeasons(in.seasons, start, end, today)
	wrapped.Achievements = wrappedAchievements(in.delegations, in.achievements, start, end)

	wrapped.Soundtrack = computeActionMediaStatistics(in.playback)
	wrapped.DataQuality.HasMedia = wrapped.Soundtrack != nil

	wrapped.FunFacts = wrappedFunFacts(year, countedYear)
	wrapped.Group = wrappedGroup(in.userID, in.workoutDays, in.lookupUser)

	return wrapped
}

// wrappedCounted holds the user's rows (all time) from workouts that count toward the goal.
// sideExercises names the workouts that don't, so the year's rows can be split the same way.
type wrappedCounted struct {
	sessions      []models.StatisticsSessionRow
	activities    []models.StatisticsActivityRow
	sets          []models.StatisticsSetRow
	sideExercises map[uuid.UUID]bool
}

// wrappedSplitCounted drops the sessions, activities and sets of workouts that don't count
// toward the goal. Only a known non-counting workout is dropped: a row whose workout isn't
// among the sessions counts, as unknown types do at import. Sets carry no workout ID, so they
// follow their activity.
func wrappedSplitCounted(in wrappedInputs) wrappedCounted {
	counted := wrappedCounted{
		sessions:      []models.StatisticsSessionRow{},
		activities:    []models.StatisticsActivityRow{},
		sets:          []models.StatisticsSetRow{},
		sideExercises: map[uuid.UUID]bool{},
	}
	for _, session := range in.sessions {
		if session.CountsTowardGoal {
			counted.sessions = append(counted.sessions, session)
		} else {
			counted.sideExercises[session.ExerciseID] = true
		}
	}
	sideOperations := map[uuid.UUID]bool{}
	for _, row := range in.activities {
		if counted.sideExercises[row.ExerciseID] {
			sideOperations[row.OperationID] = true
		} else {
			counted.activities = append(counted.activities, row)
		}
	}
	for _, set := range in.sets {
		if !sideOperations[set.OperationID] {
			counted.sets = append(counted.sets, set)
		}
	}
	return counted
}

// splitActivities splits activity rows into those of goal-counting workouts and the rest.
func (counted wrappedCounted) splitActivities(rows []models.StatisticsActivityRow) ([]models.StatisticsActivityRow, []models.StatisticsActivityRow) {
	in, out := []models.StatisticsActivityRow{}, []models.StatisticsActivityRow{}
	for _, row := range rows {
		if counted.sideExercises[row.ExerciseID] {
			out = append(out, row)
		} else {
			in = append(in, row)
		}
	}
	return in, out
}

// splitSessionsByCounted splits sessions into goal-counting ones and the rest.
func splitSessionsByCounted(sessions []models.StatisticsSessionRow) ([]models.StatisticsSessionRow, []models.StatisticsSessionRow) {
	in, out := []models.StatisticsSessionRow{}, []models.StatisticsSessionRow{}
	for _, session := range sessions {
		if session.CountsTowardGoal {
			in = append(in, session)
		} else {
			out = append(out, session)
		}
	}
	return in, out
}

// wrappedSide sums the year's workouts that don't count toward the goal: one line on the
// numbers slide, so they aren't lost. Nil when there are none.
func wrappedSide(sessions []models.StatisticsSessionRow, activities []models.StatisticsActivityRow) *models.WrappedSide {
	if len(sessions) == 0 {
		return nil
	}
	side := &models.WrappedSide{Workouts: len(sessions)}
	var seconds models.Seconds
	timed := 0
	for _, session := range sessions {
		seconds += session.DurationSeconds
		if session.DurationSeconds > 0 {
			timed++
		}
	}
	if float64(timed)/float64(len(sessions)) >= wrappedMinDurationShare {
		side.DurationSeconds = &seconds
	}

	types := map[uuid.UUID]*models.WrappedSideType{}
	for _, row := range activities {
		if row.ActionID == nil {
			continue
		}
		item := types[*row.ActionID]
		if item == nil {
			item = &models.WrappedSideType{ActionID: *row.ActionID, Name: row.ActionName}
			types[*row.ActionID] = item
		}
		item.Activities++
		item.DurationSeconds += activityDurationSeconds(row)
	}
	for _, item := range types {
		top := side.Top
		if top == nil || item.DurationSeconds > top.DurationSeconds ||
			(item.DurationSeconds == top.DurationSeconds && (item.Activities > top.Activities ||
				(item.Activities == top.Activities && item.Name < top.Name))) {
			side.Top = item
		}
	}
	if len(types) > 0 {
		side.OtherTypes = len(types) - 1
	}
	return side
}

// wrappedAvailableYears lists the years with workouts, newest first.
func wrappedAvailableYears(sessions []models.StatisticsSessionRow) []int {
	seen := map[int]bool{}
	years := []int{}
	for _, session := range sessions {
		if year := localDay(session.Date).Year(); !seen[year] {
			seen[year] = true
			years = append(years, year)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(years)))
	return years
}

// wrappedTotals sums the workouts and distances between two days. The duration is left out
// when too few workouts carry one.
func wrappedTotals(sessions []models.StatisticsSessionRow, activities []models.StatisticsActivityRow, start time.Time, end time.Time) models.WrappedTotals {
	overview := overviewTotals(sessions, activities, start, end)
	totals := models.WrappedTotals{Workouts: overview.Workouts, ActiveDays: overview.ActiveDays, Distances: overview.Distances}
	timed := 0
	for _, session := range sessions {
		if session.DurationSeconds > 0 && inDays(session.Date, start, end) {
			timed++
		}
	}
	if totals.Workouts > 0 && float64(timed)/float64(totals.Workouts) >= wrappedMinDurationShare {
		seconds := overview.DurationSeconds
		totals.DurationSeconds = &seconds
	}
	return totals
}

// wrappedCalendar lays the year's goal-counting workouts out by day and finds the standout
// month, weekday and the longest runs of active days and weeks. The other workouts are only
// counted per day (SideDays), so the page can draw those days apart.
func wrappedCalendar(year int, sessions []models.StatisticsSessionRow, side []models.StatisticsSessionRow) *models.WrappedCalendar {
	_, end := wrappedYearBounds(year)
	calendar := &models.WrappedCalendar{Days: make([]int, end.YearDay()), SideDays: make([]int, end.YearDay())}
	months := [13]int{}
	weekdays := [7]int{}
	activeDays := map[time.Time]bool{}
	activeWeeks := map[time.Time]bool{}
	for _, session := range sessions {
		day := localDay(session.Date)
		calendar.Days[day.YearDay()-1]++
		months[day.Month()]++
		weekdays[day.Weekday()]++
		activeDays[day] = true
		activeWeeks[localWeekStart(day)] = true
	}
	for _, session := range side {
		calendar.SideDays[localDay(session.Date).YearDay()-1]++
	}
	for month := 1; month <= 12; month++ {
		if months[month] > calendar.BusiestMonthCount {
			calendar.BusiestMonth, calendar.BusiestMonthCount = month, months[month]
		}
	}
	// Ties go to the earlier weekday, Monday first.
	for _, weekday := range []int{1, 2, 3, 4, 5, 6, 0} {
		if weekdays[weekday] > calendar.FavouriteCount {
			calendar.FavouriteWeekday, calendar.FavouriteCount = weekday, weekdays[weekday]
		}
	}
	calendar.LongestDayStreak = longestRun(sortedTimes(activeDays), 1)
	calendar.LongestWeekStreak = longestRun(sortedTimes(activeWeeks), 7)
	return calendar
}

func sortedTimes(set map[time.Time]bool) []time.Time {
	times := make([]time.Time, 0, len(set))
	for t := range set {
		times = append(times, t)
	}
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
	return times
}

// wrappedMix ranks the year's activity types. The newest activity is only named for users who
// trained before the year, since for a new user every activity is new.
func wrappedMix(activities []models.StatisticsActivityRow, history []models.StatisticsActivityRow, start time.Time, end time.Time, hadEarlierWorkouts bool) *models.WrappedMix {
	items := map[uuid.UUID]*models.StatisticsMixItem{}
	for _, row := range activities {
		if row.ActionID == nil {
			continue
		}
		item := items[*row.ActionID]
		if item == nil {
			item = &models.StatisticsMixItem{ActionID: *row.ActionID, Name: row.ActionName}
			items[*row.ActionID] = item
		}
		item.Activities++
		item.DurationSeconds += activityDurationSeconds(row)
	}
	if len(items) == 0 {
		return nil
	}
	mix := &models.WrappedMix{Top: []models.StatisticsMixItem{}, Distinct: len(items)}
	for _, item := range items {
		mix.Top = append(mix.Top, *item)
	}
	sort.Slice(mix.Top, func(i, j int) bool {
		if mix.Top[i].DurationSeconds != mix.Top[j].DurationSeconds {
			return mix.Top[i].DurationSeconds > mix.Top[j].DurationSeconds
		}
		if mix.Top[i].Activities != mix.Top[j].Activities {
			return mix.Top[i].Activities > mix.Top[j].Activities
		}
		return mix.Top[i].Name < mix.Top[j].Name
	})
	if len(mix.Top) > wrappedMixTop {
		mix.Top = mix.Top[:wrappedMixTop]
	}

	if hadEarlierWorkouts {
		first := map[uuid.UUID]models.StatisticsActivityRow{}
		for _, row := range history {
			if row.ActionID == nil {
				continue
			}
			if seen, found := first[*row.ActionID]; !found || localDay(row.Date).Before(localDay(seen.Date)) {
				first[*row.ActionID] = row
			}
		}
		for id, row := range first {
			if !inDays(row.Date, start, end) {
				continue
			}
			day := localDay(row.Date)
			current := mix.NewActivity
			if current == nil || day.After(current.FirstDate) || (day.Equal(current.FirstDate) && row.ActionName < current.Name) {
				mix.NewActivity = &models.WrappedNewActivity{ActionID: id, Name: row.ActionName, FirstDate: day}
			}
		}
	}
	return mix
}

// wrappedDistance totals the distances per unit and finds the longest activity.
func wrappedDistance(activities []models.StatisticsActivityRow) *models.WrappedDistance {
	distance := &models.WrappedDistance{Totals: []models.UnitAmount{}}
	count := 0
	bestMeters := 0.0
	for _, row := range activities {
		if row.Distance <= 0 {
			continue
		}
		count++
		distance.Totals = addUnitAmount(distance.Totals, row.DistanceUnit, row.Distance)
		if meters := distanceMeters(row.Distance, row.DistanceUnit); meters > bestMeters {
			bestMeters = meters
			distance.Longest = &models.WrappedBest{Value: round2(row.Distance), Unit: row.DistanceUnit, ActionName: row.ActionName, Date: localDay(row.Date), ExerciseDayID: row.ExerciseDayID}
		}
	}
	if count < wrappedMinDistanceActivities {
		return nil
	}
	distance.Totals = roundUnitAmounts(distance.Totals)
	return distance
}

// wrappedStrength sums the year's lifting sets: volume per weight unit, reps and the heaviest set.
func wrappedStrength(sets []models.StatisticsSetRow, actionNames map[uuid.UUID]string) *models.WrappedStrength {
	if len(sets) < wrappedMinStrengthSets {
		return nil
	}
	strength := &models.WrappedStrength{Volume: []models.UnitAmount{}, Sets: len(sets)}
	bestScore := 0.0
	for _, set := range sets {
		strength.Repetitions += set.Repetitions
		strength.Volume = addUnitAmount(strength.Volume, set.WeightUnit, set.Weight*set.Repetitions)
		if set.Weight <= 0 {
			continue
		}
		// More reps break a tie, as for the heaviest-set record.
		if score := weightKg(set.Weight, set.WeightUnit) + set.Repetitions/1000; score > bestScore {
			bestScore = score
			reps := set.Repetitions
			strength.Heaviest = &models.WrappedBest{Value: set.Weight, Unit: set.WeightUnit, Reps: &reps, ActionName: actionNames[set.ActionID], Date: localDay(set.Date), ExerciseDayID: set.ExerciseDayID}
		}
	}
	strength.Volume = roundUnitAmounts(strength.Volume)
	return strength
}

// wrappedRecords finds the records broken during the year. For each record key, the history up
// to the end of the year is replayed; if its latest improvement falls in the year, that is the
// year's record. A first attempt beats nothing and is not counted as a record.
func wrappedRecords(series map[uuid.UUID]map[string]*recordSeries, activities []models.StatisticsActivityRow, start time.Time, end time.Time) *models.WrappedRecords {
	names := map[uuid.UUID]string{}
	sports := map[uuid.UUID]string{}
	for _, row := range activities {
		if row.ActionID != nil {
			names[*row.ActionID] = row.ActionName
			sports[*row.ActionID] = row.StravaName
		}
	}

	records := []models.WrappedRecord{}
	for actionID, byKey := range series {
		for _, s := range byKey {
			upToYear := []recordCandidate{}
			for _, candidate := range s.candidates {
				if !localDay(candidate.entry.SetAt).After(end) {
					upToYear = append(upToYear, candidate)
				}
			}
			progression := recordProgression(upToYear)
			if len(progression) < 2 {
				continue
			}
			best := progression[len(progression)-1]
			if !inDays(best.entry.SetAt, start, end) {
				continue
			}
			improvements := 0
			for i := len(progression) - 1; i > 0 && inDays(progression[i].entry.SetAt, start, end); i-- {
				improvements++
			}
			previous := progression[len(progression)-2].entry
			allTime := recordProgression(s.candidates)
			top := allTime[len(allTime)-1].entry
			records = append(records, models.WrappedRecord{
				ActionID:      actionID,
				ActionName:    names[actionID],
				Key:           s.key,
				Label:         s.label,
				Kind:          s.kind,
				Sport:         sports[actionID],
				Current:       best.entry,
				Previous:      &previous,
				Improvements:  improvements,
				AllTimeRecord: top.OperationID == best.entry.OperationID && top.Value == best.entry.Value,
			})
		}
	}
	if len(records) == 0 {
		return nil
	}

	sort.Slice(records, func(i, j int) bool {
		a, b := records[i], records[j]
		if a.AllTimeRecord != b.AllTimeRecord {
			return a.AllTimeRecord
		}
		if a.Improvements != b.Improvements {
			return a.Improvements > b.Improvements
		}
		if a.ActionName != b.ActionName {
			return a.ActionName < b.ActionName
		}
		return recordKeyRank(a.Key) < recordKeyRank(b.Key)
	})
	result := &models.WrappedRecords{Count: len(records)}
	for _, record := range records {
		if record.AllTimeRecord {
			result.AllTimeCount++
		}
	}
	if len(records) > wrappedRecordsTop {
		records = records[:wrappedRecordsTop]
	}
	result.Top = records
	return result
}

// wrappedEffort reads the heart-rate and elevation rollups. It also reports whether any
// activity had heart rate.
func wrappedEffort(activities []models.StatisticsActivityRow) (*models.WrappedEffort, bool) {
	effort := &models.WrappedEffort{}
	hasHeartrate := false
	elevation := 0.0
	for _, row := range activities {
		if row.AvgHeartrate != nil || row.MaxHeartrate != nil {
			hasHeartrate = true
		}
		if row.MaxHeartrate != nil && *row.MaxHeartrate > 0 && (effort.MaxHeartrate == nil || float64(*row.MaxHeartrate) > effort.MaxHeartrate.Value) {
			effort.MaxHeartrate = &models.WrappedBest{Value: float64(*row.MaxHeartrate), Unit: "bpm", ActionName: row.ActionName, Date: localDay(row.Date), ExerciseDayID: row.ExerciseDayID}
		}
		if row.ElevationGainM != nil && *row.ElevationGainM > 0 {
			elevation += *row.ElevationGainM
		}
		seconds := activityDurationSeconds(row)
		if row.AvgHeartrate != nil && *row.AvgHeartrate > 0 && seconds > 0 {
			beats := int64(*row.AvgHeartrate) * int64(seconds) / 60
			if effort.Hardest == nil || beats > effort.Hardest.Heartbeats {
				effort.Hardest = &models.WrappedHardest{ActionName: row.ActionName, Date: localDay(row.Date), ExerciseDayID: row.ExerciseDayID,
					DurationSeconds: seconds, AvgHeartrate: *row.AvgHeartrate, Heartbeats: beats}
			}
		}
	}
	if elevation > 0 {
		rounded := round1(elevation)
		effort.ElevationGainM = &rounded
	}
	if effort.MaxHeartrate == nil && effort.ElevationGainM == nil {
		return nil, hasHeartrate
	}
	return effort, hasHeartrate
}

// wrappedSeasons sums the season weeks that start in the year. Only finished weeks are judged
// (the running week counts once its goal is met); weeks before the user joined are skipped,
// and a sick-leave week is counted on its own and freezes the streak, as on the leaderboard.
func wrappedSeasons(seasons []wrappedSeasonInput, start time.Time, end time.Time, today time.Time) *models.WrappedSeasons {
	chapter := &models.WrappedSeasons{Seasons: []string{}}
	for _, season := range seasons {
		weeks := append([]wrappedSeasonWeek(nil), season.weeks...)
		sort.Slice(weeks, func(i, j int) bool { return weeks[i].date.Before(weeks[j].date) })
		played := false
		run := 0
		for _, week := range weeks {
			result := week.result
			weekStart := localDay(week.date)
			if !inDays(weekStart, start, end) {
				continue
			}
			finished := !weekStart.AddDate(0, 0, 7).After(today)
			if !result.FullWeekParticipation && !result.GoalMet() {
				continue
			}
			if result.SickLeave {
				played = true
				chapter.SickLeaveWeeks++
				continue
			}
			if !finished && !result.GoalMet() {
				continue
			}
			played = true
			chapter.WeeksJudged++
			if result.GoalMet() {
				chapter.WeeksMet++
				run++
				if run > chapter.BestStreak {
					chapter.BestStreak = run
				}
			} else {
				run = 0
			}
		}
		for _, debt := range season.lost {
			if inDays(debt.Date, start, end) {
				played = true
				chapter.SpinsLost++
			}
		}
		for _, debt := range season.won {
			if inDays(debt.Date, start, end) {
				played = true
				chapter.SpinsWon++
			}
		}
		if played {
			chapter.Seasons = append(chapter.Seasons, season.name)
		}
	}
	if len(chapter.Seasons) == 0 {
		return nil
	}
	if chapter.WeeksJudged > 0 {
		chapter.PercentMet = int(float64(chapter.WeeksMet)*100/float64(chapter.WeeksJudged) + 0.5)
	}
	return chapter
}

// wrappedAchievements lists each achievement given during the year once, with how many times
// it was given: the most given first, then the earliest first.
func wrappedAchievements(delegations []models.AchievementDelegation, achievements map[uuid.UUID]models.Achievement, start time.Time, end time.Time) *models.WrappedAchievements {
	items := []models.WrappedAchievement{}
	index := map[uuid.UUID]int{}
	count := 0
	for _, delegation := range delegations {
		achievement, found := achievements[delegation.AchievementID]
		if !found || !inDays(delegation.GivenAt, start, end) {
			continue
		}
		count++
		if i, seen := index[achievement.ID]; seen {
			items[i].Times++
			if delegation.GivenAt.Before(items[i].GivenAt) {
				items[i].GivenAt = delegation.GivenAt
			}
			continue
		}
		index[achievement.ID] = len(items)
		items = append(items, models.WrappedAchievement{ID: achievement.ID, Name: achievement.Name, Category: achievement.Category,
			CategoryColor: achievement.CategoryColor, Times: 1, GivenAt: delegation.GivenAt})
	}
	if len(items) == 0 {
		return nil
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Times != items[j].Times {
			return items[i].Times > items[j].Times
		}
		return items[i].GivenAt.Before(items[j].GivenAt)
	})
	return &models.WrappedAchievements{Count: count, Unique: len(items), Items: items}
}

// wrappedFunFacts picks up to wrappedMaxFunFacts facts that apply, in a fixed order of how
// surprising they are. The busiest week always applies, so there is at least one.
func wrappedFunFacts(year int, sessions []models.StatisticsSessionRow) []models.WrappedFunFact {
	facts := []models.WrappedFunFact{}
	add := func(fact models.WrappedFunFact) {
		if len(facts) < wrappedMaxFunFacts {
			facts = append(facts, fact)
		}
	}
	onDay := func(month time.Month, day int) *time.Time {
		date := time.Date(year, month, day, 0, 0, 0, 0, time.Local)
		for _, session := range sessions {
			if localDay(session.Date).Equal(date) {
				return &date
			}
		}
		return nil
	}

	if date := onDay(time.January, 1); date != nil {
		add(models.WrappedFunFact{Key: "new_years_day", Date: date})
	}
	if date := onDay(time.December, 24); date != nil {
		add(models.WrappedFunFact{Key: "christmas_eve", Date: date})
	}

	// Start times. A time of exactly midnight (in UTC, local time or its own offset) is a
	// date without a time, not a night workout: see isDateOnly.
	var earliest, latest *models.WrappedFunFact
	timed := 0
	for _, session := range sessions {
		if session.Time == nil || isDateOnly(*session.Time) {
			continue
		}
		clock := session.Time.In(time.Local)
		minutes := clock.Hour()*60 + clock.Minute()
		timed++
		day := localDay(session.Date)
		if earliest == nil || float64(minutes) < earliest.Value {
			earliest = &models.WrappedFunFact{Key: "earliest_workout", Value: float64(minutes), Date: &day}
		}
		if latest == nil || float64(minutes) > latest.Value {
			latest = &models.WrappedFunFact{Key: "latest_workout", Value: float64(minutes), Date: &day}
		}
	}
	if timed >= wrappedMinTimedWorkouts {
		add(*earliest)
		if latest.Value != earliest.Value {
			add(*latest)
		}
	}

	weekdays := [7]int{}
	for _, session := range sessions {
		weekdays[localDay(session.Date).Weekday()]++
	}
	if len(sessions) >= wrappedWeekdayPersonMinWorkouts {
		favourite := 1
		for _, weekday := range []int{1, 2, 3, 4, 5, 6, 0} {
			if weekdays[weekday] > weekdays[favourite] {
				favourite = weekday
			}
		}
		if share := weekdays[favourite] * 100 / len(sessions); share >= wrappedWeekdayPersonMinShare {
			add(models.WrappedFunFact{Key: "weekday_person", Value: float64(favourite), Share: &share})
		}
	}

	var longest *models.StatisticsSessionRow
	for i := range sessions {
		if sessions[i].DurationSeconds > 0 && (longest == nil || sessions[i].DurationSeconds > longest.DurationSeconds) {
			longest = &sessions[i]
		}
	}
	if longest != nil {
		day := localDay(longest.Date)
		add(models.WrappedFunFact{Key: "longest_workout", Value: float64(longest.DurationSeconds), Date: &day})
	}

	weeks := map[time.Time]int{}
	for _, session := range sessions {
		weeks[localWeekStart(session.Date)]++
	}
	var busiest time.Time
	for week, count := range weeks {
		if count > weeks[busiest] || (count == weeks[busiest] && week.Before(busiest)) {
			busiest = week
		}
	}
	if len(weeks) > 0 {
		add(models.WrappedFunFact{Key: "busiest_week", Value: float64(weeks[busiest]), Date: &busiest})
	}

	return facts
}

// wrappedGroup compares the user with every enabled user who worked out in the year: the
// share of the others with fewer workouts, and the user they most often shared a workout day
// with. Ties for the twin go to the lowest user ID, so the answer is stable.
func wrappedGroup(userID uuid.UUID, days []models.UserWorkoutDay, lookupUser func(uuid.UUID) (models.PublicUser, bool)) *models.WrappedGroup {
	workouts := map[uuid.UUID]int{}
	activeDays := map[uuid.UUID]map[time.Time]bool{}
	for _, day := range days {
		if day.Workouts <= 0 {
			continue
		}
		workouts[day.UserID] += day.Workouts
		if activeDays[day.UserID] == nil {
			activeDays[day.UserID] = map[time.Time]bool{}
		}
		activeDays[day.UserID][localDay(day.Date)] = true
	}
	mine, active := workouts[userID]
	if !active || len(workouts) < wrappedGroupMinUsers {
		return nil
	}

	group := &models.WrappedGroup{ActiveUsers: len(workouts)}
	below := 0
	for id, count := range workouts {
		if id != userID && count < mine {
			below++
		}
	}
	group.Percentile = below * 100 / (len(workouts) - 1)

	var twinID uuid.UUID
	twinDays := 0
	for id, dates := range activeDays {
		if id == userID {
			continue
		}
		shared := 0
		for date := range dates {
			if activeDays[userID][date] {
				shared++
			}
		}
		if shared > twinDays || (shared == twinDays && shared > 0 && strings.Compare(id.String(), twinID.String()) < 0) {
			twinID, twinDays = id, shared
		}
	}
	if twinDays >= wrappedTwinMinSharedDays && lookupUser != nil {
		if user, found := lookupUser(twinID); found {
			group.Twin = &models.WrappedTwin{User: user, SharedDays: twinDays}
		}
	}
	return group
}

// ── Handler ──────────────────────────────────────────────────────────────────

// wrappedYearFromQuery reads ?year=, defaulting to the current year. It must be between
// wrappedMinYear and the current year.
func wrappedYearFromQuery(context *gin.Context, now time.Time) (int, bool) {
	value := strings.TrimSpace(context.Query("year"))
	if value == "" {
		return now.Year(), true
	}
	year, err := strconv.Atoi(value)
	if err != nil || year < wrappedMinYear || year > now.Year() {
		return 0, false
	}
	return year, true
}

// loadWrappedSeasons reads the user's season weeks for every season overlapping the year.
func loadWrappedSeasons(userID uuid.UUID, start time.Time, end time.Time, now time.Time) ([]wrappedSeasonInput, error) {
	goals, err := database.GetGoalsForUserUsingUserID(userID)
	if err != nil {
		return nil, err
	}
	inputs := []wrappedSeasonInput{}
	for _, goal := range goals {
		season, err := database.GetSeasonByID(goal.SeasonID)
		if err != nil {
			return nil, err
		} else if season == nil {
			continue
		}
		if localDay(season.Start).After(end) || localDay(season.End).Before(start) || season.Start.After(now) {
			continue
		}
		seasonObject, err := ConvertSeasonToSeasonObject(*season)
		if err != nil {
			return nil, err
		}
		results, err := RetrieveWeekResultsFromSeasonWithinTimeframe(season.Start, now, seasonObject)
		if err != nil {
			return nil, err
		}
		input := wrappedSeasonInput{name: season.Name, weeks: []wrappedSeasonWeek{}}
		for _, week := range results {
			for _, result := range week.UserWeekResults {
				if result.GoalID == goal.ID {
					input.weeks = append(input.weeks, wrappedSeasonWeek{date: week.WeekDate, result: result})
				}
			}
		}
		if input.lost, _, err = database.GetDebtInSeasonLostByUserID(season.ID, userID); err != nil {
			return nil, err
		}
		if input.won, _, err = database.GetDebtInSeasonWonByUserID(season.ID, userID); err != nil {
			return nil, err
		}
		inputs = append(inputs, input)
	}
	return inputs, nil
}

// loadWrappedInputs reads everything buildWrapped needs for the user and year.
func loadWrappedInputs(userID uuid.UUID, year int, now time.Time) (wrappedInputs, error) {
	start, end := wrappedYearBounds(year)
	in := wrappedInputs{userID: userID, achievements: map[uuid.UUID]models.Achievement{}}
	var err error
	if in.sessions, err = database.GetStatisticsSessionRows(userID, database.StatisticsFilter{}); err != nil {
		return in, err
	}
	if in.activities, err = database.GetStatisticsActivityRows(userID, database.StatisticsFilter{}); err != nil {
		return in, err
	}
	if in.sets, err = database.GetStatisticsSetRows(userID, database.StatisticsFilter{}); err != nil {
		return in, err
	}
	if in.efforts, err = database.GetBestEffortRowsForUser(userID); err != nil {
		return in, err
	}
	if in.seasons, err = loadWrappedSeasons(userID, start, end, now); err != nil {
		return in, err
	}
	if in.delegations, _, err = database.GetDelegatedAchievementsByUserID(userID); err != nil {
		return in, err
	}
	achievements, err := database.GetAllEnabledAchievements()
	if err != nil {
		return in, err
	}
	for _, achievement := range achievements {
		in.achievements[achievement.ID] = achievement
	}
	if files.ConfigFile.Media.Enabled {
		playback, err := database.GetMediaPlaybackForUserBetweenDates(userID, start, end)
		if err != nil {
			return in, err
		}
		in.playback = ConvertMediaPlaybackToObjects(playback)
	}
	if in.workoutDays, err = database.GetWorkoutDaysForAllUsersBetweenDates(start, end); err != nil {
		return in, err
	}
	in.lookupUser = func(id uuid.UUID) (models.PublicUser, bool) {
		user, err := database.GetUserInformation(id)
		if err != nil {
			logger.Log.Warn("Failed to get training twin for Wrapped. Leaving it out. Error: " + err.Error())
			return models.PublicUser{}, false
		}
		return user, true
	}
	return in, nil
}

// APIGetWrapped returns the caller's year in review for ?year= (the current year when omitted).
func APIGetWrapped(context *gin.Context) {
	if !requireWrappedEnabled(context) {
		return
	}

	userID, err := middlewares.GetAuthUsername(context.GetHeader("Authorization"))
	if err != nil {
		logger.Log.Info("Failed to verify user ID. Error: " + err.Error())
		context.JSON(http.StatusBadRequest, gin.H{"error": "Failed to verify user ID."})
		context.Abort()
		return
	}

	now := time.Now()
	year, ok := wrappedYearFromQuery(context, now)
	if !ok {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid year. Use a year from " + strconv.Itoa(wrappedMinYear) + " up to this year."})
		context.Abort()
		return
	}

	in, err := loadWrappedInputs(userID, year, now)
	if err != nil {
		logger.Log.Info("Failed to load year in review. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load year in review."})
		context.Abort()
		return
	}

	context.JSON(http.StatusOK, gin.H{"wrapped": buildWrapped(year, now, in), "message": "Year in review retrieved."})
}
