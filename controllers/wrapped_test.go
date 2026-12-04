package controllers

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/files"
	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
	"gorm.io/gorm/clause"
)

// ── Builders ─────────────────────────────────────────────────────────────────

func wDay(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.Local)
}

func wSession(date time.Time, seconds models.Seconds) models.StatisticsSessionRow {
	return models.StatisticsSessionRow{ExerciseID: uuid.New(), Date: date, CountsTowardGoal: true, DurationSeconds: seconds}
}

func wTimedSession(date time.Time, hour int, minute int) models.StatisticsSessionRow {
	session := wSession(date, 0)
	clock := time.Date(date.Year(), date.Month(), date.Day(), hour, minute, 0, 0, time.Local)
	session.Time = &clock
	return session
}

func wActivity(date time.Time, actionID uuid.UUID, name string, distance float64, unit string, seconds models.Seconds) models.StatisticsActivityRow {
	id := actionID
	return models.StatisticsActivityRow{OperationID: uuid.New(), ExerciseID: uuid.New(), ExerciseDayID: uuid.New(), Date: date,
		ActionID: &id, ActionName: name, Type: "moving", Distance: distance, DistanceUnit: unit, SetSeconds: seconds}
}

func wSet(date time.Time, actionID uuid.UUID, reps float64, weight float64) models.StatisticsSetRow {
	return models.StatisticsSetRow{OperationID: uuid.New(), ExerciseDayID: uuid.New(), Date: date, ActionID: actionID, Type: "lifting", WeightUnit: "kg", Repetitions: reps, Weight: weight}
}

// tickedDays is a user who only ticks days on the front page: workouts with no activities,
// no durations and no start times.
func tickedDays(year int, count int) []models.StatisticsSessionRow {
	sessions := []models.StatisticsSessionRow{}
	for i := 0; i < count; i++ {
		sessions = append(sessions, wSession(wDay(year, 3, 2).AddDate(0, 0, i*3), 0))
	}
	return sessions
}

// ── buildWrapped, per kind of user ───────────────────────────────────────────

func TestBuildWrappedEmptyYear(t *testing.T) {
	now := wDay(2026, 12, 3)
	wrapped := buildWrapped(2025, now, wrappedInputs{sessions: tickedDays(2024, 3)})

	if !wrapped.Empty || wrapped.Totals.Workouts != 0 {
		t.Errorf("empty = %v, workouts = %d; want an empty year", wrapped.Empty, wrapped.Totals.Workouts)
	}
	if len(wrapped.AvailableYears) != 1 || wrapped.AvailableYears[0] != 2024 {
		t.Errorf("available years = %v, want [2024] for the empty state's link", wrapped.AvailableYears)
	}
	if wrapped.Calendar != nil || wrapped.Mix != nil || wrapped.Group != nil || wrapped.Previous != nil || len(wrapped.FunFacts) != 0 {
		t.Errorf("an empty year must carry no sections: %+v", wrapped)
	}
	if wrapped.Totals.Distances == nil || wrapped.FunFacts == nil {
		t.Errorf("lists must be empty, not null")
	}
}

func TestBuildWrappedTickedDaysOnly(t *testing.T) {
	now := wDay(2026, 1, 15)
	me, peerA, peerB := uuid.New(), uuid.New(), uuid.New()
	sessions := tickedDays(2025, 20)
	days := []models.UserWorkoutDay{}
	for _, session := range sessions {
		days = append(days, models.UserWorkoutDay{UserID: me, Date: session.Date, Workouts: 1})
	}
	days = append(days, models.UserWorkoutDay{UserID: peerA, Date: wDay(2025, 6, 1), Workouts: 3}, models.UserWorkoutDay{UserID: peerB, Date: wDay(2025, 6, 1), Workouts: 40})

	achievementID := uuid.New()
	in := wrappedInputs{
		userID:       me,
		sessions:     sessions,
		delegations:  []models.AchievementDelegation{{AchievementID: achievementID, GivenAt: wDay(2025, 5, 1)}, {AchievementID: achievementID, GivenAt: wDay(2024, 5, 1)}},
		achievements: map[uuid.UUID]models.Achievement{achievementID: {GormModel: models.GormModel{ID: achievementID}, Name: "Week warrior"}},
		workoutDays:  days,
	}
	wrapped := buildWrapped(2025, now, in)

	if wrapped.Empty || wrapped.SoFar {
		t.Errorf("empty/so far = %v/%v, want a finished year with data", wrapped.Empty, wrapped.SoFar)
	}
	if wrapped.Totals.Workouts != 20 || wrapped.Totals.ActiveDays != 20 || wrapped.Totals.DurationSeconds != nil {
		t.Errorf("totals = %+v, want 20 workouts on 20 days and no total time", wrapped.Totals)
	}
	if wrapped.DataQuality != (models.WrappedDataQuality{}) {
		t.Errorf("data quality = %+v, want nothing", wrapped.DataQuality)
	}
	if wrapped.Calendar == nil || len(wrapped.Calendar.Days) != 365 || wrapped.Calendar.Days[wDay(2025, 3, 2).YearDay()-1] != 1 {
		t.Fatalf("calendar = %+v, want 365 days with March 2 ticked", wrapped.Calendar)
	}
	if wrapped.Calendar.BusiestMonth != 3 || wrapped.Calendar.LongestDayStreak != 1 {
		t.Errorf("busiest month %d, day streak %d; want March and 1 (every third day)", wrapped.Calendar.BusiestMonth, wrapped.Calendar.LongestDayStreak)
	}
	if wrapped.Mix != nil || wrapped.Distance != nil || wrapped.Strength != nil || wrapped.Records != nil || wrapped.Effort != nil || wrapped.Soundtrack != nil {
		t.Errorf("activity sections must be nil for ticked days")
	}
	if wrapped.Achievements == nil || wrapped.Achievements.Count != 1 || wrapped.Achievements.Unique != 1 || wrapped.Achievements.Items[0].Name != "Week warrior" || wrapped.Achievements.Items[0].Times != 1 {
		t.Errorf("achievements = %+v, want the one given in 2025", wrapped.Achievements)
	}
	if len(wrapped.FunFacts) == 0 || wrapped.FunFacts[len(wrapped.FunFacts)-1].Key != "busiest_week" {
		t.Errorf("fun facts = %+v, want at least the busiest week", wrapped.FunFacts)
	}
	if wrapped.Group == nil || wrapped.Group.ActiveUsers != 3 || wrapped.Group.Percentile != 50 {
		t.Errorf("group = %+v, want 3 users and more active than 50%%", wrapped.Group)
	}
}

