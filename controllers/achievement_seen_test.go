package controllers

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

// oneOfUsAchievementID is the seeded "One of us" achievement (ValidateAchievements).
const oneOfUsAchievementID = "7f2d49ad-d056-415e-aa80-0ada6db7cc00"

func newUnseenDelegation(t *testing.T, userID uuid.UUID) models.AchievementDelegation {
	t.Helper()
	delegation := models.AchievementDelegation{UserID: userID, AchievementID: uuid.MustParse(oneOfUsAchievementID), GivenAt: time.Now(), Enabled: true}
	delegation.ID = uuid.New()
	created, err := database.RegisterAchievementDelegationInDB(delegation)
	if err != nil {
		t.Fatal(err)
	}
	return created
}

func delegationSeen(t *testing.T, delegationID uuid.UUID) bool {
	t.Helper()
	var delegation models.AchievementDelegation
	if err := database.Instance.Where("id = ?", delegationID).First(&delegation).Error; err != nil {
		t.Fatal(err)
	}
	return delegation.Seen
}

// TestAchievementsSeen: reading achievements (as the profile page does) no longer marks them
// seen; /achievements marks the ones it showed, by id, and only the caller's own.
func TestAchievementsSeen(t *testing.T) {
	h := newAPIHarness(t)
	user, token := h.user("seen@achievements.test", false)
	_, strangerToken := h.user("stranger@achievements.test", false)

	shown := newUnseenDelegation(t, user.ID)
	grantedLater := newUnseenDelegation(t, user.ID)

	h.ok("GET", "/api/auth/achievements?user="+user.ID.String(), token, nil)
	h.ok("GET", "/api/auth/achievements", token, nil)
	if delegationSeen(t, shown.ID) || delegationSeen(t, grantedLater.ID) {
		t.Fatal("reading achievements marked them seen")
	}

	// Someone else can't mark them.
	stranger := h.ok("POST", "/api/auth/achievements/seen", strangerToken, models.AchievementSeenRequest{DelegationIDs: []string{shown.ID.String()}})
	if stranger["updated"] != float64(0) || delegationSeen(t, shown.ID) {
		t.Errorf("a stranger marked another user's achievement seen: %v", stranger)
	}

	result := h.ok("POST", "/api/auth/achievements/seen", token, models.AchievementSeenRequest{DelegationIDs: []string{shown.ID.String()}})
	if result["updated"] != float64(1) {
		t.Errorf("updated = %v, want 1", result["updated"])
	}
	if !delegationSeen(t, shown.ID) {
		t.Error("the shown achievement is not seen")
	}
	if delegationSeen(t, grantedLater.ID) {
		t.Error("an achievement the page didn't show was marked seen")
	}

	h.expect(http.StatusBadRequest, "POST", "/api/auth/achievements/seen", token, models.AchievementSeenRequest{DelegationIDs: []string{"nope"}})
	h.expect(http.StatusBadRequest, "POST", "/api/auth/achievements/seen", token, "{broken")
	tooMany := make([]string, maxAchievementSeenIDs+1)
	for i := range tooMany {
		tooMany[i] = uuid.NewString()
	}
	h.expect(http.StatusBadRequest, "POST", "/api/auth/achievements/seen", token, models.AchievementSeenRequest{DelegationIDs: tooMany})
	h.ok("POST", "/api/auth/achievements/seen", token, models.AchievementSeenRequest{})
}

// TestAchievementPushBody: the push names the achievement it is about.
func TestAchievementPushBody(t *testing.T) {
	if got := achievementPushBody(models.Achievement{Name: "One of us"}); !strings.Contains(got, "“One of us”") {
		t.Errorf("body = %q, want the achievement's name", got)
	}
	if got := achievementPushBody(models.Achievement{Name: "  "}); got != "You just got a new achievement 🏆" {
		t.Errorf("nameless body = %q", got)
	}
}
