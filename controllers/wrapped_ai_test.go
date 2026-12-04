package controllers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aunefyren/treningheten/models"
)

func resetWrappedAICache() {
	wrappedAICacheMu.Lock()
	wrappedAICache = map[string]ollamaCacheEntry{}
	wrappedAICacheMu.Unlock()
}

func TestBuildWrappedAIPayload(t *testing.T) {
	duration := models.Seconds(7 * 3600)
	previousDuration := models.Seconds(5 * 3600)
	elevation := 1234.56
	reps := 10.0
	share := 40
	early := wDay(2025, 3, 17)
	sideDuration := models.Seconds(130 * 3600)
	w := models.WrappedYear{
		Year:     2025,
		Totals:   models.WrappedTotals{Workouts: 120, ActiveDays: 100, DurationSeconds: &duration, Distances: []models.UnitAmount{{Unit: "km", Amount: 1005.04}, {Unit: "miles", Amount: 12.5}}},
		Previous: &models.WrappedTotals{Workouts: 100, ActiveDays: 80, DurationSeconds: &previousDuration},
		Calendar: &models.WrappedCalendar{BusiestMonth: 11, BusiestMonthCount: 29, FavouriteWeekday: 1, LongestDayStreak: 6, LongestWeekStreak: 40},
		Mix: &models.WrappedMix{
			Distinct:    3,
			Top:         []models.StatisticsMixItem{{Name: "Run", Activities: 50, DurationSeconds: 90000}, {Name: "Plank", Activities: 7}},
			NewActivity: &models.WrappedNewActivity{Name: "Swim", FirstDate: wDay(2025, 6, 3)},
		},
		Distance: &models.WrappedDistance{Longest: &models.WrappedBest{Value: 21.1, Unit: "km", ActionName: "Run", Date: wDay(2025, 9, 14)}},
		Strength: &models.WrappedStrength{Volume: []models.UnitAmount{{Unit: "kg", Amount: 344000}}, Repetitions: 8115, Sets: 900, Heaviest: &models.WrappedBest{Value: 68, Unit: "kg", Reps: &reps, ActionName: "Low Row"}},
		Records: &models.WrappedRecords{Count: 3, AllTimeCount: 2, Top: []models.WrappedRecord{
			{Label: "Best 5 km", ActionName: "Run", Key: "effort_5000", Kind: "time", Current: models.PersonalRecordEntry{Value: 1445}},
			{Label: "Estimated one-rep max", ActionName: "Low Row", Key: recordOneRepMax, Kind: "weight", Current: models.PersonalRecordEntry{Value: 84, Unit: "kg", Reps: &reps}},
			{Label: "Heaviest set", ActionName: "Low Row", Key: recordHeaviestSet, Kind: "weight", Current: models.PersonalRecordEntry{Value: 68, Unit: "kg", Reps: &reps}},
		}},
		Effort: &models.WrappedEffort{
			MaxHeartrate:   &models.WrappedBest{Value: 192, ActionName: "Bicycling", Date: wDay(2025, 2, 1)},
			ElevationGainM: &elevation,
			Hardest:        &models.WrappedHardest{ActionName: "Run", Date: wDay(2025, 4, 11), DurationSeconds: 7260, AvgHeartrate: 150},
		},
		Seasons:      &models.WrappedSeasons{Seasons: []string{"Spring"}, WeeksJudged: 8, WeeksMet: 7, PercentMet: 88, BestStreak: 5},
		Achievements: &models.WrappedAchievements{Count: 4, Unique: 2, Items: []models.WrappedAchievement{{Name: "Joker", Times: 3}, {Name: "One of us", Times: 1}}},
		Soundtrack:   &models.ActionMediaStatistics{ListeningTime: 3000, SpokenTime: 600, TopArtist: &models.MediaCountItem{Title: "Aurora", Count: 84}, TopTrack: &models.MediaCountItem{Title: "Runaway", Artist: "Aurora"}},
		FunFacts: []models.WrappedFunFact{
			{Key: "earliest_workout", Value: 428, Date: &early},
			{Key: "weekday_person", Value: 2, Share: &share},
			{Key: "something_new"},
		},
		Group: &models.WrappedGroup{ActiveUsers: 5, Percentile: 75, Twin: &models.WrappedTwin{User: models.PublicUser{FirstName: "Kari"}, SharedDays: 94}},
		Side:  &models.WrappedSide{Workouts: 85, DurationSeconds: &sideDuration, Top: &models.WrappedSideType{Name: "Walking"}},
	}

	payload := buildWrappedAIPayload(w, "Ola")
	if payload.UserFirstName != "Ola" || payload.Year != 2025 || payload.Period != "the whole of 2025 (the year is over)" {
		t.Errorf("payload header = %+v", payload)
	}
	want := []string{
		"You logged 120 workouts on 100 different days.",
		"That added up to 7 h of training.",
		"You covered 1005 km and 12.5 miles.",
		"Compared with the same part of 2024: workouts up 20%, active days up 25% and time up 40%.",
		"You worked out more than 75% of the other people on the app.",
		"You broke 3 personal records, and 2 of them still stand as your best ever.",
		"Your best new records: best 5 km in Run, 24:05; estimated one-rep max in Low Row, 84 kg; heaviest set in Low Row, 68 kg × 10.",
		"Your busiest month was November, with 29 workouts.",
		"You trained most on Mondays.",
		"You worked out 6 days in a row at most, and in 40 weeks in a row.",
		"Your top activities were Run (50 times, 25 h) and Plank (7 times).",
		"You tried Swim for the first time, on 3 June.",
		"Your longest distance was 21.1 km, Run on 14 September.",
		"You lifted 344000 kg in total, over 900 sets and 8115 reps.",
		"Your heaviest set was 68 kg × 10, Low Row.",
		"Your highest heart rate was 192 bpm, during Bicycling on 1 February.",
		"You climbed 1234.6 m in total.",
		"Your hardest workout was Run on 11 April: 2 h 1 min at 150 bpm on average.",
		"In the seasons you were in (Spring), you reached the weekly goal in 7 of 8 weeks (88%), with a longest streak of 5 weeks in one season.",
		`You earned 4 achievements (2 different): "Joker" (3 times) and "One of us".`,
		"You listened to 60 minutes of music and audio while working out; your top artist was Aurora, with 84 plays, and your top song Runaway by Aurora.",
		"Your earliest workout started at 07:08, on 17 March.",
		"You are a Tuesday person: 40% of your workouts were on a Tuesday.",
		"Your training twin is Kari, who worked out on 94 of the same days as you.",
		"Separately from your training, you also logged 130 h of Walking, which you don't count toward your goal.",
	}
	if strings.Join(payload.Facts, "\n") != strings.Join(want, "\n") {
		t.Errorf("facts =\n%s\nwant\n%s", strings.Join(payload.Facts, "\n"), strings.Join(want, "\n"))
	}
	raw, err := json.Marshal(payload)
	if err != nil || !strings.Contains(string(raw), `"period":"the whole of 2025`) || !strings.Contains(string(raw), `"facts":[`) {
		t.Errorf("payload JSON = %s (%v)", raw, err)
	}

	// The running year, a standing below half and the sections that are missing stay out.
	w.Group.Percentile = 30
	sparse := buildWrappedAIPayload(models.WrappedYear{Year: 2026, SoFar: true, Totals: models.WrappedTotals{Workouts: 1, ActiveDays: 1}, Group: w.Group}, "Ola")
	wantSparse := []string{
		"You logged 1 workout on 1 different day.",
		"Your training twin is Kari, who worked out on 94 of the same days as you.",
	}
	if sparse.Period != "2026 so far (the year isn't over yet)" || strings.Join(sparse.Facts, "\n") != strings.Join(wantSparse, "\n") {
		t.Errorf("sparse payload = %+v", sparse)
	}

	// Sick leave and the wheel are told only when they happened.
	wheel := buildWrappedAIPayload(models.WrappedYear{Seasons: &models.WrappedSeasons{Seasons: []string{"A", "B"}, WeeksJudged: 2, WeeksMet: 1, PercentMet: 50, BestStreak: 1, SickLeaveWeeks: 1, SpinsWon: 2, SpinsLost: 1}}, "Ola")
	for _, fact := range []string{
		"In the seasons you were in (A and B), you reached the weekly goal in 1 of 2 weeks (50%), with a longest streak of 1 week in one season.",
		"You took sick leave for 1 week.",
		"You won the prize on the wheel 2 times.",
		"You had to spin the wheel 1 time for missing your goal.",
	} {
		if !strings.Contains(strings.Join(wheel.Facts, "\n"), fact) {
			t.Errorf("seasons facts = %v, want %q", wheel.Facts, fact)
		}
	}
}

