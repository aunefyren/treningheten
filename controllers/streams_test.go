package controllers

import (
	"math"
	"testing"
	"time"

	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

func f64Stream(d []float64) *models.StravaStream[float64] {
	return &models.StravaStream[float64]{Data: d}
}
func intStream(d []int) *models.StravaStream[int] {
	return &models.StravaStream[int]{Data: d}
}
func llStream(d [][]float64) *models.StravaStream[[]float64] {
	return &models.StravaStream[[]float64]{Data: d}
}

// steadyRun builds a synthetic run: seconds seconds long, 1 Hz, moving at speedMps with a
// constant heart rate. Distance comes from velocity so tests can assert exact splits.
func steadyRun(seconds int, speedMps float64, hr int) *models.StravaActivityStreams {
	n := seconds + 1
	times := make([]int, n)
	vel := make([]float64, n)
	hrs := make([]int, n)
	for i := 0; i < n; i++ {
		times[i] = i
		vel[i] = speedMps
		hrs[i] = hr
	}
	return &models.StravaActivityStreams{
		Time:           intStream(times),
		VelocitySmooth: f64Stream(vel),
		Heartrate:      intStream(hrs),
	}
}

func TestSummarizeStreams_NilAndEmpty(t *testing.T) {
	if SummarizeStreams(nil, "km", hrAnchor{}, nil) != nil {
		t.Fatal("nil streams should summarize to nil")
	}
	// Streams present but every channel empty: header stats nil, no segments/route/zones.
	empty := &models.StravaActivityStreams{Heartrate: intStream([]int{})}
	s := SummarizeStreams(empty, "km", hrAnchor{}, nil)
	if s == nil {
		t.Fatal("empty (non-nil) streams should still return a summary")
	}
	if s.Heartrate != nil || len(s.Segments) != 0 || s.Route != nil || len(s.HRZones) != 0 {
		t.Fatalf("empty streams produced content: %+v", s)
	}
}

func TestSummarizeStreams_Header(t *testing.T) {
	streams := steadyRun(100, 3.0, 150) // 3 m/s -> 10.8 km/h
	streams.Altitude = f64Stream(func() []float64 {
		d := make([]float64, 101)
		for i := range d {
			d[i] = float64(i) // climbs 1 m/s -> 100 m gain
		}
		return d
	}())
	streams.Watts = intStream(func() []int {
		d := make([]int, 101)
		for i := range d {
			d[i] = 200
		}
		return d
	}())

	s := SummarizeStreams(streams, "km", hrAnchor{MaxBpm: 200, Basis: "age"}, nil)
	if s.Heartrate == nil || s.Heartrate.Avg != 150 {
		t.Fatalf("avg HR = %+v, want 150", s.Heartrate)
	}
	if s.Speed == nil || math.Abs(s.Speed.AvgKmh-10.8) > 0.1 {
		t.Fatalf("avg speed = %+v, want ~10.8 km/h", s.Speed)
	}
	if s.Elevation == nil || math.Abs(s.Elevation.GainM-100) > 0.1 {
		t.Fatalf("elevation gain = %+v, want 100 m", s.Elevation)
	}
	if s.Power == nil || s.Power.AvgW != 200 {
		t.Fatalf("avg power = %+v, want 200 W", s.Power)
	}
	if s.Power.NormalizedW == nil || *s.Power.NormalizedW != 200 {
		t.Fatalf("normalised power = %v, want 200 W for a steady effort", s.Power.NormalizedW)
	}
	if s.DurationSeconds != 100 {
		t.Fatalf("duration = %d, want 100", s.DurationSeconds)
	}
}

func TestSummarizeStreams_Segments(t *testing.T) {
	// 1000 s at 3 m/s = ~3000 m -> three full km splits plus a small trailing split.
	streams := steadyRun(1000, 3.0, 150)
	s := SummarizeStreams(streams, "km", hrAnchor{}, nil)
	if len(s.Segments) < 3 {
		t.Fatalf("got %d segments, want >= 3", len(s.Segments))
	}
	// First full split is ~1 km and its indices/pace are set.
	first := s.Segments[0]
	if math.Abs(first.Distance-1.0) > 0.02 {
		t.Fatalf("first split distance = %v, want ~1.0", first.Distance)
	}
	if first.Index != 1 || first.ToPoint <= first.FromPoint {
		t.Fatalf("first split indices bad: %+v", first)
	}
	// 3 m/s -> 12000 s per... pace = 1000 m / 3 (m/s) = 333 s/km = 5.56 min/km.
	if math.Abs(first.AvgPaceMinKm-5.56) > 0.1 {
		t.Fatalf("first split pace = %v, want ~5.56 min/km", first.AvgPaceMinKm)
	}
	if first.AvgHeartrateBpm == nil || *first.AvgHeartrateBpm != 150 {
		t.Fatalf("first split HR = %v, want 150", first.AvgHeartrateBpm)
	}
	// Total split distance ~ 3.0 km.
	total := 0.0
	for _, seg := range s.Segments {
		total += seg.Distance
	}
	if math.Abs(total-3.0) > 0.05 {
		t.Fatalf("summed split distance = %v, want ~3.0", total)
	}
}

func TestSummarizeStreams_SegmentsMileUnit(t *testing.T) {
	// Same distance measured in miles yields fewer (longer) splits than in km.
	streams := steadyRun(1000, 3.0, 150)
	km := SummarizeStreams(streams, "km", hrAnchor{}, nil)
	mi := SummarizeStreams(steadyRun(1000, 3.0, 150), "mi", hrAnchor{}, nil)
	if !(len(mi.Segments) < len(km.Segments)) {
		t.Fatalf("mile splits (%d) should be fewer than km splits (%d)", len(mi.Segments), len(km.Segments))
	}
	if mi.Segments[0].DistanceUnit != "mi" {
		t.Fatalf("segment unit = %q, want mi", mi.Segments[0].DistanceUnit)
	}
}

func TestSummarizeStreams_NoDistanceNoSegments(t *testing.T) {
	// HR only (e.g. a treadmill run): no distance signal, so no segments and no route.
	streams := &models.StravaActivityStreams{
		Time:      intStream([]int{0, 1, 2, 3}),
		Heartrate: intStream([]int{120, 130, 140, 150}),
	}
	s := SummarizeStreams(streams, "km", hrAnchor{MaxBpm: 190, Basis: "age"}, nil)
	if len(s.Segments) != 0 {
		t.Fatalf("expected no segments without distance, got %d", len(s.Segments))
	}
	if s.Route != nil {
		t.Fatal("expected no route without GPS")
	}
	if len(s.HRZones) == 0 {
		t.Fatal("expected HR zones from the heart-rate channel")
	}
}

func TestSummarizeStreams_Route(t *testing.T) {
	pts := [][]float64{{59.9, 10.7}, {59.9, 10.701}, {59.901, 10.701}}
	streams := &models.StravaActivityStreams{
		Time:   intStream([]int{0, 10, 20}),
		LatLng: llStream(pts),
	}
	s := SummarizeStreams(streams, "km", hrAnchor{}, nil)
	if !s.HasGPS || s.Route == nil {
		t.Fatal("expected a route with GPS")
	}
	r := s.Route
	if r.PointCount != 3 {
		t.Fatalf("point count = %d, want 3", r.PointCount)
	}
	if len(r.Start) != 2 || r.Start[0] != 59.9 || r.Start[1] != 10.7 {
		t.Fatalf("start = %v", r.Start)
	}
	if len(r.End) != 2 || r.End[0] != 59.901 || r.End[1] != 10.701 {
		t.Fatalf("end = %v", r.End)
	}
	if r.BoundingBox == nil || r.BoundingBox.MinLat != 59.9 || r.BoundingBox.MaxLat != 59.901 {
		t.Fatalf("bbox = %+v", r.BoundingBox)
	}
	if r.DistanceKm <= 0 {
		t.Fatalf("route distance = %v, want > 0", r.DistanceKm)
	}
}

func TestSummarizeStreams_RouteDownsample(t *testing.T) {
	// A long trace is strided to the overview cap and still keeps the true final point.
	n := routeOverviewMaxPoints * 3
	pts := make([][]float64, n)
	for i := range pts {
		pts[i] = []float64{59.9 + float64(i)*1e-5, 10.7}
	}
	streams := &models.StravaActivityStreams{LatLng: llStream(pts)}
	s := SummarizeStreams(streams, "km", hrAnchor{}, nil)
	if len(s.Route.Polyline) > routeOverviewMaxPoints+1 {
		t.Fatalf("polyline has %d points, want <= %d", len(s.Route.Polyline), routeOverviewMaxPoints+1)
	}
	last := s.Route.Polyline[len(s.Route.Polyline)-1]
	if !sameLatLng(last, s.Route.End) {
		t.Fatalf("polyline end %v != route end %v", last, s.Route.End)
	}
}

func TestSummarizeStreams_Elevation(t *testing.T) {
	// A climb of 100 m over 200 s then a descent of 40 m: gain 100, loss 40, and the
	// biggest climb is that 100 m ascent. Distance from a steady 3 m/s.
	n := 301
	times := make([]int, n)
	vel := make([]float64, n)
	alt := make([]float64, n)
	for i := 0; i < n; i++ {
		times[i] = i
		vel[i] = 3.0
		if i <= 200 {
			alt[i] = float64(i) * 0.5 // 0 -> 100 m over 200 s
		} else {
			alt[i] = 100 - float64(i-200)*0.4 // 100 -> 60 m over 100 s
		}
	}
	streams := &models.StravaActivityStreams{
		Time:           intStream(times),
		VelocitySmooth: f64Stream(vel),
		Altitude:       f64Stream(alt),
	}
	s := SummarizeStreams(streams, "km", hrAnchor{}, nil)

	if s.Elevation == nil {
		t.Fatal("expected elevation stats")
	}
	if math.Abs(s.Elevation.GainM-100) > 0.5 {
		t.Fatalf("gain = %v, want ~100", s.Elevation.GainM)
	}
	if math.Abs(s.Elevation.LossM-40) > 0.5 {
		t.Fatalf("loss = %v, want ~40", s.Elevation.LossM)
	}
	if s.Elevation.BiggestClimb == nil {
		t.Fatal("expected a biggest climb")
	}
	c := s.Elevation.BiggestClimb
	if math.Abs(c.GainM-100) > 0.5 || c.FromPoint != 0 || c.ToPoint != 200 {
		t.Fatalf("biggest climb = %+v, want ~100 m over [0,200]", c)
	}
	if c.GradePct <= 0 {
		t.Fatalf("climb grade = %v, want > 0", c.GradePct)
	}
	if len(s.ElevationProfile) < 2 {
		t.Fatalf("expected an elevation profile, got %d points", len(s.ElevationProfile))
	}
	// Profile is ordered by distance and ends at the final sample's altitude.
	if s.ElevationProfile[len(s.ElevationProfile)-1].AltitudeM != 60 {
		t.Fatalf("profile should end at 60 m, got %v", s.ElevationProfile[len(s.ElevationProfile)-1])
	}
}

func TestSummarizeStreams_FlatNoClimb(t *testing.T) {
	// Flat altitude: no meaningful climb to report.
	streams := steadyRun(100, 3.0, 150)
	flat := make([]float64, 101)
	for i := range flat {
		flat[i] = 12
	}
	streams.Altitude = f64Stream(flat)
	s := SummarizeStreams(streams, "km", hrAnchor{}, nil)
	if s.Elevation != nil && s.Elevation.BiggestClimb != nil {
		t.Fatalf("flat course should have no biggest climb, got %+v", s.Elevation.BiggestClimb)
	}
}

func TestAttachStreamSummaries(t *testing.T) {
	streams := steadyRun(100, 3.0, 150)
	day := &models.ExerciseDayObject{
		Date: time.Date(2020, 6, 1, 0, 0, 0, 0, time.UTC), // age drives the "age" basis

		Exercises: []models.ExerciseObject{{
			Operations: []models.OperationObject{
				{
					DistanceUnit: "km",
					OperationSets: []models.OperationSetObject{
						{StravaStreams: &models.StravaStreamsJSON{StravaActivityStreams: *streams}},
					},
				},
				{DistanceUnit: "km"}, // no streams -> left nil
			},
		}},
	}
	// The owner is passed separately: day.User is the public view and carries no heart-rate
	// settings, so the age-based HR basis has to come from the real row.
	owner := models.User{BirthDate: timePtr(time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC))}
	attachStreamSummaries(day, owner, nil)

	withStreams := day.Exercises[0].Operations[0]
	if withStreams.StreamSummary == nil {
		t.Fatal("operation with streams should have a summary")
	}
	if withStreams.StreamSummary.HRMaxBasis != "age" {
		t.Fatalf("HR basis = %q, want age (birth date present)", withStreams.StreamSummary.HRMaxBasis)
	}
	if withStreams.StreamSummary.HRZoneSystem != models.HRZoneSystemPercentMax {
		t.Fatalf("HR zone system = %q, want percent_max (nothing chosen, no resting HR)", withStreams.StreamSummary.HRZoneSystem)
	}
	if day.Exercises[0].Operations[1].StreamSummary != nil {
		t.Fatal("operation without streams should have no summary")
	}
}