func TestBuildWrappedStrengthUser(t *testing.T) {
	now := wDay(2026, 12, 3)
	squat, bench := uuid.New(), uuid.New()
	sessions := []models.StatisticsSessionRow{wSession(wDay(2024, 6, 1), 3600)}
	activities := []models.StatisticsActivityRow{}
	sets := []models.StatisticsSetRow{wSet(wDay(2024, 6, 1), squat, 5, 100), wSet(wDay(2024, 6, 1), bench, 5, 80)}
	for week := 0; week < 6; week++ {
		date := wDay(2025, 2, 3).AddDate(0, 0, 7*week)
		sessions = append(sessions, wSession(date, 3600))
		squatRow := wActivity(date, squat, "Squat", 0, "km", 0)
		squatRow.Type = "lifting"
		activities = append(activities, squatRow)
		// Squat climbs past last year's 100 kg; bench never beats 80 kg.
		sets = append(sets, wSet(date, squat, 5, 95+float64(week)*2), wSet(date, bench, 5, 70))
	}
	activities = append(activities, func() models.StatisticsActivityRow {
		row := wActivity(wDay(2024, 6, 1), squat, "Squat", 0, "km", 0)
		row.Type = "lifting"
		return row
	}())

	wrapped := buildWrapped(2025, now, wrappedInputs{sessions: sessions, activities: activities, sets: sets})

	if !wrapped.DataQuality.HasSets || !wrapped.DataQuality.HasDurations || wrapped.DataQuality.HasDistance {
		t.Errorf("data quality = %+v", wrapped.DataQuality)
	}
	strength := wrapped.Strength
	if strength == nil {
		t.Fatal("strength = nil, want the slide for 12 sets")
	}
	if strength.Sets != 12 || strength.Repetitions != 60 || strength.Heaviest == nil || strength.Heaviest.Value != 105 || strength.Heaviest.ActionName != "Squat" {
		t.Errorf("strength = %+v, heaviest %+v; want 12 sets, 60 reps, a 105 kg squat", strength, strength.Heaviest)
	}
	if len(strength.Volume) != 1 || strength.Volume[0].Unit != "kg" {
		t.Errorf("volume = %+v, want one kg total", strength.Volume)
	}

	records := wrapped.Records
	if records == nil {
		t.Fatal("records = nil, want the squat records")
	}
	for _, record := range records.Top {
		if record.ActionID == bench {
			t.Errorf("bench never beat last year's best, yet has record %+v", record)
		}
		if record.ActionID != squat || !record.AllTimeRecord || record.Previous == nil {
			t.Errorf("record %+v, want an all-time squat record that beat something", record)
		}
	}
	if records.Count != records.AllTimeCount || len(records.Top) > wrappedRecordsTop {
		t.Errorf("records = %+v", records)
	}
	if wrapped.Mix == nil || wrapped.Mix.NewActivity != nil {
		t.Errorf("mix = %+v, want no new activity (squat was done in 2024)", wrapped.Mix)
	}
}

func TestBuildWrappedRunnerWithHeartrateAndMedia(t *testing.T) {
	now := wDay(2026, 12, 3)
	run, swim := uuid.New(), uuid.New()
	sessions := []models.StatisticsSessionRow{wSession(wDay(2024, 1, 10), 1800)}
	activities := []models.StatisticsActivityRow{wActivity(wDay(2024, 1, 10), run, "Run", 5, "km", 1800)}
	for i := 0; i < 4; i++ {
		date := wDay(2025, 4, 1).AddDate(0, 0, i)
		sessions = append(sessions, wSession(date, 3000))
		row := wActivity(date, run, "Run", 10+float64(i), "km", 3000)
		row.AvgHeartrate, row.MaxHeartrate = intPtr(150+i), intPtr(180+i)
		elevation := 100.0
		row.ElevationGainM = &elevation
		activities = append(activities, row)
	}
	swimDate := wDay(2025, 8, 1)
	sessions = append(sessions, wSession(swimDate, 1200))
	activities = append(activities, wActivity(swimDate, swim, "Swim", 0, "km", 1200))

	artist := "Röyksopp"
	playback := []models.MediaPlaybackObject{
		{MediaType: models.MediaTypeSong, Title: "Eple", Artist: &artist, StartedAt: wDay(2025, 4, 1)},
		{MediaType: models.MediaTypeSong, Title: "Eple", Artist: &artist, StartedAt: wDay(2025, 4, 2)},
	}

	wrapped := buildWrapped(2025, now, wrappedInputs{sessions: sessions, activities: activities, playback: playback})

	q := wrapped.DataQuality
	if !q.HasDurations || !q.HasDistance || !q.HasHeartrate || !q.HasMedia || q.HasSets {
		t.Errorf("data quality = %+v", q)
	}
	if wrapped.Distance == nil || len(wrapped.Distance.Totals) != 1 || wrapped.Distance.Totals[0].Amount != 46 {
		t.Errorf("distance = %+v, want 46 km", wrapped.Distance)
	}
	if wrapped.Distance.Longest == nil || wrapped.Distance.Longest.Value != 13 {
		t.Errorf("longest = %+v, want 13 km", wrapped.Distance.Longest)
	}
	effort := wrapped.Effort
	if effort == nil || effort.MaxHeartrate == nil || effort.MaxHeartrate.Value != 183 || effort.ElevationGainM == nil || *effort.ElevationGainM != 400 {
		t.Fatalf("effort = %+v, want max 183 bpm and 400 m", effort)
	}
	if effort.Hardest == nil || effort.Hardest.AvgHeartrate != 153 || effort.Hardest.Heartbeats != 153*50 {
		t.Errorf("hardest = %+v, want the 153 bpm run, 50 minutes", effort.Hardest)
	}
	if wrapped.Soundtrack == nil || wrapped.Soundtrack.TopArtist == nil || wrapped.Soundtrack.TopArtist.Title != artist {
		t.Errorf("soundtrack = %+v, want %s on top", wrapped.Soundtrack, artist)
	}
	if wrapped.Mix == nil || wrapped.Mix.Distinct != 2 || wrapped.Mix.Top[0].Name != "Run" {
		t.Errorf("mix = %+v, want run first of two", wrapped.Mix)
	}
	if wrapped.Mix.NewActivity == nil || wrapped.Mix.NewActivity.Name != "Swim" {
		t.Errorf("new activity = %+v, want the first swim", wrapped.Mix.NewActivity)
	}
	if wrapped.Records == nil || wrapped.Records.Count == 0 {
		t.Errorf("records = %+v, want the longer runs", wrapped.Records)
	}
}

