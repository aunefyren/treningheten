package controllers

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

// tagFixture is a user with two runs, a treadmill run and an outdoor one, plus a ride tagged
// commute: enough to tell a tag filter from no filter and a type filter from a tag filter.
type tagFixture struct {
	h         *apiHarness
	token     string
	user      models.User
	run       uuid.UUID
	treadmill uuid.UUID // the treadmill run's operation
	outdoor   uuid.UUID // the outdoor run's operation
}

func newTagFixture(t *testing.T) tagFixture {
	t.Helper()
	h := newAPIHarness(t)
	user, token := h.user("tags@filter.test", false)
	run := actionIDByStravaName(t, "Run")
	ride := actionIDByStravaName(t, "Ride")
	track := &models.StravaActivityStreams{
		Time:   &models.StravaStream[int]{Data: []int{0, 1, 2}},
		LatLng: &models.StravaStream[[]float64]{Data: [][]float64{{59.9, 10.7}, {59.91, 10.7}, {59.92, 10.7}}},
	}

	treadmill := seedWorkout(t, user.ID, daysAgo(2), true,
		seedActivity{actionID: run, kind: "moving", distance: 10, seconds: 3000, tags: models.TagList{models.TagTreadmill}, streams: track})[0]
	outdoor := seedWorkout(t, user.ID, daysAgo(1), true,
		seedActivity{actionID: run, kind: "moving", distance: 5, seconds: 1200, streams: track})[0]
	seedWorkout(t, user.ID, daysAgo(1), true,
		seedActivity{actionID: ride, kind: "moving", distance: 20, seconds: 3600, tags: models.TagList{models.TagCommute}})

	// The outdoor 5 km is faster than the treadmill's, so a tag-limited record must differ.
	if err := database.ReplaceBestEffortsForOperation(treadmill, user.ID, []models.BestEffortResult{{DistanceM: 5000, ElapsedSeconds: 1500}}); err != nil {
		t.Fatal(err)
	}
	if err := database.ReplaceBestEffortsForOperation(outdoor, user.ID, []models.BestEffortResult{{DistanceM: 5000, ElapsedSeconds: 1200}}); err != nil {
		t.Fatal(err)
	}
	return tagFixture{h: h, token: token, user: user, run: run, treadmill: treadmill, outdoor: outdoor}
}

func (f tagFixture) range_() string {
	return "start=" + daysAgo(30).Format("2006-01-02") + "&end=" + time.Now().Format("2006-01-02")
}

// The /exercises feed filters by tag (with the type, on the same activity), lists the tags in
// use, carries each activity's tags, and rejects an unknown tag.
func TestActivityFeedTagFilter(t *testing.T) {
	f := newTagFixture(t)

	all := f.h.ok("GET", "/api/auth/activities", f.token, nil)
	if got := asList(all["available_tags"]); len(got) != 2 || got[0] != models.TagCommute || got[1] != models.TagTreadmill {
		t.Errorf("available_tags = %v, want [commute treadmill] in vocabulary order", got)
	}
	if total := all["total"].(float64); total != 3 {
		t.Errorf("unfiltered total = %v, want 3", total)
	}

	tagged := f.h.ok("GET", "/api/auth/activities?tag=Treadmill", f.token, nil)
	sessions := asList(tagged["sessions"])
	if len(sessions) != 1 {
		t.Fatalf("tag=treadmill sessions = %d, want 1", len(sessions))
	}
	activity := asMap(asList(asMap(sessions[0])["activities"])[0])
	if tags := asList(activity["tags"]); len(tags) != 1 || tags[0] != models.TagTreadmill {
		t.Errorf("feed activity tags = %v, want [treadmill]", tags)
	}

	// Type and tag must hold on the same activity: no Run is tagged commute.
	both := f.h.ok("GET", "/api/auth/activities?action_id="+f.run.String()+"&tag=commute", f.token, nil)
	if total := both["total"].(float64); total != 0 {
		t.Errorf("Run + commute total = %v, want 0", total)
	}
	runTags := asList(both["available_tags"])
	if len(runTags) != 1 || runTags[0] != models.TagTreadmill {
		t.Errorf("available_tags for Run = %v, want [treadmill]", runTags)
	}

	f.h.expect(http.StatusBadRequest, "GET", "/api/auth/activities?tag=bogus", f.token, nil)
}

