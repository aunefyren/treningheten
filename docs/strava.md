# Strava integration

Treningheten can import a user's Strava activities and turn them into logged
exercises, so workouts recorded on Strava count toward their goals and streaks
without manual entry. The whole integration is gated by the `StravaEnabled` config
flag; when it is off, every Strava route and the sync job are disabled.

Code: `controllers/strava.go`, `models/strava.go`. Activities map onto the normal
`ExerciseDay → Exercise → Operation → OperationSet` model — see
[seasons-and-goals.md](seasons-and-goals.md) and
[data-conventions.md](data-conventions.md) for that model and its conventions.

## Configuration

Server-wide settings (in `config/config.json`, `models/config.go`):

| Field | Purpose |
|---|---|
| `StravaEnabled` | Master switch for the whole integration |
| `StravaClientID` | The Strava API application's client id |
| `StravaClientSecret` | The Strava API application's client secret |
| `StravaRedirectURI` | Where Strava sends the user back after they authorize |
| `StravaTokenKey` | Base64 AES-256 key used to encrypt stored refresh tokens; auto-generated on first run |

`StravaClientID`, `StravaRedirectURI` and `StravaEnabled` are surfaced to the frontend
(login/config payload, injected via the `stravaRedirectURI` template variable) so the
browser can build the authorize URL.

Per-user state lives on the `User` model (`models/user.go`):