func timePtr(t time.Time) *time.Time { return &t }

// TestAttachStreamSummaries_PerSportMax covers a day mixing sports: each activity anchors to
// its own sport's max, and a sport without one (or an activity without an action) falls back
// to the global max.
func TestAttachStreamSummaries_PerSportMax(t *testing.T) {
	streams := steadyRun(100, 3.0, 150)
	withStreams := func(action *models.Action) models.OperationObject {
		return models.OperationObject{
			Action:       action,
			DistanceUnit: "km",
			OperationSets: []models.OperationSetObject{
				{StravaStreams: &models.StravaStreamsJSON{StravaActivityStreams: *streams}},
			},
		}
	}
	run, ride, swim := &models.Action{Name: "Run"}, &models.Action{Name: "Bicycling"}, &models.Action{Name: "Swim"}
	run.ID, ride.ID, swim.ID = uuid.New(), uuid.New(), uuid.New()

	day := &models.ExerciseDayObject{
		Date: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
		Exercises: []models.ExerciseObject{
			{Operations: []models.OperationObject{withStreams(run), withStreams(ride)}},
			{Operations: []models.OperationObject{withStreams(swim), withStreams(nil)}},
		},
	}
	owner := models.User{MaxHeartrate: intPtr(198)}
	attachStreamSummaries(day, owner, map[uuid.UUID]int{run.ID: 195, ride.ID: 186})

	tests := []struct {
		name      string
		summary   *models.StreamSummary
		wantMax   int
		wantBasis string
	}{
		{"run uses its sport max", day.Exercises[0].Operations[0].StreamSummary, 195, "sport_max"},
		{"ride uses its sport max", day.Exercises[0].Operations[1].StreamSummary, 186, "sport_max"},
		{"swim falls back to global", day.Exercises[1].Operations[0].StreamSummary, 198, "max"},
		{"no action falls back to global", day.Exercises[1].Operations[1].StreamSummary, 198, "max"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.summary == nil {
				t.Fatal("missing stream summary")
			}
			if tc.summary.HRMaxBpm != tc.wantMax || tc.summary.HRMaxBasis != tc.wantBasis {
				t.Fatalf("got %d/%q, want %d/%q", tc.summary.HRMaxBpm, tc.summary.HRMaxBasis, tc.wantMax, tc.wantBasis)
			}
		})
	}
}

