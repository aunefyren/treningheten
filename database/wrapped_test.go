package database

import (
	"testing"
	"time"

	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

func TestGetMediaPlaybackForUserBetweenDates(t *testing.T) {
	newTestDB(t)
	user := makeTestUser(t, "wrapped-media@test.dev", nil)
	other := makeTestUser(t, "wrapped-media-other@test.dev", nil)

	jan := time.Date(2025, 1, 1, 0, 0, 0, 0, time.Local)
	dec := time.Date(2025, 12, 31, 0, 0, 0, 0, time.Local)

	first, _ := statsWorkout(t, user.ID, jan, nil, "")
	last, _ := statsWorkout(t, user.ID, dec, nil, "")
	before, _ := statsWorkout(t, user.ID, jan.AddDate(0, 0, -1), nil, "")
	hidden, _ := statsWorkout(t, user.ID, jan.AddDate(0, 1, 0), nil, "")
	disableRow(t, &models.Exercise{}, hidden)
	theirs, _ := statsWorkout(t, other.ID, jan.AddDate(0, 2, 0), nil, "")

	for _, row := range []models.MediaPlayback{
		makeMediaPlayback(last, "spotify", "Last song", dec.Add(18*time.Hour)),
		makeMediaPlayback(first, "spotify", "First song", jan.Add(9*time.Hour)),
		makeMediaPlayback(before, "spotify", "Last year", jan.Add(-6*time.Hour)),
		makeMediaPlayback(hidden, "spotify", "Hidden", jan.AddDate(0, 1, 0)),
		makeMediaPlayback(theirs, "spotify", "Someone else", jan.AddDate(0, 2, 0)),
	} {
		row := row
		insertRow(t, &row)
	}

	playback, err := GetMediaPlaybackForUserBetweenDates(user.ID, jan, dec)
	if err != nil {
		t.Fatal(err)
	}
	if len(playback) != 2 || playback[0].Title != "First song" || playback[1].Title != "Last song" {
		titles := []string{}
		for _, row := range playback {
			titles = append(titles, row.Title)
		}
		t.Errorf("playback = %v, want the first and last day of the year, oldest first", titles)
	}
}

func TestGetWorkoutDaysForAllUsersBetweenDates(t *testing.T) {
	newTestDB(t)
	alice := makeTestUser(t, "wrapped-days-a@test.dev", nil)
	bob := makeTestUser(t, "wrapped-days-b@test.dev", nil)
	gone := makeTestUser(t, "wrapped-days-gone@test.dev", nil)
	disableRow(t, &models.User{}, gone.ID)

	jan := time.Date(2025, 1, 1, 0, 0, 0, 0, time.Local)
	dec := time.Date(2025, 12, 31, 0, 0, 0, 0, time.Local)

	// Two workouts on one day for Alice, one for Bob; a hidden one, one out of range, a
	// disabled user's and workouts that don't count toward the goal are all left out.
	day := makeDay(t, alice.ID, jan)
	for i := 0; i < 3; i++ {
		exercise := models.Exercise{ExerciseDayID: day.ID, Enabled: true, IsOn: true}
		exercise.ID = uuid.New()
		insertRow(t, &exercise)
		if i == 2 {
			if err := SetExerciseCountsTowardGoal(exercise.ID, false); err != nil {
				t.Fatal(err)
			}
		}
	}
	walk, _ := statsWorkout(t, bob.ID, jan.AddDate(0, 5, 0), nil, "")
	if err := SetExerciseCountsTowardGoal(walk, false); err != nil {
		t.Fatal(err)
	}
	statsWorkout(t, bob.ID, dec, nil, "")
	hidden, _ := statsWorkout(t, bob.ID, jan.AddDate(0, 3, 0), nil, "")
	disableRow(t, &models.Exercise{}, hidden)
	statsWorkout(t, bob.ID, dec.AddDate(0, 0, 1), nil, "")
	statsWorkout(t, gone.ID, jan, nil, "")

	rows, err := GetWorkoutDaysForAllUsersBetweenDates(jan, dec)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want Alice's and Bob's days", rows)
	}
	if rows[0].UserID != alice.ID || rows[0].Workouts != 2 {
		t.Errorf("first row = %+v, want Alice with 2 workouts", rows[0])
	}
	if rows[1].UserID != bob.ID || rows[1].Workouts != 1 {
		t.Errorf("second row = %+v, want Bob with 1 workout", rows[1])
	}
}
