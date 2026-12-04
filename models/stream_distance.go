package models

import (
	"math"
	"strings"
)

// Distance conversions shared by the stream maths (splits, routes, best efforts).
const (
	MetersPerKm   = 1000.0
	MetersPerMile = 1609.344
)

// StreamLength is the sample count of a stream: the longest channel it carries.
func StreamLength(s *StravaActivityStreams) int {
	n := 0
	consider := func(l int) {
		if l > n {
			n = l
		}
	}
	if s.Time != nil {
		consider(len(s.Time.Data))
	}
	if s.Heartrate != nil {
		consider(len(s.Heartrate.Data))
	}
	if s.Altitude != nil {
		consider(len(s.Altitude.Data))
	}
	if s.VelocitySmooth != nil {
		consider(len(s.VelocitySmooth.Data))
	}
	if s.Cadence != nil {
		consider(len(s.Cadence.Data))
	}
	if s.Watts != nil {
		consider(len(s.Watts.Data))
	}
	if s.Temp != nil {
		consider(len(s.Temp.Data))
	}
	if s.LatLng != nil {
		consider(len(s.LatLng.Data))
	}
	return n
}

// StreamTimes returns seconds-from-start per sample, synthesizing a 1 Hz clock when the
// activity has no time channel (mirrors assembleWorkoutStreams).
func StreamTimes(streams *StravaActivityStreams, n int) []int {
	times := make([]int, n)
	if streams.Time != nil && len(streams.Time.Data) == n {
		copy(times, streams.Time.Data)
		return times
	}
	for i := range times {
		times[i] = i
	}
	return times
}

// CumulativeDistanceMeters builds a per-sample cumulative distance. GPS is authoritative
// (haversine over latlng); without it, velocity_smooth is integrated over the time deltas.
// Returns nil when neither signal exists (e.g. a treadmill run with only HR).
func CumulativeDistanceMeters(streams *StravaActivityStreams, times []int, n int) []float64 {
	if streams.LatLng != nil && len(streams.LatLng.Data) > 0 {
		pts := streams.LatLng.Data
		cum := make([]float64, n)
		for i := 1; i < n; i++ {
			cum[i] = cum[i-1]
			if i < len(pts) && len(pts[i]) == 2 && len(pts[i-1]) == 2 {
				cum[i] += HaversineMeters(pts[i-1][0], pts[i-1][1], pts[i][0], pts[i][1])
			}
		}
		return cum
	}
	if streams.VelocitySmooth != nil && len(streams.VelocitySmooth.Data) > 0 {
		vel := streams.VelocitySmooth.Data
		cum := make([]float64, n)
		for i := 1; i < n; i++ {
			cum[i] = cum[i-1]
			dt := times[i] - times[i-1]
			if dt < 0 {
				dt = 0
			}
			if i < len(vel) && vel[i] > 0 {
				cum[i] += vel[i] * float64(dt)
			}
		}
		return cum
	}
	return nil
}

// HaversineMeters is the great-circle distance between two lat/lng points, in metres.
func HaversineMeters(lat1, lng1, lat2, lng2 float64) float64 {
	const earthRadiusM = 6371000.0
	rad := math.Pi / 180.0
	dLat := (lat2 - lat1) * rad
	dLng := (lng2 - lng1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return earthRadiusM * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

// Distance-calibration bounds (see CalibratedStreams). A stream within
// distanceCalibrationTolerance of the recorded total is left alone; a ratio outside
// [distanceCalibrationMin, distanceCalibrationMax] is more likely a unit mix-up or a bad edit
// than a calibration, so it is left alone too.
const (
	distanceCalibrationTolerance = 0.005
	distanceCalibrationMin       = 0.5
	distanceCalibrationMax       = 2.0
)

// CalibratedStreams returns streams with velocity_smooth scaled so its integrated distance
// matches the activity's recorded total (activityDistanceKm, the operation set's distance), and
// the factor applied (1 when nothing changed).
//
// A watch calibrating a treadmill run, or a distance edited on Strava or in Treningheten,
// corrects the activity's total but not its per-second speed, so splits, pace and best efforts
// built from the stream would disagree with the total shown above them. Only activities
// without GPS are calibrated: there the cumulative distance is the speed integral (see
// CumulativeDistanceMeters), so one uniform factor fixes every derived distance at once. A GPS
// trace stays the reference, since its haversine distance normally differs from the recorded
// total by a percent or two.
//
// The stored stream is never changed: a calibrated result is a shallow copy with a new
// velocity_smooth channel. Pure.
func CalibratedStreams(streams *StravaActivityStreams, activityDistanceKm *float64) (*StravaActivityStreams, float64) {
	if streams == nil || activityDistanceKm == nil || *activityDistanceKm <= 0 {
		return streams, 1
	}
	if streams.LatLng != nil && len(streams.LatLng.Data) > 0 {
		return streams, 1
	}
	if streams.VelocitySmooth == nil || len(streams.VelocitySmooth.Data) == 0 {
		return streams, 1
	}
	n := StreamLength(streams)
	if n < 2 {
		return streams, 1
	}
	cum := CumulativeDistanceMeters(streams, StreamTimes(streams, n), n)
	if cum == nil || cum[n-1] <= 0 {
		return streams, 1
	}
	factor := *activityDistanceKm * MetersPerKm / cum[n-1]
	if math.Abs(factor-1) <= distanceCalibrationTolerance || factor < distanceCalibrationMin || factor > distanceCalibrationMax {
		return streams, 1
	}

	scaled := make([]float64, len(streams.VelocitySmooth.Data))
	for i, v := range streams.VelocitySmooth.Data {
		scaled[i] = v * factor
	}
	velocity := *streams.VelocitySmooth
	velocity.Data = scaled
	calibrated := *streams
	calibrated.VelocitySmooth = &velocity
	return &calibrated, factor
}

// DistanceToKm normalizes a distance value to kilometres based on its unit. Units
// are free-form strings (default "km"); unrecognized units are treated as km, which
// is the overwhelmingly common case (Strava import and the model default).
func DistanceToKm(value float64, unit string) float64 {
	switch strings.ToLower(strings.TrimSpace(unit)) {
	case "mi", "mile", "miles":
		return value * 1.609344
	case "m", "meter", "meters", "metre", "metres":
		return value / 1000.0
	case "yd", "yard", "yards":
		return value * 0.0009144
	case "ft", "foot", "feet":
		return value * 0.0003048
	default:
		return value
	}
}

// RecordedDistanceKm is an operation set's distance, stored in the operation's distance unit,
// in kilometres: the form CalibratedStreams and ComputeBestEfforts take. nil when no distance
// was recorded.
func RecordedDistanceKm(distance *float64, unit string) *float64 {
	if distance == nil {
		return nil
	}
	km := DistanceToKm(*distance, unit)
	return &km
}
