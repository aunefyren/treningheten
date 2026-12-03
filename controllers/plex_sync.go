package controllers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aunefyren/treningheten/database"
	"github.com/aunefyren/treningheten/files"
	"github.com/aunefyren/treningheten/logger"
	"github.com/aunefyren/treningheten/models"
	"github.com/aunefyren/treningheten/utilities"

	"github.com/google/uuid"
)

// defaultActivityWindow is the last-resort session length when neither the session
// nor its operations/sets carry a duration — a real start time with an unknown
// length still captures a plausible (if generous) listening window.
const defaultActivityWindow = 2 * time.Hour

// isPlexAudioListen reports whether a Plex history item is actual audio listening.
// Only "track" qualifies — music, audiobooks (Plex stores them in music libraries),
// and audio podcasts all surface as tracks. Video plays ("episode", "movie",
// "clip") are watching, not listening, and are excluded from the overlay.
func isPlexAudioListen(plexType string) bool {
	return strings.EqualFold(plexType, "track")
}

// classifyPlexSection maps the Plex library a "track" lives in to Treningheten's media
// vocabulary. Plex stores audiobooks and podcasts as plain music tracks, so the only
// signal is the library's metadata agent, or failing that a keyword in its name.
// Anything unrecognised stays a song — a wrong label is worse than a plain dot. The
// heuristic is setup-dependent by nature (agents vary between installs); see
// docs/media.md.
func classifyPlexSection(agent, title string) string {
	a := strings.ToLower(agent)
	switch {
	case strings.Contains(a, "audnexus"), strings.Contains(a, "audiobook"),
		strings.Contains(a, "lazyaudio"), strings.Contains(a, "prologue"),
		strings.Contains(a, "booklore"), strings.Contains(a, "audible"):
		return models.MediaTypeAudiobook
	case strings.Contains(a, "podcast"):
		return models.MediaTypePodcast
	}

	t := strings.ToLower(title)
	switch {
	case strings.Contains(t, "audiobook"), strings.Contains(t, "audio book"):
		return models.MediaTypeAudiobook
	case strings.Contains(t, "podcast"):
		return models.MediaTypePodcast
	}

	return models.MediaTypeSong
}

// resolveSessionWindow computes the absolute [start, end] listening window for a
// session and whether it is trustworthy enough to match against (ok). It is pure:
// fallbackSeconds is a session length derived from the operations/sets (0 when
// unknown), used only when the session carries no explicit Duration.
//
// ok is false when the session has no real clock time — either no Time at all, or a
// date-only midnight stamp (manual past-day logs write midnight, which is not a real
// start of day). We can't place a soundtrack within a day we don't have a time for,
// and a wrong soundtrack is worse than none, so the caller stamps the guard and
// stores nothing. Durations are a raw seconds count (repo convention).
func resolveSessionWindow(exercise models.Exercise, fallbackSeconds int64) (start time.Time, end time.Time, ok bool) {
	if exercise.Time == nil || isDateOnly(*exercise.Time) {
		return time.Time{}, time.Time{}, false
	}
	start = *exercise.Time

	seconds := int64(0)
	if exercise.Duration != nil && int64(*exercise.Duration) > 0 {
		seconds = int64(*exercise.Duration)
	} else if fallbackSeconds > 0 {
		seconds = fallbackSeconds
	}

	window := defaultActivityWindow
	if seconds > 0 {
		window = time.Duration(seconds) * time.Second
	}

	return start, start.Add(window), true
}

// isDateOnly reports whether a timestamp is a date without a clock time: exactly midnight
// in UTC, in the server's local time, or in the offset it carries. Which midnight depends
// on who wrote it — manual past-day logs stamp local midnight, imports UTC midnight, and a
// client in another zone its own — and read in Oslo a UTC midnight is 01:00 or 02:00, not
// a night workout. Used by the soundtrack window (resolveSessionWindow) and Wrapped's
// earliest/latest workout facts. A genuine workout started at exactly 00:00:00 in one of
// those zones is a rare, accepted false positive.
func isDateOnly(t time.Time) bool {
	midnight := func(c time.Time) bool {
		return c.Hour() == 0 && c.Minute() == 0 && c.Second() == 0 && c.Nanosecond() == 0
	}
	return midnight(t) || midnight(t.UTC()) || midnight(t.In(time.Local))
}

