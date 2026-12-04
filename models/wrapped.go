package models

import (
	"time"

	"github.com/google/uuid"
)

// Wrapped is the year-in-review story (docs/wrapped.md). Every section is a pointer that the
// server leaves nil when the user's data for the year does not support it; the page renders
// only the sections that are present, in a fixed order.

// WrappedYear is one user's calendar year.
type WrappedYear struct {
	Year  int       `json:"year"`
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	// SoFar is true for the current year, which has not finished yet.
	SoFar bool `json:"so_far"`
	// Empty is true when the user has no workouts in the year; every section is then nil.
	Empty bool `json:"empty"`
	// AvailableYears are the years the user has workouts in, newest first, for the year picker.
	AvailableYears []int              `json:"available_years"`
	DataQuality    WrappedDataQuality `json:"data_quality"`

	// Totals and the sections below count only workouts that count toward the goal, except
	// Records, Effort, Seasons, Achievements and Soundtrack, which read every workout. Side
	// sums up the rest (docs/wrapped.md#what-counts).
	Totals       WrappedTotals          `json:"totals"`
	Side         *WrappedSide           `json:"side"`
	Previous     *WrappedTotals         `json:"previous"`
	Calendar     *WrappedCalendar       `json:"calendar"`
	Mix          *WrappedMix            `json:"mix"`
	Distance     *WrappedDistance       `json:"distance"`
	Strength     *WrappedStrength       `json:"strength"`
	Records      *WrappedRecords        `json:"records"`
	Effort       *WrappedEffort         `json:"effort"`
	Seasons      *WrappedSeasons        `json:"seasons"`
	Achievements *WrappedAchievements   `json:"achievements"`
	Soundtrack   *ActionMediaStatistics `json:"soundtrack"`
	FunFacts     []WrappedFunFact       `json:"fun_facts"`
	Group        *WrappedGroup          `json:"group"`
}

// WrappedDataQuality says which kinds of data the year has, so the page can word its copy.
type WrappedDataQuality struct {
	HasDurations bool `json:"has_durations"`
	HasDistance  bool `json:"has_distance"`
	HasSets      bool `json:"has_sets"`
	HasHeartrate bool `json:"has_heartrate"`
	HasMedia     bool `json:"has_media"`
}

// WrappedTotals are the headline numbers. DurationSeconds is nil when too few workouts carry a
// duration for the total to mean anything.
type WrappedTotals struct {
	Workouts        int          `json:"workouts"`
	ActiveDays      int          `json:"active_days"`
	DurationSeconds *int64       `json:"duration_seconds"`
	Distances       []UnitAmount `json:"distances"`
}

// WrappedSide sums up the year's workouts that don't count toward the goal, such as walks a
// user excluded. DurationSeconds follows the same rule as WrappedTotals. Top is the activity
// type with the most time, nil when none of the workouts has a type; OtherTypes counts the rest.
type WrappedSide struct {
	Workouts        int              `json:"workouts"`
	DurationSeconds *int64           `json:"duration_seconds"`
	Top             *WrappedSideType `json:"top"`
	OtherTypes      int              `json:"other_types"`
}

type WrappedSideType struct {
	ActionID        uuid.UUID `json:"action_id"`
	Name            string    `json:"name"`
	Activities      int       `json:"activities"`
	DurationSeconds int64     `json:"duration_seconds"`
}

// WrappedCalendar is the year as a grid of days.
type WrappedCalendar struct {
	// Days holds the goal-counting workouts on each day of the year, index 0 being January 1.
	Days []int `json:"days"`
	// SideDays holds the other workouts on each day, parallel to Days.
	SideDays          []int `json:"side_days"`
	BusiestMonth      int   `json:"busiest_month" jsonschema:"1 = January"`
	BusiestMonthCount int   `json:"busiest_month_workouts"`
	FavouriteWeekday  int   `json:"favourite_weekday" jsonschema:"0 = Sunday, as in JavaScript"`
	FavouriteCount    int   `json:"favourite_weekday_workouts"`
	LongestDayStreak  int   `json:"longest_day_streak"`
	LongestWeekStreak int   `json:"longest_week_streak"`
}

// WrappedMix is the activity types of the year.
type WrappedMix struct {
	Top      []StatisticsMixItem `json:"top"`
	Distinct int                 `json:"distinct"`
	// NewActivity is the activity type most recently tried for the first time this year.
	NewActivity *WrappedNewActivity `json:"new_activity"`
}

type WrappedNewActivity struct {
	ActionID  uuid.UUID `json:"action_id"`
	Name      string    `json:"name"`
	FirstDate time.Time `json:"first_date"`
}

// WrappedBest is one standout activity or set.
type WrappedBest struct {
	Value         float64   `json:"value"`
	Unit          string    `json:"unit"`
	Reps          *float64  `json:"reps,omitempty"`
	ActionName    string    `json:"action_name"`
	Date          time.Time `json:"date"`
	ExerciseDayID uuid.UUID `json:"exercise_day_id"`
}