func TestBuildWrappedMixedUnits(t *testing.T) {
	now := wDay(2026, 12, 3)
	run := uuid.New()
	sessions := []models.StatisticsSessionRow{}
	activities := []models.StatisticsActivityRow{}
	for i, row := range []struct {
		distance float64
		unit     string
	}{{10, "km"}, {12, "km"}, {8, "miles"}} {
		date := wDay(2025, 5, 1).AddDate(0, 0, i)
		sessions = append(sessions, wSession(date, 3600))
		activities = append(activities, wActivity(date, run, "Run", row.distance, row.unit, 3600))
	}

	wrapped := buildWrapped(2025, now, wrappedInputs{sessions: sessions, activities: activities})

	totals := wrapped.Distance.Totals
	if len(totals) != 2 || totals[0].Unit != "km" || totals[0].Amount != 22 || totals[1].Unit != "miles" || totals[1].Amount != 8 {
		t.Errorf("totals = %+v, want 22 km and 8 miles, never summed", totals)
	}
	if longest := wrapped.Distance.Longest; longest.Unit != "miles" || longest.Value != 8 {
		t.Errorf("longest = %+v, want 8 miles (12.9 km beats 12 km)", longest)
	}
	if len(wrapped.Totals.Distances) != 2 {
		t.Errorf("headline distances = %+v, want both units", wrapped.Totals.Distances)
	}
}

func TestBuildWrappedSoFarAndComparison(t *testing.T) {
	now := wDay(2026, 12, 3)
	sessions := []models.StatisticsSessionRow{}
	// 2025: 12 workouts by December 3, then 10 more after it.
	for i := 0; i < 12; i++ {
		sessions = append(sessions, wSession(wDay(2025, 1, 5).AddDate(0, 0, i*7), 1800))
	}
	for i := 0; i < 10; i++ {
		sessions = append(sessions, wSession(wDay(2025, 12, 10).AddDate(0, 0, i), 1800))
	}
	// 2026 so far: 15.
	for i := 0; i < 15; i++ {
		sessions = append(sessions, wSession(wDay(2026, 2, 1).AddDate(0, 0, i*7), 1800))
	}
	in := wrappedInputs{sessions: sessions}

	current := buildWrapped(2026, now, in)
	if !current.SoFar {
		t.Error("the current year must be marked so far")
	}
	if current.Previous == nil || current.Previous.Workouts != 12 {
		t.Errorf("previous = %+v, want 12: last year up to December 3 only", current.Previous)
	}
	if current.Previous.DurationSeconds == nil || *current.Previous.DurationSeconds != 12*1800 {
		t.Errorf("previous duration = %v", current.Previous.DurationSeconds)
	}

	past := buildWrapped(2025, now, in)
	if past.SoFar || past.Totals.Workouts != 22 {
		t.Errorf("2025 = so far %v, %d workouts; want a finished year of 22", past.SoFar, past.Totals.Workouts)
	}
	if past.Previous != nil {
		t.Errorf("previous = %+v, want none: 2024 has no workouts", past.Previous)
	}
	if len(current.Calendar.Days) != 365 || len(buildWrapped(2024, now, wrappedInputs{sessions: tickedDays(2024, 1)}).Calendar.Days) != 366 {
		t.Error("the calendar must have one cell per day of the year, leap years included")
	}
}

func TestBuildWrappedPreviousYearBelowThreshold(t *testing.T) {
	now := wDay(2026, 12, 3)
	sessions := append(tickedDays(2024, wrappedComparisonMinWorkouts-1), tickedDays(2025, 30)...)
	wrapped := buildWrapped(2025, now, wrappedInputs{sessions: sessions})
	if wrapped.Previous != nil {
		t.Errorf("previous = %+v, want none below %d workouts", wrapped.Previous, wrappedComparisonMinWorkouts)
	}
	sessions = append(sessions, wSession(wDay(2024, 12, 1), 0))
	if wrapped = buildWrapped(2025, now, wrappedInputs{sessions: sessions}); wrapped.Previous == nil {
		t.Errorf("previous = nil, want it at %d workouts", wrappedComparisonMinWorkouts)
	}
	if wrapped.Previous.DurationSeconds != nil {
		t.Errorf("previous duration = %v, want none when this year has no total time", *wrapped.Previous.DurationSeconds)
	}
}