func TestNormalizedPower(t *testing.T) {
	constant := func(n, watts int) []int {
		d := make([]int, n)
		for i := range d {
			d[i] = watts
		}
		return d
	}
	clock := func(n, step int) []int {
		d := make([]int, n)
		for i := range d {
			d[i] = i * step
		}
		return d
	}
	// 60 s easy then 60 s hard: the same 200 W average as a steady ride, but surges cost more.
	surges := append(constant(60, 100), constant(60, 300)...)

	tests := []struct {
		name   string
		data   []int
		times  []int
		check  func(np *float64) bool
		expect string
	}{
		{"no samples", nil, nil, func(np *float64) bool { return np == nil }, "nil"},
		{"shorter than one window", constant(20, 250), clock(20, 1), func(np *float64) bool { return np == nil }, "nil"},
		{"exactly one window", constant(30, 180), clock(30, 1), func(np *float64) bool { return np != nil && *np == 180 }, "180"},
		{"steady effort equals average", constant(100, 200), clock(100, 1), func(np *float64) bool { return np != nil && *np == 200 }, "200"},
		{"sparse samples average over time", constant(31, 250), clock(31, 2), func(np *float64) bool { return np != nil && *np == 250 }, "250"},
		{"missing time channel assumes 1 Hz", constant(40, 150), nil, func(np *float64) bool { return np != nil && *np == 150 }, "150"},
		{"surges weigh above the average", surges, clock(120, 1), func(np *float64) bool { return np != nil && *np > 200 && *np < 300 }, "between 200 and 300"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			np := normalizedPower(tc.data, tc.times)
			if !tc.check(np) {
				t.Fatalf("normalizedPower = %v, want %s", deref(np), tc.expect)
			}
		})
	}
}