// The activity-type statistics, heatmap and records narrow to a tag; the type page lists the
// tags used on the type.
func TestActionStatisticsTagFilter(t *testing.T) {
	f := newTagFixture(t)
	base := "/api/auth/actions/" + f.run.String()

	all := f.h.ok("GET", base+"/statistics?"+f.range_(), f.token, nil)
	if n := asMap(all["statistics"])["activities"].(float64); n != 2 {
		t.Errorf("Run activities = %v, want 2", n)
	}
	if tags := asList(all["available_tags"]); len(tags) != 1 || tags[0] != models.TagTreadmill {
		t.Errorf("available_tags = %v, want [treadmill]", tags)
	}
	tagged := f.h.ok("GET", base+"/statistics?"+f.range_()+"&tag=treadmill", f.token, nil)
	if n := asMap(tagged["statistics"])["activities"].(float64); n != 1 {
		t.Errorf("Run + treadmill activities = %v, want 1", n)
	}

	heatmap := f.h.ok("GET", base+"/heatmap?"+f.range_()+"&tag=treadmill", f.token, nil)
	if tracks := asList(heatmap["tracks"]); len(tracks) != 1 {
		t.Errorf("Run + treadmill tracks = %d, want 1", len(tracks))
	}

	// The fastest 5 km: 20:00 outdoors overall, 25:00 on the treadmill.
	fastest := func(query string) float64 {
		body := f.h.ok("GET", "/api/auth/records?action_id="+f.run.String()+query, f.token, nil)
		for _, group := range asList(body["records"]) {
			for _, record := range asList(asMap(group)["records"]) {
				if asMap(record)["key"] == "effort_5000" {
					return asMap(asMap(record)["current"])["value"].(float64)
				}
			}
		}
		t.Fatalf("no effort_5000 record for %q", query)
		return 0
	}
	if got := fastest(""); got != 1200 {
		t.Errorf("fastest 5 km = %v, want 1200", got)
	}
	if got := fastest("&tag=treadmill"); got != 1500 {
		t.Errorf("fastest treadmill 5 km = %v, want 1500", got)
	}
	history := f.h.ok("GET", "/api/auth/records/history?action_id="+f.run.String()+"&key=effort_5000&tag=treadmill", f.token, nil)
	if entries := asList(history["history"]); len(entries) != 1 || asMap(entries[0])["value"].(float64) != 1500 {
		t.Errorf("treadmill 5 km history = %v, want the one treadmill run", entries)
	}

	for _, path := range []string{
		base + "/statistics?" + f.range_() + "&tag=bogus",
		base + "/heatmap?" + f.range_() + "&tag=bogus",
		"/api/auth/records?tag=bogus",
		"/api/auth/records/history?action_id=" + f.run.String() + "&key=effort_5000&tag=bogus",
	} {
		f.h.expect(http.StatusBadRequest, "GET", path, f.token, nil)
	}
}

// MCP: list_workouts filters by tag and carries tags; the records and type statistics tools
// take a tag; an unknown tag is a client error.
func TestMCPTagFilters(t *testing.T) {
	f := newTagFixture(t)
	now := time.Now()

	filter, err := activityFeedFilterFromSearchArgs(mcpListExercisesArgs{Tag: " treadmill "})
	if err != nil || filter.Tag != models.TagTreadmill {
		t.Fatalf("filter = %+v, %v", filter, err)
	}
	workouts, total, _, err := assembleWorkoutSearch(f.user.ID, filter)
	if err != nil || total != 1 || len(workouts) != 1 {
		t.Fatalf("list_workouts tag=treadmill: %d workouts (total %d), %v", len(workouts), total, err)
	}
	if tags := workouts[0].Activities[0].Tags; !slices.Equal(tags, []string{models.TagTreadmill}) {
		t.Errorf("summary tags = %v, want [treadmill]", tags)
	}
	if _, err := activityFeedFilterFromSearchArgs(mcpListExercisesArgs{Tag: "bogus"}); err == nil {
		t.Error("list_workouts accepted an unknown tag")
	}

	records, err := assemblePersonalRecords(f.user.ID, "Run", "", "", "", "treadmill", now)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, group := range records.ActivityTypes {
		for _, record := range group.Records {
			if record.Key == "effort_5000" {
				found = true
				if record.Value != 1500 {
					t.Errorf("treadmill 5 km record = %+v, want 1500 s", record)
				}
			}
		}
	}
	if !found {
		t.Error("no treadmill 5 km record")
	}
	if _, err := assemblePersonalRecords(f.user.ID, "Run", "", "", "", "bogus", now); err == nil {
		t.Error("get_personal_records accepted an unknown tag")
	}

	stats, err := assembleActivityTypeStatistics(f.user.ID, "Run", "", "", "treadmill", now)
	if err != nil || stats.Activities != 1 {
		t.Errorf("get_activity_type_statistics tag=treadmill: %d activities, %v", stats.Activities, err)
	}
	if _, err := assembleActivityTypeStatistics(f.user.ID, "Run", "", "", "bogus", now); err == nil {
		t.Error("get_activity_type_statistics accepted an unknown tag")
	}
}