// The workouts that don't count toward the goal are told apart from the training, in every shape
// the side section comes in; a year with only those has no training totals to tell.
func TestWrappedAISideFact(t *testing.T) {
	hours := models.Seconds(130 * 3600)
	walking := &models.WrappedSideType{Name: "Walking"}
	cases := []struct {
		side *models.WrappedSide
		want string
	}{
		{nil, ""},
		{&models.WrappedSide{Workouts: 85, DurationSeconds: &hours, Top: walking}, "Separately from your training, you also logged 130 h of Walking, which you don't count toward your goal."},
		{&models.WrappedSide{Workouts: 85, DurationSeconds: &hours, Top: walking, OtherTypes: 2}, "Separately from your training, you also logged 130 h of other activity, mostly Walking, which you don't count toward your goal."},
		{&models.WrappedSide{Workouts: 85, DurationSeconds: &hours}, "Separately from your training, you also logged 130 h of other activity, which you don't count toward your goal."},
		{&models.WrappedSide{Workouts: 85, Top: walking}, "Separately from your training, you also logged 85 other workouts, mostly Walking, which you don't count toward your goal."},
		{&models.WrappedSide{Workouts: 1}, "Separately from your training, you also logged 1 other workout, which you don't count toward your goal."},
	}
	for _, c := range cases {
		if got := wrappedAISideFact(c.side); got != c.want {
			t.Errorf("side fact = %q, want %q", got, c.want)
		}
	}

	onlySide := buildWrappedAIPayload(models.WrappedYear{Year: 2025, Calendar: &models.WrappedCalendar{}, Side: cases[1].side}, "Ola")
	if len(onlySide.Facts) != 1 || onlySide.Facts[0] != cases[1].want {
		t.Errorf("facts for a year of only side workouts = %v", onlySide.Facts)
	}
}

