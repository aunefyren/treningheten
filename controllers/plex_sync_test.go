package controllers

import (
	"testing"
	"time"

	"github.com/aunefyren/treningheten/models"
)

func TestIsPlexAudioListen(t *testing.T) {
	cases := map[string]bool{
		"track":   true,
		"TRACK":   true,
		"episode": false, // TV episode = watching, not listening
		"movie":   false,
		"clip":    false,
		"":        false,
	}
	for in, want := range cases {
		if got := isPlexAudioListen(in); got != want {
			t.Errorf("isPlexAudioListen(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestBuildPlexPlaybackForWindow(t *testing.T) {
	start := time.Date(2026, 6, 27, 10, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour) // 11:00

	at := func(min int) int64 { return start.Add(time.Duration(min) * time.Minute).Unix() }

	items := []models.PlexHistoryMetadata{
		// Inside the window: a full song with artist/album/duration/thumb, in the music library.
		{RatingKey: "1", Title: "In Window", GrandparentTitle: "Artist", ParentTitle: "Album", Type: "track", ViewedAt: at(20), Duration: 180000, LibrarySectionID: "1", Thumb: "/library/metadata/1/thumb/9"},
		// Before the window (and before grace) — excluded.
		{RatingKey: "2", Title: "Too Early", Type: "track", ViewedAt: at(-30)},
		// Inside grace just after the end — included.
		{RatingKey: "3", Title: "Grace", Type: "track", ViewedAt: end.Add(3 * time.Minute).Unix()},
		// A TV episode inside the window — excluded (video, not listening).
		{RatingKey: "4", Title: "Vox Machina", Type: "episode", ViewedAt: at(40)},
		// Another track inside the window.
		{RatingKey: "5", Title: "Late Track", GrandparentTitle: "Band", Type: "track", ViewedAt: at(45)},
	}

	sections := map[string]models.PlexLibrarySection{
		"1": {Key: "1", Type: "artist", Agent: "tv.plex.agents.music", Title: "Music"},
	}

	got := buildPlexPlaybackForWindow(items, sections, start, end)

	if len(got) != 3 {
		t.Fatalf("expected 3 matched rows, got %d (%+v)", len(got), got)
	}
	for _, row := range got {
		if row.Title == "Vox Machina" {
			t.Errorf("video episode should be filtered out of the audio timeline")
		}
	}

	// Row 1: full mapping with clamped/known length.
	first := got[0]
	if first.Title != "In Window" {
		t.Errorf("title: got %q", first.Title)
	}
	if first.Artist == nil || *first.Artist != "Artist" {
		t.Errorf("artist not mapped: %v", first.Artist)
	}
	if first.Album == nil || *first.Album != "Album" {
		t.Errorf("album not mapped: %v", first.Album)
	}
	if first.MediaType != models.MediaTypeSong {
		t.Errorf("media type: got %q", first.MediaType)
	}
	if first.TrackLength == nil || *first.TrackLength != 180 {
		t.Errorf("track length (seconds): got %v, want 180", first.TrackLength)
	}
	if first.ArtworkURL == nil || *first.ArtworkURL != "/library/metadata/1/thumb/9" {
		t.Errorf("artwork should carry the raw PMS thumb path: got %v", first.ArtworkURL)
	}
	if want := start.Add(17 * time.Minute); !first.StartedAt.Equal(want) {
		t.Errorf("StartedAt should be viewedAt minus the track length: got %v, want %v", first.StartedAt, want)
	}
	if first.EndedAt == nil {
		t.Errorf("expected EndedAt to be set when duration is known")
	} else if want := first.StartedAt.Add(180 * time.Second); !first.EndedAt.Equal(want) {
		t.Errorf("EndedAt: got %v, want %v", first.EndedAt, want)
	}

	// A duration-less track maps with no length/EndedAt.
	var late *models.MediaPlayback
	for i := range got {
		if got[i].Title == "Late Track" {
			late = &got[i]
		}
	}
	if late == nil {
		t.Fatalf("expected the duration-less track to be present")
	}
	if late.MediaType != models.MediaTypeSong {
		t.Errorf("media type: got %q", late.MediaType)
	}
	if late.TrackLength != nil || late.EndedAt != nil {
		t.Errorf("expected no length/EndedAt for duration-less item")
	}
}

func TestClassifyPlexSection(t *testing.T) {
	cases := []struct {
		name  string
		agent string
		title string
		want  string
	}{
		{"music agent", "tv.plex.agents.music", "Music", models.MediaTypeSong},
		{"audnexus agent", "com.plexapp.agents.audnexus", "My Books", models.MediaTypeAudiobook},
		{"lazyaudio agent", "com.plexapp.agents.lazyaudio", "Shelf", models.MediaTypeAudiobook},
		{"podcast agent", "com.plexapp.agents.podcasts", "Shows", models.MediaTypePodcast},
		{"audiobook by title", "tv.plex.agents.music", "Audiobooks", models.MediaTypeAudiobook},
		{"podcast by title", "tv.plex.agents.music", "My Podcasts", models.MediaTypePodcast},
		{"unknown stays song", "", "", models.MediaTypeSong},
		{"agent wins over title", "com.plexapp.agents.audnexus", "Podcasts", models.MediaTypeAudiobook},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyPlexSection(tc.agent, tc.title); got != tc.want {
				t.Errorf("classifyPlexSection(%q, %q) = %q, want %q", tc.agent, tc.title, got, tc.want)
			}
		})
	}
}

func TestBuildPlexPlaybackClassifiesByLibrary(t *testing.T) {
	start := time.Date(2026, 6, 27, 10, 0, 0, 0, time.UTC)
	end := start.Add(2 * time.Hour)
	at := func(min int) int64 { return start.Add(time.Duration(min) * time.Minute).Unix() }

	items := []models.PlexHistoryMetadata{
		{RatingKey: "1", Title: "A Song", Type: "track", ViewedAt: at(5), LibrarySectionID: "1"},
		{RatingKey: "2", Title: "A Chapter", Type: "track", ViewedAt: at(10), LibrarySectionID: "2"},
		// A track in a library with no known section falls back to song.
		{RatingKey: "3", Title: "Orphan", Type: "track", ViewedAt: at(15), LibrarySectionID: "99"},
	}
	sections := map[string]models.PlexLibrarySection{
		"1": {Key: "1", Agent: "tv.plex.agents.music", Title: "Music"},
		"2": {Key: "2", Agent: "com.plexapp.agents.audnexus", Title: "Audiobooks"},
	}

	got := buildPlexPlaybackForWindow(items, sections, start, end)
	byTitle := map[string]string{}
	for _, row := range got {
		byTitle[row.Title] = row.MediaType
	}
	if byTitle["A Song"] != models.MediaTypeSong {
		t.Errorf("music library track: got %q, want song", byTitle["A Song"])
	}
	if byTitle["A Chapter"] != models.MediaTypeAudiobook {
		t.Errorf("audiobook library track: got %q, want audiobook", byTitle["A Chapter"])
	}
	if byTitle["Orphan"] != models.MediaTypeSong {
		t.Errorf("unknown library track should default to song: got %q", byTitle["Orphan"])
	}
}

func TestBuildPlexPlaybackClampsToActivityEnd(t *testing.T) {
	start := time.Date(2026, 6, 27, 10, 0, 0, 0, time.UTC)
	end := start.Add(30 * time.Minute) // 10:30

	// A 10-minute track scrobbled (finished) at 10:33, inside the grace after the end,
	// played 10:23–10:33 — past the activity end, so EndedAt must clamp to 10:30.
	items := []models.PlexHistoryMetadata{
		{RatingKey: "1", Title: "Long", Type: "track", ViewedAt: start.Add(33 * time.Minute).Unix(), Duration: 600000},
	}

	got := buildPlexPlaybackForWindow(items, nil, start, end)
	if len(got) != 1 {
		t.Fatalf("expected 1 row, got %d", len(got))
	}
	if got[0].EndedAt == nil {
		t.Fatalf("expected EndedAt set")
	}
	if !got[0].EndedAt.Equal(end) {
		t.Errorf("EndedAt should clamp to activity end %v, got %v", end, got[0].EndedAt)
	}
	if want := start.Add(23 * time.Minute); !got[0].StartedAt.Equal(want) {
		t.Errorf("StartedAt should be the scrobble minus the track length %v, got %v", want, got[0].StartedAt)
	}
}

// TestBuildPlexPlaybackTreatsViewedAtAsFinish pins the scrobble semantics: viewedAt is
// when the track finished, so the play is placed one track length earlier, and a track
// that started before the run but finished inside it is "already playing".
func TestBuildPlexPlaybackTreatsViewedAtAsFinish(t *testing.T) {
	start := time.Date(2026, 6, 27, 10, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	at := func(min int) int64 { return start.Add(time.Duration(min) * time.Minute).Unix() }

	cases := []struct {
		name          string
		viewedAt      int64
		durationMs    models.Milliseconds
		wantMatched   bool
		wantStart     time.Time
		wantEnd       *time.Time
		wantStartedBe bool
	}{
		{"inside the run", at(20), 300000, true, start.Add(15 * time.Minute), timePtr(start.Add(20 * time.Minute)), false},
		{"started before, finished inside", at(2), 300000, true, start, timePtr(start.Add(2 * time.Minute)), true},
		{"finished before the grace", at(-6), 300000, false, time.Time{}, nil, false},
		{"unknown length keeps viewedAt as start", at(30), 0, true, start.Add(30 * time.Minute), nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			items := []models.PlexHistoryMetadata{{RatingKey: "1", Title: "Song", Type: "track", ViewedAt: tc.viewedAt, Duration: tc.durationMs}}
			got := buildPlexPlaybackForWindow(items, nil, start, end)
			if !tc.wantMatched {
				if len(got) != 0 {
					t.Fatalf("expected no match, got %+v", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("expected 1 row, got %d", len(got))
			}
			row := got[0]
			if !row.StartedAt.Equal(tc.wantStart) {
				t.Errorf("StartedAt: got %v, want %v", row.StartedAt, tc.wantStart)
			}
			if row.StartedBefore != tc.wantStartedBe {
				t.Errorf("StartedBefore: got %v, want %v", row.StartedBefore, tc.wantStartedBe)
			}
			switch {
			case tc.wantEnd == nil && row.EndedAt != nil:
				t.Errorf("EndedAt: got %v, want nil", row.EndedAt)
			case tc.wantEnd != nil && (row.EndedAt == nil || !row.EndedAt.Equal(*tc.wantEnd)):
				t.Errorf("EndedAt: got %v, want %v", row.EndedAt, tc.wantEnd)
			}
		})
	}
}

// TestBuildPlexPlaybackMergesOverlappingScrobbles checks two clients scrobbling the same
// track a minute apart still collapse into one listen under the finish-time spans.
func TestBuildPlexPlaybackMergesOverlappingScrobbles(t *testing.T) {
	start := time.Date(2026, 6, 27, 10, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	items := []models.PlexHistoryMetadata{
		{RatingKey: "1", Title: "Song", Type: "track", ViewedAt: start.Add(20 * time.Minute).Unix(), Duration: 240000},
		{RatingKey: "1", Title: "Song", Type: "track", ViewedAt: start.Add(21 * time.Minute).Unix(), Duration: 240000},
	}
	got := buildPlexPlaybackForWindow(items, nil, start, end)
	if len(got) != 1 {
		t.Fatalf("expected the overlapping scrobbles to merge into 1 row, got %d", len(got))
	}
	if want := start.Add(16 * time.Minute); !got[0].StartedAt.Equal(want) {
		t.Errorf("StartedAt: got %v, want %v", got[0].StartedAt, want)
	}
	if got[0].EndedAt == nil || !got[0].EndedAt.Equal(start.Add(21*time.Minute)) {
		t.Errorf("EndedAt: got %v, want %v", got[0].EndedAt, start.Add(21*time.Minute))
	}
}

func TestResolveSessionWindow(t *testing.T) {
	startTime := time.Date(2026, 6, 27, 8, 0, 0, 0, time.UTC)
	duration := models.Seconds(3600) // raw seconds count (repo convention)

	// Explicit session Duration wins.
	ex := models.Exercise{Time: &startTime, Duration: &duration}
	gotStart, gotEnd, ok := resolveSessionWindow(ex, 0)
	if !ok {
		t.Fatalf("expected a trustworthy window for a real clock time")
	}
	if !gotStart.Equal(startTime) {
		t.Errorf("start: got %v, want %v", gotStart, startTime)
	}
	if want := startTime.Add(time.Hour); !gotEnd.Equal(want) {
		t.Errorf("end: got %v, want %v", gotEnd, want)
	}

	// No session Duration but an operations/sets fallback → use the fallback.
	exFallback := models.Exercise{Time: &startTime}
	_, gotEnd, ok = resolveSessionWindow(exFallback, 1800)
	if !ok {
		t.Fatalf("expected a trustworthy window with a fallback duration")
	}
	if want := startTime.Add(30 * time.Minute); !gotEnd.Equal(want) {
		t.Errorf("fallback window end: got %v, want %v", gotEnd, want)
	}

	// No duration anywhere → default window length.
	_, gotEnd, ok = resolveSessionWindow(exFallback, 0)
	if !ok {
		t.Fatalf("expected a trustworthy window on the default fallback")
	}
	if want := startTime.Add(defaultActivityWindow); !gotEnd.Equal(want) {
		t.Errorf("default window end: got %v, want %v", gotEnd, want)
	}

	// No Time at all → not trustworthy (skip matching).
	if _, _, ok := resolveSessionWindow(models.Exercise{Duration: &duration}, 0); ok {
		t.Errorf("expected ok=false when the session has no time")
	}

	// Date-only midnight stamp (manual past-day log) → not trustworthy.
	midnight := time.Date(2026, 6, 27, 0, 0, 0, 0, time.UTC)
	if _, _, ok := resolveSessionWindow(models.Exercise{Time: &midnight, Duration: &duration}, 0); ok {
		t.Errorf("expected ok=false for a date-only midnight session")
	}
}

// TestBuildPlexPlaybackArtworkFallback: a track takes its album's cover first (history can
// name a track thumb the server doesn't have), then its own, then the artist's. The artist
// image is kept apart for the "top artist" tile.
func TestBuildPlexPlaybackArtworkFallback(t *testing.T) {
	start := time.Date(2026, 6, 27, 10, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	at := func(min int) int64 { return start.Add(time.Duration(min) * time.Minute).Unix() }

	items := []models.PlexHistoryMetadata{
		{RatingKey: "1", Title: "Own Thumb", GrandparentTitle: "A", Type: "track", ViewedAt: at(10), Thumb: "/library/metadata/1/thumb/1", ParentThumb: "/library/metadata/10/thumb/1", GrandparentThumb: "/library/metadata/100/thumb/1"},
		{RatingKey: "2", Title: "Album Thumb", GrandparentTitle: "A", Type: "track", ViewedAt: at(20), ParentThumb: "/library/metadata/10/thumb/1", GrandparentThumb: "/library/metadata/100/thumb/1"},
		{RatingKey: "3", Title: "Artist Thumb", GrandparentTitle: "A", Type: "track", ViewedAt: at(30), GrandparentThumb: "/library/metadata/100/thumb/1"},
		{RatingKey: "4", Title: "No Thumb", Type: "track", ViewedAt: at(40)},
		{RatingKey: "5", Title: "Track Only", GrandparentTitle: "A", Type: "track", ViewedAt: at(45), Thumb: "/library/metadata/5/thumb/1"},
	}

	want := map[string][2]string{
		"Own Thumb":    {"/library/metadata/10/thumb/1", "/library/metadata/100/thumb/1"},
		"Track Only":   {"/library/metadata/5/thumb/1", ""},
		"Album Thumb":  {"/library/metadata/10/thumb/1", "/library/metadata/100/thumb/1"},
		"Artist Thumb": {"/library/metadata/100/thumb/1", "/library/metadata/100/thumb/1"},
		"No Thumb":     {"", ""},
	}
	value := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}

	rows := buildPlexPlaybackForWindow(items, nil, start, end)
	if len(rows) != len(want) {
		t.Fatalf("rows = %d, want %d", len(rows), len(want))
	}
	for _, row := range rows {
		expected := want[row.Title]
		if got := value(row.ArtworkURL); got != expected[0] {
			t.Errorf("%s: artwork = %q, want %q", row.Title, got, expected[0])
		}
		if got := value(row.ArtistArtworkURL); got != expected[1] {
			t.Errorf("%s: artist artwork = %q, want %q", row.Title, got, expected[1])
		}
	}
}
