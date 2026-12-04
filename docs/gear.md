# Gear tracking

Treningheten lets a user track **gear** — shoes, a bike, or other equipment — and
which workouts used it. Gear can be created manually or imported automatically from
Strava, and each gear item shows the total distance and time computed from the workouts
it is linked to.

Code: `models/gear.go`, `database/gear.go`, `controllers/gear.go`; Strava import lives
in `controllers/strava.go`.

## Data model

A `Gear` row (`models/gear.go`, table `gear`) is per-user equipment:

| Field | Purpose |
|---|---|
| `Name`, `Type`, `Brand`, `Model`, `Nickname` | Identity. `Type` is one of `shoe` / `bike` / `other`. |
| `Retired` | Hidden-by-default flag for gear no longer in use (still kept for history). |
| `IsPrimary` | The default gear **of its type**: a user has at most one primary shoe, one primary bike and one primary "other". Promoting one demotes the other primary of the same type. See [Primary gear](#primary-gear). |
| `StravaGearID` | The Strava equipment id (e.g. `g12345` shoe / `b12345` bike) when imported from Strava; **null** for manually created gear. |
| `Enabled` | App-level soft delete (deleting gear sets this false). |

Gear links to workouts through **`Operation.GearID`** (`*uuid.UUID`). One gear per
operation, mirroring Strava's per-activity `gear_id`.

> **Usage is not stored.** A gear's total distance and time are always computed by summing
> the `OperationSet.Distance` (km) and `OperationSet.Time` (seconds, the same source as the
> `/exercises` feed's duration) of the operations linked to it (`GetGearUsageTotalsForUser`,
> returning a `models.GearUsage` per gear) — one source of truth that works for manual gear
> too. It deliberately does **not** mirror Strava's lifetime total, so pre-Treningheten
> mileage is not included.
>
> Time matters for gear that wears without covering ground: court shoes for padel log hours
> and next to no distance. The gear card leads with **distance** once a gear has at least 1 km,
> and with **time** below that, showing the other figure underneath (`gearUsageHTML` in
> `web/js/gear-shared.js`). The builder's gear dropdown lists both.

## Read shape

`GearObject` (`ConvertGearToGearObject`) is the enriched read form: the gear identity
plus the computed `Distance` and `DurationSeconds`. `BuildGearObjectsForUser` assembles a
user's full gear list in two queries (the gear rows + one grouped usage roll-up). Operations
also flatten their gear into `OperationObject.Gear` — but **identity only** (usage left at
zero), to avoid a roll-up query per operation in list views.

## Selection — per operation, with a session-level convenience

Gear is **stored on the operation** (so a combined session that mixes activities can
hold different gear per activity, matching Strava). The builder edits it **per
operation**: each **gear-carrying** activity card has its own gear selector, which writes
through the normal operation update — `PUT /api/auth/operations/:operation_id` with
`{ "gear_id": "<uuid>" | "" }` (empty clears it, `APIUpdateOperation` →
`resolveGearIDForUser`).

**Which activities carry gear:** distance (`moving`: shoes, a bike) and time-based (`timing`:
court shoes for padel, tennis) — `operationTakesGear` in `controllers/gear.go`, mirrored in
`web/js/exercise.js`. Strength work (`lifting`) shows no selector. The read view shows the gear
on both the cardio and the time card. Time-based activities were added because the Strava
import attaches whatever gear an activity carries regardless of type, so a padel session's
shoes used to be stored but invisible and uneditable.

The card's selector shows the **stored** gear only. It never shows an unsaved suggestion, and
`updateOperation` sends `gear_id` only when the user changed the selector. Other edits leave gear
to the server, which fills in the primary (below).

For a session with **2+ gear-carrying activities**, a session-level "Set gear for all" control
assigns one gear to all of them at once: `PUT /api/auth/exercises/:exercise_id/gear` with
`{ "gear_id": "<uuid>" | null }` (`APISetGearForExercise`, which skips strength operations).
It is a convenience over the per-operation path, not the only way in.

## Primary gear

Primary gear is **per type**: one primary shoe, one primary bike, one primary "other". The
rules live in the write helpers in `database/gear.go`, so the API and the Strava import both
follow them:

- **The first gear of a type becomes its primary** (`CreateGearWithPrimary`). This applies to
  manual gear and to gear the Strava import creates. A user's first shoe and first bike are
  both primary. A second shoe isn't, unless Strava marks it primary.
- **Promoting gear demotes the other primary of its type** (`SaveGearWithPrimary`, one
  transaction). Changing a primary gear's type also demotes the primary of the new type.
- **Retired gear is never primary.** Retiring clears the flag. A request that sets both
  `retired` and `is_primary` to true is a 400, and so is promoting gear that is already retired.
- **Un-marking is honoured.** Saving never promotes, so a type can be left without a primary.

### Activity types carry a gear type

Which primary an activity gets comes from its activity type: **`Action.GearType`** (`shoe`,
`bike`, `other`, or `""` for none).

- **Seeded and existing actions** take it from their Strava sport type
  (`models.ActionGearTypeForStravaName`):
  - **bike:** Ride, VirtualRide, MountainBikeRide, GravelRide, EBikeRide,
    EMountainBikeRide, Velomobile, Handcycle
  - **shoe:** Run, TrailRun, VirtualRun, Walk, Hike
  - `SeedActions` applies the map on every boot. The one-time `backfillActionGearTypes` fills
    the column for actions that are still empty.
- **Unlisted sports get none.** Padel, swimming and the rest have no gear type, so a padel card
  never quietly gets running shoes.
- **New activity types** get a gear type when they are created: the "Done in" field of the add
  activity type dialog, `gear_type` on `POST /actions`. There is no endpoint for editing an
  existing action yet, so it can't be changed afterwards.

### Auto-assign

`APIUpdateOperation` fills in the primary gear (`gearAutoAssignApplies`) when **all** of these
hold:

- the request omits `gear_id`;
- the activity carries gear (`moving` or `timing`) and has none;
- its action has a gear type, and the user has an active primary of that type;
- the update is a **transition**: the action changed, or the activity just became
  gear-carrying (lifting → moving/timing).

The transition rule is what keeps an explicit clear cleared. After "No gear" is picked, later
edits of the same activity don't refill it, until a different activity type is picked. Gear that
is already set is never swapped. Imports don't auto-assign: a Strava activity without a
`gear_id` keeps whatever gear it has, and Hevy imports strength work.

In the builder this means: add an activity, pick "Run", and your primary shoe is saved on it
right away. Pick "Bicycling", and your primary bike is saved.

## Where gear is managed

The **`/gear` page** owns gear management. It groups gear by type (Shoes / Bikes / Other), with
each type's primary first, and folds retired gear into a collapsed "Retired" section. It is
where gear is renamed, retyped, promoted, retired and deleted. Its entry points are the account
page, `/exercises` and the day page's links.

The day page's **gear modal** (the "Manage gear" button and the sliders icons next to the gear
selectors) is a **quick pick**, not a second editor. It shows:

