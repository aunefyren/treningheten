package controllers

import (
	"net/http"
	"testing"

	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

// TestGearPrimaryPerTypeAndAutoAssign drives the #31 gear rules through the API: one primary
// per gear type, the first gear of a type becoming primary, retiring clearing it, and the
// builder's activity update filling in the matching primary on a transition only.
func TestGearPrimaryPerTypeAndAutoAssign(t *testing.T) {
	h := newAPIHarness(t)
	_, token := h.user("primary@gear.test", false)
	sessionID := createTodaySession(t, h, token)

	createGear := func(name string, gearType string) map[string]any {
		return field(t, h.expect(http.StatusCreated, "POST", "/api/auth/gear", token, models.GearCreationRequest{Name: name, Type: gearType}), "gear").(map[string]any)
	}
	gearPrimary := func(id string) bool {
		for _, item := range field(t, h.ok("GET", "/api/auth/gear", token, nil), "gear").([]any) {
			if gear := item.(map[string]any); gear["id"] == id {
				return gear["is_primary"] == true
			}
		}
		t.Fatalf("gear %s not listed", id)
		return false
	}

	// The first gear of each type becomes that type's primary; a second one doesn't.
	shoe := createGear("Racer", "shoe")
	bike := createGear("Gravel bike", "bike")
	spare := createGear("Spare shoe", "shoe")
	if shoe["is_primary"] != true || bike["is_primary"] != true {
		t.Errorf("the first shoe and the first bike should both be primary: %v / %v", shoe["is_primary"], bike["is_primary"])
	}
	if spare["is_primary"] != false {
		t.Errorf("a second shoe should not become primary")
	}
	shoeID, bikeID, spareID := shoe["id"].(string), bike["id"].(string), spare["id"].(string)

	// Actions carry a gear type; an unknown one is rejected.
	createAction := func(name string, actionType string, gearType string) {
		h.expect(http.StatusCreated, "POST", "/api/auth/actions", token, models.ActionCreationRequest{
			Name: name, NorwegianName: name, Type: actionType, GearType: gearType,
		})
	}
	createAction("Trail Jog", "moving", models.GearTypeShoe)
	createAction("Gravel Spin", "moving", models.GearTypeBike)
	createAction("Court Game", "timing", "")
	h.expect(http.StatusBadRequest, "POST", "/api/auth/actions", token, models.ActionCreationRequest{
		Name: "Boat Trip", NorwegianName: "Boat Trip", Type: "moving", GearType: "boat",
	})

	newOperation := func() string {
		return idOf(t, h.expect(http.StatusCreated, "POST", "/api/auth/operations", token, models.OperationCreationRequest{
			ExerciseID: uuid.MustParse(sessionID), Type: "lifting", WeightUnit: "kg", DistanceUnit: "km",
		}), "operation")
	}
	update := func(id string, action string, gearID *string) {
		h.ok("PUT", "/api/auth/operations/"+id, token, models.OperationUpdateRequest{
			Action: action, Type: "lifting", WeightUnit: "kg", DistanceUnit: "km", GearID: gearID,
		})
	}
	gearOf := func(id string) any {
		gear := field(t, h.ok("GET", "/api/auth/operations/"+id, token, nil), "operation").(map[string]any)["gear"]
		if gear == nil {
			return nil
		}
		return gear.(map[string]any)["id"]
	}

	// Picking a shoe action fills the primary shoe; a bike action the primary bike.
	run := newOperation()
	update(run, "Trail Jog", nil)
	if got := gearOf(run); got != shoeID {
		t.Errorf("run gear = %v, want the primary shoe", got)
	}
	ride := newOperation()
	update(ride, "Gravel Spin", nil)
	if got := gearOf(ride); got != bikeID {
		t.Errorf("ride gear = %v, want the primary bike", got)
	}

	// An explicit clear stays cleared: later edits of the same activity don't refill it.
	update(run, "Trail Jog", stringPtr(""))
	update(run, "Trail Jog", nil)
	if got := gearOf(run); got != nil {
		t.Errorf("cleared gear was refilled: %v", got)
	}

	// No gear type on the action, or a strength activity: nothing is filled.
	court := newOperation()
	update(court, "Court Game", nil)
	if got := gearOf(court); got != nil {
		t.Errorf("an action without a gear type got gear: %v", got)
	}
	lift := newOperation()
	update(lift, "", nil)
	if got := gearOf(lift); got != nil {
		t.Errorf("a strength activity got gear: %v", got)
	}

	// Gear already set is never swapped, even when the action changes type of gear.
	switched := newOperation()
	update(switched, "Trail Jog", stringPtr(spareID))
	update(switched, "Gravel Spin", nil)
	if got := gearOf(switched); got != spareID {
		t.Errorf("existing gear was swapped: %v, want the spare shoe", got)
	}

	// Promoting the spare shoe demotes the other shoe only.
	h.ok("PUT", "/api/auth/gear/"+spareID, token, models.GearUpdateRequest{IsPrimary: boolPtr(true)})
	if gearPrimary(shoeID) || !gearPrimary(spareID) || !gearPrimary(bikeID) {
		t.Errorf("per-type demotion: shoe %v, spare %v, bike %v", gearPrimary(shoeID), gearPrimary(spareID), gearPrimary(bikeID))
	}

	// Retiring clears the primary, and retired gear can't be made primary.
	retired := field(t, h.ok("PUT", "/api/auth/gear/"+spareID, token, models.GearUpdateRequest{Retired: boolPtr(true)}), "gear").(map[string]any)
	if retired["is_primary"] != false {
		t.Errorf("retired gear should no longer be primary")
	}
	h.expect(http.StatusBadRequest, "PUT", "/api/auth/gear/"+spareID, token, models.GearUpdateRequest{IsPrimary: boolPtr(true)})

	// With no active primary shoe, a run gets no gear.
	orphan := newOperation()
	update(orphan, "Trail Jog", nil)
	if got := gearOf(orphan); got != nil {
		t.Errorf("a run without a primary shoe got gear: %v", got)
	}
}