// A user who logs long walks but doesn't count them toward the goal: the story is told from the
// training, and the walks are summed up on the side. Records and effort still see them.
func TestBuildWrappedSideWorkouts(t *testing.T) {
	now := wDay(2026, 1, 15)
	run, walk, hike := uuid.New(), uuid.New(), uuid.New()
	in := wrappedInputs{userID: uuid.New()}
	heartrate := 190

	// Ten counted runs of 30 minutes and 5 km in 2025.
	for i := 0; i < 10; i++ {
		day := wDay(2025, 4, 1).AddDate(0, 0, i*7)
		session := wSession(day, 1800)
		activity := wActivity(day, run, "Run", 5, "km", 1800)
		activity.ExerciseID = session.ExerciseID
		in.sessions = append(in.sessions, session)
		in.activities = append(in.activities, activity)
	}
	// Twenty walks of two hours and 8 km, and one hike, none counting. The first walk shares a
	// day with a run; the hike has the year's highest heart rate.
	addSide := func(day time.Time, action uuid.UUID, name string, km float64, seconds models.Seconds) *models.StatisticsActivityRow {
		session := wSession(day, seconds)
		session.CountsTowardGoal = false
		activity := wActivity(day, action, name, km, "km", seconds)
		activity.ExerciseID = session.ExerciseID
		in.sessions = append(in.sessions, session)
		in.activities = append(in.activities, activity)
		return &in.activities[len(in.activities)-1]
	}
	for i := 0; i < 20; i++ {
		addSide(wDay(2025, 4, 1).AddDate(0, 0, i*3), walk, "Walking", 8, 7200)
	}
	addSide(wDay(2025, 8, 10), hike, "Hiking", 15, 3600).MaxHeartrate = &heartrate
	// A lifting set on a walk (a weighted vest) stays out of strength.
	for _, row := range in.activities {
		if row.ActionName == "Walking" {
			for i := 0; i < 12; i++ {
				set := wSet(row.Date, walk, 10, 20)
				set.OperationID = row.OperationID
				in.sets = append(in.sets, set)
			}
			break
		}
	}

	w := buildWrapped(2025, now, in)
	if w.Empty || w.Totals.Workouts != 10 || w.Totals.ActiveDays != 10 {
		t.Fatalf("totals = %+v, want the 10 runs only", w.Totals)
	}
	if w.Totals.DurationSeconds == nil || *w.Totals.DurationSeconds != 18000 {
		t.Errorf("duration = %v, want 5 h of running", w.Totals.DurationSeconds)
	}
	if len(w.Totals.Distances) != 1 || w.Totals.Distances[0].Amount != 50 {
		t.Errorf("distances = %+v, want 50 km", w.Totals.Distances)
	}
	if w.Mix == nil || w.Mix.Distinct != 1 || w.Mix.Top[0].Name != "Run" {
		t.Errorf("mix = %+v, want Run alone", w.Mix)
	}
	if w.Distance == nil || w.Distance.Longest.ActionName != "Run" {
		t.Errorf("distance = %+v, want the runs only", w.Distance)
	}
	if w.Strength != nil || w.DataQuality.HasSets {
		t.Errorf("strength = %+v, want nil: the sets belong to a walk", w.Strength)
	}
	for _, fact := range w.FunFacts {
		if fact.Key == "longest_workout" && fact.Value != 1800 {
			t.Errorf("longest workout = %v, want a 30-minute run", fact.Value)
		}
	}
	if w.Effort == nil || w.Effort.MaxHeartrate == nil || w.Effort.MaxHeartrate.ActionName != "Hiking" {
		t.Errorf("effort = %+v, want the hike's heart rate: effort reads every workout", w.Effort)
	}

	side := w.Side
	if side == nil || side.Workouts != 21 || side.DurationSeconds == nil || *side.DurationSeconds != 20*7200+3600 {
		t.Fatalf("side = %+v, want 21 workouts and 41 h", side)
	}
	if side.Top == nil || side.Top.Name != "Walking" || side.Top.Activities != 20 || side.OtherTypes != 1 {
		t.Errorf("side top = %+v (others %d), want Walking and 1 other", side.Top, side.OtherTypes)
	}

	walkDay := wDay(2025, 4, 4).YearDay() - 1
	if w.Calendar.Days[walkDay] != 0 || w.Calendar.SideDays[walkDay] != 1 {
		t.Errorf("a walk-only day = %d counted, %d side; want 0 and 1", w.Calendar.Days[walkDay], w.Calendar.SideDays[walkDay])
	}
	sharedDay := wDay(2025, 4, 1).YearDay() - 1
	if w.Calendar.Days[sharedDay] != 1 || w.Calendar.SideDays[sharedDay] != 1 {
		t.Errorf("a run-and-walk day must be in both arrays")
	}

	// Last year's walks don't count in the comparison either.
	for i := 0; i < 10; i++ {
		addSide(wDay(2024, 5, 1).AddDate(0, 0, i), walk, "Walking", 8, 7200)
	}
	if again := buildWrapped(2025, now, in); again.Previous != nil {
		t.Errorf("previous = %+v, want nil: 2024 has only walks", again.Previous)
	}
}

// A year of only side workouts still has a story: the calendar and the side line.
func TestBuildWrappedOnlySideWorkouts(t *testing.T) {
	session := wSession(wDay(2025, 6, 1), 3600)
	session.CountsTowardGoal = false
	w := buildWrapped(2025, wDay(2026, 1, 15), wrappedInputs{sessions: []models.StatisticsSessionRow{session}})
	if w.Empty || w.Totals.Workouts != 0 || w.Side == nil || w.Side.Workouts != 1 || w.Side.Top != nil {
		t.Fatalf("wrapped = empty %v, totals %+v, side %+v", w.Empty, w.Totals, w.Side)
	}
	if w.Calendar == nil || w.Calendar.BusiestMonth != 0 || w.Calendar.SideDays[wDay(2025, 6, 1).YearDay()-1] != 1 {
		t.Errorf("calendar = %+v, want only the side day", w.Calendar)
	}
	if len(w.FunFacts) != 0 || w.Mix != nil {
		t.Errorf("fun facts = %+v, mix = %+v; want none", w.FunFacts, w.Mix)
	}
}

// ── Sections in detail ───────────────────────────────────────────────────────

