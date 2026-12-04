# Trained with (partners)

A workout's owner can tag the people they trained with. The tag shows on the front-page
feed, and two people who tag each other's workouts on the same day share one feed entry.
Issue #27.

## Model

`ExercisePartner` (`models/exercise_partner.go`) joins a session (`ExerciseID`) to a tagged
user (`UserID`), with the tagger in `TaggedByID`. Removing a tag sets `Enabled = false`;
tagging the same person again re-enables the row and clears `DismissedAt`, so there is at
most one row per session and user. `DismissedAt` is set when the tagged user dismisses the
front-page prompt for the tag (see [Answering a tag](#answering-a-tag)). The tagged users reach the read layer as `ExerciseObject.Partners` (`[]PublicUser`, in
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
| `GET /api/auth/partner-tags/open` | anyone | The caller's open tags, as `tags` ([Answering a tag](#answering-a-tag)). |
| `POST /api/auth/partner-tags/:exercise_id/tag-back` | a tagged user | Tags the owner on the caller's own workout that day. |
| `POST /api/auth/partner-tags/:exercise_id/copy` | a tagged user | Adds a copy of the workout to the caller's own and tags the owner on it; 201 with `exercise_id` and `exercise_day_id`. |
| `POST /api/auth/partner-tags/:exercise_id/dismiss` | a tagged user | Hides the prompt; the tag stays. |

The three `partner-tags/:exercise_id` actions answer 404 when the tag isn't open (any more).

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

## Answering a tag

A one-sided tag gives two feed entries when both people logged the workout, or leaves the
tagged person with nothing logged. The front page asks the tagged person to answer
(`controllers/exercise_partner_prompt.go`). Prompts are computed, not stored: there is no
general notifications table.

- **An open tag:** the caller is tagged (enabled, not dismissed), the workout is switched on,
  **not private**, its owner enabled, and its day is in the **current week**
  (`dayLoggableError`, the same rule as logging). It closes as soon as the caller has a
  workout that day tagging the owner back, however that happened.
- **Tag back** (when the caller logged a workout that day): tags the owner on the caller's
  workout. With several that day, the one overlapping the owner's the most is picked, else
  the earliest (`tagBackTarget`). The two entries then merge.
- **Add to my workouts** (when the caller logged nothing that day): a copy of the workout,
  tagging the owner, so the entries merge. The owner tagging you is taken as consent to copy.
  - Copied: time, duration, note, every activity (type, units, equipment, description,
    activity tags, position) and every set (distance, time, moving time, reps, weight, floors,
    steps). Weights and reps are the owner's: the page opens the copy so they can be checked.
  - Not copied: Strava/Hevy links, GPS streams and their rollups, soundtrack, gear.
  - An activity type **private to the owner** is replaced by a namesake the caller can use,
    else dropped, with its name kept as the activity's note (its title).
  - It counts toward the goal like any manual workout, and follows the logging rules:
    current week, not in the future, three counting workouts a day.
- **Not me:** removes the caller's tag (the remove-self route).
- **Dismiss:** keeps the tag and hides the prompt for good. Re-tagging asks again.
- The page shows one row per open tag under the notifications prompt, with the tagger's photo
  and "Kari says you played some football together today."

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

Newly tagged users get a push in the `partner` category, worded like their front-page prompt
(`partnerPushMessage`):

| Situation | Push | Opens |
|---|---|---|
| Open tag, you logged that day | "Alice says you went for a run together today. Tag them back?" | `/?partner_tag=<workout id>` |
| Open tag, you logged nothing | "… Add it to your workouts?" | `/?partner_tag=<workout id>` |
| A tag-back (you already tagged Alice that day) | "Alice tagged you back: you went for a run together today." | `/` |
| Anything else (e.g. last week's workout) | "Alice says you went for a run together on 20 November." | `/` |

The workout id travels as the payload's `additional_data`; the service worker puts it in the
URL only when it is a UUID, and gives each workout its own notification tag (`partner-<id>`).
The front page then rings that prompt, scrolls it into view and focuses its main button
(`highlightPartnerPrompt`), and drops the parameter from the address. The prompts often load
before the rest of the hero (banners, the week) and a status message scrolls to the top, so
`keepInViewWhileSettling` re-centres the row on any layout change or scroll for six seconds,
stopping at the user's first touch, scroll, click or key. To see it settle on a slow
connection: `./docker-test/screenshot.sh --slow auth/seasons=2500 --slow wrapped=2500 '/?partner_tag=<id>'`. An answered tag has no
row, so nothing is highlighted.

Pushes go to devices that opted into **account alerts**; there is no separate opt-in. Nothing
is sent when the session is private, and re-saving a list notifies only the people added by
that save (`SetExercisePartners` returns them). Not me and Dismiss send nothing, and an
unanswered prompt isn't pushed again. See [push-notifications.md](push-notifications.md).

## UI

- **Builder** (`web/js/exercise.js`, "Trained with"): tagged people are selected tag chips
  with a × (click to untag), suggestions are dimmed chips naming the reason with a +
  ("Bob? same time and place +"), and a select adds any other season-mate. Each chip is a
  `<button>` with an `aria-label` saying what it does. The summary card shows "Trained with …".
- **Front page** (`web/js/frontpage.js`, `generateActivityHTML`): the joint sentence, the
  overlapping avatars, and "Remove me" when the viewer is tagged. Open tags show as prompts
  above the feed (`loadPartnerPrompts`).

## Statistics

A tag changes no numbers. Goals, streaks, the leaderboard, `/statistics`, records and Wrapped
count only workouts the user logged themself. Being tagged adds nothing to your account until
you add a copy, which is then your own workout.
