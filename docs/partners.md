# Trained with (partners)

A workout's owner can tag the people they trained with. The tag shows on the front-page
feed, and two people who tag each other's workouts on the same day share one feed entry.
Issue #27.

## Model

`ExercisePartner` (`models/exercise_partner.go`) joins a session (`ExerciseID`) to a tagged
user (`UserID`), with the tagger in `TaggedByID`. Removing a tag sets `Enabled = false`;
tagging the same person again re-enables the row, so there is at most one row per session and
user. The tagged users reach the read layer as `ExerciseObject.Partners` (`[]PublicUser`, in
tag order), filled by `ConvertExerciseToExerciseObject`.

## Who can tag whom

- Only the **owner** edits a session's partners. Another user gets 404, as for any session
  that isn't theirs.
- Only **season peers** can be tagged: people the owner shares or shared a season with
  (`GetSeasonPeerUserIDsForUser`, the same relation as the [activity feed](activity-feed.md)).
  Disabled accounts and the owner themself are refused with 400.
- A **tagged user can remove their own tag** from someone else's workout ("Remove me" on the
  front-page entry). They can't edit the rest of the list.
- Tagging has **no week freeze**: it changes nothing about goals or streaks, like privacy.

## API

| Route | Who | Does |
|---|---|---|
| `PUT /api/auth/exercises/:exercise_id/partners` | owner | Body `{"user_ids": [...]}` replaces the list; returns `partners`. |
| `DELETE /api/auth/exercises/:exercise_id/partners/me` | a tagged user | Removes the caller's own tag; 404 when they weren't tagged. |
| `GET /api/auth/exercises/:exercise_id/partner-options` | owner | `options.peers` (everyone who can be tagged, by name) and `options.suggestions` (see below). |

The builder loads `partner-options` once per editor.

## Feed

All of it lives in `buildActivitiesFromExerciseDays` → `mergeJointActivities`
(`controllers/activity.go`), the one builder behind every social feed.

- **Private sessions** are dropped before anything else, so their tags never show and they
  never merge.
- **Joint entry:** A's session tags B, and B's session on the same exercise day tags A. The
  two merge into one entry, and groups merge transitively. The entry is the group's
  **earliest** session (its headline and logos) with the other owners in `participants` and
  every member's Strava links (each per its owner's `StravaPublic`). The page shows both
  avatars and reads "Alice and Bob went for a run together!".
- **One-sided tag:** nothing merges. The tagged person shows in `partners`: "Dave went for a
  run with Alice!".
- **The viewer decides which names show.** `partners` names only tagged users who are the
  viewer's own season peers, or the viewer. The rest are counted in `hidden_partners`
  ("… with Bob and 1 other"), so a tag can't reveal someone to a person who shares no season
  with them.
- A feed can only merge sessions it holds. The profile feed holds one user's sessions, so it
  shows tags but never joint entries.

## Suggestions (auto-detect)

`suggestPartners` (`controllers/exercise_partner.go`) proposes season peers who look like they
trained along. **It never tags anyone by itself.**

- A candidate is a peer's session on the same day that is enabled, switched on, **not
  private**, and from someone with `share_activities` on (`GetPartnerCandidateSessions`).
  Peers already tagged are skipped.
- **Same time:** the two session windows overlap by at least half of the shorter one
  (`windowsOverlapEnough`). A window is the session's time plus its duration, or the summed
  activity times when it has no duration, through the same `resolveSessionWindow` that places
  the soundtrack. Sessions without a time of day (date-only) are never compared.
- **Same time and place:** both sessions also have a GPS stream, and the tracks start within
  **250 m** of each other (`GetExerciseStartLatLng`, `models.HaversineMeters`).
- Only the peer and the reason are returned, never the peer's session, times or coordinates.
- Strava partner tags can't be imported. Strava's API gives only `athlete_count`, not who the
  athletes were, so it isn't used.

## Notification

Newly tagged users get a push, "Alice says you trained together.", in the `partner` category
(it opens the front page). It goes to devices that opted into **account alerts**; there is no
separate opt-in. Nothing is sent when the session is private, and re-saving a list notifies
only the people added by that save (`SetExercisePartners` returns them). See
[push-notifications.md](push-notifications.md).

## UI

- **Builder** (`web/js/exercise.js`, "Trained with"): tagged people are selected tag chips
  with a × (click to untag), suggestions are dimmed chips naming the reason with a +
  ("Bob? same time and place +"), and a select adds any other season-mate. Each chip is a
  `<button>` with an `aria-label` saying what it does. The summary card shows "Trained with …".
- **Front page** (`web/js/frontpage.js`, `generateActivityHTML`): the joint sentence, the
  overlapping avatars, and "Remove me" when the viewer is tagged.