type WrappedDistance struct {
	Totals  []UnitAmount `json:"totals"`
	Longest *WrappedBest `json:"longest"`
}

type WrappedStrength struct {
	Volume      []UnitAmount `json:"volume" jsonschema:"weight × reps over every set, per weight unit"`
	Repetitions float64      `json:"repetitions"`
	Sets        int          `json:"sets"`
	Heaviest    *WrappedBest `json:"heaviest"`
}

// WrappedRecords are the personal records broken during the year.
type WrappedRecords struct {
	Count        int             `json:"count"`
	AllTimeCount int             `json:"all_time_count"`
	Top          []WrappedRecord `json:"top"`
}

// WrappedRecord is the best a record reached during the year. Previous is the best it beat,
// which may be from an earlier year; AllTimeRecord is true when nothing has beaten it since.
type WrappedRecord struct {
	ActionID      uuid.UUID            `json:"action_id"`
	ActionName    string               `json:"action_name"`
	Key           string               `json:"key"`
	Label         string               `json:"label"`
	Kind          string               `json:"kind"`
	Sport         string               `json:"sport,omitempty"`
	Current       PersonalRecordEntry  `json:"current"`
	Previous      *PersonalRecordEntry `json:"previous"`
	Improvements  int                  `json:"improvements"`
	AllTimeRecord bool                 `json:"all_time_record"`
}

type WrappedEffort struct {
	MaxHeartrate   *WrappedBest `json:"max_heartrate"`
	ElevationGainM *float64     `json:"elevation_gain_m"`
	// Hardest is the activity with the most heartbeats: average heart rate × minutes.
	Hardest *WrappedHardest `json:"hardest"`
}

type WrappedHardest struct {
	ActionName      string    `json:"action_name"`
	Date            time.Time `json:"date"`
	ExerciseDayID   uuid.UUID `json:"exercise_day_id"`
	DurationSeconds int64     `json:"duration_seconds"`
	AvgHeartrate    int       `json:"avg_heartrate"`
	Heartbeats      int64     `json:"heartbeats"`
}

// WrappedSeasons is the competitive chapter: the season weeks that fall in the year.
type WrappedSeasons struct {
	Seasons        []string `json:"seasons"`
	WeeksJudged    int      `json:"weeks_judged" jsonschema:"finished weeks, sick-leave weeks left out"`
	WeeksMet       int      `json:"weeks_met"`
	PercentMet     int      `json:"percent_met"`
	BestStreak     int      `json:"best_streak" jsonschema:"longest run of met weeks inside the year"`
	SickLeaveWeeks int      `json:"sick_leave_weeks"`
	SpinsLost      int      `json:"spins_lost" jsonschema:"wheel spins the user had to take"`
	SpinsWon       int      `json:"spins_won" jsonschema:"wheel spins the user was drawn as winner of"`
}

// WrappedAchievements counts every time an achievement was given (Count) but lists each
// achievement once (Items, Unique of them): stackable ones are given again and again.
type WrappedAchievements struct {
	Count  int                  `json:"count"`
	Unique int                  `json:"unique"`
	Items  []WrappedAchievement `json:"items"`
}

// WrappedAchievement is one achievement given Times times during the year, first at GivenAt.
type WrappedAchievement struct {
	ID            uuid.UUID `json:"id"`
	Name          string    `json:"name"`
	Category      string    `json:"category"`
	CategoryColor string    `json:"category_color"`
	Times         int       `json:"times"`
	GivenAt       time.Time `json:"given_at"`
}

// WrappedFunFact is one surprising fact. Key names the fact; the page writes the sentence.
type WrappedFunFact struct {
	Key   string     `json:"key" jsonschema:"earliest_workout, latest_workout, new_years_day, christmas_eve, weekday_person, longest_workout or busiest_week"`
	Value float64    `json:"value" jsonschema:"minutes after midnight for times, seconds for longest_workout, workouts for busiest_week, the weekday (0 = Sunday) for weekday_person"`
	Share *int       `json:"share,omitempty" jsonschema:"percent of the year's workouts, for weekday_person"`
	Date  *time.Time `json:"date,omitempty"`
}

// WrappedGroup compares the user with everyone active on Treningheten in the year.
type WrappedGroup struct {
	ActiveUsers int `json:"active_users"`
	// Percentile is the share of the other active users with fewer workouts.
	Percentile int          `json:"percentile"`
	Twin       *WrappedTwin `json:"twin"`
}

// WrappedTwin is the user who most often trained on the same days.
type WrappedTwin struct {
	User       PublicUser `json:"user"`
	SharedDays int        `json:"shared_days"`
}

// UserWorkoutDay is one exercise day with visible workouts, for the group comparisons.
type UserWorkoutDay struct {
	UserID   uuid.UUID `json:"user_id"`
	Date     time.Time `json:"date"`
	Workouts int       `json:"workouts"`
}
