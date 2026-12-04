package controllers

import (
	"math"
	"testing"

	"github.com/aunefyren/treningheten/models"
)

// The MCP summary and its raw speed series follow the recorded distance of a treadmill run
// without GPS, so an LLM reading both sees one consistent pace (see models.CalibratedStreams).
func TestAssembleWorkoutStreams_CalibratesTreadmillRun(t *testing.T) {
	h := newAPIHarness(t)
	user, _ := h.user("mcp-treadmill@streams.test", false)
	run := actionIDByStravaName(t, "Run")

	times := make([]int, 3001)
	velocity := make([]float64, 3001)
	for i := range times {
		times[i] = i
		velocity[i] = 2.94
	}
	streams := &models.StravaActivityStreams{Time: &models.StravaStream[int]{Data: times}, VelocitySmooth: &models.StravaStream[float64]{Data: velocity}}
	ids := seedWorkout(t, user.ID, daysAgo(1), true, seedActivity{actionID: run, kind: "moving", distance: 10, seconds: 3000, streams: streams})

	out, err := assembleWorkoutStreams(user.ID, ids[0], 0, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	summary := out.StreamSummary
	if summary.DistanceCalibration == nil || summary.Speed == nil || summary.Speed.AvgKmh != 12.0 {
		t.Fatalf("summary speed %+v, calibration %v; want 12.0 km/h, calibrated", summary.Speed, summary.DistanceCalibration)
	}
	if out.Series == nil || len(out.Series.SpeedKmh) == 0 {
		t.Fatal("no speed series")
	}
	for i, kmh := range out.Series.SpeedKmh {
		if math.Abs(kmh-12.0) > 0.05 {
			t.Fatalf("series speed[%d] = %v km/h, want 12.0", i, kmh)
		}
	}

	// The stored stream stays as the watch recorded it.
	streamContext, err := loadActivityStreamContext(user.ID, ids[0])
	if err != nil || streamContext.streams == nil || streamContext.streams.VelocitySmooth.Data[0] != 2.94 {
		t.Errorf("stored stream changed: %v", err)
	}
}
