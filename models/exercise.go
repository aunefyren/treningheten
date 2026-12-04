package models

import (
	"time"

	"github.com/google/uuid"
)

type ExerciseDay struct {
	GormModel
	Date    time.Time  `json:"date" gorm:"not null"`
	Note    string     `json:"note"`
	Enabled bool       `json:"enabled" gorm:"not null; default: true"`
	GoalID  *uuid.UUID `json:"" gorm:"type:varchar(100);default: null; null;"`
	Goal    *Goal      `json:"goal" gorm:""`
	UserID  *uuid.UUID `json:"" gorm:"type:varchar(100);"`
	// Never serialized: this is the GORM association, and rows like this one reach response
	// bodies embedded in other structures (models.Week carries []Goal, for one). It marshals
	// as an empty object today only because nothing preloads it — accidental safety. The
	// read path hands out models.PublicUser instead. See docs/security.md, S15.
	User *User `json:"-" gorm:"not null"`
}

type ExerciseDayObject struct {
	GormModel
	Date             time.Time        `json:"date"`
	Note             string           `json:"note"`
	Enabled          bool             `json:"enabled"`
	Goal             *GoalObject      `json:"goal"`
	User             PublicUser       `json:"user"`
	ExerciseInterval int              `json:"exercise_interval"`
	Exercises        []ExerciseObject `json:"exercises"`
}

// ExerciseDayWeek is the week around one day, for the day page's header: the counted
// workouts, which days can still be logged, and the result in every season the user had a
// goal in that week. See docs/exercises.md, "Day header".
type ExerciseDayWeek struct {
	Workouts     int                     `json:"workouts"`
	WorkoutLimit int                     `json:"workout_limit"`
	Loggable     bool                    `json:"loggable"`
	Days         []ExerciseDayWeekDay    `json:"days"`
	Seasons      []ExerciseDayWeekSeason `json:"seasons"`
}

// ExerciseDayWeekDay is one weekday. ID is nil where no day row exists yet; rows for the
// current week are created on demand by GET /exercise-days/week?weekDay=n.
type ExerciseDayWeekDay struct {
	ID       *uuid.UUID `json:"id"`
	Date     time.Time  `json:"date"`
	Workouts int        `json:"workouts"`
	Loggable bool       `json:"loggable"`
}

// ExerciseDayWeekSeason is the week's result in one season, as the leaderboard computes it.
type ExerciseDayWeekSeason struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	Goal       int       `json:"goal"`
	Workouts   int       `json:"workouts"`
	Completion float64   `json:"completion"`
	SickLeave  bool      `json:"sick_leave"`
	// GoalMet includes saved workouts; CarryUsed is how many the week used
	// (docs/flexible-workouts.md).
	GoalMet   bool `json:"goal_met"`
	CarryUsed int  `json:"carry_used"`
}

type ExerciseDayUpdateRequest struct {
	Note string `json:"note" sanitize:"trim"`
}

type Exercise struct {
	GormModel
	Note     string   `json:"note"`
	Duration *Seconds `json:"duration"`
	Enabled  bool     `json:"enabled" gorm:"not null; default: true"`
	IsOn     bool     `json:"is_on" gorm:"not null; default: true"`
	// CountsTowardGoal decides whether this session tallies toward the weekly goal,
	// season streak and personal streak. Distinct from IsOn (a reversible builder
	// soft-delete): a session can be fully "on" and visible in the activity feed yet
	// not count (e.g. an imported walk). Snapshotted at creation; later flipped via the
	// builder, or re-snapshotted when a Strava sport type changes. See docs/data-model.md.
	CountsTowardGoal bool `json:"counts_toward_goal" gorm:"not null; default: true"`
	// Private hides this session from everyone else — it is left out of every activity
	// feed and profile view, while staying fully visible to its owner and still counting
	// toward the goal, season streak and leaderboard. Provider-neutral: Strava mirrors its
	// own privacy setting onto it on every sync, other sources set it manually.
	// See docs/data-model.md.
	Private       bool        `json:"private" gorm:"not null; default: false"`
	ExerciseDayID uuid.UUID   `json:"" gorm:"type:varchar(100);"`
	ExerciseDay   ExerciseDay `json:"exercise_day" gorm:"not null"`
	Time          *time.Time  `json:"time"`
	HevyWorkoutID *string     `json:"hevy_workout_id" gorm:"default: null"`
	// MediaRetrievedAt is the per-session media-pull guard. A non-null value
	// distinguishes "pulled, found nothing" from "never pulled", which drives the
	// re-pull button state. Lives on the session because the soundtrack is matched
	// against the session window, not per operation (see docs/media.md).
	MediaRetrievedAt *time.Time `json:"media_retrieved_at" gorm:"default: null"`
	// MediaSettled marks that the one-time delayed "settle" re-pull has run (or that
	// the session was retired from it — no trustworthy window, or already old at first
	// pull). The reconcile cron does a single settle pass to catch providers whose
	// history lags (Spotify); once true it's left alone (see docs/media.md).
	MediaSettled bool `json:"media_settled" gorm:"not null; default: false"`
	// SupersededByID marks an imported session hidden as a duplicate of a higher-priority
	// source's session (Enabled is false while it is set). Distinguishes "hidden duplicate,
	// restorable" from "deleted" — see docs/activity-dedup.md.
	SupersededByID *uuid.UUID `json:"superseded_by_id" gorm:"type:varchar(100);default: null"`
}