- the active gear by type, read-only, with usage and the primary marked (`gearQuickListHTML`
  in `web/js/gear-shared.js`);
- a short add form (name and type, `gearQuickAddHTML`), so a new pair of shoes can be added
  mid-workout;
- a link to `/gear` for everything else.

It used to show the whole `/gear` list and form in a full-screen dialog, so there were two
places to do the same thing.

## Endpoints

All under `/api/auth` (`middlewares.Auth(false)`):

| Method | Path | Handler | Use |
|---|---|---|---|
| GET | `/gear` | `APIGetGearForUser` | List the user's gear with computed distance and time. |
| POST | `/gear` | `APICreateGear` | Create manual gear (name required; type defaults to `shoe`). The first active gear of its type becomes primary. |
| PUT | `/gear/:gear_id` | `APIUpdateGear` | Update gear. Partial — omitted fields are untouched. Applies the [primary rules](#primary-gear). |
| DELETE | `/gear/:gear_id` | `APIDeleteGear` | Soft-delete gear (`Enabled = false`). |
| PUT | `/exercises/:exercise_id/gear` | `APISetGearForExercise` | Assign/clear gear on all of a session's gear-carrying operations (strength work is skipped). |

**Strava-sourced gear is identity-read-only:** `APIUpdateGear` rejects edits to
`Name`/`Type`/`Brand`/`Model` when `StravaGearID` is set (Strava owns those), but still
allows `Nickname`, `Retired`, and `IsPrimary`.

## Strava import

During a sync, `StravaSyncOperationForActivity` maps the activity's `gear_id` onto a
local gear row via `resolveStravaGearForUser`:

1. If the activity has **no** `gear_id`, the operation's existing gear is **left
   unchanged** (so a user-set gear on a non-gear Strava activity is preserved).
2. Otherwise it finds the user's gear by `StravaGearID`, or **creates** it the first
   time — fetching the equipment detail once via `StravaGetGear` (`GET /gear/{id}`) to
   resolve name/brand/model. The id prefix sets the type (`b…` → bike, `g…` → shoe). A
   failed detail fetch is non-fatal: the gear is imported with the id as its name.
   New gear is created through `CreateGearWithPrimary`: it becomes its type's primary when
   Strava marks it primary, or when it is the user's first gear of that type. Retired gear
   never is.
3. `Operation.GearID` is set to the resolved gear.

Strava is the source of truth for the gear *on its own activities*: a re-sync re-links
the operation to whatever gear Strava reports. Imported gear is **kept until deleted in
Treningheten** — we never auto-remove a local gear row because Strava retired or deleted
it (a Strava `retired` flag is mirrored onto the row as information only).

## Related

- [strava.md](strava.md) — the sync pipeline that imports gear.
- [data-conventions.md](data-conventions.md) — the `Convert*Object` read layer and the
  durations/units conventions.
