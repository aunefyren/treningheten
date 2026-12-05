# Data model

What the core entities **are** and how they **relate** — the map to read before
touching the data layer. For the *gotchas* that bite when you read/write this data (the
`Convert*Object` layer's semantics, durations-as-seconds, per-operation units, soft
deletes) see [data-conventions.md](data-conventions.md); this doc is the entity
reference those conventions apply to.

Scope: the **stable domain spine** (the entities the app is built around). Integration
models (Strava/Hevy/OAuth/PAT/MCP) are listed as pointers to their own docs rather than
re-documented here — they change more often and are covered in depth elsewhere.

## The three struct flavors

Almost every entity exists as up to three Go structs. Knowing which one you're holding
matters:

| Flavor | Name pattern | What it is | Where |
| --- | --- | --- | --- |
| **GORM model** | `Exercise` | The persisted table row. `AutoMigrate`d, has GORM tags, foreign keys, `Enabled`, and `models.GormModel` (`ID`, `CreatedAt`, `UpdatedAt`, `DeletedAt`). | `models/`, listed in `database.Migrate()` |
| **Object (read layer)** | `ExerciseObject` | The **canonical read shape**. Built from the model by a `Convert<X>To<X>Object` function that resolves associations, rolls up derived data, and applies fallbacks. Consume these on read paths — don't re-walk raw models. | `models/` (struct) + `controllers/` (`Convert*`) |
| **DTO** | `ExerciseCreationRequest`, `ExerciseUpdateRequest`, `ExerciseDaySummary`, `SeasonListItem` | Request bodies (`…CreationRequest` / `…UpdateRequest`) and slim list/response views that deliberately don't carry the full tree. | `models/` |

Worked example — `Exercise` (a workout session):

- `Exercise` — the row: `Note`, `Duration`, `IsOn`, `CountsTowardGoal`, `ExerciseDayID`,
  `HevyWorkoutID`, `MediaRetrievedAt`, …
- `ExerciseObject` — adds `Operations []OperationObject`, rolled-up `StravaID []string`,
  a `Time` resolved with a fallback to the day's date, and the media overlay.
- `ExerciseCreationRequest` / `ExerciseUpdateRequest` — just the client-writable fields.

Rule of thumb: **write** through the model + a `database.…InDB`/`Update…` function;
**read** through the `…Object`. See
[data-conventions.md § The `Convert*Object` read layer](data-conventions.md#the-convertobject-read-layer)
for why the read layer isn't a trivial field copy.

## The domain spine

```mermaid
erDiagram
    User            ||--o{ Goal            : "joins a season via"
    User            ||--o{ ExerciseDay     : owns
    User            ||--o{ Gear            : owns
    User            ||--o{ WeightValue     : logs
    User            ||--o{ MediaConnection : links
    User            ||--o{ Subscription    : "push-subscribes"
    User            ||--o{ AchievementDelegation : earns

    Season          ||--o{ Goal            : "has participants"
    Season          ||--|| Prize           : "awards"
    Season          ||--o{ Debt            : "produces (losers owe)"

    Goal            ||--o{ Sickleave       : "grants"
    Goal            ||--o{ CarryOverUse    : "uses saved workouts in"
    Goal            ||--o{ ExerciseDay     : "counts toward"

    ExerciseDay     ||--o{ Exercise        : "holds sessions"
    Exercise        ||--o{ Operation       : "holds activities"
    Exercise        ||--o{ MediaPlayback   : "soundtrack"
    Operation       ||--o{ OperationSet    : "sets/laps"
    Operation       }o--|| Action          : "is a kind of"
    Operation       }o--o| Gear            : "used"

    Debt            ||--o| Wheelview       : "spun via"
    AchievementDelegation }o--|| Achievement : "of"
```

The **core logging chain** is the important one to internalise:

```
User ─ owns ─▶ ExerciseDay ─ has ─▶ Exercise ─ has ─▶ Operation ─ has ─▶ OperationSet
              (calendar day)      (a session)       (one activity type)  (reps/weight/distance/time)
```

`ExerciseDay` also carries an optional `GoalID`, which is how a day's exercises "count
toward" a season goal. Everything from `Operation` down is what the statistics, streak,
Strava and media features read.

## Entity reference

### Participation & competition

- **User** (`models/user.go`) — the account. Beyond auth fields it stores integration
  state (`StravaCode`/`StravaID`, `HevyAPIKey`, …), wheel appearance
  (`WheelColor`/`WheelBorderColor`/`WheelEmoji`, see
  [wheel-customization.md](wheel-customization.md)), and share toggles
  (`ShareActivities`/`ShareStatistics`). `HevyConnected` is `gorm:"-"` (computed, not
  stored). Credential fields are `json:"-"`. `OnboardedAt` is when the user finished
  [onboarding](onboarding.md); `NULL` holds them in it.
- **Season** (`models/season.go`) — a time-boxed competition (`Start`/`End`), a
  `Sickleave` allowance, an awarded `Prize`, `JoinAnytime`, and the saved-workouts rule
  (`CarryOverMax`, `CarryOverWeeks`; 0 = off). See [seasons-and-goals.md](seasons-and-goals.md)
  and [flexible-workouts.md](flexible-workouts.md).
- **Goal** (`models/goal.go`) — **one user's participation in one season** (the join
  row). Holds the weekly `ExerciseInterval` (target workouts/week) and whether the user
  is `Competing`. `GoalObject` adds the computed `SickleaveLeft`. A user has one goal
  per season joined.