type ExerciseUpdateRequest struct {
	Note     string   `json:"note" sanitize:"trim"`
	IsOn     bool     `json:"is_on"`
	Duration *Seconds `json:"duration"`
	Time     string   `json:"time" sanitize:"trim"`
	// CountsTowardGoal is a pointer so an omitted field leaves the stored value
	// untouched — existing update callers that don't send it must not zero it.
	CountsTowardGoal *bool `json:"counts_toward_goal"`
	// Private follows the same nil-means-no-change rule as CountsTowardGoal.
	Private *bool `json:"private"`
}

type ExerciseCreationRequest struct {
	ExerciseDayID uuid.UUID `json:"exercise_day_id"`
	Note          string    `json:"note" sanitize:"trim"`
	IsOn          bool      `json:"is_on"`
	Duration      *Seconds  `json:"duration"`
}

type ExerciseObject struct {
	GormModel
	Note             string   `json:"note"`
	Duration         *Seconds `json:"duration"`
	Enabled          bool     `json:"enabled"`
	IsOn             bool     `json:"is_on"`
	CountsTowardGoal bool     `json:"counts_toward_goal"`
	Private          bool     `json:"private"`
	// Partners are the users the owner tagged as having trained along (docs/partners.md).
	Partners      []PublicUser      `json:"partners"`
	ExerciseDay   uuid.UUID         `json:"exercise_day"`
	Operations    []OperationObject `json:"operations"`
	StravaID      []string          `json:"strava_id"`
	HevyWorkoutID *string           `json:"hevy_workout_id"`
	Time          time.Time         `json:"time"`
	// MediaPlayback is the listening timeline overlaid on this session, enriched
	// only when the media feature is enabled (see docs/media.md).
	MediaPlayback    []MediaPlaybackObject `json:"media_playback"`
	MediaRetrievedAt *time.Time            `json:"media_retrieved_at"`
	// Headline names the session (title, feed phrase, category, logos); see SessionHeadline.
	Headline SessionHeadline `json:"headline"`
}

type ExerciseDayCreationRequest struct {
	Date             time.Time `json:"date"`
	Note             string    `json:"note" sanitize:"trim"`
	ExerciseInterval int       `json:"exercise_interval"`
}

type Week struct {
	Days  []ExerciseDayObject `json:"days"`
	Goals []Goal              `json:"goals"`
}

type WeekCreationRequest struct {
	Days     []ExerciseDayCreationRequest `json:"days"`
	TimeZone string                       `json:"timezone" sanitize:"trim"`
}

type WeekFrequency struct {
	Monday    int `json:"monday"`
	Tuesday   int `json:"tuesday"`
	Wednesday int `json:"wednesday"`
	Thursday  int `json:"thursday"`
	Friday    int `json:"friday"`
	Saturday  int `json:"saturday"`
	Sunday    int `json:"sunday"`
}

type WeekResult struct {
	WeekNumber            int         `json:"week_number"`
	WeekYear              int         `json:"week_year"`
	WeekDate              time.Time   `json:"week_date"`
	UserID                uuid.UUID   `json:"user_id"`
	Goals                 []uuid.UUID `json:"goals"`
	DebtID                *uuid.UUID  `json:"debt_id"`
	ExercisePercentage    float64     `json:"exercise_percentage"`
	SickLeave             bool        `json:"sick_leave"`
	FullWeekParticipation bool        `json:"full_week_participation"`
}

type Activity struct {
	ExerciseID    uuid.UUID  `json:"id"`
	User          PublicUser `json:"user"`
	Time          time.Time  `json:"time"`
	StravaIDs     []string   `json:"strava_ids"`
	HevyWorkoutID *string    `json:"hevy_workout_id"`
	Actions       []Action   `json:"actions"`
	// Headline is the session's description, shared with the session view (see SessionHeadline).
	Headline SessionHeadline `json:"headline"`
	// Participants are the other people whose own sessions merged into this entry: a joint
	// workout, where each tagged the other. Empty for a solo entry. See docs/partners.md.
	Participants []PublicUser `json:"participants"`
	// Partners are the people tagged on the entry who didn't merge in, limited to the
	// viewer's own season peers; HiddenPartners counts the rest.
	Partners       []PublicUser `json:"partners"`
	HiddenPartners int          `json:"hidden_partners"`
}
