package controllers

import (
	"testing"

	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

// TestStravaSyncKeepsUserAction covers the rule that lets an activity type picked in
// Treningheten survive a Strava sync until the sport type changes on Strava.
func TestStravaSyncKeepsUserAction(t *testing.T) {
	run, walk := uuid.New(), uuid.New()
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
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := stravaSyncKeepsUserAction(tt.old, run, tt.sportType); got != tt.want {
				t.Errorf("stravaSyncKeepsUserAction = %v, want %v", got, tt.want)
			}
		})
	}
}