func TestWrappedAIFormatters(t *testing.T) {
	for seconds, want := range map[models.Seconds]string{0: "0 min", 59: "1 min", 2700: "45 min", 3600: "1 h", 3900: "1 h 5 min"} {
		if got := formatAIDuration(seconds); got != want {
			t.Errorf("formatAIDuration(%d) = %q, want %q", seconds, got, want)
		}
	}
	for value, want := range map[float64]string{12: "12", 12.04: "12", 12.25: "12.3", 0.5: "0.5"} {
		if got := formatAINumber(value); got != want {
			t.Errorf("formatAINumber(%v) = %q, want %q", value, got, want)
		}
	}
	cases := []struct {
		key, kind string
		entry     models.PersonalRecordEntry
		want      string
	}{
		{"effort_42195", "time", models.PersonalRecordEntry{Value: 6730}, "1:52:10"},
		{"longest_duration", "duration", models.PersonalRecordEntry{Value: 5400}, "1 h 30 min"},
		{"longest_distance", "distance", models.PersonalRecordEntry{Value: 21.1, Unit: "km"}, "21.1 km"},
		{"most_elevation", "elevation", models.PersonalRecordEntry{Value: 812}, "812 m"},
		{"most_reps", "reps", models.PersonalRecordEntry{Value: 30}, "30 reps"},
	}
	for _, c := range cases {
		if got := formatAIRecordValue(c.key, c.kind, c.entry); got != c.want {
			t.Errorf("formatAIRecordValue(%s) = %q, want %q", c.key, got, c.want)
		}
	}
	date := wDay(2025, 12, 1)
	facts := map[string]models.WrappedFunFact{
		"You worked out on New Year's Day.":               {Key: "new_years_day"},
		"You worked out on Christmas Eve.":                {Key: "christmas_eve"},
		"Your latest workout started at 21:30.":           {Key: "latest_workout", Value: 1290},
		"Your longest workout lasted 3 h, on 1 December.": {Key: "longest_workout", Value: 10800, Date: &date},
		"Your busiest week had 9 workouts.":               {Key: "busiest_week", Value: 9},
		"You are a Sunday person.":                        {Key: "weekday_person", Value: 0},
		"":                                                {Key: "something_new"},
	}
	for want, fact := range facts {
		if got := formatAIFunFact(fact); got != want {
			t.Errorf("formatAIFunFact(%s) = %q, want %q", fact.Key, got, want)
		}
	}
	if percentChange(5, 0) != 0 || percentChange(15, 10) != 50 || percentChange(5, 10) != -50 {
		t.Error("percentChange is off")
	}
	if changePhrase("workouts", 15, 10) != "workouts up 50%" || changePhrase("time", 5, 10) != "time down 50%" || changePhrase("active days", 4, 4) != "active days the same" {
		t.Error("changePhrase is off")
	}

	// The standing at the top is a finished sentence.
	top := buildWrappedAIPayload(models.WrappedYear{Group: &models.WrappedGroup{ActiveUsers: 3, Percentile: 100}}, "Ola")
	if !strings.Contains(strings.Join(top.Facts, "\n"), "You worked out more than anyone else on the app.") {
		t.Errorf("facts at the top = %v", top.Facts)
	}
	if joinAnd(nil) != "" || joinAnd([]string{"a"}) != "a" || joinAnd([]string{"a", "b", "c"}) != "a, b and c" {
		t.Error("joinAnd is off")
	}
}

