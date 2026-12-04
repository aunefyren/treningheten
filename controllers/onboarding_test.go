package controllers

import (
	"net/http"
	"testing"
	"time"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/middlewares"
	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

// registerThroughInvite registers a member with the invite code and returns the access
// token the registration answers with (registering logs you in).
func registerThroughInvite(t *testing.T, h *apiHarness, email, code string) string {
	t.Helper()
	registered := h.expect(http.StatusCreated, "POST", "/api/open/users", "", models.UserCreationRequest{
		FirstName: "New", LastName: "Member", Email: email,
		Password: "Password123", PasswordRepeat: "Password123", InviteCode: code,
	})
	token, _ := field(t, registered, "data", "access_token").(string)
	if token == "" {
		t.Fatalf("registration answered no access token: %v", registered)
	}
	return token
}

// TestOnboardingFlow walks a new member from an invite that suggests a season to the end of
// onboarding: held by the takeover, the invite's season offered, joining it, finishing.
func TestOnboardingFlow(t *testing.T) {
	h := newAPIHarness(t)
	_, adminToken := h.user("admin@onboarding.test", true)

	now := time.Now()
	invited := seedSeason(t, "Invited season", now.AddDate(0, 0, 7), now.AddDate(0, 0, 60), false)
	other := seedSeason(t, "Other season", now.AddDate(0, 0, 7), now.AddDate(0, 0, 60), false)
	seedSeason(t, "Finished season", now.AddDate(0, 0, -60), now.AddDate(0, 0, -7), false)

	created := h.expect(http.StatusCreated, "POST", "/api/admin/invites", adminToken, models.InviteCreationRequest{SeasonID: &invited.ID})
	code, _ := field(t, created, "invitation").(string)
	token := registerThroughInvite(t, h, "new@onboarding.test", code)

	// The new member is held by onboarding, and validation says so.
	if validated := h.ok("POST", "/api/auth/tokens/validate", token, nil); validated["pending_flow"] != middlewares.FlowOnboarding {
		t.Fatalf("validate pending_flow = %v, want onboarding", validated["pending_flow"])
	}
	held := h.expect(http.StatusForbidden, "GET", "/api/auth/news", token, nil)
	if held["pending_flow"] != middlewares.FlowOnboarding {
		t.Errorf("locked response = %v, want pending_flow onboarding", held)
	}

	state := field(t, h.ok("GET", "/api/auth/onboarding", token, nil), "onboarding").(map[string]any)
	if state["first_name"] != "New" || state["onboarded_at"] != nil {
		t.Errorf("onboarding state = %v", state)
	}
	if id := idOf(t, state, "invite_season"); id != invited.ID.String() {
		t.Errorf("invite_season = %s, want the invited season", id)
	}
	if joinable := field(t, state, "joinable_seasons").([]any); len(joinable) != 2 {
		t.Errorf("joinable_seasons = %v, want the two upcoming seasons (not the finished one)", joinable)
	}

	// The season step's routes are open while onboarding.
	h.ok("GET", "/api/auth/seasons/"+invited.ID.String(), token, nil)
	h.expect(http.StatusCreated, "POST", "/api/auth/goals", token, models.GoalCreationRequest{ExerciseInterval: 3, Competing: true, SeasonID: invited.ID})
	// A new account starts with walks left out of the goal.
	walksExcluded := false
	for _, setting := range field(t, h.ok("GET", "/api/auth/activity-goal-settings", token, nil), "activity_goal_settings").([]any) {
		if field(t, setting, "action_name") == "Walking" && field(t, setting, "counts_toward_goal") == false {
			walksExcluded = true
		}
	}
	if !walksExcluded {
		t.Error("a new account should start with Walking excluded from the goal")
	}
	h.ok("GET", "/api/auth/hr-zone-systems", token, nil)
	member, err := database.GetAllUserInformationByEmail("new@onboarding.test")
	if err != nil {
		t.Fatal(err)
	}
	maxHR := 190
	h.ok("PUT", "/api/auth/users/"+member.ID.String()+"/training-profile", token, models.UserTrainingProfileRequest{MaxHeartrate: &maxHR})

	state = field(t, h.ok("GET", "/api/auth/onboarding", token, nil), "onboarding").(map[string]any)
	if state["invite_season"] != nil {
		t.Errorf("invite_season = %v after joining it, want none", state["invite_season"])
	}
	joined := field(t, state, "joined_seasons").([]any)
	if len(joined) != 1 || idOf(t, joined[0]) != invited.ID.String() {
		t.Errorf("joined_seasons = %v, want the invited season", joined)
	}
	if joinable := field(t, state, "joinable_seasons").([]any); len(joinable) != 1 || idOf(t, joinable[0]) != other.ID.String() {
		t.Errorf("joinable_seasons = %v, want only the other season", joinable)
	}

	// Finishing lifts the lock; finishing again keeps the first moment.
	h.ok("POST", "/api/auth/onboarding/complete", token, nil)
	h.expect(http.StatusCreated, "GET", "/api/auth/news", token, nil)
	if validated := h.ok("POST", "/api/auth/tokens/validate", token, nil); validated["pending_flow"] != "" {
		t.Errorf("validate pending_flow = %v after finishing, want none", validated["pending_flow"])
	}
	member, err = database.GetAllUserInformationByEmail("new@onboarding.test")
	if err != nil || member.OnboardedAt == nil {
		t.Fatalf("onboarded_at not set: %v, %v", member.OnboardedAt, err)
	}
	first := *member.OnboardedAt
	h.ok("POST", "/api/auth/onboarding/complete", token, nil)
	member, _ = database.GetAllUserInformationByEmail("new@onboarding.test")
	if member.OnboardedAt == nil || !member.OnboardedAt.Equal(first) {
		t.Errorf("onboarded_at moved on a second finish: %v, want %v", member.OnboardedAt, first)
	}
}

// An invite without a season (the startup invite, say) still onboards; there is just no
// season to preselect.
func TestOnboardingWithoutInviteSeason(t *testing.T) {
	h := newAPIHarness(t)
	_, adminToken := h.user("admin@plain.test", true)
	created := h.expect(http.StatusCreated, "POST", "/api/admin/invites", adminToken, nil)
	token := registerThroughInvite(t, h, "plain@onboarding.test", field(t, created, "invitation").(string))

	state := field(t, h.ok("GET", "/api/auth/onboarding", token, nil), "onboarding").(map[string]any)
	if state["invite_season"] != nil {
		t.Errorf("invite_season = %v, want none", state["invite_season"])
	}
	if joinable := field(t, state, "joinable_seasons").([]any); len(joinable) != 0 {
		t.Errorf("joinable_seasons = %v, want none", joinable)
	}
}

func TestInviteWithSeason(t *testing.T) {
	h := newAPIHarness(t)
	_, adminToken := h.user("admin@invite.test", true)
	now := time.Now()
	season := seedSeason(t, "Spring", now.AddDate(0, 0, 7), now.AddDate(0, 0, 60), false)
	over := seedSeason(t, "Last year", now.AddDate(0, 0, -60), now.AddDate(0, 0, -7), false)

	nilID := uuid.Nil
	unknown := uuid.New()
	h.expect(http.StatusBadRequest, "POST", "/api/admin/invites", adminToken, "{broken")
	h.expect(http.StatusBadRequest, "POST", "/api/admin/invites", adminToken, models.InviteCreationRequest{SeasonID: &nilID})
	h.expect(http.StatusBadRequest, "POST", "/api/admin/invites", adminToken, models.InviteCreationRequest{SeasonID: &unknown})
	h.expect(http.StatusBadRequest, "POST", "/api/admin/invites", adminToken, models.InviteCreationRequest{SeasonID: &over.ID})

	created := h.expect(http.StatusCreated, "POST", "/api/admin/invites", adminToken, models.InviteCreationRequest{SeasonID: &season.ID})
	invites := field(t, created, "invites").([]any)
	if len(invites) != 1 {
		t.Fatalf("invites = %v, want only the valid one", invites)
	}
	if name := field(t, invites[0], "season", "name"); name != "Spring" {
		t.Errorf("invite season = %v, want Spring", name)
	}
}
