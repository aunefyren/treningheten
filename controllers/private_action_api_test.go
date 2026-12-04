package controllers

import (
	"net/http"
	"testing"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

// actionNames lists the names of the actions GET /actions offers the caller.
func actionNames(t *testing.T, h *apiHarness, token string) map[string]bool {
	t.Helper()
	names := map[string]bool{}
	for _, raw := range field(t, h.ok("GET", "/api/auth/actions", token, nil), "actions").([]any) {
		names[raw.(map[string]any)["name"].(string)] = true
	}
	return names
}

func TestPrivateActions(t *testing.T) {
	h := newAPIHarness(t)
	database.SeedActions()
	owner, token := h.user("owner@private.test", false)
	_, strangerToken := h.user("stranger@private.test", false)
	_, adminToken := h.user("admin@private.test", true)

	// A regular user's new action is private to them.
	created := h.expect(http.StatusCreated, "POST", "/api/auth/actions", token, models.ActionCreationRequest{
		Name: "secret move", Type: "lifting",
	})
	action := field(t, created, "action").(map[string]any)
	actionID := action["id"].(string)
	if action["user_id"] != owner.ID.String() {
		t.Errorf("new action owner = %v, want %s", action["user_id"], owner.ID)
	}

	// Only admins share with everyone.
	h.expect(http.StatusForbidden, "POST", "/api/auth/actions", token, models.ActionCreationRequest{
		Name: "Everyone Move", Type: "lifting", Shared: true,
	})
	shared := field(t, h.expect(http.StatusCreated, "POST", "/api/auth/actions", adminToken, models.ActionCreationRequest{
		Name: "Everyone Move", Type: "lifting", Shared: true,
	}), "action").(map[string]any)
	if shared["user_id"] != nil {
		t.Errorf("shared action owner = %v, want none", shared["user_id"])
	}

	// The picker offers the catalog plus the caller's own actions only.
	if names := actionNames(t, h, token); !names["Secret Move"] || !names["Everyone Move"] || !names["Padel"] {
		t.Errorf("owner's picker lacks an expected action: %v", names["Secret Move"])
	}
	if names := actionNames(t, h, strangerToken); names["Secret Move"] || !names["Everyone Move"] {
		t.Errorf("stranger's picker: secret=%v everyone=%v, want false/true", names["Secret Move"], names["Everyone Move"])
	}

	// Names stay unambiguous among the actions a user sees, ignoring case.
	h.expect(http.StatusConflict, "POST", "/api/auth/actions", token, models.ActionCreationRequest{Name: "SECRET MOVE", Type: "lifting"})
	h.expect(http.StatusConflict, "POST", "/api/auth/actions", token, models.ActionCreationRequest{Name: "padel", Type: "timing"})
	// Another user may have a private action of the same name.
	h.expect(http.StatusCreated, "POST", "/api/auth/actions", strangerToken, models.ActionCreationRequest{Name: "Secret Move", Type: "timing"})

	// The owner can use it by id and by name; the stranger's same-named action stays theirs.
	sessionID := uuid.MustParse(createTodaySession(t, h, token))
	operation := field(t, h.expect(http.StatusCreated, "POST", "/api/auth/operations", token, models.OperationCreationRequest{
		ExerciseID: sessionID, Action: uuidPtr(uuid.MustParse(actionID)), WeightUnit: "kg", DistanceUnit: "km",
	}), "operation").(map[string]any)
	operationID := operation["id"].(string)
	updated := field(t, h.ok("PUT", "/api/auth/operations/"+operationID, token, models.OperationUpdateRequest{
		Action: "Secret Move", WeightUnit: "kg", DistanceUnit: "km",
	}), "operation").(map[string]any)
	if got := updated["action"].(map[string]any)["id"]; got != actionID {
		t.Errorf("selecting \"Secret Move\" by name picked %v, want the owner's %s", got, actionID)
	}

	// A stranger can't attach the private action, nor read its statistics.
	strangerSession := uuid.MustParse(createTodaySession(t, h, strangerToken))
	h.expect(http.StatusBadRequest, "POST", "/api/auth/operations", strangerToken, models.OperationCreationRequest{
		ExerciseID: strangerSession, Action: uuidPtr(uuid.MustParse(actionID)), Type: "lifting", WeightUnit: "kg", DistanceUnit: "km",
	})
	statistics := "/api/auth/actions/" + actionID + "/statistics?start=2026-01-01T00:00:00Z&end=2027-01-01T00:00:00Z"
	h.ok("GET", statistics, token, nil)
	h.expect(http.StatusBadRequest, "GET", statistics, strangerToken, nil)
	h.expect(http.StatusNotFound, "PUT", "/api/auth/activity-goal-settings", strangerToken, models.ActivityGoalSettingUpdateRequest{
		ActionID: uuid.MustParse(actionID), CountsTowardGoal: false,
	})

	// Catalog lookups never match a private action.
	if catalog, _ := database.GetEnabledActionByName("Secret Move"); catalog != nil {
		t.Error("a private action matched a catalog name lookup")
	}
}

func uuidPtr(value uuid.UUID) *uuid.UUID { return &value }