func TestWrappedCalendarStreaksAndFavourites(t *testing.T) {
	sessions := []models.StatisticsSessionRow{}
	// Five days in a row from Monday June 2, then the next two Mondays: a 5-day run and a
	// 3-week run, with Monday the favourite.
	for i := 0; i < 5; i++ {
		sessions = append(sessions, wSession(wDay(2025, 6, 2).AddDate(0, 0, i), 0))
	}
	sessions = append(sessions, wSession(wDay(2025, 6, 9), 0), wSession(wDay(2025, 6, 16), 0), wSession(wDay(2025, 6, 16), 0))
	side := []models.StatisticsSessionRow{wSession(wDay(2025, 6, 24), 0), wSession(wDay(2025, 6, 16), 0)}

	calendar := wrappedCalendar(2025, sessions, side)
	if calendar.LongestDayStreak != 5 || calendar.LongestWeekStreak != 3 {
		t.Errorf("streaks = %d days, %d weeks; want 5 and 3", calendar.LongestDayStreak, calendar.LongestWeekStreak)
	}
	if calendar.FavouriteWeekday != 1 || calendar.FavouriteCount != 4 {
		t.Errorf("favourite = %d (%d), want Monday with 4", calendar.FavouriteWeekday, calendar.FavouriteCount)
	}
	if calendar.BusiestMonth != 6 || calendar.BusiestMonthCount != 8 {
		t.Errorf("busiest = %d (%d), want June with 8", calendar.BusiestMonth, calendar.BusiestMonthCount)
	}
	if calendar.Days[wDay(2025, 6, 16).YearDay()-1] != 2 {
		t.Error("a day with two workouts must count two")
	}
	if calendar.SideDays[wDay(2025, 6, 24).YearDay()-1] != 1 || calendar.Days[wDay(2025, 6, 24).YearDay()-1] != 0 {
		t.Error("a side workout must land in side_days only")
	}
	if calendar.SideDays[wDay(2025, 6, 16).YearDay()-1] != 1 || len(calendar.SideDays) != len(calendar.Days) {
		t.Error("side_days must run parallel to days")
	}
}

// A date without a time can be stamped at midnight in any zone: UTC (imports), the server's
// local time (manual past-day logs) or a client's own offset. Read in Oslo those become 01:00
// or 23:00, so none of them may count as the earliest or latest workout.
func TestWrappedFunFactsIgnoreDateOnlyTimes(t *testing.T) {
	sessions := []models.StatisticsSessionRow{}
	for i := 0; i < 5; i++ {
		day := wDay(2025, 3, 3).AddDate(0, 0, 7*i)
		sessions = append(sessions, wTimedSession(day, 6+i, 30)) // 06:30 to 10:30
	}
	for _, stamp := range []time.Time{
		time.Date(2025, 2, 10, 0, 0, 0, 0, time.UTC),                        // 01:00 in Oslo
		time.Date(2025, 7, 10, 0, 0, 0, 0, time.UTC),                        // 02:00 in Oslo (summer)
		time.Date(2025, 2, 11, 0, 0, 0, 0, time.FixedZone("UTC+9", 9*3600)), // 16:00 the day before, UTC
		time.Date(2025, 2, 12, 0, 0, 0, 0, time.Local).UTC(),                // local midnight, carried as UTC
	} {
		stamp := stamp
		sessions = append(sessions, models.StatisticsSessionRow{Date: wDay(stamp.Year(), stamp.Month(), stamp.Day()), Time: &stamp, CountsTowardGoal: true})
	}

	var earliest, latest float64 = -1, -1
	for _, fact := range wrappedFunFacts(2025, sessions) {
		if fact.Key == "earliest_workout" {
			earliest = fact.Value
		} else if fact.Key == "latest_workout" {
			latest = fact.Value
		}
	}
	if earliest != 6*60+30 || latest != 10*60+30 {
		t.Errorf("earliest/latest = %v/%v minutes, want 06:30 and 10:30 (date-only stamps ignored)", earliest, latest)
	}
}

func TestIsDateOnly(t *testing.T) {
	plus9 := time.FixedZone("UTC+9", 9*3600)
	for name, c := range map[string]struct {
		at   time.Time
		want bool
	}{
		"UTC midnight":               {time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC), true},
		"local midnight":             {time.Date(2025, 6, 1, 0, 0, 0, 0, time.Local), true},
		"local midnight as UTC":      {time.Date(2025, 6, 1, 0, 0, 0, 0, time.Local).UTC(), true},
		"midnight in its own zone":   {time.Date(2025, 6, 1, 0, 0, 0, 0, plus9), true},
		"a morning workout":          {time.Date(2025, 6, 1, 6, 30, 0, 0, time.Local), false},
		"a minute past UTC midnight": {time.Date(2025, 6, 1, 0, 1, 0, 0, time.UTC), false},
	} {
		if got := isDateOnly(c.at); got != c.want {
			t.Errorf("%s: isDateOnly(%s) = %v, want %v", name, c.at, got, c.want)
		}
	}
}

func TestWrappedFunFacts(t *testing.T) {
	sessions := []models.StatisticsSessionRow{
		wTimedSession(wDay(2025, 1, 1), 5, 30),
		wTimedSession(wDay(2025, 12, 24), 22, 15),
	}
	for i := 0; i < 10; i++ {
		sessions = append(sessions, wTimedSession(wDay(2025, 3, 3).AddDate(0, 0, 7*i), 12, 0)) // Mondays
	}
	facts := wrappedFunFacts(2025, sessions)
	want := []string{"new_years_day", "christmas_eve", "earliest_workout", "latest_workout"}
	if len(facts) != len(want) {
		t.Fatalf("facts = %+v, want %v", facts, want)
	}
	for i, key := range want {
		if facts[i].Key != key {
			t.Errorf("fact %d = %s, want %s", i, facts[i].Key, key)
		}
	}
	if facts[2].Value != 5*60+30 || facts[3].Value != 22*60+15 {
		t.Errorf("times = %v / %v minutes", facts[2].Value, facts[3].Value)
	}

	// Without holidays or times, the weekday person and the longest workout show.
	plain := []models.StatisticsSessionRow{}
	for i := 0; i < 10; i++ {
		plain = append(plain, wSession(wDay(2025, 3, 3).AddDate(0, 0, 7*i), models.Seconds(1000+i)))
	}
	plain = append(plain, wTimedSession(wDay(2025, 5, 7), 0, 0)) // a midnight time is no time
	facts = wrappedFunFacts(2025, plain)
	keys := []string{}
	for _, fact := range facts {
		keys = append(keys, fact.Key)
	}
	if len(facts) != 3 || facts[0].Key != "weekday_person" || facts[1].Key != "longest_workout" || facts[2].Key != "busiest_week" {
		t.Fatalf("facts = %v", keys)
	}
	if facts[0].Value != 1 || facts[0].Share == nil || *facts[0].Share != 90 {
		t.Errorf("weekday person = %+v, want Monday at 90%%", facts[0])
	}
	if facts[1].Value != 1009 {
		t.Errorf("longest = %v, want 1009 s", facts[1].Value)
	}
}

