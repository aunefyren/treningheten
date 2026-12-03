package controllers

import (
	"testing"

	"github.com/aunefyren/treningheten/models"
)

func TestResolveMediaArtworkURL(t *testing.T) {
	strPtr := func(s string) *string { return &s }

	t.Run("plex thumb path is rewritten to the proxy", func(t *testing.T) {
		got := resolveMediaArtworkURL(models.MediaProviderPlex, strPtr("/library/metadata/1/thumb/9"))
		want := "/api/auth/media/plex/artwork?path=%2Flibrary%2Fmetadata%2F1%2Fthumb%2F9"
		if got == nil || *got != want {
			t.Errorf("plex artwork: got %v, want %q", got, want)
		}
	})

	t.Run("spotify public url passes through", func(t *testing.T) {
		url := "https://i.scdn.co/image/abc"
		got := resolveMediaArtworkURL(models.MediaProviderSpotify, strPtr(url))
		if got == nil || *got != url {
			t.Errorf("spotify artwork should pass through: got %v", got)
		}
	})

	t.Run("nil and empty stay untouched", func(t *testing.T) {
		if got := resolveMediaArtworkURL(models.MediaProviderPlex, nil); got != nil {
			t.Errorf("nil artwork: got %v, want nil", got)
		}
		if got := resolveMediaArtworkURL(models.MediaProviderPlex, strPtr("")); got == nil || *got != "" {
			t.Errorf("empty artwork: got %v, want empty", got)
		}
	})

	t.Run("audiobookshelf cover path is rewritten to the cover proxy", func(t *testing.T) {
		got := resolveMediaArtworkURL(models.MediaProviderAudiobookshelf, strPtr("/api/items/li_abc-1/cover"))
		want := "/api/auth/media/audiobookshelf/cover?item=li_abc-1"
		if got == nil || *got != want {
			t.Errorf("abs artwork: got %v, want %q", got, want)
		}
	})

	t.Run("audiobookshelf value that is not a cover path is dropped", func(t *testing.T) {
		for _, value := range []string{"https://evil.test/x.jpg", "/api/items/../me/cover", "/api/items/a/b/cover", "/api/me"} {
			if got := resolveMediaArtworkURL(models.MediaProviderAudiobookshelf, strPtr(value)); got != nil {
				t.Errorf("abs artwork %q: got %v, want nil", value, *got)
			}
		}
	})

	t.Run("abs cover path is only built from a valid item id", func(t *testing.T) {
		if got := absCoverPath("3f2c-uuid_like"); got != "/api/items/3f2c-uuid_like/cover" {
			t.Errorf("absCoverPath = %q", got)
		}
		for _, id := range []string{"", "../x", "a/b", "a?b", "a.b"} {
			if got := absCoverPath(id); got != "" {
				t.Errorf("absCoverPath(%q) = %q, want empty", id, got)
			}
		}
	})

	t.Run("plex non-library value is not rewritten", func(t *testing.T) {
		got := resolveMediaArtworkURL(models.MediaProviderPlex, strPtr("http://evil/x"))
		if got == nil || *got != "http://evil/x" {
			t.Errorf("non-library plex value should pass through unchanged: got %v", got)
		}
	})
}
