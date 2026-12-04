package controllers

import (
	"testing"
	"time"

	"github.com/aunefyren/treningheten/models"
)

func strPtrLocal(s string) *string { return &s }
func i64Ptr(v int64) *int64        { return &v }

// mediaPlay is a small builder for a playback row in these tests.
func mediaPlay(mediaType, title, artist string, length models.Seconds) models.MediaPlaybackObject {
	return models.MediaPlaybackObject{
		MediaType:   mediaType,
		Title:       title,
		Artist:      strPtrLocal(artist),
		TrackLength: models.SecondsPtr(length),
		StartedAt:   time.Now(),
	}
}

// TestComputeActionMediaStatisticsNilOnEmpty: no playback rows → nil block, so the
// frontend leaves the soundtrack section out.
func TestComputeActionMediaStatisticsNilOnEmpty(t *testing.T) {
	if got := computeActionMediaStatistics(nil); got != nil {
		t.Fatalf("expected nil for empty playback, got %+v", got)
	}
	if got := computeActionMediaStatistics([]models.MediaPlaybackObject{}); got != nil {
		t.Fatalf("expected nil for empty slice, got %+v", got)
	}
}

// TestComputeActionMediaStatisticsSongs: songs drive the counts, listening time, and the
// most-played track/artist tallies.
func TestComputeActionMediaStatisticsSongs(t *testing.T) {
	playback := []models.MediaPlaybackObject{
		mediaPlay(models.MediaTypeSong, "One", "Metallica", 100),
		mediaPlay(models.MediaTypeSong, "One", "Metallica", 100),
		mediaPlay(models.MediaTypeSong, "Enter Sandman", "Metallica", 200),
		mediaPlay(models.MediaTypeSong, "Paranoid", "Black Sabbath", 60),
	}

	stats := computeActionMediaStatistics(playback)
	if stats == nil {
		t.Fatal("expected non-nil stats")
	}
	if stats.Songs != 4 {
		t.Errorf("Songs = %d, want 4", stats.Songs)
	}
	if stats.UniqueArtists != 2 {
		t.Errorf("UniqueArtists = %d, want 2", stats.UniqueArtists)
	}
	if int64(stats.ListeningTime) != 460 {
		t.Errorf("ListeningTime = %d, want 460 seconds", int64(stats.ListeningTime))
	}
	if stats.TopTrack == nil || stats.TopTrack.Title != "One" || stats.TopTrack.Count != 2 {
		t.Errorf("TopTrack = %+v, want One x2", stats.TopTrack)
	}
	if stats.TopArtist == nil || stats.TopArtist.Title != "Metallica" || stats.TopArtist.Count != 3 {
		t.Errorf("TopArtist = %+v, want Metallica x3", stats.TopArtist)
	}
	if stats.SpokenTime != 0 {
		t.Errorf("SpokenTime = %d, want 0", int64(stats.SpokenTime))
	}
}

// TestComputeActionMediaStatisticsSpokenFolded: podcasts/audiobooks fold into SpokenTime
// and never appear in the song tallies.
func TestComputeActionMediaStatisticsSpokenFolded(t *testing.T) {
	playback := []models.MediaPlaybackObject{
		mediaPlay(models.MediaTypeSong, "Run", "Artist", 180),
		mediaPlay(models.MediaTypePodcast, "Episode 12", "Some Show", 1200),
		mediaPlay(models.MediaTypeAudiobook, "Chapter 3", "Author", 1800),
	}

	stats := computeActionMediaStatistics(playback)
	if stats == nil {
		t.Fatal("expected non-nil stats")
	}
	if stats.Songs != 1 {
		t.Errorf("Songs = %d, want 1", stats.Songs)
	}
	if int64(stats.SpokenTime) != 3000 {
		t.Errorf("SpokenTime = %d, want 3000 seconds", int64(stats.SpokenTime))
	}
	if int64(stats.PodcastTime) != 1200 {
		t.Errorf("PodcastTime = %d, want 1200 seconds", int64(stats.PodcastTime))
	}
	if int64(stats.AudiobookTime) != 1800 {
		t.Errorf("AudiobookTime = %d, want 1800 seconds", int64(stats.AudiobookTime))
	}
	if stats.TopTrack == nil || stats.TopTrack.Title != "Run" {
		t.Errorf("TopTrack = %+v, want Run", stats.TopTrack)
	}
}