// TestSummarizeStreams_FlatAltitude covers indoor activities: Strava sends an all-zero altitude
// stream for a treadmill run or a padel court, and a stuck barometer reports one constant value.
// Neither describes terrain, so the summary carries no elevation views — while the channel is
// still listed as recorded and the caller's streams keep it.
func TestSummarizeStreams_FlatAltitude(t *testing.T) {
	altitudeOf := func(n int, value func(i int) float64) []float64 {
		data := make([]float64, n)
		for i := range data {
			data[i] = value(i)
		}
		return data
	}
	tests := []struct {
		name          string
		altitude      []float64
		wantElevation bool
	}{
		{"all zero (indoor)", altitudeOf(101, func(int) float64 { return 0 }), false},
		{"constant non-zero", altitudeOf(101, func(int) float64 { return 120 }), false},
		{"varying", altitudeOf(101, func(i int) float64 { return 100 + float64(i)/10 }), true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			streams := steadyRun(100, 3.0, 150)
			streams.Altitude = f64Stream(tc.altitude)

			summary := SummarizeStreams(streams, "km", hrAnchor{}, nil)
			hasElevation := summary.Elevation != nil && len(summary.ElevationProfile) > 0
			if hasElevation != tc.wantElevation {
				t.Fatalf("elevation present = %v (block %v, profile %d points), want %v",
					hasElevation, summary.Elevation, len(summary.ElevationProfile), tc.wantElevation)
			}
			if !tc.wantElevation && summary.Analysis != nil && len(summary.Analysis.HRByGradient) > 0 {
				t.Errorf("flat altitude still produced an HR-by-gradient view: %+v", summary.Analysis.HRByGradient)
			}
			if !containsStreamName(summary.Available, "altitude") {
				t.Errorf("available = %v, want the recorded altitude channel listed", summary.Available)
			}
			if streams.Altitude == nil || len(streams.Altitude.Data) != len(tc.altitude) {
				t.Error("the caller's altitude stream was modified")
			}
		})
	}
}