// sessionFallbackSeconds derives a session length from its operations when the
// session itself has no Duration: first the sum of the operations' own durations
// (Strava carries these), else the sum of every set's logged Time (manual/Hevy).
// Returns 0 when nothing is logged, leaving the caller on the default window.
func sessionFallbackSeconds(exercise models.Exercise) int64 {
	exerciseObject, err := ConvertExerciseToExerciseObject(exercise)
	if err != nil {
		logger.Log.Warn("Failed to resolve session duration fallback. Error: " + err.Error())
		return 0
	}

	var opSeconds int64
	var setSeconds int64
	for _, operation := range exerciseObject.Operations {
		if operation.Duration != nil {
			opSeconds += int64(*operation.Duration)
		}
		for _, set := range operation.OperationSets {
			if set.Time != nil {
				setSeconds += int64(*set.Time)
			}
		}
	}

	if opSeconds > 0 {
		return opSeconds
	}
	return setSeconds
}

// plexPlaybackArtwork picks the cover for a history track: its album's (or podcast show's)
// cover first, then its own thumb, then the artist's image. Not its own thumb first: history
// can name a track thumb the server doesn't have (the track has no art of its own and
// inherits the album's), and fetching it 404s, leaving a blank tile.
func plexPlaybackArtwork(item models.PlexHistoryMetadata) string {
	return firstNonEmpty(item.ParentThumb, item.Thumb, item.GrandparentThumb)
}

// buildPlexPlaybackForWindow maps Plex history items into provider-neutral play
// events (audio only — TV/movie plays are watching, not listening) and defers the
// window matching + EndedAt clamp to the shared playbackForWindow. The sections map
// (library id → library) classifies each track as song/podcast/audiobook; an item
// whose library is unknown (empty map, or a missing section) stays a song.
//
// Note: account scoping is handled at fetch time (the server history request), not
// here — the server uses server-local account ids that don't match the plex.tv
// global id, so filtering by it client-side would wrongly drop everything.
func buildPlexPlaybackForWindow(items []models.PlexHistoryMetadata, sections map[string]models.PlexLibrarySection, start, end time.Time) []models.MediaPlayback {
	events := []mediaPlayEvent{}

	for _, item := range items {
		if item.ViewedAt <= 0 || !isPlexAudioListen(item.Type) {
			continue
		}

		var lengthSeconds int64
		if item.Duration > 0 {
			lengthSeconds = item.Duration / 1000
		}

		// viewedAt is logged when the track finished, so the play began a track earlier.
		startedAt, coverageEnd := scrobbleSpan(time.Unix(item.ViewedAt, 0).UTC(), lengthSeconds)

		mediaType := models.MediaTypeSong
		if section, ok := sections[string(item.LibrarySectionID)]; ok {
			mediaType = classifyPlexSection(section.Agent, section.Title)
		}

		events = append(events, mediaPlayEvent{
			mediaType:      mediaType,
			title:          item.Title,
			artist:         item.GrandparentTitle,
			album:          item.ParentTitle,
			providerItemID: item.RatingKey,
			// The show (podcast) or artist (music) where Plex names one, else the album.
			providerParentID: firstNonEmpty(item.GrandparentRatingKey, item.ParentRatingKey),
			providerGUID:     item.Guid,
			// Raw PMS-relative thumb paths; the read layer rewrites them to the
			// authenticated artwork proxy (a thumb needs the server token to fetch).
			artworkURL:       plexPlaybackArtwork(item),
			artistArtworkURL: item.GrandparentThumb,
			startedAt:        startedAt,
			coverageEnd:      coverageEnd,
			trackLengthSec:   lengthSeconds,
		})
	}

	return playbackForWindow(events, start, end)
}