- **Sickleave** (`models/sickleave.go`) — a used/available sick-leave token for a
  `Goal` on a `Date`. Excuses a week from breaking a streak.
- **CarryOverUse** (`models/carryover.go`) — a `Goal` chose "Use saved workouts" for the week
  holding `Date`; undoing it disables the row. The saved workouts themselves are not stored:
  the season walk computes them. See [flexible-workouts.md](flexible-workouts.md).
- **Prize** (`models/prize.go`) — the reward a season awards (`Name`, `Quantity`).
- **Debt** (`models/debt.go`) — a `Loser` owes a `Winner` within a `Season`; drives the
  wheel-of-fortune. `Winner` is nullable until the wheel is spun. Written only by the week
  reconciliation ([admin-week-fix.md](admin-week-fix.md)), which also switches a debt off
  (`Enabled = false`) when the week no longer calls for it — never once it is paid or spun.
- **Wheelview** (`models/wheelview.go`) — tracks that a user has seen/spun the wheel for
  a given `Debt`. Its existence is how the reconciliation knows a debt's wheel was spun.

### Logging (the core chain)

- **ExerciseDay** (`models/exercise.go`) — a **calendar day** of training for a user
  (the `/exercises/:id` builder). Optional `GoalID` ties the day to a season goal.
  `ExerciseDayObject.ExerciseInterval` is the day's **goal-counting tally** — it is
  compared against the goal's own `ExerciseInterval` (the weekly target) by the front-page
  progress ring, so it uses `exerciseCountsTowardGoal` (enabled + on + counts), not a raw
  session count. Non-counting sessions still appear in `Exercises`.
  Saving the front-page calendar (`APIRegisterWeek` → `CorrelateExerciseWithExerciseDay`) moves
  the day to the requested count by the **same rule**, so an on-but-not-counting session neither
  satisfies a +1 nor is switched off by a -1. `planSessionCorrelation` decides the changes: a +1
  reuses a switched-off, empty, manual counting session before creating one (it never restores a
  session with activities or an import); a -1 switches off empty sessions first, then manual
  sessions with activities, and imports (Strava/Hevy) last.
  `ExerciseDaySummary` is the slim list view.
