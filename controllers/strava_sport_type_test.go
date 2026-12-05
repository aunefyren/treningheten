package controllers

import (
	"testing"

	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

// TestStravaSyncKeepsUserAction covers the rule that lets an activity type picked in
// Treningheten survive a Strava sync until the sport type changes on Strava.
func TestStravaSyncKeepsUserAction(t *testing.T) {
	run, walk, workout := uuid.New(), uuid.New(), uuid.New()
	op := func(actionID *uuid.UUID, sportType string) *models.Operation {
		return &models.Operation{ActionID: actionID, StravaSportType: sportType}
	}

	tests := []struct {
		name      string
		old       *models.Operation
		sportType string
		want      bool
	}{
		{"new activity", nil, "Run", false},
		{"no stored type", op(nil, "Run"), "Run", false},
		{"stored type is Strava's", op(&run, "Run"), "Run", false},
		{"user picked another type", op(&walk, "Run"), "Run", true},
		{"user picked another type before the column existed", op(&walk, ""), "Run", true},
		{"sport type changed on Strava", op(&walk, "Run"), "Hike", false},
		// The Workout fallback is never the user's choice: a VirtualRide that landed there
		// before the variants gets its mapping on the next sync.
		{"Workout fallback before the column existed", op(&workout, ""), "VirtualRide", false},
		{"Workout fallback with the sport type stored", op(&workout, "VirtualRide"), "VirtualRide", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := stravaSyncKeepsUserAction(tt.old, run, &workout, tt.sportType); got != tt.want {
				t.Errorf("stravaSyncKeepsUserAction = %v, want %v", got, tt.want)
			}
		})
	}
}