// plexFetchLibrarySections lists the PMS libraries keyed by section id, so a history
// item's LibrarySectionID can be classified (music vs audiobook vs podcast). It is
// best-effort: on any error it returns an empty map and the caller treats every item
// as a song rather than failing the whole sync.
func plexFetchLibrarySections(serverURL, token string) map[string]models.PlexLibrarySection {
	sections := map[string]models.PlexLibrarySection{}

	req, err := http.NewRequest("GET", strings.TrimRight(serverURL, "/")+"/library/sections", nil)
	if err != nil {
		logger.Log.Warn("Plex library sections request generation threw error. Error: " + err.Error())
		return sections
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Plex-Token", token)
	req.Header.Set("X-Plex-Client-Identifier", files.ConfigFile.Media.Plex.ClientIdentifier)

	resp, err := plexServerClient(15*time.Second, req.URL).Do(req)
	if err != nil {
		logger.Log.Warn("Plex library sections request threw error. Error: " + err.Error())
		return sections
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		logger.Log.Warn("Plex library sections returned non-200. Status: " + strconv.Itoa(resp.StatusCode))
		return sections
	}

	parsed := models.PlexLibrarySectionsResponse{}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		logger.Log.Warn("Failed to parse Plex library sections. Error: " + err.Error())
		return sections
	}

	for _, section := range parsed.MediaContainer.Directory {
		if section.Key != "" {
			sections[section.Key] = section
		}
	}
	return sections
}

