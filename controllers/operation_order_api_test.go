package controllers

import (
	"net/http"
	"testing"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

// sessionOperationIDs returns the session's activity IDs in display order, and each
// activity's set IDs, as the builder reads them.
func sessionOperationIDs(t *testing.T, sessionID uuid.UUID, userID uuid.UUID) ([]uuid.UUID, map[uuid.UUID][]uuid.UUID) {
	t.Helper()
	exercise, err := database.GetExerciseByIDAndUserID(sessionID, userID)
	if err != nil || exercise == nil {
		t.Fatalf("session not found: %v", err)
	}
	operations, err := database.GetOperationsByExerciseID(exercise.ID)
	if err != nil {
		t.Fatal(err)
	}
	objects, err := ConvertOperationsToOperationObjects(operations)
	if err != nil {
		t.Fatal(err)
	}
	ids := []uuid.UUID{}
	sets := map[uuid.UUID][]uuid.UUID{}
	for _, object := range objects {
		ids = append(ids, object.ID)
		for _, set := range object.OperationSets {
			sets[object.ID] = append(sets[object.ID], set.ID)
		}
	}
	return ids, sets
}

func TestReorderActivitiesAndSets(t *testing.T) {
	h := newAPIHarness(t)
	user, token := h.user("lifter@order.test", false)
	_, strangerToken := h.user("stranger@order.test", false)

	sessionID := uuid.MustParse(createTodaySession(t, h, token))
	created := []uuid.UUID{}
	for i := 0; i < 3; i++ {
		operation := h.expect(http.StatusCreated, "POST", "/api/auth/operations", token, models.OperationCreationRequest{
			ExerciseID: sessionID, Type: "lifting", WeightUnit: "kg", DistanceUnit: "km",
		})
		created = append(created, uuid.MustParse(idOf(t, operation, "operation")))
	}
	setIDs := []uuid.UUID{}
	for i := 0; i < 3; i++ {
		set := h.expect(http.StatusCreated, "POST", "/api/auth/operation-sets", token, models.OperationSetCreationRequest{
			OperationID: created[0], Repetitions: float64Ptr(float64(i + 1)),
		})
		setIDs = append(setIDs, uuid.MustParse(idOf(t, set, "operation_set")))
	}

	// New activities and sets append in creation order.
	ids, sets := sessionOperationIDs(t, sessionID, user.ID)
	if !equalIDs(ids, created) || !equalIDs(sets[created[0]], setIDs) {
		t.Fatalf("append order = %v / %v, want %v / %v", ids, sets[created[0]], created, setIDs)
	}

	// Reorder activities and read the new order back.
	operationOrder := "/api/auth/exercises/" + sessionID.String() + "/operation-order"
	reversed := []uuid.UUID{created[2], created[0], created[1]}
	h.ok("PUT", operationOrder, token, models.OperationOrderRequest{OperationIDs: reversed})
	if ids, _ := sessionOperationIDs(t, sessionID, user.ID); !equalIDs(ids, reversed) {
		t.Errorf("activity order = %v, want %v", ids, reversed)
	}

	// A later activity still goes last.
	appended := uuid.MustParse(idOf(t, h.expect(http.StatusCreated, "POST", "/api/auth/operations", token, models.OperationCreationRequest{
		ExerciseID: sessionID, Type: "lifting", WeightUnit: "kg", DistanceUnit: "km",
	}), "operation"))
	if ids, _ := sessionOperationIDs(t, sessionID, user.ID); ids[len(ids)-1] != appended {
		t.Errorf("appended activity sits at %v, want last", ids)
	}
	full := append(append([]uuid.UUID{}, reversed...), appended)

	// The order must list every activity exactly once, and only the owner may set it.
	h.expect(http.StatusBadRequest, "PUT", operationOrder, token, models.OperationOrderRequest{OperationIDs: reversed})
	h.expect(http.StatusBadRequest, "PUT", operationOrder, token, models.OperationOrderRequest{OperationIDs: []uuid.UUID{full[0], full[0], full[1], full[2]}})
	h.expect(http.StatusBadRequest, "PUT", operationOrder, token, models.OperationOrderRequest{OperationIDs: []uuid.UUID{full[0], full[1], full[2], uuid.New()}})
	h.expect(http.StatusNotFound, "PUT", operationOrder, strangerToken, models.OperationOrderRequest{OperationIDs: full})
	h.expect(http.StatusBadRequest, "PUT", "/api/auth/exercises/nope/operation-order", token, models.OperationOrderRequest{})
	h.expect(http.StatusBadRequest, "PUT", operationOrder, token, "{broken")
	if ids, _ := sessionOperationIDs(t, sessionID, user.ID); !equalIDs(ids, full) {
		t.Errorf("a rejected reorder changed the order: %v, want %v", ids, full)
	}

	// Sets likewise.
	setOrder := "/api/auth/operations/" + created[0].String() + "/set-order"
	newSetOrder := []uuid.UUID{setIDs[1], setIDs[2], setIDs[0]}
	h.ok("PUT", setOrder, token, models.OperationSetOrderRequest{OperationSetIDs: newSetOrder})
	if _, sets := sessionOperationIDs(t, sessionID, user.ID); !equalIDs(sets[created[0]], newSetOrder) {
		t.Errorf("set order = %v, want %v", sets[created[0]], newSetOrder)
	}
	h.expect(http.StatusBadRequest, "PUT", setOrder, token, models.OperationSetOrderRequest{OperationSetIDs: newSetOrder[:2]})
	h.expect(http.StatusNotFound, "PUT", setOrder, strangerToken, models.OperationSetOrderRequest{OperationSetIDs: newSetOrder})
	h.expect(http.StatusBadRequest, "PUT", "/api/auth/operations/nope/set-order", token, models.OperationSetOrderRequest{})
}

func equalIDs(a, b []uuid.UUID) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
