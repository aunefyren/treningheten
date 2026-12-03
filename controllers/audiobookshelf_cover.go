package controllers

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/files"
	"github.com/aunefyren/treningheten/logger"
	"github.com/aunefyren/treningheten/middlewares"
	"github.com/aunefyren/treningheten/models"
	"github.com/aunefyren/treningheten/utilities"

	"github.com/gin-gonic/gin"
)

// absLibraryItemIDPattern matches an Audiobookshelf library item id: a UUID on current
// servers, "li_…" on older ones. Nothing that could change the request path (a slash, a
// dot, a query) fits, so a validated id is safe to splice into /api/items/{id}/cover.
var absLibraryItemIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// absCoverPathPattern matches the stored ABS artwork reference built by absCoverPath.
var absCoverPathPattern = regexp.MustCompile(`^/api/items/([A-Za-z0-9_-]{1,64})/cover$`)

// absCoverPath is the stored artwork reference for an ABS library item: the server-
// relative cover path. It is "" when the id is missing or malformed, so nothing that
// would fail the proxy's validation is ever stored.
func absCoverPath(libraryItemID string) string {
	if !absLibraryItemIDPattern.MatchString(libraryItemID) {
		return ""
	}
	return "/api/items/" + libraryItemID + "/cover"
}

// absCoverProxyURL rewrites a stored ABS cover reference to the authenticated proxy, or
// returns "" when the reference is not one absCoverPath produced.
func absCoverProxyURL(stored string) string {
	match := absCoverPathPattern.FindStringSubmatch(stored)
	if match == nil {
		return ""
	}
	return "/api/auth/media/audiobookshelf/cover?item=" + match[1]
}

// APIGetAudiobookshelfCover proxies an Audiobookshelf cover. Covers need the user's ABS
// token, which must never reach the browser, so the read layer points artwork_url here;
// this fetches /api/items/{item}/cover from the *requesting* user's own server with their
// decrypted token and streams the image back. The item id is validated against a strict
// pattern (no path or query can be injected) and the server URL is the stored one, dialled
// through the media destination policy — the same SSRF stance as APIGetPlexArtwork. It
// 404s when ABS is disabled and lives under the image-auth group so an <img>/CSS
// background can load it via the session cookie.
func APIGetAudiobookshelfCover(context *gin.Context) {
	if !requireABSEnabled(context) {
		return
	}

	userID, err := middlewares.ImageRequestUserID(context)
	if err != nil {
		logger.Log.Info("Failed to authenticate Audiobookshelf cover request. Error: " + err.Error())
		context.JSON(http.StatusUnauthorized, gin.H{"error": "Failed to authenticate request."})
		context.Abort()
		return
	}

	itemID := context.Query("item")
	if !absLibraryItemIDPattern.MatchString(itemID) {
		context.JSON(http.StatusBadRequest, gin.H{"error": "Invalid item."})
		context.Abort()
		return
	}

	connection, err := database.GetMediaConnectionForUserProvider(userID, models.MediaProviderAudiobookshelf)
	if err != nil || connection == nil || connection.AccessToken == nil || connection.ServerURL == nil || *connection.ServerURL == "" {
		context.JSON(http.StatusNotFound, gin.H{"error": "No Audiobookshelf connection."})
		context.Abort()
		return
	}

	token, err := utilities.DecryptString(*connection.AccessToken, files.ConfigFile.Media.TokenKey)
	if err != nil {
		logger.Log.Warn("Failed to decrypt Audiobookshelf token for cover. Error: " + err.Error())
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load Audiobookshelf credentials."})
		context.Abort()
		return
	}

	req, err := http.NewRequest("GET", strings.TrimRight(*connection.ServerURL, "/")+absCoverPath(itemID), nil)
	if err != nil {
		context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to build cover request."})
		context.Abort()
		return
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := mediaHTTPClient(15*time.Second, nil).Do(req)
	if err != nil {
		logger.Log.Warn("Audiobookshelf cover fetch threw error. Error: " + err.Error())
		context.JSON(http.StatusBadGateway, gin.H{"error": "Failed to fetch cover."})
		context.Abort()
		return
	}
	defer resp.Body.Close()

	streamProxiedImage(context, resp)
}

// streamProxiedImage relays an upstream image reply from a media server. Anything but a
// 200 with an image content type becomes a 404: the proxies serve user-chosen servers, so
// relaying their HTML or JSON (an error page, a login form) under our origin is refused.
// The reply is private (fetched with the caller's own token) but stable for a day.
func streamProxiedImage(context *gin.Context, resp *http.Response) {
	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "image/jpeg"
	}
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(strings.ToLower(contentType), "image/") {
		// Say what the server answered: the browser only ever sees this 404.
		logger.Log.Info(fmt.Sprintf("Media server answered an artwork request with %d (%s).", resp.StatusCode, contentType))
		context.JSON(http.StatusNotFound, gin.H{"error": "Artwork not found."})
		context.Abort()
		return
	}

	context.Header("Cache-Control", "private, max-age=86400")
	context.Header("X-Content-Type-Options", "nosniff")
	context.DataFromReader(http.StatusOK, resp.ContentLength, contentType, resp.Body, nil)
}
