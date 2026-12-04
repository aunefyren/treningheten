package database

import (
	"testing"
	"time"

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

func TestPartnerTagDismissal(t *testing.T) {
	newTestDB(t)
	exerciseID, owner, bob := uuid.New(), uuid.New(), uuid.New()
	weekAgo := time.Now().AddDate(0, 0, -7)

	if _, err := SetExercisePartners(exerciseID, owner, []uuid.UUID{bob}); err != nil {
		t.Fatal(err)
	}
	if tags, err := GetActivePartnerTagsForUser(bob, weekAgo); err != nil || len(tags) != 1 {
		t.Fatalf("active tags = %v, %v; want one", tags, err)
	}
	if tags, _ := GetActivePartnerTagsForUser(bob, time.Now().AddDate(0, 0, 1)); len(tags) != 0 {
		t.Errorf("tags since tomorrow = %v, want none", tags)
	}

	if dismissed, err := DismissPartnerTag(exerciseID, bob); err != nil || !dismissed {
		t.Fatalf("dismiss: %v, %v", dismissed, err)
	}
	if tags, _ := GetActivePartnerTagsForUser(bob, weekAgo); len(tags) != 0 {
		t.Errorf("active tags after dismiss = %v, want none", tags)
	}
	if ids, _ := GetExercisePartnerUserIDs(exerciseID); len(ids) != 1 {
		t.Errorf("dismiss removed the tag: %v", ids)
	}
	if dismissed, _ := DismissPartnerTag(exerciseID, uuid.New()); dismissed {
		t.Errorf("dismissing someone untagged reported a dismissal")
	}

	// Removing and re-tagging clears the dismissal.
	if _, err := SetExercisePartners(exerciseID, owner, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := SetExercisePartners(exerciseID, owner, []uuid.UUID{bob}); err != nil {
		t.Fatal(err)
	}
	if tags, _ := GetActivePartnerTagsForUser(bob, weekAgo); len(tags) != 1 {
		t.Errorf("active tags after re-tag = %v, want one", tags)
	}
}

func TestGetSessionWithOwnerMissing(t *testing.T) {
	newTestDB(t)
	if session, err := GetSessionWithOwner(uuid.New()); err != nil || session != nil {
		t.Errorf("unknown session = %v, %v; want nil, nil", session, err)
	}
}