- **Exercise** (`models/exercise.go`) — **one session** within a day (several per day
  allowed). `Duration` is `*models.Seconds` (whole seconds).
  `MediaRetrievedAt`/`MediaSettled` guard the soundtrack pull (see [media.md](media.md)).
  The soundtrack and Strava streams attach here, at the session grain. A session carries
  **four independent booleans** — don't conflate them:
  - `Enabled` — hard soft-delete (GORM level); a disabled row is gone from every read.
    When `SupersededByID` is also set, the session is not deleted but **hidden as a
    duplicate** of that session (an import from a higher-ranked source), and can be restored.
    See [activity-dedup.md](activity-dedup.md).
  - `IsOn` — a **reversible builder soft-delete**. Turning a session off in the
    `/exercises/:id` builder keeps the row (it still shows as a struck-out session with
    its operations, and can be turned back on) but removes it from activity + goal counts.
  - `CountsTowardGoal` — whether the session **tallies toward the weekly goal, season
    streak and personal streak**. Distinct from `IsOn`: a session can be fully on and
    visible in the activity feed yet not count (e.g. an imported walk). Snapshotted at
    creation (manual sessions default `true`); later flipped via the builder toggle, or
    re-snapshotted when a Strava activity's sport type changes (see [strava.md](strava.md)). The
    goal-counting DB queries (`GetValidExercises…` in `database/exerciseday.go`) filter
    `enabled=1 AND is_on=1 AND counts_toward_goal=1`; the in-memory equivalent is
    `exerciseCountsTowardGoal` in `controllers/exercise.go`.
  - `Private` — whether the session is **hidden from everyone else**. It is dropped from
    every activity feed (front page, season, profile) by the single filter in
    `buildActivitiesFromExerciseDays`, while staying fully visible to its owner in the
    builder, the `/exercises` timeline and MCP. Orthogonal to `CountsTowardGoal`: a private
    session still tallies toward the goal, the season streak and the leaderboard — it hides
    *what* you did, not *that* you trained. Strava mirrors its own privacy setting onto it
    on every sync (see [strava.md](strava.md)); manual and Hevy sessions use the builder
    toggle. A new Hevy import starts private when the user turned on
    `User.HevyImportPrivate` (Hevy itself has no per-workout visibility; see
    [hevy.md](hevy.md)). There is no bulk privacy (hide a week, hide everything by default):
    decided against in #32.

    On the **profile statistics** (`GET /api/auth/users/:user_id/statistics`) the same
    reasoning splits one level finer. A private session keeps counting toward the session
    counts, the metric sums and the day/week streaks — those are already implied by the
    leaderboard, so excluding them would only make the profile disagree with it. It is left
    out of the **Tops** (best distance / time / weight), because a top is a single nameable
    session with a date rather than an aggregate: publishing it would say exactly what the
    feeds refuse to. A **window** (past month / past year / all time) holding fewer than
    `userStatisticsMinSampleSize` (3) sessions of the headline activity is withheld whole,
    not merely stripped of its averages: with one session its distance total, its longest
    session and its total time are that same workout said three ways — visibly so, since
    "distance" and "best" then show the same number. Below the floor the window is `null`,
    never a row of zeroes.
    The same floor governs the **headline activity** the breakdown is built around: it is
    picked from the past month, falls back to the all-time pick when the recent window is
    thinner than the floor, and is omitted entirely when neither window clears it. The
    all-time window gates the whole block — if it is below the floor there is no breakdown at
    all, and the profile page says so rather than showing a gap.
- **ExercisePartner** (`models/exercise_partner.go`) — a "trained with" tag: a season peer
  the session's owner tagged (`ExerciseID`, `UserID`, `TaggedByID`, `Enabled`). Read as
  `ExerciseObject.Partners`. `DismissedAt` hides the tagged user's front-page prompt for it.
  See [partners.md](partners.md).