func TestTidySummary(t *testing.T) {
	cases := map[string]string{
		"  you did well. great year!  ":                     "You did well. Great year!",
		"one. two. three. four. five. six. seven.":          "One. Two. Three. Four. Five.",
		"1,005 km covered. that's 3.7 times the road west.": "1,005 km covered. That's 3.7 times the road west.",
		"what a year? yes! keep going":                      "What a year? Yes! Keep going",
		"Ending without a full stop":                        "Ending without a full stop",
		"":                                                  "",
		"æ is lower case. øyvind too.":                      "Æ is lower case. Øyvind too.",
	}
	for in, want := range cases {
		if got := tidySummary(in, 5); got != want {
			t.Errorf("tidySummary(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWrappedAIAPI(t *testing.T) {
	h := newAPIHarness(t)
	user, token := h.user("wrapped-ai@stats.test", false)
	twin, _ := h.user("wrapped-ai-twin@stats.test", false)
	third, _ := h.user("wrapped-ai-third@stats.test", false)
	run := actionIDByStravaName(t, "Run")
	resetWrappedAICache()
	t.Cleanup(resetWrappedAICache)

	year := time.Now().Year()
	path := "/api/auth/wrapped/ai?year=" + strconv.Itoa(year)
	jan := wDay(year, 1, 1)
	seedWorkout(t, user.ID, jan, true, seedActivity{actionID: run, kind: "moving", distance: 10, seconds: 3000})
	for day := 0; day < 3; day++ {
		if day > 0 {
			seedWorkout(t, user.ID, jan.AddDate(0, 0, day), true)
		}
		seedWorkout(t, twin.ID, jan.AddDate(0, 0, day), true)
	}
	seedWorkout(t, third.ID, jan.AddDate(0, 0, 5), true)

	// Disabled: not found, and nothing is called.
	h.expect(http.StatusNotFound, "GET", path, token, nil)

	fake := withOllama(t)

	summary := h.ok("GET", path, token, nil)
	if summary["summary"] != "Nice Tuesday work!" {
		t.Errorf("summary = %v, want the trimmed model reply", summary["summary"])
	}
	if fake.requests() != 1 {
		t.Fatalf("model calls = %d, want 1", fake.requests())
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(fake.payloads[0]), &payload); err != nil {
		t.Fatalf("payload is not JSON: %v\n%s", err, fake.payloads[0])
	}
	if payload["user_first_name"] != user.FirstName || !strings.Contains(fake.payloads[0], "You logged 3 workouts") || !strings.HasSuffix(fmt.Sprint(payload["period"]), "so far (the year isn't over yet)") {
		t.Errorf("payload = %s", fake.payloads[0])
	}
	if !strings.Contains(fake.payloads[0], "Your training twin is "+twin.FirstName+",") {
		t.Errorf("payload has no training twin: %s", fake.payloads[0])
	}

	// The same facts come from the cache; new facts are written again.
	h.ok("GET", path, token, nil)
	if fake.requests() != 1 {
		t.Errorf("model calls after a cached read = %d, want still 1", fake.requests())
	}
	seedWorkout(t, user.ID, jan.AddDate(0, 0, 10), true)
	h.ok("GET", path, token, nil)
	if fake.requests() != 2 {
		t.Errorf("model calls after new data = %d, want 2", fake.requests())
	}

	// An empty year has no summary and costs no model call.
	if empty := h.ok("GET", "/api/auth/wrapped/ai?year=2001", token, nil); empty["summary"] != "" {
		t.Errorf("empty year summary = %v, want empty", empty["summary"])
	}
	if fake.requests() != 2 {
		t.Errorf("model calls after an empty year = %d, want still 2", fake.requests())
	}

	// A failing or empty model answer is a 502 and isn't cached.
	seedWorkout(t, user.ID, wDay(year-1, 5, 5), true)
	lastYear := "/api/auth/wrapped/ai?year=" + strconv.Itoa(year-1)
	fake.mutex.Lock()
	fake.status = http.StatusInternalServerError
	fake.mutex.Unlock()
	h.expect(http.StatusBadGateway, "GET", lastYear, token, nil)
	fake.mutex.Lock()
	fake.status, fake.body = http.StatusOK, `{"choices":[{"message":{"content":"   "}}]}`
	fake.mutex.Unlock()
	h.expect(http.StatusBadGateway, "GET", lastYear, token, nil)
	wrappedAICacheMu.RLock()
	_, cached := wrappedAICache[user.ID.String()+"|"+strconv.Itoa(year-1)]
	wrappedAICacheMu.RUnlock()
	if cached {
		t.Error("a failed summary was cached")
	}

	for _, bad := range []string{"1999", strconv.Itoa(year + 1), "next"} {
		h.expect(http.StatusBadRequest, "GET", "/api/auth/wrapped/ai?year="+bad, token, nil)
	}
	h.expect(http.StatusUnauthorized, "GET", path, "", nil)
}