func TestWrappedSeasons(t *testing.T) {
	start, end := wrappedYearBounds(2025)
	today := wDay(2025, 12, 3) // a Wednesday
	week := func(date time.Time, completion float64, sick bool, full bool) wrappedSeasonWeek {
		return wrappedSeasonWeek{date: date, result: models.UserWeekResults{WeekCompletion: completion, SickLeave: sick, FullWeekParticipation: full, Competing: true}}
	}
	season := wrappedSeasonInput{
		name: "Autumn",
		weeks: []wrappedSeasonWeek{
			week(wDay(2024, 12, 23), 1, false, true), // last year
			week(wDay(2025, 9, 1), 0, false, false),  // before joining
			week(wDay(2025, 9, 8), 1, false, true),
			week(wDay(2025, 9, 15), 1, false, true),
			week(wDay(2025, 9, 22), 1, true, true), // sick: freezes the streak
			week(wDay(2025, 9, 29), 1, false, true),
			week(wDay(2025, 10, 6), 0.5, false, true),
			week(wDay(2025, 12, 1), 0.3, false, true), // running week, not met yet
		},
		lost: []models.Debt{{Date: wDay(2025, 10, 12)}, {Date: wDay(2024, 12, 29)}},
		won:  []models.Debt{{Date: wDay(2025, 9, 14)}},
	}
	other := wrappedSeasonInput{name: "Long ago", weeks: []wrappedSeasonWeek{week(wDay(2023, 3, 6), 1, false, true)}}

	chapter := wrappedSeasons([]wrappedSeasonInput{season, other}, start, end, today)
	if chapter == nil {
		t.Fatal("chapter = nil")
	}
	if len(chapter.Seasons) != 1 || chapter.Seasons[0] != "Autumn" {
		t.Errorf("seasons = %v, want only Autumn", chapter.Seasons)
	}
	if chapter.WeeksJudged != 4 || chapter.WeeksMet != 3 || chapter.PercentMet != 75 {
		t.Errorf("weeks = %d judged, %d met, %d%%; want 4, 3, 75%%", chapter.WeeksJudged, chapter.WeeksMet, chapter.PercentMet)
	}
	if chapter.BestStreak != 3 || chapter.SickLeaveWeeks != 1 {
		t.Errorf("streak %d, sick %d; want 3 across the sick week, and 1", chapter.BestStreak, chapter.SickLeaveWeeks)
	}
	if chapter.SpinsLost != 1 || chapter.SpinsWon != 1 {
		t.Errorf("spins = %d lost, %d won; want 1 and 1", chapter.SpinsLost, chapter.SpinsWon)
	}
	if wrappedSeasons([]wrappedSeasonInput{other}, start, end, today) != nil {
		t.Error("a season outside the year must leave the chapter out")
	}
}

func TestWrappedGroup(t *testing.T) {
	me, a, b, c := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	day := func(user uuid.UUID, date time.Time, workouts int) models.UserWorkoutDay {
		return models.UserWorkoutDay{UserID: user, Date: date, Workouts: workouts}
	}
	lookup := func(id uuid.UUID) (models.PublicUser, bool) {
		return models.PublicUser{ID: id, FirstName: "Twin"}, true
	}

	t.Run("hidden below three users", func(t *testing.T) {
		days := []models.UserWorkoutDay{day(me, wDay(2025, 1, 1), 1), day(a, wDay(2025, 1, 1), 1)}
		if group := wrappedGroup(me, days, lookup); group != nil {
			t.Errorf("group = %+v, want none with two users", group)
		}
	})

	t.Run("not active", func(t *testing.T) {
		days := []models.UserWorkoutDay{day(a, wDay(2025, 1, 1), 1), day(b, wDay(2025, 1, 1), 1), day(c, wDay(2025, 1, 1), 1)}
		if group := wrappedGroup(me, days, lookup); group != nil {
			t.Errorf("group = %+v, want none for a user without workouts", group)
		}
	})

	t.Run("percentile and twin", func(t *testing.T) {
		days := []models.UserWorkoutDay{}
		for i := 0; i < 5; i++ {
			date := wDay(2025, 2, 1).AddDate(0, 0, i)
			days = append(days, day(me, date, 2))
			// a shares all five days; b shares three; c none.
			days = append(days, day(a, date.Add(2*time.Hour), 1)) // a UTC-midnight day is the same day
			if i < 3 {
				days = append(days, day(b, date, 1))
			}
		}
		days = append(days, day(c, wDay(2025, 7, 1), 50))
		group := wrappedGroup(me, days, lookup)
		if group == nil || group.ActiveUsers != 4 || group.Percentile != 66 {
			t.Fatalf("group = %+v, want 4 users and more active than 66%%", group)
		}
		if group.Twin == nil || group.Twin.User.ID != a || group.Twin.SharedDays != 5 {
			t.Errorf("twin = %+v, want a with 5 days", group.Twin)
		}
	})

	t.Run("ties go to the lowest id", func(t *testing.T) {
		low, high := uuid.MustParse("00000000-0000-0000-0000-000000000001"), uuid.MustParse("ffffffff-0000-0000-0000-000000000001")
		days := []models.UserWorkoutDay{}
		for i := 0; i < 4; i++ {
			date := wDay(2025, 2, 1).AddDate(0, 0, i)
			days = append(days, day(me, date, 1), day(high, date, 1), day(low, date, 1))
		}
		for run := 0; run < 20; run++ {
			if group := wrappedGroup(me, days, lookup); group.Twin == nil || group.Twin.User.ID != low {
				t.Fatalf("twin = %+v, want the lowest id every time", group.Twin)
			}
		}
	})

	t.Run("too few shared days", func(t *testing.T) {
		days := []models.UserWorkoutDay{day(me, wDay(2025, 1, 1), 1), day(a, wDay(2025, 1, 1), 1), day(b, wDay(2025, 3, 1), 1)}
		if group := wrappedGroup(me, days, lookup); group == nil || group.Twin != nil {
			t.Errorf("group = %+v, want no twin below %d shared days", group, wrappedTwinMinSharedDays)
		}
	})
}

