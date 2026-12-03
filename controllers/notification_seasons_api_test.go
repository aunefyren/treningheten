package controllers

import (
	"net/http"
	"testing"
	"time"

	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

// TestPushNotificationToSeasons: the admin form lists the seasons with who joined them, and a
// push to several seasons reaches each participant's devices once and nobody else's.
func TestPushNotificationToSeasons(t *testing.T) {
	h := newAPIHarness(t)
	withVAPIDKeys(t)

	_, adminToken := h.user("admin@seasons.test", true)
	both, bothToken := h.user("both@seasons.test", false)
	quiet, _ := h.user("quiet@seasons.test", false)
	outsider, outsiderToken := h.user("outsider@seasons.test", false)

	phone, phoneDeliveries := pushEndpoint(t, http.StatusCreated)
	outsiderPhone, outsiderDeliveries := pushEndpoint(t, http.StatusCreated)
	subscribe := func(token string, endpoint string) {
		request := models.SubscriptionCreationRequest{Subscription: browserSubscription(t, endpoint)}
		h.expect(http.StatusCreated, "POST", "/api/auth/notifications/subscribe", token, request)
	}
	subscribe(bothToken, phone.URL)
	subscribe(outsiderToken, outsiderPhone.URL)

	now := time.Now()
	spring := seedSeason(t, "Spring", now.AddDate(0, -6, 0), now.AddDate(0, -4, 0), false)
	autumn := seedSeason(t, "Autumn", now.AddDate(0, -2, 0), now.AddDate(0, 1, 0), false)
	other := seedSeason(t, "Other", now.AddDate(-1, 0, 0), now.AddDate(-1, 2, 0), false)
	seedGoal(t, both.ID, spring, 3)
	seedGoal(t, both.ID, autumn, 3)
	seedGoal(t, quiet.ID, autumn, 3)
	seedGoal(t, outsider.ID, other, 3)

	listed := h.expect(http.StatusOK, "GET", "/api/admin/notifications/seasons", adminToken, nil)
	seasons := field(t, listed, "seasons").([]any)
	if len(seasons) != 3 || field(t, seasons[0], "name") != "Autumn" {
		t.Fatalf("seasons = %v, want 3, newest (Autumn) first", seasons)
	}
	if users := field(t, seasons[0], "user_ids").([]any); len(users) != 2 {
		t.Errorf("Autumn user_ids = %v, want 2", users)
	}
	subscribed := field(t, listed, "subscribed_user_ids").([]any)
	if len(subscribed) != 2 {
		t.Errorf("subscribed_user_ids = %v, want both participants with a phone (both and outsider)", subscribed)
	}

	h.expect(http.StatusBadRequest, "POST", "/api/admin/notifications/push/seasons", adminToken, models.SeasonNotificationRequest{Title: "t", Body: "b"})
	h.expect(http.StatusBadRequest, "POST", "/api/admin/notifications/push/seasons", adminToken, models.SeasonNotificationRequest{SeasonIDs: []uuid.UUID{spring.ID}, Body: "b"})
	h.expect(http.StatusForbidden, "POST", "/api/admin/notifications/push/seasons", bothToken, models.SeasonNotificationRequest{SeasonIDs: []uuid.UUID{spring.ID}, Title: "t", Body: "b"})

	pushed := h.expect(http.StatusCreated, "POST", "/api/admin/notifications/push/seasons", adminToken, models.SeasonNotificationRequest{
		SeasonIDs: []uuid.UUID{spring.ID, autumn.ID}, Title: "Wrapped is out", Body: "See your year", Category: "wrapped",
	})
	if pushed["people"] != float64(2) || pushed["users"] != float64(1) || pushed["devices"] != float64(1) {
		t.Errorf("pushed = %v, want 2 people, 1 reached on 1 device", pushed)
	}
	if phoneDeliveries.Load() != 1 {
		t.Errorf("the participant in both seasons got %d pushes, want 1", phoneDeliveries.Load())
	}
	if outsiderDeliveries.Load() != 0 {
		t.Errorf("someone outside the chosen seasons got %d pushes, want 0", outsiderDeliveries.Load())
	}
}

func TestSeasonRecipients(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	one, two, three := uuid.New(), uuid.New(), uuid.New()
	participants := []models.SeasonParticipant{{SeasonID: one, UserID: a}, {SeasonID: two, UserID: a}, {SeasonID: two, UserID: b}, {SeasonID: three, UserID: c}}

	got := seasonRecipients(participants, []uuid.UUID{one, two})
	if len(got) != 2 || got[0] != a || got[1] != b {
		t.Errorf("recipients = %v, want a then b, each once", got)
	}
	if got := seasonRecipients(participants, nil); len(got) != 0 {
		t.Errorf("no seasons should reach nobody, got %v", got)
	}
}
