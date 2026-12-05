# Hevy integration

Imports workouts from [Hevy](https://www.hevyapp.com/) (strength-training tracker).
Gated by the `HevyEnabled` config flag. Account connect and validation, the
exercise catalog and mapping, the initial backfill and the hourly incremental sync are
implemented (sections below).

## Authentication — per-user API key (no OAuth)

Unlike Strava, Hevy has **no app-based OAuth flow**. Each user generates a personal
API key (a UUID) in the Hevy app under Settings; this is **only available to Hevy PRO
subscribers**. The key is sent as the `api-key` request header on every call. There is
no refresh/redirect lifecycle.

- Stored as `User.HevyAPIKey` (`*string`), **encrypted at rest** with AES-256-GCM using
  `ConfigStruct.HevyTokenKey` (auto-generated into `config/config.json` on first run,
  mirroring `StravaTokenKey`). The field is `json:"-"` — the key is **never** serialized
  back to clients.
- On connect, the user's public profile URL from `/user/info` is stored as
  `User.HevyProfileURL` (cleared on disconnect; kept only when it is an absolute `https` URL,
  see `hevyProfileURL`) so a Hevy link can be shown on the profile,
  gated by the `User.HevyPublic` visibility toggle (default true; mirrors `StravaPublic`).
- `User.HevyImportPrivate` (default false; "Make new Hevy workouts private" on the account
  page) makes a **newly imported** workout private (`Exercise.Private`). Hevy's API has no
  per-workout visibility field, so this per-user default stands in for it. It is applied on
  the first import only: a re-sync never touches `Private`, so a session the user made public
  (or private) in the builder stays that way.
- `User.HevyConnected` (`bool`, `gorm:"-"`) is a derived flag set only on the user's own
  `GET /api/auth/users/:id` response so the frontend can show connect vs. disconnect
  state without ever seeing the key.
- Encryption helpers: `encryptHevyAPIKey` / `decryptHevyAPIKey` in `controllers/hevy.go`.

## Config

- `HevyEnabled bool` — feature flag (config file / env only, like `StravaEnabled`; no CLI
  flag). Exposed to the frontend as `hevy_enabled` on the `auth/tokens/validate` response
  and as `hevyEnabled` in the HTML/JS template data, and reported by the admin server-info
  endpoint (`ServerInfoHevy`).
- `HevyTokenKey string` — AES key for encrypting stored API keys; auto-generated.

## Endpoints (`controllers/hevy.go`)

- `POST /api/auth/users/:user_id/hevy` — `APISetHevyAPIKey`. Validates the supplied key
  against Hevy (`GET /v1/user/info`) before storing it encrypted. Rejects when
  `HevyEnabled` is false or the key is empty/invalid.
- `DELETE /api/auth/users/:user_id/hevy` — `APIDeleteHevyAPIKey`. Clears the stored key
  (disconnect).
- `POST /api/auth/users/:user_id/hevy-sync` — `APISyncHevyForUser`. On-demand sync for the
  **authenticated user only** (resolved from the token, not the URL param). Runs a backfill
  if no baseline exists yet, otherwise an incremental events sync; async, returns
  immediately.

Managed from the `/account` page "Hevy" section (`web/js/account.js`:
`renderHevySection`, `setHevy`, `disconnectHevy`, `syncHevy`, `refreshHevySection`).

## Hevy API reference

Base URL `https://api.hevyapp.com/v1`, OpenAPI at <https://api.hevyapp.com/docs/>.
Auth header `api-key: <uuid>`. Key endpoints relevant to the integration:

- `GET /user/info` → `{ data: { id, name, url } }` — used to validate a key.
- `GET /workouts?page&pageSize` (pageSize max 10) — full list (initial backfill, planned).
- `GET /workouts/events?since=<ISO>&page&pageSize` — incremental `updated`/`deleted`
  events; the planned primary sync mechanism.
- `GET /exercise_templates?page&pageSize` (pageSize max 100) — exercise catalog; each
  template has an `is_custom` flag distinguishing Hevy's official catalog from a user's
  private custom exercises.

## Exercise → Action mapping (building blocks, implemented)

The Hevy model is finer-grained than Strava: a workout has many exercises, each with its
own template. The mapping layer lives in `controllers/hevy.go`:

- `hevyFetchExerciseTemplates(apiKey)` — pages through `GET /exercise_templates`
  (pageSize 100) into a `template_id → HevyExerciseTemplate` map. The workout payload only
  carries the template id + title, so this map supplies `is_custom`, `type`, and
  `primary_muscle_group`.
- `models.HevyActionType(hevyType)` — maps a Hevy template type onto Treningheten's
  `lifting`/`timing`/`moving` vocabulary (`duration` and the stair machines'
  `floors_duration`/`steps_duration`→timing; `*distance*`→moving; the rest, being rep/weight
  based, →lifting). Stair actions created as lifting before that mapping were retyped, with
  their operations, by `backfillHevyStairActionTypes`. Lives in `models` (not `controllers`) so the live
  import and the catalog seeder produce identical Actions; the thin `hevyTypeToActionType`
  wrapper in `controllers/hevy.go` is unit-tested in `controllers/hevy_test.go`.
- `models.HevyExerciseTemplate.ToAction()` — the single template→`Action` builder
  (Name/NorwegianName = title, Type from the mapping, BodyPart = primary muscle group,
  `Category` from the muscle group via `models.HevyActionCategory`, `Equipment` from the
  title's bracket via `models.HevyTitleEquipment`, `HevyTemplateID` set, `HasLogo=false`).
  Used by both the seeder and the live path. Actions seeded before those two fields existed
  were filled once by `backfillActionCategories`.
- `getOrCreateHevyAction(userID, template, title)`: for `is_custom=false`, it resolves a
  global `Action` by `Action.HevyTemplateID` (`database.GetActionByHevyTemplateID`, global
  actions only) and **auto-creates** one with `ToAction()` (random UUID) on a miss. With the
  catalog seeded (below), this miss path is mainly a safety net for templates Hevy adds after
  the embedded snapshot was exported.
- For `is_custom=true` (`getOrCreateHevyCustomAction`), the exercise belongs to the importing
  user and never enters the shared catalog. It resolves, in order:
  1. The user's **private action** for that template (`GetPrivateActionByHevyTemplateID`).
  2. The user's private action of the same name that has no template yet. It is adopted by
     setting its `HevyTemplateID`. These come from `backfillHevyCustomActions` (below).
  3. The one global action of that name (`GetEnabledActionByName`), for example a custom
     "Padel" or a copy of a catalog lift.
  4. A new private action: `ToAction()` with `Action.UserID` set. Without a muscle group, the
     category comes from the type (`DefaultActionCategory`) rather than strength.

  It returns `nil` only for a template missing from the template map.

Model keys:
- `Exercise.HevyWorkoutID`: idempotency for the workout→`Exercise` import.
- `Action.HevyTemplateID`: the dedup key. It is unique among global actions, and scoped by
  `Action.UserID` for private ones, since custom templates belong to one Hevy user.

All of these are `AutoMigrate`d. Private actions in general:
[exercises.md → Private activity types](exercises.md#private-activity-types).

## Built-in catalog seed (implemented)

The full official Hevy exercise catalog (~433 templates) is **built into the binary** —
the Strava-catalog equivalent for Hevy — rather than being discovered lazily as users
sync. `database/data/hevy_templates.json` (exported from the Hevy API; refresh source in
`scripts/hevyseed/`) is `//go:embed`ed, and `database.SeedHevyActions()` (in
`database/seed_hevy.go`) runs at startup when `HevyEnabled`, right after `SeedActions()`.

- **Dedup authority is `HevyTemplateID`**, identical to the live path, so the seed is
  idempotent and never duplicates an Action a sync already created.
- **Overlaps merge into curated Actions.** `hevyOverlapOverrides` maps a Hevy template id
  onto an existing curated Action UUID (Running→Run, Cycling→Bicycling, Swimming→Swim,
  Walking, Hiking→Hike, Rowing Machine→Rowing, Elliptical Trainer→Elliptical, Yoga,
  Pilates, Plank). For these the seeder sets `HevyTemplateID` on the curated Action (only
  if empty) instead of creating a new one — so no duplicate cardio/bodyweight Actions.
  Ambiguous cases (Hevy's single generic *Skiing* vs the curated Alpine/Cross-Country
  split; *Boxing*/*Climbing* with no curated equivalent) are intentionally left to seed
  standalone. Since `Action.HevyTemplateID` is a single value, each curated Action absorbs
  exactly **one** Hevy template; variant templates (e.g. a treadmill *Running*) seed as
  their own Action.
- **New Actions get deterministic UUIDs** (`uuid.NewSHA1(hevyActionNamespace, templateID)`)
  so fresh installs are stable and re-seeds never duplicate.
- **Hevy's "Treadmill" is retired as an activity type** (`models.HevyTreadmillTemplateID`,
  `243710DE`). A treadmill is where you ran, not what you did, so the seeder skips the
  template, and the import (below) turns it into the curated **Run** tagged **treadmill**,
  even for a slow session. The old seeded Treadmill action is disabled and its activities
  moved over by `retireTreadmillAction` (see [exercises.md](exercises.md#equipment)).
  Hevy's own Walking and Running exercises map to Walking and Run as before.

Data integrity (override ids exist in the catalog, deterministic ids are unique and don't
collide with override targets) is covered by `database/seed_hevy_test.go`.

## Workout import (implemented)

`HevySyncWorkoutForUser(user, workout, templates)` imports one workout into the exercise
tree, idempotent by `Exercise.HevyWorkoutID`:

- Workout → `Exercise` (on the exercise day for `start_time`, stamped midnight UTC like
  Strava). `Note` = workout title; `Duration` = end−start (seconds count). `IsOn=true` so
  it counts toward season goals.
- Each Hevy exercise → `Operation`. Official catalog → `ActionID` set + `Type` from the
  Action; the user's per-exercise note goes in `Operation.Description` (`Operation.Note` is
  the activity's title slot, so a note there would rename the card; older imports were moved
  over once by `backfillHevyOperationNotes`). A custom exercise gets an action the same way:
  a global namesake or the user's private action (see `getOrCreateHevyAction` above).
  Only a template missing from the template map keeps `ActionID=nil`, with the title in
  `Operation.Note` (the frontend uses the note as the title fallback).
  Hevy's **Treadmill** exercise is resolved first: it becomes the curated Run with
  `Tags = [treadmill]`, never its own action (see the catalog seed above).
- The catalog is shared with Strava: a Strava HIIT, stair-stepper, climbing or skating activity
  lands on the catalog's HIIT, Stair Machine (Steps), Climbing or Skating type
  ([strava.md](strava.md#data-conversion)).
- **Older custom imports:** before private actions, a custom exercise with no namesake was
  stored as `ActionID=nil` with its title in `Operation.Note`. `backfillHevyCustomActions`
  (run from `Migrate()`) fixes those once, per user and title (ignoring case):
  - The activities move onto the one global namesake if there is one. Otherwise they move onto
    the user's private action of that name, created with the operation's type.
  - The note is cleared.
  - The importer's placeholder title "Custom exercise" is left alone.
  - The backfill doesn't know the template ids. The next sync links them through step 2 above.
  - It is self-limiting: a moved row has an action.
- Each set → `OperationSet`: `Weight`=`weight_kg`, `Repetitions`=`reps`,
  `Distance`=`distance_meters`/1000 (km), `Time`=`duration_seconds` (seconds count), and
  `custom_metric` → `Floors` or `Steps` for the stair machines (`models.HevyStairMetric`).
- **Order:** `Operation.Position` = the exercise's `index`, `OperationSet.Position` = the
  set's `index`. The builder lists by `(position, created_at)` (see
  [exercises.md → Order](exercises.md#order-of-activities-and-sets)), so every row can share
  one `CreatedAt`. A re-import rebuilds the session (below), so a manual reorder of a Hevy
  session lasts until Hevy changes the workout.
- Re-import rebuilds children: existing operations/sets are soft-disabled
  (`hevyDisableExerciseChildren`) and recreated, since Hevy exercises/sets have no stable
  ids to diff against.
- Re-import leaves the user's decisions alone: `IsOn` and `CountsTowardGoal` are set only on
  a new import, so a workout deleted in the builder stays deleted (and restorable).

`HevyBackfillForUser(user)` fetches the template catalog once, then pages `GET /workouts`
(pageSize 10), importing each workout. It runs **asynchronously** after a successful
connect so the response stays fast; per-workout errors are logged and skipped. On success
it records `User.HevyLastSync` (stamped at backfill *start*, so anything changed mid-backfill
is re-caught by the next events poll), which hands off to the incremental sync.

Both the backfill and the incremental sync award the "Influencer" achievement
(`fb4f6c1f-…`) once the API key proves valid (after the template fetch), async and
best-effort. This is the shared connection achievement — the Strava sync grants the
same id, so connecting **either** integration unlocks it.

Timezone: Hevy `start_time` is UTC with no local-time field, so it is converted to the
app's configured timezone (`hevyLocation()`, falling back to UTC) before the calendar day
is bucketed — otherwise late-night workouts would land on the wrong exercise day.

## Incremental sync (implemented)

`HevyEventsSyncForUser(user)` polls `GET /workouts/events?since=<HevyLastSync>`:

- `updated` events upsert via `HevySyncWorkoutForUser` (rebuilds the workout's contents).
- `deleted` events soft-disable the imported exercise + its operations/sets
  (`hevyDeleteWorkoutForUser`); a no-op if the workout was never imported.
- It runs only once a backfill has set `HevyLastSync` (so it never races the initial
  import), and advances `HevyLastSync` to the run's start time on success.
- A rejected key (401/403: regenerated, or Hevy PRO lapsed) marks the connection
  `auth_failed` and the user is notified once. Because the baseline only moves on
  success, the first good run after a new key covers the gap by itself. No separate
  backfill is needed. See [integration-health.md](integration-health.md).

`HevyEventsSyncForAllUsers()` is the cron entrypoint (`database.GetHevyUsers()` → each
user). Scheduled hourly at **:30** when `HevyEnabled` (offset from Strava's :00), in
`main.go` via `codnect.io/chrono`.

## Source indicator (UI)

Hevy-imported workouts are marked with the Hevy logo (`/assets/hevy.png`), mirroring how
Strava is shown — but **without an external link**, since the Hevy API exposes no public
per-workout URL (the workout `id` is a private UUID, not the share slug).

- Front-page activity feed (`web/js/frontpage.js`): a Hevy logo next to the Strava logos,
  driven by `Activity.HevyWorkoutID` (populated in `season.go`/`user.go` from the exercise).
- Exercise builder (`web/js/exercise.js`): `sourceBadge()` renders a non-link "Hevy" badge
  when the parent exercise has a `hevy_workout_id` (and no `strava_id`), driven by
  `ExerciseObject.HevyWorkoutID`. CSS: `.wv-source-hevy` / `.hevy-logo-img`.
- User profile `/users/{id}` (`web/js/user.js`): a clickable Hevy logo linking to the
  user's Hevy profile, shown when `hevy_profile_url` is set **and** `hevy_public` is on —
  mirroring the Strava athlete link gated by `strava_public`. The "Show my Hevy on my
  profile" toggle lives in the `/account` Hevy section.

## Duplicates of Strava activities

When both integrations are connected, a strength session often lands twice: once from Hevy
and once from Hevy's auto-push to Strava. This is handled by the shared duplicate detection,
not by Hevy-specific logic. The user ranks the sources, and connecting Hevy defaults the
ranking to Hevy first. See [activity-dedup.md](activity-dedup.md).