func TestWrappedThresholds(t *testing.T) {
	run := uuid.New()
	date := wDay(2025, 5, 1)
	two := []models.StatisticsActivityRow{wActivity(date, run, "Run", 5, "km", 0), wActivity(date, run, "Run", 5, "km", 0)}
	if wrappedDistance(two) != nil {
		t.Errorf("distance slide needs %d activities", wrappedMinDistanceActivities)
	}
	sets := []models.StatisticsSetRow{}
	for i := 0; i < wrappedMinStrengthSets-1; i++ {
		sets = append(sets, wSet(date, run, 5, 50))
	}
	if wrappedStrength(sets, nil) != nil {
		t.Errorf("strength slide needs %d sets", wrappedMinStrengthSets)
	}
	if effort, hasHR := wrappedEffort(two); effort != nil || hasHR {
		t.Error("effort needs heart rate or elevation")
	}
	// Half the workouts timed is enough for a total time; fewer is not.
	sessions := []models.StatisticsSessionRow{wSession(date, 600), wSession(date, 0)}
	if totals := wrappedTotals(sessions, nil, date, date); totals.DurationSeconds == nil || *totals.DurationSeconds != 600 {
		t.Errorf("totals = %+v, want 600 s at half timed", totals)
	}
	sessions = append(sessions, wSession(date, 0))
	if totals := wrappedTotals(sessions, nil, date, date); totals.DurationSeconds != nil {
		t.Errorf("duration = %v, want none at a third timed", *totals.DurationSeconds)
	}
}

// ── API ──────────────────────────────────────────────────────────────────────

func TestWrappedAPI(t *testing.T) {
	h := newAPIHarness(t)
	user, token := h.user("wrapped@stats.test", false)
	peerA, _ := h.user("wrapped-a@stats.test", false)
	peerB, _ := h.user("wrapped-b@stats.test", false)
	run := actionIDByStravaName(t, "Run")

	year := time.Now().Year()
	jan := wDay(year, 1, 1)
	seedWorkout(t, user.ID, jan, true, seedActivity{actionID: run, kind: "moving", distance: 10, seconds: 3000})
	seedWorkout(t, user.ID, jan.AddDate(0, 0, 1), true, seedActivity{actionID: run, kind: "moving", distance: 12, seconds: 3200})
	seedWorkout(t, user.ID, jan.AddDate(0, 0, 2), true, seedActivity{actionID: run, kind: "moving", distance: 8, distanceUnit: "miles", seconds: 3600})
	seedWorkout(t, user.ID, jan.AddDate(-1, 0, 0), true)
	for _, peer := range []models.User{peerA, peerB} {
		seedWorkout(t, peer.ID, jan, true)
	}

	wrapped := asMap(h.ok("GET", "/api/auth/wrapped?year="+strconv.Itoa(year), token, nil)["wrapped"])
	if asFloat(wrapped["year"]) != float64(year) || wrapped["so_far"] != true || wrapped["empty"] != false {
		t.Errorf("wrapped = %v", wrapped)
	}
	if totals := asMap(wrapped["totals"]); asFloat(totals["workouts"]) != 3 || totals["duration_seconds"] == nil {
		t.Errorf("totals = %v, want 3 timed workouts", totals)
	}
	if years := asList(wrapped["available_years"]); len(years) != 2 || asFloat(years[0]) != float64(year) {
		t.Errorf("available years = %v", years)
	}
	if calendar := asMap(wrapped["calendar"]); calendar == nil || asFloat(calendar["longest_day_streak"]) != 3 {
		t.Errorf("calendar = %v, want a 3-day streak", calendar)
	}
	if distance := asMap(wrapped["distance"]); len(asList(distance["totals"])) != 2 {
		t.Errorf("distance = %v, want km and miles", distance)
	}
	if group := asMap(wrapped["group"]); group == nil || asFloat(group["active_users"]) != 3 || asFloat(group["percentile"]) != 100 {
		t.Errorf("group = %v, want first of 3", group)
	}
	for _, key := range []string{"strength", "seasons", "achievements", "soundtrack", "previous"} {
		if value, present := wrapped[key]; !present {
			t.Errorf("%s missing from the response, want null", key)
		} else if key != "achievements" && value != nil {
			t.Errorf("%s = %v, want null", key, value)
		}
	}

	defaulted := asMap(h.ok("GET", "/api/auth/wrapped", token, nil)["wrapped"])
	if asFloat(defaulted["year"]) != float64(year) {
		t.Errorf("default year = %v, want %d", defaulted["year"], year)
	}
	empty := asMap(h.ok("GET", "/api/auth/wrapped?year=2001", token, nil)["wrapped"])
	if empty["empty"] != true {
		t.Errorf("2001 = %v, want an empty year", empty)
	}

	for _, bad := range []string{"1999", strconv.Itoa(year + 1), "next", "2025.5"} {
		h.expect(http.StatusBadRequest, "GET", "/api/auth/wrapped?year="+bad, token, nil)
	}
	h.expect(http.StatusUnauthorized, "GET", "/api/auth/wrapped", "", nil)
}

