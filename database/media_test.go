package database

import (
	"sync"
	"testing"
	"time"

	"github.com/aunefyren/treningheten/models"

	"github.com/google/uuid"
)

// makeMediaPlayback builds a minimal valid MediaPlayback row for a song. Playback
// is keyed to the session (exercise), not the operation.
func makeMediaPlayback(exerciseID uuid.UUID, provider, title string, startedAt time.Time) models.MediaPlayback {
	pb := models.MediaPlayback{
		ExerciseID: exerciseID,
		Provider:   provider,
		MediaType:  models.MediaTypeSong,
		Title:      title,
		StartedAt:  startedAt,
	}
	pb.ID = uuid.New()
	return pb
}

func TestMediaConnectionLifecycle(t *testing.T) {
	newTestDB(t)
	user := makeTestUser(t, "media@example.com", nil)

	// No connection yet.
	none, err := GetMediaConnectionForUserProvider(user.ID, models.MediaProviderPlex)
	if err != nil {
		t.Fatalf("lookup returned error: %v", err)
	}
	if none != nil {
		t.Fatalf("expected no connection, got %v", none)
	}

	token := "secret-token"
	server := "https://plex.example.com"
	conn := models.MediaConnection{
		GormModel:   models.GormModel{ID: uuid.New()},
		Enabled:     true,
		UserID:      user.ID,
		Provider:    models.MediaProviderPlex,
		ServerURL:   &server,
		AccessToken: &token,
		AccountID:   strPtr("42"),
	}
	if _, err := CreateMediaConnectionInDB(conn); err != nil {
		t.Fatalf("failed to create connection: %v", err)
	}

	got, err := GetMediaConnectionForUserProvider(user.ID, models.MediaProviderPlex)
	if err != nil || got == nil {
		t.Fatalf("failed to reload connection: %v (got %v)", err, got)
	}
	if got.AccessToken == nil || *got.AccessToken != token {
		t.Errorf("token not persisted: %v", got.AccessToken)
	}

	// Lookup is scoped per provider — a different provider must not match.
	if other, _ := GetMediaConnectionForUserProvider(user.ID, models.MediaProviderSpotify); other != nil {
		t.Errorf("expected no spotify connection, got %v", other)
	}

	// Listing returns the connection.
	list, err := GetMediaConnectionsForUser(user.ID)
	if err != nil {
		t.Fatalf("list returned error: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 connection, got %d", len(list))
	}

	// Deleting removes it.
	if err := DeleteMediaConnectionForUserProvider(user.ID, models.MediaProviderPlex); err != nil {
		t.Fatalf("delete returned error: %v", err)
	}
	if gone, _ := GetMediaConnectionForUserProvider(user.ID, models.MediaProviderPlex); gone != nil {
		t.Errorf("expected connection gone after delete, got %v", gone)
	}
}

// TestReplaceMediaPlaybackConcurrently covers overlapping pulls of one session (the hourly
// reconcile racing the re-pull button, say): however they interleave, the session ends up
// with one soundtrack, never the rows of several pulls side by side. SQLite serialises writes
// anyway; run against Postgres/MySQL (internal/testdb) this is what the row lock guards.
func TestReplaceMediaPlaybackConcurrently(t *testing.T) {
	newTestDB(t)
	user := makeTestUser(t, "playback-race@example.com", nil)
	dayID := seedDay(t, user.ID, time.Now(), true)
	exerciseID := seedExerciseWithID(t, dayID)
	base := time.Date(2026, 6, 27, 10, 0, 0, 0, time.UTC)

	const pulls = 8
	var wait sync.WaitGroup
	errs := make(chan error, pulls)
	for range pulls {
		wait.Add(1)
		go func() {
			defer wait.Done()
			playback := []models.MediaPlayback{
				makeMediaPlayback(exerciseID, models.MediaProviderAudiobookshelf, "Book", base),
				makeMediaPlayback(exerciseID, models.MediaProviderAudiobookshelf, "Episode", base.Add(20*time.Minute)),
			}
			errs <- ReplaceMediaPlaybackForExerciseProvider(exerciseID, models.MediaProviderAudiobookshelf, playback)
		}()
	}
	wait.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent replace failed: %v", err)
		}
	}

	all, err := GetMediaPlaybackForExercise(exerciseID)
	if err != nil {
		t.Fatalf("get playback failed: %v", err)
	}
	if len(all) != 2 {
		t.Errorf("rows after %d concurrent pulls = %d, want one pull's 2", pulls, len(all))
	}
}

