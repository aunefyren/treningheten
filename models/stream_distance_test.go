package models

import (
	"math"
	"testing"
)

// treadmill builds a 1 Hz stream without GPS: seconds samples after t=0 at speedMps, so its
// integrated distance is seconds × speedMps.
func treadmill(seconds int, speedMps float64) *StravaActivityStreams {
	n := seconds + 1
	times := make([]int, n)
	velocity := make([]float64, n)
	for i := range times {
		times[i] = i
		velocity[i] = speedMps
	}
	return &StravaActivityStreams{
		Time:           &StravaStream[int]{Data: times},
		VelocitySmooth: &StravaStream[float64]{Data: velocity},
	}
}

func streamMeters(streams *StravaActivityStreams) float64 {
	n := StreamLength(streams)
	cum := CumulativeDistanceMeters(streams, StreamTimes(streams, n), n)
	return cum[n-1]
}

func ptr(v float64) *float64 { return &v }

func TestCalibratedStreams_ScalesCalibratedTreadmillRun(t *testing.T) {
	// The watch estimated 8.82 km over 50 minutes; the activity was corrected to 10.00 km.
	recorded := treadmill(3000, 2.94)
	calibrated, factor := CalibratedStreams(recorded, ptr(10.0))

	if want := 10000.0 / 8820.0; math.Abs(factor-want) > 1e-9 {
		t.Fatalf("factor = %v, want %v", factor, want)
	}
	if got := streamMeters(calibrated); math.Abs(got-10000) > 0.01 {
		t.Errorf("calibrated distance = %.3f m, want 10000", got)
	}
	if calibrated == recorded || calibrated.VelocitySmooth == recorded.VelocitySmooth {
		t.Fatal("calibration must return a copy, not the stored stream")
	}
	if recorded.VelocitySmooth.Data[10] != 2.94 || math.Abs(streamMeters(recorded)-8820) > 0.01 {
		t.Errorf("stored stream was modified: speed %v", recorded.VelocitySmooth.Data[10])
	}
	if calibrated.Time != recorded.Time {
		t.Error("channels other than velocity_smooth should be shared, not copied")
	}
}

func TestCalibratedStreams_LeavesStreamAlone(t *testing.T) {
	gps := treadmill(600, 3)
	gps.LatLng = &StravaStream[[]float64]{Data: make([][]float64, 601)}
	for i := range gps.LatLng.Data {
		gps.LatLng.Data[i] = []float64{59.9 + float64(i)*3/metresPerDegreeLat, 10.7}
	}
	noVelocity := treadmill(600, 3)
	noVelocity.VelocitySmooth = nil
	standing := treadmill(600, 0)

	cases := []struct {
		name     string
		streams  *StravaActivityStreams
		distance *float64
	}{
		{"nil streams", nil, ptr(10)},
		{"no recorded distance", treadmill(600, 3), nil},
		{"zero recorded distance", treadmill(600, 3), ptr(0)},
		{"negative recorded distance", treadmill(600, 3), ptr(-1)},
		{"GPS activity", gps, ptr(2.5)},
		{"no speed channel", noVelocity, ptr(2)},
		{"stream covers no distance", standing, ptr(2)},
		{"within tolerance (0.3%)", treadmill(600, 3), ptr(1.8 * 1.003)},
		{"exactly matching", treadmill(600, 3), ptr(1.8)},
		{"ratio above the sane band", treadmill(600, 3), ptr(1.8 * 3)},
		{"ratio below the sane band", treadmill(600, 3), ptr(1.8 * 0.3)},
		{"single sample", treadmill(0, 3), ptr(1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, factor := CalibratedStreams(tc.streams, tc.distance)
			if got != tc.streams || factor != 1 {
				t.Errorf("CalibratedStreams = (%p, %v), want the input unchanged with factor 1", got, factor)
			}
		})
	}
}

func TestCalibratedStreams_EdgesOfTheBand(t *testing.T) {
	// Just outside the tolerance and just inside the band both calibrate.
	for _, ratio := range []float64{1.006, 0.994, 1.99, 0.51} {
		if _, factor := CalibratedStreams(treadmill(600, 3), ptr(1.8*ratio)); math.Abs(factor-ratio) > 1e-9 {
			t.Errorf("ratio %v: factor = %v, want %v", ratio, factor, ratio)
		}
	}
}

func TestRecordedDistanceKm(t *testing.T) {
	if RecordedDistanceKm(nil, "km") != nil {
		t.Error("nil distance should stay nil")
	}
	if got := RecordedDistanceKm(ptr(10), "km"); got == nil || *got != 10 {
		t.Errorf("10 km = %v", got)
	}
	if got := RecordedDistanceKm(ptr(10), "miles"); got == nil || math.Abs(*got-16.09344) > 1e-9 {
		t.Errorf("10 miles = %v km", got)
	}
}

func TestDistanceToKm(t *testing.T) {
	cases := []struct {
		value float64
		unit  string
		want  float64
	}{
		{5, "km", 5},
		{5, "", 5},
		{5, "unknown", 5},
		{1, " Miles ", 1.609344},
		{1, "mi", 1.609344},
		{1500, "m", 1.5},
		{1000, "yd", 0.9144},
		{1000, "ft", 0.3048},
	}
	for _, tc := range cases {
		if got := DistanceToKm(tc.value, tc.unit); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("DistanceToKm(%v, %q) = %v, want %v", tc.value, tc.unit, got, tc.want)
		}
	}
}
