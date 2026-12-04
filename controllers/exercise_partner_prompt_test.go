package controllers

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

// promptSessionTime is a moment today that stays in the current week and day, so the
// prompt's "this week" rule holds whenever the suite runs.
func promptSessionTime() time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 1, 0, now.Location())
}

func openTags(t *testing.T, h *apiHarness, token string) []models.PartnerTagPrompt {
	t.Helper()
	recorder := h.do("GET", "/api/auth/partner-tags/open", token, nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("open tags: %d %s", recorder.Code, recorder.Body.String())
	}
	var body struct {
		Tags []models.PartnerTagPrompt `json:"tags"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Tags
}

func ownSessions(t *testing.T, userID uuid.UUID) []models.Exercise {
	t.Helper()
	sessions, err := ownSessionsOnDay(userID, promptSessionTime())
	if err != nil {
		t.Fatal(err)
	}
	return sessions
}

func TestPartnerPromptTagBack(t *testing.T) {
	h := newAPIHarness(t)
	w := newPartnerWorld(t, h)
	at := promptSessionTime()
	aliceRun := seedSharedActivity(t, w.alice.ID, at, &w.run.ID, "", true)
	bobRun := seedSharedActivity(t, w.bob.ID, at.Add(time.Minute), &w.run.ID, "", true)
	setPartners(t, aliceRun, w.alice.ID, w.bob.ID)

	tags := openTags(t, h, w.bobToken)
	if len(tags) != 1 || tags[0].Owner.ID != w.alice.ID || tags[0].MyExerciseID == nil || *tags[0].MyExerciseID != bobRun.ID || tags[0].CanCopy {
		t.Fatalf("open tags = %+v, want Alice's run offering a tag-back on Bob's run", tags)
	}
	if got := openTags(t, h, w.aliceToken); len(got) != 0 {
		t.Errorf("Alice, the tagger, has open tags: %+v", got)
	}

	// Someone who isn't tagged can't answer.
	h.expect(http.StatusNotFound, "POST", "/api/auth/partner-tags/"+aliceRun.ID.String()+"/tag-back", w.carolToken, nil)

	h.ok("POST", "/api/auth/partner-tags/"+aliceRun.ID.String()+"/tag-back", w.bobToken, nil)
	if got := partnerIDs(sessionPartners(t, bobRun)); len(got) != 1 || !got[w.alice.ID] {
		t.Errorf("Bob's partners after tag-back = %v, want Alice", got)
	}
	if got := openTags(t, h, w.bobToken); len(got) != 0 {
		t.Errorf("open tags after tag-back = %+v, want none", got)
	}
	if feed := feedFor(t, w.bob.ID, w.alice.ID, w.bob.ID); len(feed) != 1 || len(feed[0].Participants) != 1 {
		t.Errorf("feed after tag-back has %d entries, want one joint entry", len(feed))
	}
	// Answered: a second tag-back finds nothing open.
	h.expect(http.StatusNotFound, "POST", "/api/auth/partner-tags/"+aliceRun.ID.String()+"/tag-back", w.bobToken, nil)
}

func TestPartnerPromptCopy(t *testing.T) {
	h := newAPIHarness(t)
	w := newPartnerWorld(t, h)
	at := promptSessionTime()
	aliceRun := seedSharedActivity(t, w.alice.ID, at, &w.run.ID, "", true)
	setSessionDuration(t, aliceRun, 1800)

	// A second activity on a type private to Alice, with a set carrying every copied value.
	private := models.Action{Enabled: true, Name: "Hill sprints", Type: "running", UserID: &w.alice.ID}
	private.ID = uuid.New()
	if err := database.Instance.Create(&private).Error; err != nil {
		t.Fatal(err)
	}
	operation := models.Operation{ExerciseID: aliceRun.ID, Enabled: true, ActionID: &private.ID, Type: "running", DistanceUnit: "km", Position: 1}
	operation.ID = uuid.New()
	if err := database.Instance.Omit("Exercise", "Action", "Gear").Create(&operation).Error; err != nil {
		t.Fatal(err)
	}
	distance, reps, weight := 4.2, 8.0, 20.0
	stravaID := "123"
	set := models.OperationSet{OperationID: operation.ID, Enabled: true, Distance: &distance, Repetitions: &reps, Weight: &weight,
		Time: models.SecondsPtr(1500), MovingTime: models.SecondsPtr(1400), StravaID: &stravaID}
	set.ID = uuid.New()
	if err := database.Instance.Omit("Operation").Create(&set).Error; err != nil {
		t.Fatal(err)
	}
	setPartners(t, aliceRun, w.alice.ID, w.bob.ID)

	tags := openTags(t, h, w.bobToken)
	if len(tags) != 1 || !tags[0].CanCopy || tags[0].MyExerciseID != nil {
		t.Fatalf("open tags = %+v, want a copy offer", tags)
	}

	body := h.expect(http.StatusCreated, "POST", "/api/auth/partner-tags/"+aliceRun.ID.String()+"/copy", w.bobToken, nil)
	if body["exercise_day_id"] == nil {
		t.Errorf("copy response has no exercise_day_id: %v", body)
	}

	mine := ownSessions(t, w.bob.ID)
	if len(mine) != 1 {
		t.Fatalf("Bob has %d workouts today, want the copy", len(mine))
	}
	copied := mine[0]
	if !copied.CountsTowardGoal || copied.Private || copied.Duration == nil || *copied.Duration != 1800 || copied.Time == nil || !copied.Time.Equal(*aliceRun.Time) {
		t.Errorf("copy = counts %v private %v duration %v time %v; want counting, public, 1800 s at Alice's time",
			copied.CountsTowardGoal, copied.Private, copied.Duration, copied.Time)
	}
	if got := partnerIDs(sessionPartners(t, copied)); len(got) != 1 || !got[w.alice.ID] {
		t.Errorf("copy's partners = %v, want Alice", got)
	}

	operations, err := database.GetOperationsByExerciseID(copied.ID)
	if err != nil || len(operations) != 2 {
		t.Fatalf("copy has %d activities (%v), want 2", len(operations), err)
	}
	var run, sprints *models.Operation
	for i := range operations {
		if operations[i].Position == 1 {
			sprints = &operations[i]
		} else {
			run = &operations[i]
		}
	}
	if run == nil || run.ActionID == nil || *run.ActionID != w.run.ID {
		t.Errorf("catalog activity type not kept: %+v", run)
	}
	// Alice's private type has no namesake Bob can use: no type, the name kept as the title.
	if sprints == nil || sprints.ActionID != nil || sprints.Note == nil || *sprints.Note != "Hill sprints" {
		t.Errorf("private activity type copied as %+v, want no type and the note \"Hill sprints\"", sprints)
	}
	sets, err := database.GetOperationSetsByOperationID(sprints.ID)
	if err != nil || len(sets) != 1 {
		t.Fatalf("copy has %d sets (%v), want 1", len(sets), err)
	}
	s := sets[0]
	if *s.Distance != distance || *s.Repetitions != reps || *s.Weight != weight || *s.Time != 1500 || *s.MovingTime != 1400 || s.StravaID != nil {
		t.Errorf("copied set = %+v, want the values without the Strava link", s)
	}

	if got := openTags(t, h, w.bobToken); len(got) != 0 {
		t.Errorf("open tags after copy = %+v, want none", got)
	}
	if feed := feedFor(t, w.bob.ID, w.alice.ID, w.bob.ID); len(feed) != 1 || len(feed[0].Participants) != 1 {
		t.Errorf("feed after copy has %d entries, want one joint entry", len(feed))
	}
}

func TestPartnerPromptCopyRefusedWhenLogged(t *testing.T) {
	h := newAPIHarness(t)
	w := newPartnerWorld(t, h)
	at := promptSessionTime()
	aliceRun := seedSharedActivity(t, w.alice.ID, at, &w.run.ID, "", true)
	seedSharedActivity(t, w.bob.ID, at, &w.run.ID, "", true)
	setPartners(t, aliceRun, w.alice.ID, w.bob.ID)

	h.expect(http.StatusBadRequest, "POST", "/api/auth/partner-tags/"+aliceRun.ID.String()+"/copy", w.bobToken, nil)
	if got := ownSessions(t, w.bob.ID); len(got) != 1 {
		t.Errorf("Bob has %d workouts, want his own only", len(got))
	}
}

func TestPartnerPromptDismissAndHidden(t *testing.T) {
	h := newAPIHarness(t)
	w := newPartnerWorld(t, h)
	at := promptSessionTime()
	aliceRun := seedSharedActivity(t, w.alice.ID, at, &w.run.ID, "", true)
	setPartners(t, aliceRun, w.alice.ID, w.bob.ID)

	h.ok("POST", "/api/auth/partner-tags/"+aliceRun.ID.String()+"/dismiss", w.bobToken, nil)
	if got := openTags(t, h, w.bobToken); len(got) != 0 {
		t.Errorf("open tags after dismiss = %+v, want none", got)
	}
	if got := partnerIDs(sessionPartners(t, aliceRun)); !got[w.bob.ID] {
		t.Errorf("dismiss removed the tag: partners %v", got)
	}

	// Untagging and tagging again asks again.
	setPartners(t, aliceRun, w.alice.ID)
	setPartners(t, aliceRun, w.alice.ID, w.bob.ID)
	if got := openTags(t, h, w.bobToken); len(got) != 1 {
		t.Errorf("open tags after re-tag = %d, want 1", len(got))
	}

	// Private and switched-off workouts never ask.
	if err := database.Instance.Model(&models.Exercise{}).Where("exercises.id = ?", aliceRun.ID).Update("private", true).Error; err != nil {
		t.Fatal(err)
	}
	if got := openTags(t, h, w.bobToken); len(got) != 0 {
		t.Errorf("open tags for a private workout = %+v, want none", got)
	}
	h.expect(http.StatusNotFound, "POST", "/api/auth/partner-tags/"+aliceRun.ID.String()+"/copy", w.bobToken, nil)
}

func TestPartnerPromptOldWeekNotOpen(t *testing.T) {
	h := newAPIHarness(t)
	w := newPartnerWorld(t, h)
	old := seedSharedActivity(t, w.alice.ID, promptSessionTime().AddDate(0, 0, -8), &w.run.ID, "", true)
	setPartners(t, old, w.alice.ID, w.bob.ID)
	// The tag is new, but the workout's week is over.
	if got := openTags(t, h, w.bobToken); len(got) != 0 {
		t.Errorf("open tags for last week's workout = %+v, want none", got)
	}
}

func TestTagBackTarget(t *testing.T) {
	newControllerTestDB(t) // the window fallback looks up the session's activities
	base := time.Date(2026, 8, 5, 10, 0, 0, 0, time.UTC)
	session := func(at time.Time, seconds models.Seconds) models.Exercise {
		e := models.Exercise{Time: &at, Duration: models.SecondsPtr(seconds), IsOn: true}
		e.ID = uuid.New()
		return e
	}
	theirs := session(base, 3600)
	morning := session(base.Add(-4*time.Hour), 1800)
	same := session(base.Add(10*time.Minute), 3600)

	if got := tagBackTarget(theirs, []models.Exercise{morning, same}); got == nil || got.ID != same.ID {
		t.Errorf("target = %v, want the overlapping workout", got)
	}
	if got := tagBackTarget(theirs, []models.Exercise{morning}); got == nil || got.ID != morning.ID {
		t.Errorf("target without overlap = %v, want the earliest", got)
	}
	if got := tagBackTarget(theirs, nil); got != nil {
		t.Errorf("target with no workouts = %v, want nil", got)
	}
}

func TestPartnerPushMessage(t *testing.T) {
	h := newAPIHarness(t)
	w := newPartnerWorld(t, h)
	at := promptSessionTime()
	now := time.Now()
	alice, err := database.GetUserInformation(w.alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	bob, err := database.GetUserInformation(w.bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	aliceRun := seedSharedActivity(t, w.alice.ID, at, &w.run.ID, "", true)
	setPartners(t, aliceRun, w.alice.ID, w.bob.ID)

	// Bob logged nothing: the copy offer, opening his prompt.
	body, highlight, err := partnerPushMessage(w.bob.ID, alice, aliceRun.ID, now)
	if err != nil || highlight == nil || *highlight != aliceRun.ID.String() ||
		body != alice.FirstName+" says you went for a run together today. Add it to your workouts?" {
		t.Errorf("copy push = %q, %v, %v", body, highlight, err)
	}

	// Bob logged a workout: the tag-back offer.
	bobRun := seedSharedActivity(t, w.bob.ID, at.Add(time.Minute), &w.run.ID, "", true)
	body, highlight, _ = partnerPushMessage(w.bob.ID, alice, aliceRun.ID, now)
	if highlight == nil || body != alice.FirstName+" says you went for a run together today. Tag them back?" {
		t.Errorf("tag-back push = %q, %v", body, highlight)
	}

	// Bob tags Alice back: her push says so and opens the feed, not a prompt.
	setPartners(t, bobRun, w.bob.ID, w.alice.ID)
	body, highlight, _ = partnerPushMessage(w.alice.ID, bob, bobRun.ID, now)
	if highlight != nil || body != bob.FirstName+" tagged you back: you went for a run together today." {
		t.Errorf("tagged-back push = %q, %v", body, highlight)
	}
}

func TestPartnerDayPhrase(t *testing.T) {
	now := time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC) // a Friday
	cases := map[time.Time]string{
		time.Date(2026, 12, 4, 6, 0, 0, 0, time.UTC):  "today",
		time.Date(2026, 12, 3, 23, 0, 0, 0, time.UTC): "yesterday",
		time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC): "on Monday",
		time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC): "on 20 November",
	}
	for date, want := range cases {
		if got := partnerDayPhrase(date, now); got != want {
			t.Errorf("partnerDayPhrase(%s) = %q, want %q", date, got, want)
		}
	}
}