func TestReplaceMediaPlaybackForExerciseProvider(t *testing.T) {
	newTestDB(t)
	user := makeTestUser(t, "playback@example.com", nil)
	dayID := seedDay(t, user.ID, time.Now(), true)
	exerciseID := seedExerciseWithID(t, dayID)

	base := time.Date(2026, 6, 27, 10, 0, 0, 0, time.UTC)

	// First pull: two Plex tracks plus one Spotify track (different provider).
	plexFirst := []models.MediaPlayback{
		makeMediaPlayback(exerciseID, models.MediaProviderPlex, "Song A", base),
		makeMediaPlayback(exerciseID, models.MediaProviderPlex, "Song B", base.Add(3*time.Minute)),
	}
	if err := ReplaceMediaPlaybackForExerciseProvider(exerciseID, models.MediaProviderPlex, plexFirst); err != nil {
		t.Fatalf("first plex replace failed: %v", err)
	}
	spotify := []models.MediaPlayback{
		makeMediaPlayback(exerciseID, models.MediaProviderSpotify, "Spotify Song", base.Add(time.Minute)),
	}
	if err := ReplaceMediaPlaybackForExerciseProvider(exerciseID, models.MediaProviderSpotify, spotify); err != nil {
		t.Fatalf("spotify replace failed: %v", err)
	}

	all, err := GetMediaPlaybackForExercise(exerciseID)
	if err != nil {
		t.Fatalf("get playback failed: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("expected 3 rows across providers, got %d", len(all))
	}

	// Re-pull Plex with a single (different) track. Delete-and-replace must wipe the
	// old two Plex rows but leave the Spotify row untouched.
	plexSecond := []models.MediaPlayback{
		makeMediaPlayback(exerciseID, models.MediaProviderPlex, "Song C", base.Add(5*time.Minute)),
	}
	if err := ReplaceMediaPlaybackForExerciseProvider(exerciseID, models.MediaProviderPlex, plexSecond); err != nil {
		t.Fatalf("second plex replace failed: %v", err)
	}

	all, err = GetMediaPlaybackForExercise(exerciseID)
	if err != nil {
		t.Fatalf("get playback failed: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("expected 2 rows after re-pull, got %d", len(all))
	}

	var plexTitles, spotifyCount = []string{}, 0
	for _, pb := range all {
		switch pb.Provider {
		case models.MediaProviderPlex:
			plexTitles = append(plexTitles, pb.Title)
		case models.MediaProviderSpotify:
			spotifyCount++
		}
	}
	if len(plexTitles) != 1 || plexTitles[0] != "Song C" {
		t.Errorf("expected only Song C for plex, got %v", plexTitles)
	}
	if spotifyCount != 1 {
		t.Errorf("spotify row should survive a plex re-pull, got %d", spotifyCount)
	}

	// Results are ordered by started_at ascending (timeline order).
	if !all[0].StartedAt.Before(all[1].StartedAt) {
		t.Errorf("expected ascending started_at order, got %v then %v", all[0].StartedAt, all[1].StartedAt)
	}

	// Non-destructive empty guard: an empty pull must NOT delete existing rows — it
	// means "nothing new / outside my window" (e.g. a Spotify pull past its ~24h
	// window), not "authoritatively zero". Both providers' rows survive untouched.
	if err := ReplaceMediaPlaybackForExerciseProvider(exerciseID, models.MediaProviderPlex, nil); err != nil {
		t.Fatalf("empty replace failed: %v", err)
	}
	all, _ = GetMediaPlaybackForExercise(exerciseID)
	if len(all) != 2 {
		t.Fatalf("empty pull must preserve existing rows, got %d", len(all))
	}
}

func TestSetExerciseMediaRetrievedAt(t *testing.T) {
	newTestDB(t)
	user := makeTestUser(t, "guard@example.com", nil)
	dayID := seedDay(t, user.ID, time.Now(), true)
	exerciseID := seedExerciseWithID(t, dayID)

	stamp := time.Date(2026, 6, 27, 12, 0, 0, 0, time.UTC)
	if err := SetExerciseMediaRetrievedAt(exerciseID, stamp); err != nil {
		t.Fatalf("stamp failed: %v", err)
	}

	reloaded := models.Exercise{}
	if err := Instance.Where("id = ?", exerciseID).First(&reloaded).Error; err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if reloaded.MediaRetrievedAt == nil {
		t.Fatalf("expected media_retrieved_at to be set")
	}
	if !reloaded.MediaRetrievedAt.Equal(stamp) {
		t.Errorf("got %v, want %v", reloaded.MediaRetrievedAt, stamp)
	}
}

func TestSetExerciseMediaSettled(t *testing.T) {
	newTestDB(t)
	user := makeTestUser(t, "settled@example.com", nil)
	dayID := seedDay(t, user.ID, time.Now(), true)
	exerciseID := seedExerciseWithID(t, dayID)

	// Defaults to false on a freshly created session.
	reloaded := models.Exercise{}
	if err := Instance.Where("id = ?", exerciseID).First(&reloaded).Error; err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if reloaded.MediaSettled {
		t.Fatalf("expected media_settled to default to false")
	}

	if err := SetExerciseMediaSettled(exerciseID, true); err != nil {
		t.Fatalf("settle failed: %v", err)
	}
	if err := Instance.Where("id = ?", exerciseID).First(&reloaded).Error; err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if !reloaded.MediaSettled {
		t.Errorf("expected media_settled to be true after set")
	}
}

func TestGetExercisesForMediaReconcile(t *testing.T) {
	newTestDB(t)
	user := makeTestUser(t, "reconcile@example.com", nil)
	dayID := seedDay(t, user.ID, time.Now(), true)

	// Never-pulled and pulled-but-not-settled sessions are candidates.
	neverPulled := seedExerciseWithID(t, dayID)
	pulledUnsettled := seedExerciseWithID(t, dayID)
	if err := SetExerciseMediaRetrievedAt(pulledUnsettled, time.Now()); err != nil {
		t.Fatalf("stamp failed: %v", err)
	}

	// A settled session is excluded.
	settled := seedExerciseWithID(t, dayID)
	if err := SetExerciseMediaRetrievedAt(settled, time.Now()); err != nil {
		t.Fatalf("stamp failed: %v", err)
	}
	if err := SetExerciseMediaSettled(settled, true); err != nil {
		t.Fatalf("settle failed: %v", err)
	}

	got, err := GetExercisesForMediaReconcile(user.ID, time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("reconcile query failed: %v", err)
	}

	ids := map[uuid.UUID]bool{}
	for _, e := range got {
		ids[e.ID] = true
	}
	if !ids[neverPulled] || !ids[pulledUnsettled] {
		t.Errorf("expected never-pulled and pulled-unsettled sessions, got %v", ids)
	}
	if ids[settled] {
		t.Errorf("settled session must be excluded from reconcile scan")
	}

	// A lookback that predates every session's creation returns nothing.
	none, err := GetExercisesForMediaReconcile(user.ID, time.Now().Add(1*time.Hour))
	if err != nil {
		t.Fatalf("reconcile query failed: %v", err)
	}
	if len(none) != 0 {
		t.Errorf("expected no sessions outside the lookback, got %d", len(none))
	}
}

// A pull whose rows differ in which optional fields are set (a book with no episode id
// next to a podcast episode, one with artwork and one without) made GORM's batch INSERT
// emit the DEFAULT keyword for the unset columns, which SQLite rejects — so on SQLite
// installs a mixed soundtrack was silently never stored.
func TestReplaceMediaPlaybackStoresRowsWithDifferentOptionalFields(t *testing.T) {
	newTestDB(t)

	exerciseID := uuid.New()
	artist, item, parent := "Author", "episode-9", "show-1"
	start := time.Date(2024, 5, 10, 8, 0, 0, 0, time.UTC)
	mixed := []models.MediaPlayback{
		{Title: "A Long Book", MediaType: "audiobook", Artist: &artist, StartedAt: start},
		{Title: "Episode 9", MediaType: "podcast", ProviderItemID: &item, ProviderParentID: &parent, StartedAt: start.Add(20 * time.Minute), StartedBefore: true},
	}

	if err := ReplaceMediaPlaybackForExerciseProvider(exerciseID, models.MediaProviderAudiobookshelf, mixed); err != nil {
		t.Fatalf("ReplaceMediaPlaybackForExerciseProvider: %v", err)
	}
	var stored []models.MediaPlayback
	Instance.Where("exercise_id = ?", exerciseID).Order("started_at").Find(&stored)
	if len(stored) != 2 {
		t.Fatalf("stored rows = %d, want 2", len(stored))
	}
	if stored[1].ProviderItemID == nil || *stored[1].ProviderItemID != item || !stored[1].StartedBefore {
		t.Errorf("episode row = %+v, want its ids and started_before kept", stored[1])
	}
}

// TestCapListenedTimeToPlaySpan covers the backfill for Audiobookshelf rows stored before
// listened time was clipped to the workout — the reported run, where a podcast started
// before it read 40 min over a 21-minute overlap and the next one 49 min over 38.
func TestCapListenedTimeToPlaySpan(t *testing.T) {
	newTestDB(t)
	user := makeTestUser(t, "listened-cap@example.com", nil)
	dayID := seedDay(t, user.ID, time.Now(), true)
	exerciseID := seedExerciseWithID(t, dayID)

	base := time.Date(2026, 9, 29, 16, 41, 29, 0, time.UTC)
	int64Ptr := func(v models.Seconds) *models.Seconds { return &v }
	row := func(provider string, startOffset, endOffset time.Duration, length *models.Seconds) models.MediaPlayback {
		pb := makeMediaPlayback(exerciseID, provider, "Episode", base.Add(startOffset))
		pb.MediaType = models.MediaTypePodcast
		if endOffset >= 0 {
			ended := base.Add(endOffset)
			pb.EndedAt = &ended
		}
		pb.TrackLength = length
		return pb
	}

	cases := []struct {
		name string
		row  models.MediaPlayback
		want *models.Seconds
	}{
		{"started before the run", row(models.MediaProviderAudiobookshelf, 0, 21*time.Minute+16*time.Second, int64Ptr(2392)), int64Ptr(1276)},
		{"ran to the end of the run", row(models.MediaProviderAudiobookshelf, 21*time.Minute+17*time.Second, 58*time.Minute+55*time.Second, int64Ptr(2966)), int64Ptr(2258)},
		{"already within its span", row(models.MediaProviderAudiobookshelf, 0, 30*time.Minute, int64Ptr(1500)), int64Ptr(1500)},
		{"zero-width span clears the length", row(models.MediaProviderAudiobookshelf, 10*time.Minute, 10*time.Minute, int64Ptr(600)), nil},
		{"no end is left alone", row(models.MediaProviderAudiobookshelf, 0, -1, int64Ptr(9000)), int64Ptr(9000)},
		// A Plex track's length is the item's own length, not time listened.
		{"other providers are left alone", row(models.MediaProviderPlex, 0, time.Minute, int64Ptr(240)), int64Ptr(240)},
	}
	for _, tc := range cases {
		if err := Instance.Create(&tc.row).Error; err != nil {
			t.Fatalf("%s: failed to seed row: %v", tc.name, err)
		}
	}

	capListenedTimeToPlaySpan()
	// Self-limiting: a second boot must leave the capped values as they are.
	capListenedTimeToPlaySpan()

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got models.MediaPlayback
			if err := Instance.First(&got, "id = ?", tc.row.ID).Error; err != nil {
				t.Fatalf("failed to reload row: %v", err)
			}
			switch {
			case tc.want == nil && got.TrackLength != nil:
				t.Errorf("TrackLength: got %d, want nil", *got.TrackLength)
			case tc.want != nil && (got.TrackLength == nil || *got.TrackLength != *tc.want):
				t.Errorf("TrackLength: got %v, want %d", got.TrackLength, *tc.want)
			}
		})
	}
}

func TestCapListenedTimeToPlaySpanScanFailure(t *testing.T) {
	newTestDB(t)
	sqlDB, err := Instance.DB()
	if err != nil {
		t.Fatalf("failed to get sql db: %v", err)
	}
	sqlDB.Close()

	// A failed scan is logged and skipped, never a panic during startup.
	capListenedTimeToPlaySpan()
}
