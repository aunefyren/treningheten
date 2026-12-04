package controllers

import (
	"net/http"
	"testing"
	"time"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

// partnerWorld is a season with Alice, Bob and Dave, plus an older season Alice shared with
// Carol only. Carol is Alice's peer but not Bob's; Erin shares no season with anyone.
type partnerWorld struct {
	alice, bob, carol, dave, erin models.User
	aliceToken, bobToken          string
	carolToken, erinToken         string
	run                           *models.Action
}

func newPartnerWorld(t *testing.T, h *apiHarness) partnerWorld {
	t.Helper()
	w := partnerWorld{}
	w.alice, w.aliceToken = h.user("alice@partners.test", false)
	w.bob, w.bobToken = h.user("bob@partners.test", false)
	w.carol, w.carolToken = h.user("carol@partners.test", false)
	w.dave, _ = h.user("dave@partners.test", false)
	w.erin, w.erinToken = h.user("erin@partners.test", false)

	now := time.Now()
	current := seedSeason(t, "Current", now.AddDate(0, -1, 0), now.AddDate(0, 1, 0), false)
	for _, user := range []models.User{w.alice, w.bob, w.dave} {
		seedGoal(t, user.ID, current, 3)
	}
	old := seedSeason(t, "Old", now.AddDate(-1, 0, 0), now.AddDate(-1, 2, 0), false)
	for _, user := range []models.User{w.alice, w.carol} {
		seedGoal(t, user.ID, old, 3)
	}

	run, err := database.GetActionByStravaName("Run")
	if err != nil || run == nil {
		t.Fatalf("Run action not seeded: %v", err)
	}
	w.run = run
	return w
}

func partnerIDs(users []models.PublicUser) map[uuid.UUID]bool {
	ids := map[uuid.UUID]bool{}
	for _, user := range users {
		ids[user.ID] = true
	}
	return ids
}

func sessionPartners(t *testing.T, exercise models.Exercise) []models.PublicUser {
	t.Helper()
	object, err := ConvertExerciseToExerciseObject(exercise)
	if err != nil {
		t.Fatal(err)
	}
	return object.Partners
}

func TestExercisePartnersAPI(t *testing.T) {
	h := newAPIHarness(t)
	w := newPartnerWorld(t, h)
	session := seedSharedActivity(t, w.alice.ID, time.Now().Add(-time.Hour), &w.run.ID, "", true)
	path := "/api/auth/exercises/" + session.ID.String() + "/partners"

	h.ok("PUT", path, w.aliceToken, models.ExercisePartnersRequest{UserIDs: []uuid.UUID{w.bob.ID, w.carol.ID}})
	if got := partnerIDs(sessionPartners(t, session)); len(got) != 2 || !got[w.bob.ID] || !got[w.carol.ID] {
		t.Fatalf("partners = %v, want Bob and Carol", got)
	}

	h.expect(http.StatusBadRequest, "PUT", path, w.aliceToken, models.ExercisePartnersRequest{UserIDs: []uuid.UUID{w.erin.ID}})
	h.expect(http.StatusBadRequest, "PUT", path, w.aliceToken, models.ExercisePartnersRequest{UserIDs: []uuid.UUID{w.alice.ID}})
	h.expect(http.StatusBadRequest, "PUT", path, w.aliceToken, models.ExercisePartnersRequest{UserIDs: []uuid.UUID{uuid.New()}})
	// Only the owner edits the list.
	h.expect(http.StatusNotFound, "PUT", path, w.bobToken, models.ExercisePartnersRequest{UserIDs: []uuid.UUID{w.dave.ID}})

	// A tagged user removes themself; anyone else can't.
	h.expect(http.StatusNotFound, "DELETE", path+"/me", w.erinToken, nil)
	h.ok("DELETE", path+"/me", w.carolToken, nil)
	h.expect(http.StatusNotFound, "DELETE", path+"/me", w.carolToken, nil)
	if got := partnerIDs(sessionPartners(t, session)); len(got) != 1 || !got[w.bob.ID] {
		t.Fatalf("partners after Carol left = %v, want Bob only", got)
	}

	// Replacing the list with an empty one clears it.
	h.ok("PUT", path, w.aliceToken, models.ExercisePartnersRequest{UserIDs: []uuid.UUID{}})
	if got := sessionPartners(t, session); len(got) != 0 {
		t.Fatalf("partners after clearing = %v, want none", got)
	}

	options := h.ok("GET", "/api/auth/exercises/"+session.ID.String()+"/partner-options", w.aliceToken, nil)
	peers, _ := options["options"].(map[string]any)["peers"].([]any)
	if len(peers) != 3 {
		t.Errorf("Alice's taggable peers = %d, want Bob, Carol and Dave", len(peers))
	}
	h.expect(http.StatusNotFound, "GET", "/api/auth/exercises/"+session.ID.String()+"/partner-options", w.bobToken, nil)
}

func setPartners(t *testing.T, exercise models.Exercise, owner uuid.UUID, partners ...uuid.UUID) {
	t.Helper()
	if _, err := database.SetExercisePartners(exercise.ID, owner, partners); err != nil {
		t.Fatal(err)
	}
}

func feedFor(t *testing.T, viewer uuid.UUID, owners ...uuid.UUID) []models.Activity {
	t.Helper()
	days := []models.ExerciseDay{}
	if err := database.Instance.Where("exercise_days.user_id IN ?", owners).Find(&days).Error; err != nil {
		t.Fatal(err)
	}
	activities, err := buildActivitiesFromExerciseDays(days, viewer)
	if err != nil {
		t.Fatal(err)
	}
	return activities
}

func TestFeedMergesMutualPartners(t *testing.T) {
	h := newAPIHarness(t)
	w := newPartnerWorld(t, h)
	base := time.Date(2026, 8, 5, 10, 0, 0, 0, time.UTC)

	aliceRun := seedSharedActivity(t, w.alice.ID, base, &w.run.ID, "", true)
	bobRun := seedSharedActivity(t, w.bob.ID, base.Add(5*time.Minute), &w.run.ID, "", true)
	daveRun := seedSharedActivity(t, w.dave.ID, base.Add(3*time.Hour), &w.run.ID, "", true)
	setPartners(t, aliceRun, w.alice.ID, w.bob.ID, w.carol.ID)
	setPartners(t, bobRun, w.bob.ID, w.alice.ID)
	setPartners(t, daveRun, w.dave.ID, w.alice.ID) // one-sided: Alice didn't tag Dave

	owners := []uuid.UUID{w.alice.ID, w.bob.ID, w.dave.ID}
	asBob := feedFor(t, w.bob.ID, owners...)
	if len(asBob) != 2 {
		t.Fatalf("feed has %d entries, want the joint run and Dave's", len(asBob))
	}
	joint, solo := asBob[1], asBob[0] // newest first
	if joint.User.ID != w.alice.ID || len(joint.Participants) != 1 || joint.Participants[0].ID != w.bob.ID {
		t.Errorf("joint entry = %s with %v, want Alice (earliest) with Bob", joint.User.ID, joint.Participants)
	}
	// Carol isn't Bob's peer: counted, not named.
	if len(joint.Partners) != 0 || joint.HiddenPartners != 1 {
		t.Errorf("as Bob: partners %v / hidden %d, want none named and one hidden", joint.Partners, joint.HiddenPartners)
	}
	if solo.User.ID != w.dave.ID || len(solo.Participants) != 0 || len(solo.Partners) != 1 || solo.Partners[0].ID != w.alice.ID {
		t.Errorf("one-sided entry = %s, participants %v, partners %v; want Dave with Alice as partner", solo.User.ID, solo.Participants, solo.Partners)
	}

	asAlice := feedFor(t, w.alice.ID, owners...)
	if got := asAlice[1]; len(got.Partners) != 1 || got.Partners[0].ID != w.carol.ID || got.HiddenPartners != 0 {
		t.Errorf("as Alice: partners %v / hidden %d, want Carol named", got.Partners, got.HiddenPartners)
	}

	// A private session leaves the feed, tags and all, and so no longer merges.
	if err := database.Instance.Model(&models.Exercise{}).Where("exercises.id = ?", bobRun.ID).Update("private", true).Error; err != nil {
		t.Fatal(err)
	}
	asBob = feedFor(t, w.bob.ID, owners...)
	if len(asBob) != 2 || len(asBob[1].Participants) != 0 {
		t.Errorf("with Bob's run private: %d entries, participants %v; want Alice solo and Dave", len(asBob), asBob[1].Participants)
	}
}

func setSessionDuration(t *testing.T, exercise models.Exercise, seconds models.Seconds) {
	t.Helper()
	if err := database.Instance.Model(&models.Exercise{}).Where("exercises.id = ?", exercise.ID).Update("duration", seconds).Error; err != nil {
		t.Fatal(err)
	}
}

func addGPSStart(t *testing.T, exercise models.Exercise, lat, lng float64) {
	t.Helper()
	operations, err := database.GetOperationsByExerciseID(exercise.ID)
	if err != nil || len(operations) == 0 {
		t.Fatalf("no operation: %v", err)
	}
	streams := models.StravaStreamsJSON{StravaActivityStreams: models.StravaActivityStreams{
		LatLng: &models.StravaStream[[]float64]{Data: [][]float64{{lat, lng}, {lat + 0.01, lng}}},
	}}
	set := models.OperationSet{OperationID: operations[0].ID, Enabled: true, StravaStreams: &streams}
	set.ID = uuid.New()
	if err := database.Instance.Omit("Operation").Create(&set).Error; err != nil {
		t.Fatal(err)
	}
}

func TestPartnerSuggestions(t *testing.T) {
	h := newAPIHarness(t)
	w := newPartnerWorld(t, h)
	base := time.Now().Truncate(24 * time.Hour).Add(10 * time.Hour)

	aliceRun := seedSharedActivity(t, w.alice.ID, base, &w.run.ID, "", true)
	setSessionDuration(t, aliceRun, 3600)
	bobRun := seedSharedActivity(t, w.bob.ID, base.Add(15*time.Minute), &w.run.ID, "", true)
	setSessionDuration(t, bobRun, 3600)
	carolRun := seedSharedActivity(t, w.carol.ID, base.Add(10*time.Minute), &w.run.ID, "", true)
	setSessionDuration(t, carolRun, 3000)
	daveLater := seedSharedActivity(t, w.dave.ID, base.Add(4*time.Hour), &w.run.ID, "", true)
	setSessionDuration(t, daveLater, 3600)
	erinSameTime := seedSharedActivity(t, w.erin.ID, base, &w.run.ID, "", true)
	setSessionDuration(t, erinSameTime, 3600)

	suggestions := func() map[uuid.UUID]string {
		t.Helper()
		exercise, err := database.GetExerciseByIDAndUserID(aliceRun.ID, w.alice.ID)
		if err != nil || exercise == nil {
			t.Fatalf("session not found: %v", err)
		}
		options, err := exercisePartnerOptions(*exercise, w.alice.ID)
		if err != nil {
			t.Fatal(err)
		}
		reasons := map[uuid.UUID]string{}
		for _, suggestion := range options.Suggestions {
			reasons[suggestion.User.ID] = suggestion.Reason
		}
		return reasons
	}

	got := suggestions()
	if len(got) != 2 || got[w.bob.ID] != models.PartnerReasonSameTime || got[w.carol.ID] != models.PartnerReasonSameTime {
		t.Fatalf("suggestions = %v, want Bob and Carol at the same time (not Dave, later; not Erin, no shared season)", got)
	}

	// Both GPS tracks start within a few metres for Bob; Carol starts kilometres away.
	addGPSStart(t, aliceRun, 59.9139, 10.7522)
	addGPSStart(t, bobRun, 59.9140, 10.7523)
	addGPSStart(t, carolRun, 59.95, 10.80)
	got = suggestions()
	if got[w.bob.ID] != models.PartnerReasonSameTimeAndPlace || got[w.carol.ID] != models.PartnerReasonSameTime {
		t.Errorf("with GPS: %v, want Bob same time and place, Carol same time", got)
	}

	// Private sessions and already-tagged peers are never suggested.
	if err := database.Instance.Model(&models.Exercise{}).Where("exercises.id = ?", carolRun.ID).Update("private", true).Error; err != nil {
		t.Fatal(err)
	}
	setPartners(t, aliceRun, w.alice.ID, w.bob.ID)
	if got = suggestions(); len(got) != 0 {
		t.Errorf("suggestions = %v, want none (Bob tagged, Carol private)", got)
	}
}

func TestWindowsOverlapEnough(t *testing.T) {
	at := func(minutes int) time.Time {
		return time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC).Add(time.Duration(minutes) * time.Minute)
	}
	cases := []struct {
		name                       string
		startA, endA, startB, endB int
		want                       bool
	}{
		{"identical", 0, 60, 0, 60, true},
		{"half of the shorter", 0, 60, 30, 90, true},
		{"short one inside a long one", 0, 120, 30, 50, true},
		{"less than half", 0, 60, 40, 100, false},
		{"disjoint", 0, 60, 90, 120, false},
		{"empty window", 0, 0, 0, 60, false},
	}
	for _, c := range cases {
		if got := windowsOverlapEnough(at(c.startA), at(c.endA), at(c.startB), at(c.endB)); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
