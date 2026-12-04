package database

import (
	"testing"

	"github.com/google/uuid"
)

func TestSetExercisePartnersReplacesAndReportsAdded(t *testing.T) {
	newTestDB(t)
	exerciseID, owner := uuid.New(), uuid.New()
	bob, carol := uuid.New(), uuid.New()

	added, err := SetExercisePartners(exerciseID, owner, []uuid.UUID{bob, carol, bob})
	if err != nil || len(added) != 2 {
		t.Fatalf("first set: added %v, err %v; want Bob and Carol once each", added, err)
	}
	if added, _ = SetExercisePartners(exerciseID, owner, []uuid.UUID{bob}); len(added) != 0 {
		t.Errorf("dropping Carol added %v, want nothing", added)
	}
	if ids, _ := GetExercisePartnerUserIDs(exerciseID); len(ids) != 1 || ids[0] != bob {
		t.Errorf("partners = %v, want Bob", ids)
	}
	// Tagging Carol again re-enables her row and counts as new: she is notified again.
	if added, _ = SetExercisePartners(exerciseID, owner, []uuid.UUID{bob, carol}); len(added) != 1 || added[0] != carol {
		t.Errorf("re-tagging Carol added %v, want Carol", added)
	}

	removed, err := RemoveExercisePartner(exerciseID, carol)
	if err != nil || !removed {
		t.Fatalf("remove Carol: %v, %v", removed, err)
	}
	if removed, _ = RemoveExercisePartner(exerciseID, carol); removed {
		t.Errorf("removing Carol twice reported a removal")
	}
	if ids, _ := GetExercisePartnerUserIDs(exerciseID); len(ids) != 1 || ids[0] != bob {
		t.Errorf("partners after removal = %v, want Bob", ids)
	}
}