// plexFetchHistory queries the PMS server history within the window, scoped to the
// given server-local accountID. History is ALWAYS scoped — an empty accountID is
// rejected by the caller rather than fetched unscoped, so other users' plays can
// never leak onto an activity.
func plexFetchHistory(serverURL, token, accountID string, start, end time.Time) ([]models.PlexHistoryMetadata, error) {
	base := strings.TrimRight(serverURL, "/") + "/status/sessions/history/all"

	v := url.Values{}
	v.Set("sort", "viewedAt:asc")
	if accountID != "" {
		v.Set("accountID", accountID)
	}
	// Pull a slightly padded window; the pure matcher does the precise filtering.
	v.Set("viewedAt>", strconv.FormatInt(start.Add(-mediaMatchGrace).Unix(), 10))
	v.Set("viewedAt<", strconv.FormatInt(end.Add(mediaMatchGrace).Unix(), 10))

	req, err := http.NewRequest("GET", base+"?"+v.Encode(), nil)
	if err != nil {
		logger.Log.Error("Plex history request generation threw error. Error: " + err.Error())
		return nil, errors.New("Plex history request generation threw error.")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Plex-Token", token)
	req.Header.Set("X-Plex-Client-Identifier", files.ConfigFile.Media.Plex.ClientIdentifier)

	// plexServerClient applies the media destination policy and only skips TLS
	// verification for hosts that cannot present a verifiable certificate (bare IPs,
	// loopback, plex.direct). The stored ServerURL was probed at connect time.
	resp, err := plexServerClient(15*time.Second, req.URL).Do(req)
	if err != nil {
		logger.Log.Error("Plex history request threw error. Error: " + err.Error())
		return nil, integrationUnavailableError("Plex history request threw error.")
	}
	defer resp.Body.Close()

	if err := plexServerStatusError("Plex history", resp.StatusCode); err != nil {
		return nil, err
	}

	history := models.PlexHistoryResponse{}
	if err := json.NewDecoder(resp.Body).Decode(&history); err != nil {
		logger.Log.Error("Failed to parse Plex history. Error: " + err.Error())
		return nil, integrationUnavailableError("Failed to parse Plex history.")
	}

	return history.MediaContainer.Metadata, nil
}

// PlexSyncExerciseForUser pulls the Plex listening history overlapping a session's
// window and stores it (delete-and-replace per provider). It always stamps
// Exercise.MediaRetrievedAt — even when nothing is found, no server is known, or the
// session has no trustworthy time — so the UI can tell "pulled, found nothing" from
// "never pulled".
func PlexSyncExerciseForUser(user models.User, exercise models.Exercise) error {
	connection, err := database.GetMediaConnectionForUserProvider(user.ID, models.MediaProviderPlex)
	if err != nil {
		return err
	}

	// No connection — record the attempt and move on.
	if connection == nil || connection.AccessToken == nil {
		logger.Log.Trace("No usable Plex connection for media sync; stamping guard only.")
		return database.SetExerciseMediaRetrievedAt(exercise.ID, time.Now())
	}

	// Connected, but discovery never found a server: nothing can sync until the user
	// finishes the setup, so say so rather than skipping in silence.
	if connection.ServerURL == nil || *connection.ServerURL == "" {
		logger.Log.Trace("Plex connection has no server; stamping guard only.")
		recordIntegrationFailure(user.ID, models.IntegrationProviderPlex, errPlexSetupIncomplete())
		return database.SetExerciseMediaRetrievedAt(exercise.ID, time.Now())
	}

	token, err := utilities.DecryptString(*connection.AccessToken, files.ConfigFile.Media.TokenKey)
	if err != nil {
		return errors.New("failed to decrypt Plex token: " + err.Error())
	}

	start, end, ok := resolveSessionWindow(exercise, sessionFallbackSeconds(exercise))
	if !ok {
		// No real clock time for the session (date-only/manual) — a soundtrack can't be
		// placed, so store nothing and just record the attempt.
		logger.Log.Trace("Session has no trustworthy time for media match; stamping guard only.")
		return database.SetExerciseMediaRetrievedAt(exercise.ID, time.Now())
	}

	accountID := ""
	if connection.AccountID != nil {
		accountID = *connection.AccountID
	}

	// Fail closed: without a resolved server-local account id we cannot scope history
	// to this user, and an unscoped pull would overlay other users' plays. Stamp the
	// guard and stop rather than leak (reconnect re-resolves the account).
	if accountID == "" {
		logger.Log.Warn("Plex media sync skipped: no server-local account id resolved (reconnect to fix). Stamping guard only.")
		recordIntegrationFailure(user.ID, models.IntegrationProviderPlex, errPlexSetupIncomplete())
		return database.SetExerciseMediaRetrievedAt(exercise.ID, time.Now())
	}

	items, err := plexFetchHistory(*connection.ServerURL, token, accountID, start, end)
	if err != nil {
		recordIntegrationFailure(user.ID, models.IntegrationProviderPlex, err)
		return err
	}
	recordIntegrationSuccess(user.ID, models.IntegrationProviderPlex)

	logger.Log.Info(fmt.Sprintf("Plex history: fetched %d items for window %s..%s (account %q)", len(items), start.UTC().Format(time.RFC3339), end.UTC().Format(time.RFC3339), accountID))
	if len(items) > 0 {
		first := time.Unix(items[0].ViewedAt, 0).UTC()
		last := time.Unix(items[len(items)-1].ViewedAt, 0).UTC()
		logger.Log.Info(fmt.Sprintf("Plex history: first item %q viewedAt %s, last item viewedAt %s", items[0].Title, first.Format(time.RFC3339), last.Format(time.RFC3339)))
	}

	// Classify each track by the library it lives in (best-effort — a failed lookup
	// leaves everything a song rather than sinking the sync).
	sections := plexFetchLibrarySections(*connection.ServerURL, token)

	playback := buildPlexPlaybackForWindow(items, sections, start, end)

	if err := database.ReplaceMediaPlaybackForExerciseProvider(exercise.ID, models.MediaProviderPlex, playback); err != nil {
		return err
	}

	if err := database.SetExerciseMediaRetrievedAt(exercise.ID, time.Now()); err != nil {
		return err
	}

	now := time.Now()
	connection.LastSyncedAt = &now
	if _, err := database.UpdateMediaConnectionInDB(*connection); err != nil {
		logger.Log.Warn("Failed to update media connection last-synced time. Error: " + err.Error())
	}

	logger.Log.Info("Synced " + strconv.Itoa(len(playback)) + " Plex playback rows for session " + exercise.ID.String())
	return nil
}

// mediaSettleWindow is how long after a session's listening window closes before the
// one-time "settle" re-pull runs. It catches providers whose history lags (Spotify's
// recently-played), and is comfortably inside Spotify's ~24h window so the settle pull
// never lands past it. See docs/media.md.
const mediaSettleWindow = 1 * time.Hour

// mediaReconcileLookback bounds how far back the hourly reconcile scan reaches, so it
// doesn't re-walk all history every run. Older un-settled sessions are lost causes for
// short-window providers anyway (Spotify keeps ~24h).
const mediaReconcileLookback = 14 * 24 * time.Hour

// syncMediaProvidersForExercise pulls every enabled provider for the session,
// returning a per-provider warning list — one provider's failure never sinks the
// others (a Spotify allowlist 403 must not discard a successful Plex sync). Shared by
// the manual re-pull, the create-time trigger, and the reconcile cron.
func syncMediaProvidersForExercise(user models.User, exercise models.Exercise) []string {
	warnings := []string{}
	if plexEnabled() {
		if err := PlexSyncExerciseForUser(user, exercise); err != nil {
			logger.Log.Info("Failed to sync Plex media for session. Error: " + err.Error())
			warnings = append(warnings, "Plex: "+err.Error())
		}
	}
	if spotifyEnabled() {
		if err := SpotifySyncExerciseForUser(user, exercise); err != nil {
			logger.Log.Info("Failed to sync Spotify media for session. Error: " + err.Error())
			warnings = append(warnings, "Spotify: "+err.Error())
		}
	}
	if absEnabled() {
		if err := AudiobookshelfSyncExerciseForUser(user, exercise); err != nil {
			logger.Log.Info("Failed to sync Audiobookshelf media for session. Error: " + err.Error())
			warnings = append(warnings, "Audiobookshelf: "+err.Error())
		}
	}
	return warnings
}

// windowSettledBy reports whether the session's listening window has closed at least
// mediaSettleWindow ago — i.e. no lagging provider (Spotify) is still expected to
// reveal new plays, so a pull now is final. It is also true when the session has no
// trustworthy window (nothing to wait for), so such sessions are retired from the
// settle pass immediately rather than re-scanned every hour.
func windowSettledBy(exercise models.Exercise, now time.Time) bool {
	_, end, ok := resolveSessionWindow(exercise, sessionFallbackSeconds(exercise))
	if !ok {
		return true
	}
	return !end.Add(mediaSettleWindow).After(now)
}

// TriggerMediaSyncForExercise fires a media pull in the background after a session is
// synced/created, so the timeline appears on the next load (like Strava streams)
// without blocking the request. It is wired into the Strava and Hevy imports (both
// carry a fully-known time window at import); manual sessions instead wait for the
// reconcile cron. It is a no-op when the media feature is off or the user has no
// connected provider.
func TriggerMediaSyncForExercise(user models.User, exerciseID uuid.UUID) {
	if !mediaEnabled() {
		return
	}

	goSafely("media sync for session", func() {
		connections, err := database.GetMediaConnectionsForUser(user.ID)
		if err != nil || len(connections) == 0 {
			return
		}

		exercise, err := database.GetExerciseByIDAndUserID(exerciseID, user.ID)
		if err != nil {
			logger.Log.Warn("Background media sync could not load session. Error: " + err.Error())
			return
		} else if exercise == nil {
			return
		}

		// Fire once per session: the Strava cron re-syncs activities hourly, so skip
		// anything already pulled. The manual re-pull button bypasses this guard.
		if exercise.MediaRetrievedAt != nil {
			return
		}

		syncMediaProvidersForExercise(user, *exercise)

		// A backfilled import (window already closed) has no delayed provider data
		// still coming, so settle it now and spare it the reconcile cron's settle pass.
		// A fresh session stays un-settled so the cron does the one delayed re-pull.
		if windowSettledBy(*exercise, time.Now()) {
			if err := database.SetExerciseMediaSettled(exercise.ID, true); err != nil {
				logger.Log.Warn("Failed to mark session media settled. Error: " + err.Error())
			}
		}
	})
}

// MediaReconcileForAllUsers is the hourly media job. It is a dedicated media task — not
// a side-effect of the Strava/Hevy syncs — so it owns the whole media lifecycle across
// every session type: it does the first pull for sessions no import triggered (manual,
// and any missed Strava/Hevy), and the one-time delayed "settle" re-pull that catches
// lagging providers (Spotify). It scans only recent sessions still owing work. See
// docs/media.md.
func MediaReconcileForAllUsers() {
	if !mediaEnabled() {
		return
	}

	userIDs, err := database.GetUserIDsWithMediaConnections()
	if err != nil {
		logger.Log.Error("Media reconcile failed to list users. Error: " + err.Error())
		return
	}

	since := time.Now().Add(-mediaReconcileLookback)
	for _, userID := range userIDs {
		// Background job acting on the user's own connections: needs the real row.
		user, err := database.GetAllUserInformation(userID)
		if err != nil {
			logger.Log.Warn("Media reconcile could not load user. Error: " + err.Error())
			continue
		}

		exercises, err := database.GetExercisesForMediaReconcile(userID, since)
		if err != nil {
			logger.Log.Warn("Media reconcile could not load sessions. Error: " + err.Error())
			continue
		}

		for _, exercise := range exercises {
			reconcileMediaForExercise(user, exercise)
		}
	}

	logger.Log.Info("Media reconcile task finished.")
}

// reconcileMediaForExercise runs the first-pull / settle state machine for one session
// (callers pre-filter to sessions still owing work). See docs/media.md.
func reconcileMediaForExercise(user models.User, exercise models.Exercise) {
	now := time.Now()

	switch {
	case exercise.MediaRetrievedAt == nil:
		// Never pulled — first pull. Covers manual sessions (no import trigger) and any
		// import that missed. Retire an already-closed/untrustworthy window immediately;
		// leave a fresh session un-settled for the settle pass on a later run.
		syncMediaProvidersForExercise(user, exercise)
		if windowSettledBy(exercise, now) {
			if err := database.SetExerciseMediaSettled(exercise.ID, true); err != nil {
				logger.Log.Warn("Failed to mark session media settled. Error: " + err.Error())
			}
		}
	case !exercise.MediaSettled && windowSettledBy(exercise, now):
		// Settle pass: the one delayed re-pull, now that the window has closed long
		// enough for a lagging provider to have recorded everything.
		syncMediaProvidersForExercise(user, exercise)
		if err := database.SetExerciseMediaSettled(exercise.ID, true); err != nil {
			logger.Log.Warn("Failed to mark session media settled. Error: " + err.Error())
		}
	}
	// else: pulled but window not yet closed — wait for a later run.
}

// plexServerStatusError maps a PMS reply status onto an integration error: 401/403 is a
// rejected token (revoked, signed out of all devices, password changed), anything else
// that isn't a 200 means the server isn't answering properly. nil for a 200.
func plexServerStatusError(what string, statusCode int) error {
	switch {
	case statusCode == http.StatusOK:
		return nil
	case statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden:
		logger.Log.Error(what + " rejected the Plex token. Status: " + strconv.Itoa(statusCode))
		return integrationAuthError(what + " rejected the Plex token.")
	default:
		logger.Log.Error(what + " returned non-200. Status: " + strconv.Itoa(statusCode))
		return integrationUnavailableError(what + " returned non-200 status.")
	}
}

// plexCheckServer makes one cheap authenticated request against the PMS — the library
// list, which needs a valid token — to tell whether the connection still works.
func plexCheckServer(serverURL, token string) error {
	req, err := http.NewRequest("GET", strings.TrimRight(serverURL, "/")+"/library/sections", nil)
	if err != nil {
		return errors.New("Plex health check request generation threw error.")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Plex-Token", token)
	req.Header.Set("X-Plex-Client-Identifier", files.ConfigFile.Media.Plex.ClientIdentifier)

	resp, err := plexServerClient(15*time.Second, req.URL).Do(req)
	if err != nil {
		logger.Log.Warn("Plex health check request threw error. Error: " + err.Error())
		return integrationUnavailableError("Plex health check request threw error.")
	}
	defer resp.Body.Close()

	return plexServerStatusError("Plex health check", resp.StatusCode)
}

// errPlexSetupIncomplete is the health signal for a Plex connection that was stored but
// never resolved a server URL or the server-local account id, so nothing can sync. It is
// a function so each caller gets a fresh value.
func errPlexSetupIncomplete() error {
	return integrationAuthErrorFor(errors.New("The Plex connection has no server or account resolved."), models.IntegrationReasonSetupIncomplete)
}

// plexCheckConnection is Plex's health check. It first tries to repair the connection:
// a missing server or account id is looked up again, and a server that stopped answering
// is replaced by another advertised address that does answer (a moved or re-addressed
// Plex). When that lookup shows plex.tv rejecting the token, the token is the problem —
// not the server outage or the unfinished setup — so the check reports a rejected
// credential.
func plexCheckConnection(connection *models.MediaConnection) error {
	token, err := utilities.DecryptString(*connection.AccessToken, files.ConfigFile.Media.TokenKey)
	if err != nil {
		return errors.New("Failed to decrypt Plex token. Error: " + err.Error())
	}

	incomplete := func() bool {
		return connection.ServerURL == nil || *connection.ServerURL == "" || connection.AccountID == nil || *connection.AccountID == ""
	}
	if incomplete() {
		if _, err := plexRediscoverServer(connection, token); errors.Is(err, ErrIntegrationAuth) {
			return err
		}
	}
	if incomplete() {
		return errPlexSetupIncomplete()
	}

	err = plexCheckServer(*connection.ServerURL, token)
	if integrationErrorStatus(err) != models.IntegrationStatusUnavailable {
		return err
	}
	changed, lookupErr := plexRediscoverServer(connection, token)
	switch {
	case errors.Is(lookupErr, ErrIntegrationAuth):
		return lookupErr
	case changed:
		return plexCheckServer(*connection.ServerURL, token)
	default:
		return err
	}
}

// plexRediscoverServer asks plex.tv for the user's servers again, probes them, and stores
// the first one that answers (with its server-local account id) when it differs from what
// is stored. It reports whether anything changed, and the plex.tv lookup's error (tagged
// for integration health), so a caller can tell a revoked token from a quiet server.
//
// A URL the user set by hand is replaced too, but only by one that answers — a working
// address always beats a dead one, and a reverse-proxy setup whose advertised addresses
// are unreachable never finds a candidate, so it is left alone.
func plexRediscoverServer(connection *models.MediaConnection, token string) (bool, error) {
	accountID, serverURL, err := plexFetchAccountAndServer(token)
	if err != nil || serverURL == nil {
		return false, err
	}

	changed := false
	if connection.ServerURL == nil || *connection.ServerURL != *serverURL {
		logger.Log.Info("Plex server for user " + connection.UserID.String() + " moved; switching to a reachable address.")
		connection.ServerURL = serverURL
		changed = true
	}
	if accountID != "" && (connection.AccountID == nil || *connection.AccountID != accountID) {
		connection.AccountID = &accountID
		changed = true
	}
	if !changed {
		return false, nil
	}

	if _, err := database.UpdateMediaConnectionInDB(*connection); err != nil {
		logger.Log.Warn("Failed to store rediscovered Plex server. Error: " + err.Error())
		return false, nil
	}
	return true, nil
}