// TestSummarizeStreams_CalibratedTreadmillRun is the reported case: a treadmill run without GPS
// whose watch estimated ~8.82 km over 50 minutes, corrected to 10.00 km before saving. The
// splits, halves and speed must agree with the corrected total (5:00/km), not the watch's
// per-second estimate (5:40/km).
func TestSummarizeStreams_CalibratedTreadmillRun(t *testing.T) {
	stream := steadyRun(3000, 2.94, 150)

	s := SummarizeStreams(stream, "km", hrAnchor{}, floatPtr(10.0))
	if s == nil {
		t.Fatal("summary is nil")
	}

	total := 0.0
	for _, seg := range s.Segments {
		total += seg.Distance
		if seg.Distance >= 0.95 && math.Abs(seg.AvgPaceMinKm-5.0) > 0.02 {
			t.Errorf("split %d pace = %v min/km, want 5:00", seg.Index, seg.AvgPaceMinKm)
		}
	}
	if math.Abs(total-10.0) > 0.02 {
		t.Errorf("splits total %.2f km, want 10.00", total)
	}
	if last := s.Segments[len(s.Segments)-1]; last.Distance < 0.95 && last.Distance > 0.02 {
		t.Errorf("trailing split %.2f km: the splits should cover 10 whole km", last.Distance)
	}
	if full := len(s.Segments); full < 10 || full > 11 {
		t.Errorf("%d splits, want 10 full km", full)
	}

	if s.Speed == nil || s.Speed.AvgKmh != 12.0 || s.Speed.AvgPaceMinKm != 5.0 {
		t.Errorf("speed = %+v, want 12.0 km/h at 5:00/km", s.Speed)
	}
	if s.Analysis == nil || s.Analysis.SplitHalves == nil {
		t.Fatal("split halves missing")
	}
	for name, half := range map[string]models.StreamHalf{"first": s.Analysis.SplitHalves.First, "second": s.Analysis.SplitHalves.Second} {
		if math.Abs(half.DistanceKm-5.0) > 0.01 || math.Abs(half.AvgPaceMinKm-5.0) > 0.01 {
			t.Errorf("%s half = %.2f km at %.2f min/km, want 5.00 km at 5:00", name, half.DistanceKm, half.AvgPaceMinKm)
		}
	}
	if s.DistanceCalibration == nil || math.Abs(*s.DistanceCalibration-10000.0/8820.0) > 1e-4 {
		t.Errorf("distance_calibration = %v, want ~1.1338", s.DistanceCalibration)
	}
	if stream.VelocitySmooth.Data[0] != 2.94 {
		t.Error("the stored stream was modified")
	}

	// Without a recorded distance the stream is summarized as recorded.
	raw := SummarizeStreams(stream, "km", hrAnchor{}, nil)
	rawTotal := 0.0
	for _, seg := range raw.Segments {
		rawTotal += seg.Distance
	}
	if math.Abs(rawTotal-8.82) > 0.02 || raw.Speed.AvgKmh != 10.6 || raw.DistanceCalibration != nil {
		t.Errorf("uncalibrated: splits %.2f km, speed %v km/h, calibration %v; want 8.82 km, 10.6, nil", rawTotal, raw.Speed.AvgKmh, raw.DistanceCalibration)
	}
}

