# MCP Server

Treningheten exposes a [Model Context Protocol](https://modelcontextprotocol.io)
server so LLM clients (Claude Desktop, etc.) can read a user's training data and,
for example, give feedback on their latest run. This is Phase 3 of the auth work
(Phase 1: OAuth 2.0 — see [oauth.md](oauth.md); Phase 2: PATs — see [pat.md](pat.md)).

## Design decisions

| Decision | Choice | Rationale |
|---|---|---|
| SDK | Official `github.com/modelcontextprotocol/go-sdk` (v1.6.x) | Spec-correct protocol handling, schema inference, Streamable HTTP handler. |
| Transport | Streamable HTTP at `POST/GET /mcp` | Remote transport that reuses the OAuth bearer auth already built. |
| Auth | OAuth access token **or** Personal Access Token (bearer) | A user can do the browser OAuth flow or paste a `trh_pat_…` token into their client. |
| v1 tools | Read-only | Serves the "summarise / give feedback" use case; a read-only token suffices. |
| Per-tool scope | Checked in the MCP layer, not by HTTP method | Every MCP call is a `POST`, so the method-based read/write rule can't apply; the endpoint requires the read scope and bypasses the generic GET-only check. |
| User scoping | Tools act only on the authenticated user's data | The principal is resolved from the token per request. |

## Endpoint & auth flow

- **Endpoint:** `/mcp` (handled by `controllers.MCPHandler`).
- **Toggle:** the server can be disabled with the `mcp_enabled` config boolean
  (default **on**; existing installs missing the field default to on). When disabled
  the endpoint returns `404`. Its state is shown on the admin panel's server-info card.
- An unauthenticated request gets `401` with
  `WWW-Authenticate: Bearer … resource_metadata="…/.well-known/oauth-protected-resource"`,
  which lets an MCP client **discover** the authorization server and run the
  authorization-code + PKCE flow (with dynamic client registration) built in Phase 1.
Dynamic client registration is only available while MCP is enabled, and dynamically
registered clients never receive the `admin` scope (see [oauth.md](oauth.md)).
- The gin wrapper authenticates the bearer (token or PAT), requires the `api`/`api:read`
  scope, and passes the principal to the per-request MCP server via the request context.

## Tools (v1, read-only)

| Tool | Arguments | Returns |
|---|---|---|
| `whoami` | — | Profile: name, email, admin, member-since |
| `list_weights` | `limit?` | Body-weight entries, newest first |
| `get_latest_weight` | — | Most recent weight entry |
| `list_workouts` | `action?`, `tag?`, `query?`, `from?`, `to?`, `has_distance?`, `sort?`, `order?`, `limit?`, `offset?` | **Search** the user's workouts → a slim, ranked list of **sessions**. Each result carries id, date, `source`, `note`, metrics summed across the session (distance, duration, `moving_seconds`, reps, `top_weight`, `set_count`), `has_streams`, `counts_toward_goal`, `private`, `activity_count`, and the `activities` it was made of (each with its own id, `tags` and the per-activity metrics + stream scalars). `tag` keeps workouts with an activity carrying it (with `action`, on the same activity). Response includes `total` and `has_more`, both counted in workouts. See below |
| `get_activity` | `activity_id`, `include?` | The **rich** flat detail of one activity by id (per-set distance/time/moving-time/reps/weight, `tags`, `description`, `has_soundtrack`, `counts_toward_goal`, `private`) — drill in with an id from a workout's `activities`. Pass `include` (any of `segments`, `zones`, `elevation`, `route`, `profile`, `analysis`) to attach the processed stream blocks under `stream_summary` without pulling the raw series, and `efforts` for the activity's `best_efforts` (fastest 1 km, 5 km, … inside it, each flagged `is_personal_record`). See below |
| `get_activity_streams` | `activity_id`, `from_seconds?`, `to_seconds?`, `resolution?`, `max_points?` | Processed Strava sensor data for one activity: a summary header, per-distance **segments**, a GPS **route** overview, **HR zones**, an **analysis** block (decoupling, split-halves, pace consistency, breaks, HR-by-gradient), and a downsampled time-series. See below |
| `get_activity_soundtrack` | `activity_id` | Listening history (music/podcast/audiobook) matched to one workout, fetched on demand. Takes **either** a workout id or any of its activity ids. See below |
| `get_statistics` | `period?` | Per-window totals (`workouts`, `activities`, km distance, seconds time) over three **rolling** windows: trailing ~1 month, trailing 12 months, all-time. Plus **personal** day/week streaks (current + best). With `period` (`4w`, `12w`, `year`, `all`) also the `/statistics` **overview**: totals against the previous period, weekly (monthly for `all`) buckets, the activity mix and records set in the period. See below |
| `get_personal_records` | `action?`, `key?`, `from?`, `to?`, `tag?` | Personal records per activity type: best efforts (fastest 1 km … marathon on foot, 10–100 km on a bike), longest distance/duration, most climbing, and for strength heaviest set, estimated one-rep max, most reps, most volume. Each with `set_at`, `activity_id`, what it beat and how often it improved; `key` (with `action`) adds the `history`. `from`/`to` give the **bests inside a period** instead (this year's fastest 5 km), each flagged `all_time_record` or carrying the `all_time_best` to compare with. `tag` limits everything to activities carrying it (the fastest treadmill 5 km). See below |
| `get_activity_type_statistics` | `action`, `from?`, `to?`, `tag?` | One activity type over a range (default the last 365 days), optionally only its activities carrying `tag`: totals per unit, averages, the range's bests, sensor averages and a **trend** with one point per activity (pace/speed, heart rate, top set, one-rep max). See below |
| `list_seasons` | `active_only?` | The seasons the user has joined, newest first, with the user's weekly goal / competing / sickleave-left and, in a season with saved workouts, the saved-workouts fields; `active_only` limits to ongoing seasons |
| `get_season` | `season_id` | One season + the user's personal goal data (`joined=false` with no goal fields if not joined) |
| `list_achievements` | — | The achievement catalog with the user's earned state (earned, times, last); hidden achievements read `"Hidden"` until earned |
| `get_achievement` | `achievement_id` | One achievement with the user's earned state |
| `list_achievement_delegations` | `limit?`, `offset?`, `achievement_id?` | The user's achievement awards (newest first), paginated, optionally filtered to one achievement; response includes `total` |
| `get_achievement_delegation` | `delegation_id` | One of the user's awards (ownership-checked) |

### Tool naming convention (and why it differs from the rest of the codebase)

The MCP tool surface deliberately uses a **different vocabulary** from the Go code and the web
frontend, and the divergence is intentional — don't "fix" it by aligning the names:

| Layer | Nouns for a logged thing | Examples |
|---|---|---|
| **MCP tools + args + DTOs** | **workout** (a session) containing **activities** | `list_workouts`, `MCPWorkoutSummary`; `get_activity`, `get_activity_streams`, `get_activity_soundtrack`, `activity_id`, `MCPActivity`, `MCPActivitySummary` |
| **Go domain model / DB** | **exercise / operation** | `ExerciseDay → Exercise → Operation → OperationSet` |
| **Web frontend + routes** | **exercise** | `/exercises`, `/exercises/:id`, `web/js/exercises.js` |

Rationale:

- **MCP tools speak to an LLM, not to our schema.** The two MCP nouns map exactly onto the two
  grains that actually exist: a **workout** is one `Exercise` (a training session) and an
  **activity** is one `Operation` within it (one exercise type — a run, a bench press). Both
  words are accurate to a caller, and the pair is what makes the counts unambiguous: "how many
  workouts" and "my longest run" are different questions at different grains.
- **This used to be one noun, `activity`, and that was a bug.** While the search returned
  operations, "workout" would have been inaccurate — which is why the surface was consolidated on
  `activity`. But it also meant a session with **no** operations was unreachable, and the app's
  most common way to log training (the front page's "+") creates exactly that. Once the search
  moved to the session grain the noun became accurate, so `list_activities` → **`list_workouts`**.
  The drill-down tools stayed on `activity`: they genuinely address an operation.
- **The frontend follows the route and the domain** (`/exercises`, `Exercise`), which predate the
  MCP server; renaming pages would be a much larger, user-visible change for no gain.
- **The MCP-internal Go identifiers say `Workout`** (`MCPWorkoutStreams`, `assembleWorkoutStreams`,
  the `mcpWorkout*Args` structs) even where the tool says `activity`. These are implementation
  names, not the contract. Treat the **tool name** as the source of truth.

Practical upshot: when you touch this area, name a new **tool/arg/DTO** for whichever grain it
actually addresses — `workout` for a session, `activity` for an operation; leave existing
**domain/model** code on `Exercise`/`Operation`; and don't expect the three layers to match.

Each workout carries a stable `id` (the session id), which `get_activity_soundtrack` accepts; each activity inside it carries its own stable `id` (the operation id) used to address `get_activity` / `get_activity_streams` / `get_activity_soundtrack`, and a `has_streams` flag so the model knows whether stream detail is available before asking for it. It also reports a `source` (`strava` / `hevy` / `manual`) so the model knows the activity's provenance — Strava (set id present), Hevy (parent exercise has a Hevy workout id), or hand-logged — and `counts_toward_goal`, the session-level flag telling whether the session tallies toward the user's weekly goal or is logged-but-excluded, and `private`, whether the session is hidden from the other users' feeds. MCP is scoped to the owner, so private sessions are always returned, flagged. The richer per-set breakdown, `tags`, `description` and `has_soundtrack` live on `get_activity` (the detail shape). Because each activity is one operation, its `description`/`tags` belong unambiguously to that activity's `action`, even when an exercise day spans multiple action types.

### Finding workouts (`list_workouts`)

`list_workouts` is a **search over the same query-time aggregation that backs the `/exercises`
timeline** (`database.GetSessionFeedForUser`; see [exercises.md](exercises.md)) — the filtering,
sorting and pagination run in the database, so the model finds relevant training without the
server walking and converting the whole exercise-day tree. It shares the filter type
(`models.ActivityFeedFilter`), the aggregation and the session grain with the web feed, so the
two searches cannot disagree about what a match is.

**Why the session grain matters here.** The search returns one result per `Exercise`, with its
`Operation`s nested in `activities`. A workout logged with **no** activities is normal — the
front page's "+" button creates exactly that, and it is the most common way users log — so
`activity_count: 0` is data, not an error; the tool description says so explicitly, because an
LLM shown an empty array will otherwise assume something failed. Rooting the search in the
session also makes `total`, `limit` and `offset` count workouts, so "how many times did I train
in March" is answerable directly from `total` instead of by counting exercise rows.

**Filters select workouts.** A workout matches when any of its activities matches (the filters
are `EXISTS` subqueries, see [exercises.md](exercises.md)), and the result still reports the
whole session's totals and lists **all** of its activities — filtering by `Run` on a run+lift
session returns the whole session, not the run alone.

- **`action`** — case-insensitive substring on the exercise type name (e.g. `Run`). LLMs have
  names, not action ids, so this maps to `ActivityFeedFilter.ActionName` (a name filter the web
  feed itself doesn't set — it uses a dropdown of `action_id`s).
- **`query`** — free-text over the activity/session/day notes **and** the type name.
- **`from` / `to`** — date range; each accepts `YYYY-MM-DD` or an RFC3339 timestamp.
- **`has_distance`** — only activities that recorded a distance.
- **`sort`** (`date` | `distance` | `duration` | `weight` | `reps`) + **`order`** (`asc` | `desc`).
- **`limit`** (default 20, capped at 100) / **`offset`** for pagination; the response reports
  `total` and `has_more`.

Results are **slim, aggregated summaries** (per-set distance/time/reps SUMmed, heaviest weight as
`top_weight`), mirroring the web's deliberate two-shape split: the list stays lean, and per-set
detail, `tags`, `description` and soundtrack are fetched by drilling into one result with
`get_activity`. A bad `sort`, `order` or date is a client error.

Each row also carries **stream scalars** — `avg_heartrate_bpm`, `max_heartrate_bpm`,
`avg_cadence_rpm` (in `cadence_unit`, doubled to steps per minute for foot sports like the
summary), `temperature_c`, `elevation_gain_m` and `avg_watts` (zero samples included, as on
the read view) — plus `moving_seconds` (summed active
time) and a derived `avg_pace_min_km`. These let the model triage a list (spot the hot runs, the
hard efforts, the climbs) without a second call per row. The scalars come from **precomputed
rollup columns on the `Operation`** (`models.ComputeStreamRollup`, written on Strava sync and
by the versioned stream backfill `backfillStreamDerivedData`), so the list still never loads or parses a
stream blob — it only reads columns. They are absent for activities without a stream (strength,
manual). `avg_pace_min_km` is computed from `moving_seconds` when present (else elapsed duration)
and only for distance activities.

### Summary-first drill-in (`get_activity` include)

`get_activity` stays flat and cheap by default. For a stream-backed activity, pass **`include`**
(any of `segments`, `zones`, `elevation`, `route`, `profile`, `analysis`) to attach the matching
processed blocks under `stream_summary` — the same shapes `get_activity_streams` returns, but
**without the raw time-series**. This is the way to read per-km splits, HR zones and the derived
`analysis` metrics without pulling thousands of samples; the header stats always ride along. The
raw series stays behind `get_activity_streams` for full-resolution inspection. Unknown tokens are
ignored; an empty/omitted `include` attaches nothing.

**Discoverability — the `analysis_hint`.** Opt-in only helps if the caller opts in, and in practice
an LLM makes the minimal call first (`get_activity` with no `include`) and never learns the analysis
layer exists. So when a **stream-backed** activity is fetched **without** `include`, the flat
response carries an **`analysis_hint`** string naming exactly what to re-request
(`include:["segments","zones","analysis"]`) and what each block gives — an in-band nudge at the
moment of need, not buried in the tool description. The hint is omitted once `include` is supplied
(or when the activity has no streams). The `has_streams` flag on `get_activity` and on
`list_workouts` (per workout and per nested activity) likewise points at the cheap `include` path first, with `get_activity_streams`
framed as the raw-series fallback. Deliberately kept opt-in (not defaulted on): a drill-in stays
predictable and lean unless the caller asks for depth — the hint closes the discoverability gap
without inflating every call.

**Hevy custom exercises** have no global `Action` (they're private to the user), so their name is stored on the operation's note. The flattener mirrors the frontend's title fallback: when an operation has no `Action`, its note is promoted to `action` (and the real per-exercise note lives in `description`), rather than reporting `action: "Unknown"`.

Durations are exposed in **seconds** for LLM friendliness (`*_seconds` keys). The model
fields are already `models.Seconds`, so the flattener copies them as they are; see
[data-conventions](data-conventions.md#durations-carry-their-unit-in-their-type).

### Data assembly

`get_activity` converts through the **enriched `*Object` layer**, not raw GORM models,
reusing the canonical action resolution, exercise-time fallback and Strava roll-up the rest
of the app relies on. `list_workouts` reads the `/exercises` session feed. The statistics tools
read the same flat rows `/statistics` uses (see below).

### Statistics and records (`get_statistics`, `get_personal_records`, `get_activity_type_statistics`)

All three are thin views over the `/statistics` computations (`controllers/mcp_statistics.go`
calling `statistics.go` and `records.go`; see [statistics.md](statistics.md)), so an MCP answer
and the page can't disagree:

- **What counts** is the page's rule: every logged workout, including ones excluded from the
  goal; hidden duplicates and deleted workouts are left out. `get_statistics` used to walk the
  whole enriched day tree; it now reads `GetStatisticsSessionRows` / `GetStatisticsActivityRows`,
  which is also far cheaper.
- **Workouts vs activities.** Each window reports both: `workouts` is the unit the app counts
  (a "+" workout with no activities included), `activities` the older count of activity rows.
  Distance stays normalised to km in the windows (`models.DistanceToKm`); the overview and the type
  statistics keep distances **per unit**.
- **`period`** adds the Overview tab (`buildStatisticsOverview`) as `MCPOverview`.
- **Activity types are named in plain text.** `action` takes a name in any case, a fragment
  matching exactly one type, or an id, among the types the user has logged
  (`resolveMCPActivityType`); an ambiguous or unknown name errors with the candidates, so the
  model can retry.
- **Every record, best and trend point carries an `activity_id`** for `get_activity`.
- **Pace and speed are computed server-side** (`pace_min_km`, `speed_kmh`) on best efforts and
  trend points; models are unreliable at that arithmetic. Best efforts read as pace for foot
  sports and speed for rides.
- **The trend** holds at most `mcpTrendLimit` (400) points, the newest, with `trend_truncated`.
- **Ids are strings** in every MCP DTO: `uuid.UUID` is a byte array to the output-schema
  generator, which is why the overview has its own `MCPOverview` rather than reusing
  `models.StatisticsOverview`.

### Activity streams (`get_activity_streams`)

Strava-imported activities carry second-by-second sensor streams (`time`, `latlng`,
`altitude`, `heartrate`, `cadence`, `watts`, `temp`, `velocity_smooth`), stored
locally on `OperationSet.StravaStreams` — so no Strava API call happens at read time.
These exist **only** for GPS/sensor activities; strength and manual logs have none.

Raw streams are too large and too low-level to hand an LLM directly (a long ride is
thousands of points across ~8 channels, easily tens of thousands of tokens), so the
tool processes them into:

1. **A whole-workout summary** (the shared `StreamSummary`, see below) — the header
   stats `heartrate_bpm`/`cadence_rpm`/`temperature_c` (avg/min/max), `speed` (avg &
   max km/h + avg pace min/km), `elevation` (gain / **loss** / min / max m, plus
   `biggest_climb`: the largest sustained ascent with its gain, distance and average
   grade), `power` (avg/max W, integrated work kJ, and `normalized_w` — the fourth-power
   mean of the 30-second rolling average), plus `available` and `has_gps`. **Cadence is
   presented per sport** (`cadence_unit`): Strava records foot-sport cadence per leg, so for
   runs, walks and hikes (`Action.StravaName` `Run`/`TrailRun`/`VirtualRun`/`Walk`/`Hike`) the
   header stat, the per-split averages and the raw `series` are doubled into steps per minute
   (`spm`); everything else stays `rpm`. The field names keep `_rpm` for compatibility. The
   conversion is a read-time step (`applyCadenceUnit`, `controllers/cadence.go`) — stored
   streams and the `Operation.AvgCadence` rollup stay as recorded;
   **`segments`** (one per km or mile — distance, elapsed time, pace/speed, avg HR,
   elevation gain, avg cadence/power, and the raw-sample index range); a **`route`**
   overview (point count, GPS distance, start/end, bounding box, a down-sampled overview
   polyline); an **`elevation_profile`** (down-sampled altitude-over-distance points); and
   **`hr_zones`** (time and % in each zone, each with its `code` — `Z3`, `I-3` — and bpm
   bounds). `hr_zone_system` names the zone model applied (`percent_max`, `reserve` with
   `hr_rest_bpm`, or `olympiatoppen`) and `hr_max_basis` where the max came from — `sport_max`
   (the athlete's configured maximum for this activity's sport), `max` (their configured
   global maximum), `observed_max` (their all-time observed max), `age`
   (220 − age), or `observed` (the activity's own peak, when nothing is configured); and an **`analysis`**
   block of second-order coach metrics: `decoupling_pct` (aerobic decoupling — the drop in
   pace-to-HR efficiency from the first half to the second), `split_halves` (first vs second
   half time/distance/HR/pace), `pace_std_dev_seconds` (pacing consistency across the full
   splits, seconds per km) with `pace_variation_pct` (the same as a share of the mean pace, so
   it compares across easy and fast efforts), `breaks` (stops and walk breaks from sustained near-zero speed), and
   `hr_by_gradient` (time and avg HR bucketed by terrain grade). Each analysis field needs
   specific channels and is omitted when its inputs are absent. The summary always describes
   the entire workout.
2. **A `series`** — raw samples restricted to `[from_seconds, to_seconds]` and
   downsampled to fit `max_points`. Arrays are time-aligned to `t_seconds`; only
   recorded channels are populated. This raw view is **retained** alongside the
   processed summary — the summary is additive, not a replacement.

**Shared summary (`StreamSummary`).** The processed summary (everything except the
`series`) is computed by one pure function, `controllers.SummarizeStreams`
(`controllers/streams.go`), and reused verbatim by the `/exercises` detail page — the
`APIGetExerciseDay` handler attaches it to each Strava activity's `OperationObject`
(`stream_summary`), so the web card renders the same segments/route/elevation/HR-zones
without re-deriving stats in JS. Splits use the activity's `distance_unit` (km vs mile).
For non-distance activities (`timing`, `lifting`) both paths then apply
`scopeSummaryToActivityType` (`controllers/stream_scope.go`), which drops `speed`, `segments`
and the pace-based `analysis` fields (decoupling, split halves, pace variation, breaks) — on a
padel court those read as 36 min/km and "stops" covering the whole session. It only shapes the
computed summary; the stored raw streams and the `series` are untouched.
A **flat altitude channel** (every sample the same value) is likewise ignored by the summary
(`withoutFlatAltitude` in `controllers/streams.go`). Strava sends an all-zero altitude stream for
indoor activities without GPS (treadmill runs, padel), so there is no `elevation` block,
`elevation_profile`, biggest climb, HR-by-gradient view or per-split gain, and the detail page
draws no flat "0 m" chart. `available` still lists `altitude`, and the raw `series` keeps it.
**Distance calibration.** On an activity **without GPS** the distance behind every split, half,
pace and speed is the integral of `velocity_smooth`, which is the device's own per-second
estimate. When the total was corrected after recording, that estimate disagrees with the
recorded distance (`OperationSet.Distance`, in the operation's `distance_unit`). Examples: a
Garmin treadmill run calibrated from 8.8 to 10 km before saving, a distance edited on Strava or
in Treningheten, or a trainer wheel sensor with the wrong circumference. Left alone, a 10 km /
5:00 per km run would show splits that add up to 8.8 km at 5:40 per km.
`models.CalibratedStreams` therefore scales the speed channel by recorded ÷ stream distance
before anything is derived. The summary reports the factor as `distance_calibration`, and
the MCP `series` uses the same scaled speed. The web card's per-song speed (soundtrack)
multiplies by it too. Calibration applies only when:
- the activity has no `latlng` but has `velocity_smooth`
- a positive distance was recorded
- the two differ by more than 0.5% (smaller gaps are rounding)
- the ratio is within 0.5×–2× (outside that band a unit mix-up or a bad edit is more likely
  than a calibration, so the stream is used as recorded)

GPS activities are never calibrated: their haversine distance normally differs from Strava's
total by a percent or two, and the trace stays the reference. The stored stream is never
changed; calibration works on a copy at read time. Best efforts use the same calibration (see
[statistics.md](statistics.md#best-efforts)).
HR-zone anchoring is resolved from the user's settings by `resolveUserHR`, per activity, in
precedence order: the explicit **max heart rate for the activity's sport** (see
[exercises.md](exercises.md#per-sport-max-heart-rate)), then the explicit global **max heart
rate**, then the **all-time max observed** across the
user's activities (real data over a formula; maintained on Strava sync via
`database.BumpObservedMaxHeartrate` and seeded once by `backfillObservedMaxHeartrate`),
then the **age-based** estimate (220 − age), then this activity's own peak. The **zone
system** is the user's choice (see [exercises.md](exercises.md#heart-rate-zones)). Users set the
birth date, max (global and per sport) and resting heart rate and the zone system under **Training** on `/account`, saved through
`PUT /api/auth/users/:user_id/training-profile` (`APIUpdateTrainingProfile`, full replace — a null
clears a field; not password-gated). The password-gated account update no longer touches them.

**Stability over time.** The summary is recomputed on each read, so it matters which parts
can change. Everything derived from the recorded stream — header stats, **segments**,
**elevation** (incl. profile and biggest climb), **route** and the **analysis** metrics
(except HR-dependent ones, which follow the zone anchoring below) — is a pure function of the
immutable stored stream (and, without GPS, the recorded distance it is calibrated to), so it is
**identical whenever the activity is viewed**. Only the
**HR zones** depend on the athlete's settings, and even there the **age-based anchor is
frozen to the activity's own date** (not "now"): an old activity's age-based zones stay
historically accurate and don't drift as the athlete ages. The max (global and per sport)/observed/resting inputs
reflect the athlete's *current* values by design — e.g. a new all-time max re-anchors past
activities too, which is what makes an old easy run correctly read as low-effort rather
than maxed-out. Max and
resting HR are optional user settings on `/account` (the observed max is system-derived,
offered there as a one-click prefill suggestion). The MCP tool embeds the summary in
`MCPWorkoutStreams`.

**Default (no knobs):** the whole workout, auto-downsampled to ~2000 points, so a
single call is always context-safe. **Zoom:** to read a moment at full fidelity,
re-call with a narrow `from_seconds`/`to_seconds` window and `resolution=1`. The
response reports `sampled_every_seconds`, `returned_points` and
`total_points_in_window` so the model knows how much detail it actually got.
`max_points` is capped at 5000 to protect the context window.

Energy/elevation are integrated using the time deltas, so totals stay correct even
when the series is not 1 Hz. Durations follow the seconds-as-int convention (see
above).

### Activity soundtrack (`get_activity_soundtrack`)

The media integration (see [`docs/media.md`](media.md)) overlays a user's listening
history onto time-based sessions. The soundtrack is a **session-level** fact — matched
against one session window and keyed to the `Exercise`, not an `Operation` — so it is
exposed on demand rather than inlined into every activity:

- `get_activity` carries a `has_soundtrack` flag (true when any `MediaPlayback` row is
  matched to the session). Because it is session-level, every activity of the same session
  shares the same flag and the same tracks. (The slim `list_workouts` search omits it — drill
  into an activity with `get_activity` to see it.)
- `get_activity_soundtrack(activity_id)` accepts **either** a workout id or an activity id
  (`resolveSoundtrackExerciseID`) — an activity id only ever stands in for the session that owns
  it, and a workout logged without any activity has no activity id to pass while still being
  able to have a soundtrack, since the media reconcile cron covers manually logged sessions. It
  resolves the session and returns
  `has_soundtrack`, `retrieved_at` (last pull), and `tracks[]` in play order (earliest
  `started_at` first). Each track is `{type` (song/podcast/audiobook)`, title, artist,
  album, provider` (plex/spotify/audiobookshelf)`, started_at, ended_at, started_before,
  track_length_seconds}`. `started_before` marks an item that was already playing when the
  session began — its `started_at` is the session start, not the moment the play began, so
  the model shouldn't read it as the track's true start when correlating against streams.
  (The provider identity columns are deliberately **not** exposed: they exist for matching
  and de-duplication, and carry nothing an LLM can reason about.)

It **fails soft**, mirroring `get_activity_streams`: when media is disabled on the
server, no provider is connected, or nothing was matched, it returns
`has_soundtrack=false` with an explanatory `message` rather than an error. The absolute
`started_at`/`ended_at` timestamps let the model line a track up against
`get_activity_streams` to relate what was playing to the athlete's effort.

Reads honour the `media.enabled` config gate — when off, the operation-level presence
check short-circuits without a query and the tool reports the feature is disabled.

### Example use cases

> "Give me feedback on my newest run."

The client calls `list_workouts(action:"Run", limit:1)`, receives the workout and reads the
run out of its `activities` (with that activity's `id` and `has_streams`), then — if
`has_streams` is true — `get_activity_streams(id)` for HR/pace/elevation trends, and composes
feedback.

> "What was I listening to on my long run, and did the fast bits line up with the music?"

The model searches with `list_workouts` (sorting by `distance` to find the long run and
seeing `has_streams` true), calls `get_activity(id)` on the run activity, which confirms
`has_soundtrack`, then
`get_activity_soundtrack(id)` for the tracks and `get_activity_streams(id)` for the pace
series, and correlates the two on their shared absolute timestamps.

> "Did I fade on the final climb?"

After the overview call, the model spots the climb in the coarse series, then
re-calls `get_activity_streams(id, from_seconds=…, to_seconds=…, resolution=1)` to read
that segment's heart rate and speed at full resolution.

### Seasons, achievements & delegations (personal)

All of these are scoped to the authenticated user:

> Background on these mechanics lives in [seasons-and-goals.md](seasons-and-goals.md)
> and [streaks.md](streaks.md).

- **Seasons** are global, but the user participates through a **Goal**. `list_seasons`
  returns only the seasons the user has joined (their goals), each carrying the user's
  weekly target, competing flag and remaining sick-leave; `get_season` works for any
  season id but only fills the goal fields when the user has joined it (`joined`
  reflects this). v1 is deliberately lean — no within-season streak/standing (that
  needs the week-result computation in `season.go` and is a follow-up).
- **Saved workouts** ([flexible-workouts.md](flexible-workouts.md)): every season that has them
  carries `saved_workouts_rule` (one plain sentence). For a joined, ongoing one,
  `addSavedWorkoutsToMCPSeason` walks the season like the leaderboard and adds
  `saved_workouts` (held this week), `saved_workouts_use_by`, `using_saved_workouts_this_week`,
  `saved_workouts_used_this_week` (above 0 = this week counts as met) and
  `weeks_made_up_by_saved_workouts` (finished weeks met thanks to them), so a client never reads
  a made-up week as missed. This is the one place the season tools run the week walk.
- **Achievements** combine the catalog with the user's earned state. Hidden
  achievements keep their description as `"Hidden"` until the user earns them (mirrors
  the web's `ConvertAchievement…UserObject` behaviour). See
  [data-conventions.md](data-conventions.md) for the `Convert*Object` read layer.
- **Achievement delegations** are the individual awards. Because a user can accrue
  many, `list_achievement_delegations` is paginated (`limit`/`offset`) and filterable
  by `achievement_id`, and reports `total`. `get_achievement_delegation` is
  ownership-checked (`GetAchievementDelegationByIDAndUserID`) — another user's award id
  returns "not found".

## Connecting a client

Point an MCP client at `https://<your-host>/mcp`. Either:
- let it run the OAuth flow (it will discover the auth server from the 401), or
- configure it with a Personal Access Token (`Authorization: Bearer trh_pat_…`),
  created from the **Developer access tokens** section on the account page. A
  read-only PAT is enough.

## Key code locations

- `controllers/mcp.go` — server construction, tool registration, gin handler + auth.
- `controllers/mcp_data.go` — assembly of the operation-centric model into flat DTOs.
- `controllers/streams.go` — `SummarizeStreams`, the shared pure summarizer (header stats, segments, route, HR zones, and the `analysis` metrics via `computeAnalysis`) consumed by both the MCP tool and the `/exercises` detail page; `attachStreamSummaries` enriches an exercise day for the web card.
- `controllers/hr_zones.go` — the selectable zone systems (`hrZoneSystems`), `resolveUserHR` / `effectiveHRZoneSystem` / `sportMaxHeartrate` (the athlete's `hrAnchor`), `computeHRZones`, `GET /api/auth/hr-zone-systems` and `GET /api/auth/sport-heartrates`.
- `controllers/mcp_streams.go` — the MCP streams tool: `loadActivityStreamContext` gathers the streams + HR anchors (shared with `get_activity`), `assembleActivityStreamSummary` builds the summary, `filterStreamSummary` keeps only the `include`d blocks, and the streams tool adds the downsampled `series`.
- `controllers/mcp_engagement.go` — assembly of seasons, achievements and achievement delegations (all user-scoped).
- `controllers/mcp_statistics.go` — `get_statistics`, `get_personal_records`, `get_activity_type_statistics` and the `efforts` include, over the `/statistics` computations.
- `models/mcp.go` — MCP DTOs (`MCPProfile`, `MCPWeight`, `MCPActivity`, `MCPActivitySummary`, `MCPStatistics`, `MCPWorkoutStreams`, `MCPSeason`, `MCPAchievement`, `MCPAchievementDelegation`). `MCPActivity` optionally carries a filtered `StreamSummary`; `MCPWorkoutStreams` embeds the full shared `models.StreamSummary`.
- `models/stream_summary.go` — the shared `StreamSummary` (header stats, `StreamSegment`, `StreamRoute`, `StreamHRZone`, `StreamAnalysis`) used by both the MCP tool and `OperationObject`; plus `ComputeStreamRollup` (the `Operation` list scalars) alongside `ObservedMaxHeartrate`.
- `middlewares/auth.go` — `Authenticate` (shared token/PAT validation) + `BearerChallenge`.
- `main.go` — `router.Any("/mcp", controllers.MCPHandler())`.

## Known limitations / next steps

- Read-only only; write tools (`log_exercise`, `add_weight`) are a follow-up and
  would require the `api:write` scope and per-tool write checks.
- `get_statistics`' rolling windows normalise distance to one km total (kept for
  compatibility); the `period` overview and `get_activity_type_statistics` report it per unit.
- `get_statistics` reports **personal** streaks only, not *season* (weekly-goal) streaks. The
  personal-streak rule is shared with the web endpoints (`computePersonalStreaksFromDates` in
  `controllers/streaks.go`), so they cannot drift. This week's progress against each season's
  goal (the day page's week endpoint, `buildExerciseDayWeek`) would be the natural `get_week`
  tool.
- Seasons, achievements and achievement-delegation tools are read-only and personal.
  Within-season **standing/streak** and the **leaderboard** are not exposed yet (they
  need `season.go`'s week-result computation); season write/join actions are out of
  scope too.
- Granular per-resource scopes are still not implemented (coarse read/write/admin).