// TestComputeActionMediaStatisticsSpokenDetail: podcasts group by show (its Count is the
// episode count) and audiobooks group by book with the author on Artist, so a spoken
// soundtrack surfaces real detail instead of a single lump.
func TestComputeActionMediaStatisticsSpokenDetail(t *testing.T) {
	playback := []models.MediaPlaybackObject{
		mediaPlay(models.MediaTypePodcast, "Episode 1", "Hardcore History", 1000),
		mediaPlay(models.MediaTypePodcast, "Episode 2", "Hardcore History", 1000),
		mediaPlay(models.MediaTypePodcast, "Solo Show", "Other Show", 500),
		mediaPlay(models.MediaTypeAudiobook, "Dune", "Frank Herbert", 2400),
		mediaPlay(models.MediaTypeAudiobook, "Dune", "Frank Herbert", 600),
	}

	stats := computeActionMediaStatistics(playback)
	if stats == nil {
		t.Fatal("expected non-nil stats")
	}
	if stats.PodcastEpisodes != 3 {
		t.Errorf("PodcastEpisodes = %d, want 3", stats.PodcastEpisodes)
	}
	if stats.Audiobooks != 1 {
		t.Errorf("Audiobooks = %d, want 1", stats.Audiobooks)
	}
	if stats.TopPodcast == nil || stats.TopPodcast.Title != "Hardcore History" || stats.TopPodcast.Count != 2 {
		t.Errorf("TopPodcast = %+v, want Hardcore History x2", stats.TopPodcast)
	}
	if stats.TopAudiobook == nil || stats.TopAudiobook.Title != "Dune" || stats.TopAudiobook.Artist != "Frank Herbert" {
		t.Errorf("TopAudiobook = %+v, want Dune by Frank Herbert", stats.TopAudiobook)
	}
	// A songless period has no track/artist tallies.
	if stats.TopTrack != nil || stats.TopArtist != nil {
		t.Errorf("expected no song tallies, got track=%+v artist=%+v", stats.TopTrack, stats.TopArtist)
	}
}

// TestComputeActionMediaStatisticsSpanFallback: when TrackLength is absent, the play's
// span is derived from StartedAt→EndedAt.
func TestComputeActionMediaStatisticsSpanFallback(t *testing.T) {
	start := time.Now()
	end := start.Add(3 * time.Minute)
	playback := []models.MediaPlaybackObject{
		{MediaType: models.MediaTypeSong, Title: "No Length", Artist: strPtrLocal("A"), StartedAt: start, EndedAt: &end},
	}

	stats := computeActionMediaStatistics(playback)
	if stats == nil {
		t.Fatal("expected non-nil stats")
	}
	if int64(stats.ListeningTime) != 180 {
		t.Errorf("ListeningTime = %d, want 180 seconds", int64(stats.ListeningTime))
	}
}

// TestComputeActionMediaStatisticsPodcastShows: Audiobookshelf podcasts group by the show
// (album), not the publisher in artist — two NRK shows are two podcasts, not one "NRK".
// Plex keeps grouping by artist (its GrandparentTitle is the show).
func TestComputeActionMediaStatisticsPodcastShows(t *testing.T) {
	absEpisode := func(show, publisher, title string) models.MediaPlaybackObject {
		row := mediaPlay(models.MediaTypePodcast, title, publisher, 600)
		row.Provider = models.MediaProviderAudiobookshelf
		row.Album = strPtrLocal(show)
		return row
	}
	playback := []models.MediaPlaybackObject{
		absEpisode("Både Erlend og Steinar", "NRK", "Ep 1"),
		absEpisode("Både Erlend og Steinar", "NRK", "Ep 2"),
		absEpisode("Tazte priv", "NRK", "Ep 9"),
		// An ABS row from before the show was stored falls back to the publisher.
		mediaPlay(models.MediaTypePodcast, "Old", "NRK", 600),
	}
	plex := mediaPlay(models.MediaTypePodcast, "Plex Ep", "Plex Show", 600)
	plex.Provider = models.MediaProviderPlex
	plex.Album = strPtrLocal("Season 1")
	playback = append(playback, plex)

	stats := computeActionMediaStatistics(playback)
	if stats.TopPodcast == nil || stats.TopPodcast.Title != "Både Erlend og Steinar" || stats.TopPodcast.Count != 2 {
		t.Errorf("TopPodcast = %+v, want Både Erlend og Steinar x2", stats.TopPodcast)
	}
	if stats.PodcastEpisodes != 5 {
		t.Errorf("PodcastEpisodes = %d, want 5", stats.PodcastEpisodes)
	}
}

// TestComputeActionMediaStatisticsArtistArtwork: the top artist shows the artist's own
// image where one is stored, else one of their covers; an item without artwork picks it
// up from a later play.
func TestComputeActionMediaStatisticsArtistArtwork(t *testing.T) {
	first := mediaPlay(models.MediaTypeSong, "One", "Metallica", 100)
	second := mediaPlay(models.MediaTypeSong, "One", "Metallica", 100)
	second.ArtworkURL = strPtrLocal("album-cover")
	second.ArtistArtworkURL = strPtrLocal("artist-photo")
	other := mediaPlay(models.MediaTypeSong, "Paranoid", "Black Sabbath", 60)
	other.ArtworkURL = strPtrLocal("sabbath-cover")

	stats := computeActionMediaStatistics([]models.MediaPlaybackObject{first, second, other})
	if stats.TopTrack == nil || stats.TopTrack.Artwork != "album-cover" {
		t.Errorf("TopTrack artwork = %+v, want album-cover filled from the later play", stats.TopTrack)
	}
	if stats.TopArtist == nil || stats.TopArtist.Artwork != "artist-photo" {
		t.Errorf("TopArtist artwork = %+v, want artist-photo", stats.TopArtist)
	}

	only := computeActionMediaStatistics([]models.MediaPlaybackObject{other})
	if only.TopArtist == nil || only.TopArtist.Artwork != "sabbath-cover" {
		t.Errorf("TopArtist without an artist image = %+v, want the cover", only.TopArtist)
	}
}