| Field | Purpose |
|---|---|
| `StravaCode` | The connection credential — see [token lifecycle](#token-lifecycle) for the `c:` / `r:` scheme |
| `StravaID` | The athlete's numeric Strava id (captured at authorization time from the auth-code exchange's `athlete` object, in `StravaGetAuthorizationForUser`'s `c:` branch — the only Strava response that includes it) |
| `StravaIgnoreWalks` | **Deprecated.** Formerly skipped `walk` activities on import. Walks now import like any other activity; whether they count toward the goal is governed per-activity-type by `UserActivityGoalSetting` (see [data-model.md](data-model.md)). `Migrate()` backfills any user who had this on into a `Walking → doesn't count` setting and clears the flag. |
| `StravaPublic` | Whether the user's Strava-derived activities are shown on their profile |
| `StravaSkipHevyDuplicates` | **Deprecated.** Formerly skipped Strava activities that overlapped a Hevy workout. Replaced by the source ranking `ActivitySourcePriority`. See [activity-dedup.md](activity-dedup.md). |

An imported activity that duplicates a session from a higher-ranked source (typically Hevy's
auto-push of a Hevy workout) is still imported, then hidden. Later syncs leave the hidden copy
alone. See [activity-dedup.md](activity-dedup.md).

## Connecting an account (OAuth login)

Strava uses standard OAuth 2.0 authorization-code. The flow:

1. **Authorize** — the account page builds a Strava authorize URL
   (`web/js/account.js`):

   ```
   https://www.strava.com/oauth/authorize
     ?client_id=<StravaClientID>
     &response_type=code
     &redirect_uri=<StravaRedirectURI>
     &approval_prompt=force
     &scope=activity:read_all
   ```

   The user approves on Strava (`activity:read_all` = read all their activities).

2. **Callback** — Strava redirects to the redirect URI with `?code=…`. The callback
   page (`web/js/oauth.js`) reads that code and `POST`s it to
   `POST /api/auth/users/:user_id/strava` (`APISetStravaCode`). It then goes to `/`, or
   back to `/onboarding` when the authorize URL carried `state=onboarding`: the
   [onboarding](onboarding.md) connect step starts the same flow.

3. **Store + first sync** — the handler stores the code as `StravaCode = "c:" + code`
   and immediately runs a sync for the current week (`StravaSyncWeekForUser`).

No Strava access token is ever persisted — only the refresh token is kept (after the
first exchange), and only ever inside the `StravaCode` field.

### Token lifecycle

`StravaCode` is a single string that encodes **what kind** of credential it holds via a
one-letter prefix, dispatched in `StravaGetAuthorizationForUser`:

- **`c:<authorization_code>`** — a fresh, one-time authorization code from the OAuth
  callback. On the next sync it is exchanged via `StravaAuthorize`
  (`grant_type=authorization_code`) for an access token + refresh token, and the field
  is **rewritten** to `r:<encrypted_refresh_token>`.
- **`r:<encrypted_refresh_token>`** — the long-lived refresh token. Each sync decrypts
  it, exchanges it via `StravaReauthorize` (`grant_type=refresh_token`) for a fresh
  access token, and re-stores the (possibly rotated) refresh token.

Both exchanges `POST` to `https://www.strava.com/oauth/token` (note: **not** under
`/api/v3`) with the client id/secret. The access token returned is used in-memory for
that sync only.

**Encryption at rest:** the refresh token is encrypted with AES-256-GCM
(`utilities.EncryptString`, key `StravaTokenKey`) before being stored, so the database
never holds a usable refresh token in plaintext. Values written before encryption was
introduced are plaintext; they fail to decrypt, are used as-is once, and are
re-encrypted on the next successful exchange — so no migration is needed.

**Failure handling:** the token exchanges return an error on any non-200 response, and
never store an empty token. The response is then split into two cases:

- **Transient failure** (5xx, network): `StravaCode` is **left intact**, so the failure
  surfaces as a failed sync and the next run retries the same credential. After 24
  hours of it the connection is reported as unavailable. A **429** is our own rate limit,
  not the connection's fault, and is never reported.
- **Invalid session**: Strava answers the token exchange with **HTTP 400 or 401**
  (an already-used authorization code, or a revoked/invalid refresh token). The
  exchange returns the `ErrStravaSessionInvalid` sentinel, wrapped as an integration
  auth error. The connection is **kept** and marked `auth_failed`. The user gets one
  push notification, and `/account` shows the notice with a **Reconnect Strava**
  button. It used to be cleared instead, which looked like "never connected" and gave
  no hint that weeks were going missing.
- **Recovery:** the first sync that works again clears the status and re-syncs every
  week since the breakage began (`stravaBackfillSince`). The hourly sync only looks at
  the current week, so without this a longer gap would never be re-imported. See
  [integration-health.md](integration-health.md).

A user can also disconnect manually: `DELETE /api/auth/users/:user_id/strava`
(`APIDeleteStravaConnection`) clears the same fields. The account page shows a
**Disconnect Strava** button whenever a connection exists.

## Retrieval

All Strava reads go through helpers in `controllers/strava.go`:

| Helper | Endpoint | Use |
|---|---|---|
| `StravaGetActivities(token, before, after)` | `GET /athlete/activities` | A page (up to 30) of the athlete's activities in a UNIX-time window |
| `StravaGetActivity(token, id)` | `GET /activities/{id}` | Full detail for one activity |
| `StravaGetActivityStreams(token, id)` | `GET /activities/{id}/streams` | The per-second sensor streams (`time,latlng,altitude,heartrate,cadence,watts,temp,velocity_smooth`, `key_by_type=true`) |

### Rate limiting

Strava's read limit is windowed at **~100 requests per 15 minutes**. A flat
per-minute cap can still exceed that window under load, so `stravaWait()` enforces a
**sliding 15-minute window** (`stravaRateWindow` / `stravaRateLimit`, currently 90 per
15 min): it records request timestamps, drops ones that have aged out, and blocks
until a slot frees when the window is full. Each of the three read helpers calls it
before issuing its request; the token-exchange calls are not throttled. (The daily cap
is not separately tracked.)

## Scheduling

Three ways a sync runs (all no-ops unless `StravaEnabled`):

| Trigger | Entry point | Scope |
|---|---|---|
| **Hourly cron** (`0 0 * * * *`, registered in `main.go`) | `StravaSyncWeekForAllUsers` → `StravaSyncWeekForUser` | Every connected user, current week |
| **On connect** + **manual** (`POST /api/auth/users/:user_id/strava-sync`, `APISyncStravaForUser`, optional `pointInTime` query) | `StravaSyncWeekForUser` | The calling user, the chosen week |
| **Admin bulk refresh** (`POST /api/admin/strava/sync-activities-for-users`, `APISyncStravaActivitiesForUsers`) | `SyncStravaActivitiesForUsers` | Re-fetches full detail for already-imported activities |

`StravaSyncWeekForAllUsers` pulls connected users via `database.GetStravaUsers`
(enabled users whose `strava_code` is non-null).

The **bulk refresh** walks each user's existing Strava-linked operation sets and
re-pulls each activity's full detail, but **skips any set whose `StravaDataRetrievedAt`
is less than 7 days old** — so it backfills/refreshes older imports without hammering
the API for recent ones.

### A weekly sync (`StravaSyncWeekForUser`)

1. Resolve the week window with `utilities.FindEarlierMonday` / `FindNextSunday`.
2. Get an access token (authorize/reauthorize per the token lifecycle).
3. `StravaGetActivities(token, before=sunday, after=monday)` — the activities in that
   week (Strava's `before`/`after` are exclusive UNIX bounds).
4. Award the "Influencer" achievement (`fb4f6c1f-…`), async and best-effort. This is
   the shared Strava-or-Hevy connection achievement — the Hevy sync paths grant the
   same id.
5. Import each activity via `StravaSyncActivityForUser`.
6. Kick off an async Ollama front-page cache refresh for the user.

## Data conversion

`StravaSyncActivityForUser` + `StravaSyncOperationForActivity` map one Strava activity
onto the platform model. The whole path is **idempotent**: it looks up existing rows by
Strava activity id and updates them rather than duplicating, so re-syncing a week is
safe.

**Filtering & identity**
- No sport type is skipped anymore — every activity imports. On a **new** import the session's
  `CountsTowardGoal` is snapshotted from the user's per-activity-type settings
  (`stravaActivityCountsTowardGoal`); re-syncs leave it alone so a manual builder toggle sticks.
- **One exception: the sport type changed on Strava** (a walk edited into a hike). The re-sync
  rewrites the operation's action, so `reevaluateStravaSessionGoalCounting` re-snapshots the flag
  for the new type — but only when the session holds a single Strava activity, its week is still
  current (the same freeze as the builder toggle), and the stored flag still equals what the
  *old* type would have snapshotted, i.e. the user never toggled it by hand. The rules are the
  pure `stravaGoalCountingAfterActionChange`. No schema change: "never toggled" is inferred, so a
  user who toggled a session and then toggled it back is treated as untouched.
- **On/off (`IsOn`) is the user's, too.** Only a new import is switched on; a re-sync refreshes
  a session's contents but leaves `IsOn` as stored, so a session deleted in the builder stays
  deleted (and restorable) instead of reappearing on the next hourly run. Field ownership on
  re-sync: `CountsTowardGoal` (bar the sport-type exception above) and `IsOn` are snapshotted
  at import; `Private` is mirrored from
  Strava (below); everything else is Strava's and is overwritten.
- The user's `StravaID` is **not** set here — it is captured at authorization time (see
  `StravaCode` above). Nothing in the sync saves the (possibly stale) `user` struct: the
  rotated refresh token and the athlete id are written as their own columns
  (`database.SetStravaCredentialsForUser`), so a profile edit made mid-sync survives.

**Activity → ExerciseDay → Exercise**
- Find the exercise already linked to this Strava id
  (`GetExerciseForUserWithStravaID`). If none, find-or-create the `ExerciseDay` for the
  activity's **local** start date (`StartDateLocal`), then create an `Exercise`. The
  day is stamped at **midnight UTC** (not the server's local zone) so it is
  deterministic and matches the date-string day lookups regardless of where the server
  runs.
- The exercise is set `Enabled`/`IsOn = true`, `Note = activity.Name`,
  `Time = activity.StartDate`, `Duration = ElapsedTime`, and `Private`
  (see [activity privacy](#activity-privacy)).

**Activity → Operation → OperationSet**
- **Gear:** the activity's `gear_id` is mapped onto a local gear row
  (`resolveStravaGearForUser`), creating it on first sight with a one-time
  `GET /gear/{id}` detail fetch for its name/brand. An activity with no gear leaves the
  operation's existing gear untouched. See [gear.md](gear.md).
- **Action mapping** (`stravaActionForSport`): `activity.SportType` is matched to an
  `Action` via `GetActionByStravaName` (case-insensitive match on `Action.StravaName`). A
  sport type without a type of its own that is a **variant** of one maps to its parent,
  with a tag (`models.StravaSportVariants`):

  | Strava sport type | Activity type | Tag |
  |---|---|---|
  | `VirtualRide` | Bicycling | Virtual |
  | `VirtualRun` | Run | Virtual |
  | `TrailRun` | Run | Trail |
  | `GravelRide` | Bicycling | Gravel |
  | `MountainBikeRide` | Bicycling | MTB |
  | `EMountainBikeRide` | E-Bike Ride | MTB |
  | `VirtualRow` | Rowing | Virtual |

  A Zwift ride or a trail run is still a ride or a run, so it keeps the parent's best
  efforts, cadence, pace and statistics. `EBikeRide` has its own curated type, **E-Bike
  Ride**, so assisted speeds and efforts stay out of Bicycling. A few sport types have no
  curated type but a **Hevy catalog** one for the same activity
  (`models.StravaHevyCatalogSports`, looked up by Hevy template id):
  `HighIntensityIntervalTraining` → HIIT, `StairStepper` → Stair Machine (Steps),
  `RockClimbing` → Climbing, `IceSkate` / `InlineSkate` → Skating. The catalog is only seeded
  with Hevy enabled; without it these fall back too. Anything else falls back to the generic
  **`Workout`** action. So the order is: `StravaName`, the variant's parent, the Hevy catalog
  type, Workout. The operation's `Type` comes from the matched action.
- **A type the user picked is kept.** An activity type changed in Treningheten survives
  later syncs **until the sport type changes on Strava**, at which point Strava's mapping
  wins again (`stravaSyncKeepsUserAction`). The sync records the `sport_type` it saw on
  `Operation.StravaSportType`. A stored type that differs from the mapping is kept while
  the sport type is unchanged, or when the column is empty: an empty column means a row
  synced before the column existed, and the sync always wrote the mapped type until then,
  so a difference there can only be the user's choice. The **Workout fallback** is never
  taken for a choice, so an activity that landed on Workout before its sport type had a
  mapping (a Zwift ride before the variants) gets its proper type on its next sync. Older
  activities outside the sync window keep Workout until they are re-synced one by one
  (`POST /api/auth/operation-sets/:id/strava-sync`), because their sport type was never
  stored. Best efforts computed by the sync follow the type the activity ends up with.
- The **Operation** (found/created by Strava id + user + exercise) gets `ActionID`,
  `Duration = ElapsedTime`, `Note = activity.Name`, the derived `Tags`
  (see [tags](#activity-tags)), and — when detail was fetched this run —
  `Description`.
- The **OperationSet** (found/created by Strava id + user + operation) is where the
  Strava data lands: `StravaID`, `MovingTime`, `Time = ElapsedTime`,
  `StravaDataRetrievedAt = now`, `StravaDetailRetrievedAt` (when detail was fetched),
  the sensor `StravaStreams`, and `Distance = activity.Distance / 1000` (Strava
  reports metres; stored as km).

**Session aggregation**
- `SyncStravaOperationsToExerciseSession` then recomputes the parent exercise's
  `Duration` as the **sum** of its operations' durations and its `Note` as the
  operations' notes joined with `" + "`. This is what lets a single exercise session
  hold several Strava activities (see [combine/divide](#user-facing-management)).

> **Units:** `ElapsedTime`/`MovingTime` are Strava **seconds**, decoded straight into
> `models.Seconds` and stored as they are. See
> [data-conventions.md](data-conventions.md#durations-carry-their-unit-in-their-type).

### Activity tags

Treningheten owns a 14-value tag vocabulary (`models/tag.go`): **Race, Long Run, Workout,
Commute, Treadmill, Indoor Trainer, Virtual, Trail, Gravel, MTB, For a Cause, Recovery, With
Pet, With Kid**. Tags live on the `Operation` as a JSON `TagList` column and are surfaced
per-activity in the UI (not folded into the aggregated session note).

Strava's **public** API only exposes some of this, so ten tags are derived on sync
(`controllers/strava.go` `stravaDerivedTags`), in two kinds:

| Tag | Strava source | Kind |
|---|---|---|
| Commute | `commute == true` | managed |
| Race | `workout_type` 1 (run) / 11 (ride) | managed |
| Long Run | `workout_type` 2 | managed |
| Workout | `workout_type` 3 (run) / 12 (ride) | managed |
| Virtual / Trail / Gravel / MTB | the sport-type variants (see [action mapping](#data-conversion)) | managed |
| Treadmill | `trainer == true` on a foot sport (Run, TrailRun, VirtualRun, Walk, Hike) | added only |
| Indoor Trainer | `trainer == true` on a ride (Ride, VirtualRide, GravelRide, MountainBikeRide, EBikeRide, EMountainBikeRide) | added only |

All of these ride along in the **list** payload, so deriving them costs **no extra API
call**.

- **Managed** tags (`StravaManagedTags`) belong to Strava. Each sync recomputes them, so if
  a user removes "Commute" while Strava still reports it, the next sync adds it back, and a
  sport type changed on Strava swaps its variant tag.
- **Added-only** tags come from `trainer`, one flag that Strava labels "Treadmill" on a run
  and "Indoor trainer" on a ride. The sync adds them but never removes them, so a user can
  tag an activity Strava doesn't flag and it sticks. An indoor-track run recorded without
  GPS may also arrive with `trainer` and get the Treadmill tag.
- **Treadmill is a tag, not a type.** Strava has no treadmill sport type: a Garmin treadmill
  run arrives as a `Run` with `trainer: true`. It stays a **Run** plus the tag, so it keeps
  running best efforts, step cadence, pace and the Run statistics. The old Treadmill type is
  retired; see [exercises.md](exercises.md#equipment).
- The remaining four (For a Cause, Recovery, With Pet, With Kid) exist only in Strava's
  *internal* app, and the public v3 API returns no field for them. They can only be set
  **manually** in Treningheten (operation edit view → tag chips →
  `PUT /api/auth/operations/:id`).

**Merge on re-sync** (`mergeStravaTags`): each sync keeps every valid tag that isn't
managed (added-only and user-only), drops the managed ones, then adds the freshly derived
tags without duplicates.

The manual-edit path (`APIUpdateOperation`) validates incoming tags against the
vocabulary, de-duplicates, and — because `OperationUpdateRequest.Tags` is a pointer —
leaves stored tags **untouched** when the field is omitted (so ordinary action/unit
edits don't wipe tags).

### Activity privacy

A Strava activity you keep to yourself must not become public here by being imported, so
the session's `Private` flag mirrors Strava's own setting (`stravaActivityIsPrivate`).
Strava carries two overlapping fields on the **summary** payload — the legacy `private`
bool and the three-way `visibility` (`everyone` / `followers_only` / `only_me`) — so no
extra detail fetch is needed; either one saying "only me" marks the session private.

**`followers_only` is deliberately not private.** Treningheten's audience is the people
you have shared a season with, which is roughly the circle Strava followers are, and a
user who uses followers-only as their normal default would otherwise vanish from the
feed entirely.

Unlike `CountsTowardGoal`, privacy is **mirrored on every sync, not snapshotted**: Strava
owns the setting for the activities it exports, so making one private there has to
propagate here. The builder toggle is therefore **read-only on Strava-sourced sessions**
("Set on Strava") rather than being silently reverted an hour later by the next sync.

Two exceptions keep the mirroring from leaking:
- **Combined sessions ratchet.** A [combined](#user-facing-management) session holds
  several Strava activities and a sync only speaks for one of them, so it can turn such a
  session private but never public (`CountStravaActivitiesInExercise`). Clear it by
  splitting the session, or by making every part public on Strava and re-combining.
- **Splitting inherits.** Sessions split off a private one start private, instead of
  being briefly visible until the next sync hides them again.

What `Private` does elsewhere — hidden from every feed, still counted toward the goal and
the leaderboard — is documented in [data-model.md](data-model.md).

### Description

`activity.description` is **only** returned by the detailed endpoint
(`GET /activities/{id}`), not the list sync. To avoid an extra rate-limited call on
every hourly run, `StravaSyncActivityForUser` takes a `hasDetail` flag:

- **Bulk refresh** and **single-set sync** already fetch the detailed activity, so
  they pass `hasDetail = true` and use its description directly.
- The **weekly list sync** passes `hasDetail = false` and fetches detail **lazily**,
  guarded by `OperationSet.StravaDetailRetrievedAt`: only when it is missing or older
  than `stravaDetailRefreshInterval` (7 days). A list-only sync that doesn't fetch
  detail never overwrites an existing description.

The description is stored on `Operation.Description` (parallel to `Note`) and shown
per-activity in the summary card — it is deliberately **not** rolled into the
`Exercise.Note` aggregation (which joins operation notes with `" + "`).

### Sensor streams

The per-second streams fetched at import are stored on `OperationSet.StravaStreams`
(`StravaStreamsJSON`, a GORM JSON type). They are processed for the frontend charts and
for the MCP `get_activity_streams` tool — their structure and processing are documented
in [mcp.md](mcp.md#activity-streams-get_activity_streams).
They are stored exactly as Strava sends them. On an activity without GPS, the
`velocity_smooth` stream keeps the device's original estimate even when the total was
corrected (a calibrated treadmill run), so splits, pace and best efforts scale it to the
activity's distance when they are derived. The stored stream is never rewritten (see
[mcp.md](mcp.md#activity-streams-get_activity_streams), *Distance calibration*).

## User-facing management

Beyond connect/sync, a few endpoints let users curate imported activities:

- `POST /api/auth/exercises/strava-combine` (`APIStravaCombine`) — merge several Strava
  activities into one exercise session.
- `POST /api/auth/exercises/:exercise_id/strava-divide` (`APIStravaDivide`) — split a
  combined session back apart.
- `POST /api/auth/operation-sets/:operation_set_id/strava-sync`
  (`APISyncStravaOperationSet`) — refresh a single set's data from Strava.
- `DELETE /api/auth/users/:user_id/strava` (`APIDeleteStravaConnection`) — disconnect
  Strava (clears `StravaCode` + `StravaID`). Backs the account-page **Disconnect Strava**
  button.

> The account page warns users to log a session to **either** Strava or Treningheten,
> not both — there is no cross-source de-duplication beyond the Strava-id idempotency,
> so a manually logged session plus its Strava import would double-count.

## Key code locations

- `controllers/strava.go` — auth/token exchange, retrieval helpers, rate limiter, sync
  orchestration, conversion, tag derivation/merge (`stravaDerivedTags`,
  `mergeStravaTags`), the description detail-fetch guard, the privacy mapping
  (`stravaActivityIsPrivate`).
- `models/strava.go` — Strava API response shapes (incl. `WorkoutType`,
  `Description`), `StravaActivityStreams`, `StravaStreamsJSON`.
- `models/tag.go` — the 8-tag vocabulary, the Strava-managed subset, and the
  `TagList` JSON column type.
- `models/user.go` — `StravaCode`, `StravaID`, `StravaWalks`, `StravaPublic`.
- `models/config.go` / `files/config.go` — the `Strava*` config fields.
- `database/user.go` (`GetStravaUsers`), `database/operation.go`
  (`GetActionByStravaName`, the Strava-id lookups).
- `main.go` — the hourly cron registration and route wiring.

## Related

- [data-conventions.md](data-conventions.md) — durations-as-seconds, units, the `Convert*Object` read layer
- [mcp.md](mcp.md) — workout streams exposed to LLM clients
- [seasons-and-goals.md](seasons-and-goals.md) — how imported exercises feed goals and streaks