// TestAttachStreamSummaries_CalibratesToSetDistance covers the /exercises read path: the
// recorded distance comes from the set carrying the stream, in the operation's own unit.
func TestAttachStreamSummaries_CalibratesToSetDistance(t *testing.T) {
	treadmillOp := func(unit string, distance float64) models.OperationObject {
		return models.OperationObject{
			Type:         "distance",
			DistanceUnit: unit,
			OperationSets: []models.OperationSetObject{
				{Distance: floatPtr(distance), StravaStreams: &models.StravaStreamsJSON{StravaActivityStreams: *steadyRun(3000, 2.94, 150)}},
			},
		}
	}
	day := &models.ExerciseDayObject{
		Date: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Exercises: []models.ExerciseObject{{Operations: []models.OperationObject{
			treadmillOp("km", 10),
			treadmillOp("miles", 10/1.609344),
		}}},
	}
	attachStreamSummaries(day, models.User{}, nil)

	for i, op := range day.Exercises[0].Operations {
		s := op.StreamSummary
		if s == nil || s.Speed == nil || s.Speed.AvgKmh != 12.0 || s.DistanceCalibration == nil {
			t.Errorf("operation %d (%s): summary %+v, want calibrated to 10 km (12.0 km/h)", i, op.DistanceUnit, s)
		}
	}
}

func containsStreamName(names []string, want string) bool {
	for _, name := range names {
		if name == want {
			return true
		}
	}
	return false
}