func TestWrappedAPISeasonsAchievementsAndSoundtrack(t *testing.T) {
	h := newAPIHarness(t)
	previous := files.ConfigFile.Media.Enabled
	files.ConfigFile.Media.Enabled = true
	restoreAfterBackgroundWork(t, func() { files.ConfigFile.Media.Enabled = previous })

	user, token := h.user("wrapped-seasons@stats.test", false)
	peer, _ := h.user("wrapped-seasons-peer@stats.test", false)

	// Last year: an eight-week season with a goal of one workout a week, missed in week 4.
	lastYear := time.Now().Year() - 1
	start := wDay(lastYear, 3, 1)
	for start.Weekday() != time.Monday {
		start = start.AddDate(0, 0, 1)
	}
	season := seedSeason(t, "Spring", start, start.AddDate(0, 0, 8*7-1), true)
	seedGoal(t, user.ID, season, 1)
	seedGoal(t, peer.ID, season, 1)
	for week := 0; week < 8; week++ {
		if week != 3 {
			seedWorkout(t, user.ID, start.AddDate(0, 0, 7*week+2), true)
		}
	}
	winner := peer.ID
	debt := models.Debt{Date: start.AddDate(0, 0, 7*3+6), SeasonID: season.ID, LoserID: user.ID, WinnerID: &winner, Enabled: true}
	debt.ID = uuid.New()
	if err := database.Instance.Omit(clause.Associations).Create(&debt).Error; err != nil {
		t.Fatalf("seed debt: %v", err)
	}
	achievements, err := database.GetAllEnabledAchievements()
	if err != nil || len(achievements) == 0 {
		t.Fatalf("no achievements seeded: %v", err)
	}
	delegation := models.AchievementDelegation{UserID: user.ID, AchievementID: achievements[0].ID, GivenAt: start.AddDate(0, 0, 10), Enabled: true}
	delegation.ID = uuid.New()
	if err := database.Instance.Omit(clause.Associations).Create(&delegation).Error; err != nil {
		t.Fatalf("seed achievement: %v", err)
	}

	wrapped := asMap(h.ok("GET", "/api/auth/wrapped?year="+strconv.Itoa(lastYear), token, nil)["wrapped"])
	seasons := asMap(wrapped["seasons"])
	if seasons == nil {
		t.Fatalf("seasons = nil in %v", wrapped)
	}
	if asFloat(seasons["weeks_judged"]) != 8 || asFloat(seasons["weeks_met"]) != 7 || asFloat(seasons["best_streak"]) != 4 {
		t.Errorf("seasons = %v, want 7 of 8 weeks met and a best streak of 4", seasons)
	}
	if asFloat(seasons["spins_lost"]) != 1 || asFloat(seasons["spins_won"]) != 0 {
		t.Errorf("spins = %v lost, %v won; want 1 and 0", seasons["spins_lost"], seasons["spins_won"])
	}
	if names := asList(seasons["seasons"]); len(names) != 1 || names[0] != "Spring" {
		t.Errorf("season names = %v", names)
	}
	if got := asMap(wrapped["achievements"]); asFloat(got["count"]) != 1 {
		t.Errorf("achievements = %v, want 1", got)
	}

	// This year: a workout with a soundtrack.
	artist := "Kaizers Orchestra"
	seedSessionWithSoundtrack(t, user.ID, nil, []models.MediaPlayback{
		{Provider: models.MediaProviderSpotify, MediaType: models.MediaTypeSong, Title: "Kontroll på kontinentet", Artist: &artist, StartedAt: time.Now()},
	})
	current := asMap(h.ok("GET", "/api/auth/wrapped", token, nil)["wrapped"])
	soundtrack := asMap(current["soundtrack"])
	if soundtrack == nil || asMap(soundtrack["top_artist"])["title"] != artist {
		t.Errorf("soundtrack = %v, want %s", soundtrack, artist)
	}
	if asMap(current["data_quality"])["has_media"] != true {
		t.Errorf("data quality = %v, want media", current["data_quality"])
	}
}

// Stackable achievements are given again and again: Wrapped counts every time but lists each
// achievement once, the most given first and the earliest first among equals.
func TestWrappedAchievementsGroupsRepeats(t *testing.T) {
	joker, garfield, candle := uuid.New(), uuid.New(), uuid.New()
	achievements := map[uuid.UUID]models.Achievement{
		joker:    {GormModel: models.GormModel{ID: joker}, Name: "Joker"},
		garfield: {GormModel: models.GormModel{ID: garfield}, Name: "Garfield"},
		candle:   {GormModel: models.GormModel{ID: candle}, Name: "Candle"},
	}
	delegations := []models.AchievementDelegation{
		{AchievementID: candle, GivenAt: wDay(2025, 1, 5)},
		{AchievementID: joker, GivenAt: wDay(2025, 6, 1)},
		{AchievementID: garfield, GivenAt: wDay(2025, 3, 1)},
		{AchievementID: joker, GivenAt: wDay(2025, 2, 1)},
		{AchievementID: garfield, GivenAt: wDay(2025, 4, 1)},
		{AchievementID: joker, GivenAt: wDay(2025, 9, 1)},
		{AchievementID: joker, GivenAt: wDay(2024, 9, 1)}, // last year: not counted
	}
	got := wrappedAchievements(delegations, achievements, wDay(2025, 1, 1), wDay(2025, 12, 31))
	if got == nil || got.Count != 6 || got.Unique != 3 || len(got.Items) != 3 {
		t.Fatalf("achievements = %+v, want 6 given, 3 different", got)
	}
	want := []struct {
		name  string
		times int
		first time.Time
	}{{"Joker", 3, wDay(2025, 2, 1)}, {"Garfield", 2, wDay(2025, 3, 1)}, {"Candle", 1, wDay(2025, 1, 5)}}
	for i, w := range want {
		item := got.Items[i]
		if item.Name != w.name || item.Times != w.times || !item.GivenAt.Equal(w.first) {
			t.Errorf("item %d = %s ×%d first %s, want %s ×%d first %s", i, item.Name, item.Times, item.GivenAt, w.name, w.times, w.first)
		}
	}
}