- **Operation** (`models/operation.go`) — **one activity type** inside a session (a run,
  a lift). Points at an `Action` and optionally a `Gear`. Carries per-operation
  `WeightUnit`/`DistanceUnit` (free-form — never blindly sum across them), `Tags`
  (`TagList`, JSON column), and `Duration` (seconds). `Position` orders the activities of a
  session (sorted with `CreatedAt` as the tie-break; see
  [exercises.md](exercises.md#order-of-activities-and-sets)).
  Also carries the **stream rollups** (average/max heart rate, cadence, temperature,
  elevation gain, average power) and `StreamDerivedVersion`, the version they were computed
  with; see [statistics.md](statistics.md#stream-derived-data-and-its-version).
  `StravaSportType` is the Strava `sport_type` at the last sync, which lets a type the user
  picked survive later syncs (see [strava.md](strava.md)).
- **BestEffort** (`models/best_effort.go`) — an activity's fastest time over one target
  distance (its 5 km inside a 12 km run). Derived from the stream, one row per (operation,
  distance), replaced as a set; read through the usual enabled/on joins. See
  [statistics.md](statistics.md#best-efforts).
- **OperationSet** (`models/operation.go`) — a **set / lap** of an operation:
  `Repetitions`, `Weight`, `Distance`, `Time`/`MovingTime` (both seconds), `Floors`/`Steps`
  (stair-machine counts, only from Hevy so far), plus the Strava per-set data (`StravaStreams` JSON blob, retrieval guards). This is the leaf
  where the raw numbers live. `Position` orders the sets of an activity, like `Operation.Position`.
- **Action** (`models/operation.go`) — the **catalog** of activity types (run, bench
  press, …): names (incl. `NorwegianName`, `StravaName`, `HevyTemplateID` for import
  mapping), `Type` (how it is measured), `Category` (what kind of training — drives the
  session headline), `Equipment`, `BodyPart`, `HasLogo`, `GearType` (the gear it is done in,
  `shoe`/`bike`/`other` or empty; picks which primary gear a new activity gets, see
  [gear.md](gear.md#primary-gear)). Shared reference data, except where
  `UserID` is set: then the action is **private** to that user (their builder-made
  types and Hevy custom exercises). Catalog lookups ignore private actions; the picker and
  per-action reads use "visible to the user" lookups (catalog plus own). See
  [exercises.md](exercises.md#private-activity-types) and
  [exercises.md](exercises.md#session-headline-title-feed-phrase-logos).
- **Gear** (`models/gear.go`) — a piece of equipment (shoe/bike/other) a user logs against, with
  at most one primary per type,
  linked per-operation via `Operation.GearID`. Total distance is **computed** from
  linked operations, not stored (`GearObject.Distance`). See [gear.md](gear.md).
- **UserActivityGoalSetting** (`models/useractivitygoalsetting.go`) — a per-user, per-`Action`
  opt-out from goal counting. A `CountsTowardGoal=false` row means "imports of this activity
  type don't count toward my goal by default"; absence of a row = counts. Sync-agnostic (keyed
  on `Action`, applied by both Strava and Hevy import), snapshotted onto `Exercise.CountsTowardGoal`
  at import time — later edits don't retro-apply. Replaces the old `User.StravaIgnoreWalks` flag.
  Both importers persist the snapshot through `database.SetExerciseCountsTowardGoal`, because a
  `false` set on the struct is dropped by the insert — see
  [data-conventions.md](data-conventions.md#gorm-drops-a-false-on-insert-when-the-field-has-default-true).
- **UserSportMaxHeartrate** (`models/user_sport_max_heartrate.go`) — a per-user, per-`Action`
  explicit **max heart rate** for one sport, anchoring that sport's HR zones ahead of
  `User.MaxHeartrate`. Absence of a row = the sport follows the global anchors. Replaced as a
  set with the training profile (hard delete + insert, one transaction). See
  [exercises.md](exercises.md#per-sport-max-heart-rate).
- **Tags** (`models/tag.go`) — not a table: a controlled vocabulary (`ValidTags`) stored
  as a JSON `TagList` on `Operation`. `StravaManagedTags` are owned by Strava on sync;
  the rest are user-controlled and preserved across syncs.

### Per-user extras

- **WeightValue** (`models/weight.go`) — a bodyweight log point (`Date`, `Weight`).
- **MediaConnection** / **MediaPlayback** (`models/media.go`) — per-(user, provider)
  account link and the per-session listening timeline. Credentials are `json:"-"` and
  encrypted at rest. Full design in [media.md](media.md).
- **Achievement** / **AchievementDelegation** (`models/achievement.go`) — the
  achievement catalog and the award of one to a user (`GivenAt`, `Seen` — set only when
  `/achievements` has shown it, see [achievements.md](achievements.md#what-counts-as-seen)). A revoked award
  (a debt achievement whose debt the week reconciliation removed) is switched off
  (`Enabled = false`), not deleted.
- **ServerSettings** (`models/settings.go`) — the one row of instance-wide switches an admin
  changes on `/admin` (today `WrappedDisabled`). No row means the defaults; fields are worded
  so false is the default. See [server-settings.md](server-settings.md).
- **Subscription** (`models/notification.go`) — a Web Push subscription plus its
  per-category alert toggles.
- **Invite** (`models/invite.go`) — a signup invite `Code`, optionally tied to a
  `Recipient`, and optionally suggesting a season (`SeasonID`, see [invites.md](invites.md)).
- **News** (`models/news.go`) — an admin-posted news/changelog entry.

### Integration & infrastructure models (documented elsewhere)

These are part of `database.Migrate()` but covered by their feature docs — start there
rather than here:

| Models | Doc |
| --- | --- |
| `OAuthClient`, `OAuthAuthorizationCode`, `OAuthRefreshToken` | [oauth.md](oauth.md) |
| `PersonalAccessToken` | [pat.md](pat.md) |
| Strava sync structs, `StravaStreamsJSON` | [strava.md](strava.md) |
| Hevy sync structs | [hevy.md](hevy.md) |
| MCP request/response shapes | [mcp.md](mcp.md) |
| `Config` and friends | `models/config.go` |

## Where the canonical list lives

`database.Migrate()` in `database/client.go` is the authoritative list of persisted
models (GORM `AutoMigrate`, run at startup — there are no migration files). When you add
a model, register it there; data backfills go in `utilities/migrate.go`. See
[conventions.md § Migrations](conventions.md#migrations).

## Related

- [data-conventions.md](data-conventions.md) — the gotchas that apply to reading/writing
  these entities.
- [conventions.md](conventions.md) — naming, DTO conventions, error handling, migrations.
- [seasons-and-goals.md](seasons-and-goals.md) · [streaks.md](streaks.md) — the domain
  logic that consumes the spine.
