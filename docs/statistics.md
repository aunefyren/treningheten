# Statistics (`/statistics`)

The page for a user's own training, in five tabs: **Overview**, **Records**, **Activity
types**, **Seasons** and **Body**. Every number is computed server-side; `web/js/statistics.js`
only lays them out. The tab and what is chosen in it live in the URL, so a view can be
reloaded or linked: `?tab=types&action=<id>`, `?tab=seasons&season=<id>`, and the Records
filters `?tab=records&category=strength&muscle=legs&q=squat`. Only the open tab's choices are
kept; each tab loads its data the first time it opens.

**Categories and muscle groups.** Both the Records filters and the Activity types dropdown sort
types by the action's `category` (Cardio, Strength, Sport, Mobility, General; none counts as
General) and split strength by **muscle group**, read from the action's `body_part` (Hevy's
primary muscle group, or a curated seed's word) and folded into a few groups in
`statistics.js` (`muscleGroups`):

| Group | `body_part` values |
|---|---|
| Chest | chest |
| Back | back, lats, upper_back, lower_back, traps |
| Shoulders | shoulders, neck |
| Arms | arms, biceps, triceps, forearms |
| Legs | legs, quadriceps, hamstrings, calves, glutes, abductors, adductors |
| Core | core, abdominals |
| Full body | full_body, full body |
| Other | anything else, or empty |

## What counts

Statistics and records read **every logged workout**: an enabled day, an enabled and
switched-on workout, enabled activities and sets. Two things follow from that:

- **Counting toward the goal doesn't matter here.** That setting is about the weekly goal; an
  imported walk you excluded from the goal is still a walk you did. The one exception is the
  **personal streaks**, which keep their own rule (only goal-counting workouts, see
  [streaks.md](streaks.md)). **Wrapped differs on purpose**: it tells the year from the
  goal-counting workouts and sums the rest up on the side, because it is the story you share,
  not the full record ([wrapped.md](wrapped.md#what-counts)).
- **Hidden duplicates and deleted workouts are left out**, because both have
  `exercises.enabled = false` (see [activity-dedup.md](activity-dedup.md)).
- **Private workouts are included.** The page is only ever the owner's.

Distances and weights are reported **per unit** (`[]UnitAmount`) and never summed across units
(see [data-conventions.md](data-conventions.md)). Where a best has to be picked across units it
is compared in metres or kilograms (`distanceMeters`, `weightKg`) and shown in the unit it was
logged in.

The queries are in `database/statistics.go` (`GetStatisticsSessionRows`,
`GetStatisticsActivityRows`, `GetStatisticsSetRows`, `GetActionTracksForUser`), one flat row per
workout, activity or set, so the controllers never walk GORM trees or parse streams. The same
rows feed the year in review ([wrapped.md](wrapped.md)).

## Overview

`GET /api/auth/statistics/overview?period=4w|12w|year|all` → `APIGetStatisticsOverview`
(`controllers/statistics.go`, `buildStatisticsOverview`).

| Period | Range | Compared with | Buckets |
|---|---|---|---|
| `4w` (default) | this week and the 3 before | the 4 weeks before that | weeks |
| `12w` | this week and the 11 before | the 12 weeks before that | weeks |
| `year` | 1 January to today | the same span last year | weeks |
| `all` | the month of the first workout to today | nothing | months |

Weeks run Monday–Sunday in the server zone. The response holds the period's **totals**
(workouts, active time, active days, distance per unit) and the previous period's, a bucket per
week or month (empty ones included, so the chart has no gaps), the **activity mix** (activities
and time per type, most time first), the all-time **personal streaks** and up to six **records
set in the period** (the page's **All records** button next to them opens the Records tab, and
is hidden for `all`, where they are the same records). A workout with no activities (the front page's "+") counts as a workout.

## Personal records

`GET /api/auth/records[?action_id=][&start=][&end=][&tag=]` → `APIGetPersonalRecords`, and
`GET /api/auth/records/history?action_id=&key=[&tag=]` → `APIGetPersonalRecordHistory`
(`controllers/records.go`). A `tag` limits every candidate, the all-time comparison included,
to activities carrying it: the fastest **treadmill** 5 km. An unknown tag is a `400`.

Records are computed on read. Each one is a series of candidates (one per activity or set);
`recordProgression` sorts them by date and keeps each one that beat everything before it. The
last entry is the record, the one before it is what it beat (`previous`), and the length is how
often it improved. A record set in the last 30 days is `fresh`. A tie doesn't count as an
improvement. Groups are ordered by how often the type was logged.

**Bests in a period.** With `start` and/or `end` (inclusive days), each record is the best
*inside* the period, from the same candidates filtered by date (so its `previous` and
improvements are within the period too). `all_time_record` says whether it is also the best
ever; when it isn't, `all_time_best` carries that record to compare with. Types with nothing in
the period are left out. Without a range every record is the all-time one
(`all_time_record: true`). This is how "my fastest 5 km this year" works without changing what
a record means; the history endpoint stays all-time.

| Key | Applies to | Value | Compared as |
|---|---|---|---|
| `effort_<metres>` | foot sports and rides with a stream | fastest time over the distance | seconds, lower is better |
| `longest_distance` | `moving` activities | the activity's distance | metres |
| `longest_duration` | `moving` and `timing` activities | summed set times, else the activity's duration | seconds |
| `most_elevation` | activities with an elevation rollup | elevation gain | metres |
| `heaviest_set` | `lifting` sets with a weight | the set's weight (with its reps) | kilograms, more reps break a tie |
| `estimated_one_rep_max` | `lifting` sets of 1–10 reps | Epley: weight × (1 + reps/30), a single rep is the weight itself | kilograms |
| `most_reps` | `lifting` sets | reps in one set | reps |
| `most_volume` | `lifting` activities | weight × reps over every set | kilograms |

Epley drifts badly above 10 reps, so those sets don't feed the one-rep max. Each record carries
the activity type's Strava sport (`sport`) so the page can show a best effort as pace (foot
sports) or speed.

**The Records tab** ([#50](https://github.com/aunefyren/treningheten/issues/50)). Someone who
lifts has dozens of strength types, each with up to four records, which used to be a wall of
panels that buried the runs. So:

- Every type that is **not** a lifting type keeps its panel of record tiles, most logged first.
- Every **lifting type** (category strength, and all its records are lifting records:
  heaviest set, estimated 1RM, most reps, most volume) is a row in **one Strength table**
  below them: the name (a button into Activity types) over its muscle group and how often it
  was logged, then one column per record. Each value is a button into that record's history,
  like a tile; a row with a record under 30 days old is tagged New once, by its name. A strength type with another kind of
  record (a plank's longest hold) keeps its tiles.
- Above them, with two or more types: **category segments** (All plus the categories the user
  has records in), a **search** on the name (English or Norwegian), and under Strength the
  **muscle-group segments**. Filtering is client-side over the one `/records` response; the
  endpoint takes no filters. A filter that matches nothing says so and offers "Show all
  records".

### Best efforts

A best effort is the fastest stretch of an activity over a fixed distance — the 5 km inside a
12 km run — found by a sliding window over the stream (`models.ComputeBestEfforts`,
`models/best_effort.go`). Distances depend on the sport (`BestEffortTargets`):

| Sports (`Action.StravaName`) | Distances |
|---|---|
| Run, TrailRun, VirtualRun, Walk, Hike | 1 km, 1 mile, 5 km, 10 km, half marathon, marathon |
| Ride, VirtualRide, EBikeRide, GravelRide, MountainBikeRide | 10, 20, 40 and 100 km |

- **Distance** is the same cumulative distance the splits use (`models.CumulativeDistanceMeters`:
  haversine over GPS, else integrated `velocity_smooth`), so a treadmill run with a speed stream
  gets best efforts too. Without GPS that stream is first **calibrated to the recorded
  distance** (`models.CalibratedStreams`, see
  [mcp.md](mcp.md#activity-streams-get_activity_streams)), so a treadmill run corrected from
  8.8 to 10 km gets the 5 km effort of a 10 km run.
- **Time is the recorded clock.** A pause inside the window counts, as on a stopwatch.
- **The window covers exactly the distance**: its start is interpolated between samples.
- **GPS jumps are removed first.** A step between two samples faster than 1.5× the sport's cap
  adds no distance, and a whole window faster than the cap (30 km/h on foot, 100 km/h on a bike)
  is skipped. Without the first rule a 900 m jump could sit inside a longer window whose average
  still looked believable.
- We compute them ourselves rather than read Strava's `best_efforts`: Strava only offers them
  for runs, and only from the detailed-activity call.

Best efforts are **stored** (`models.BestEffort`, one row per activity and distance), because
the window search is far too heavy to run over every stream on every read. They are derived
data, always replaced as a set (`database.ReplaceBestEffortsForOperation`):

- **Strava sync** writes them with the stream (`StravaSyncOperationForActivity`).
- **Changing an activity's type** in the builder recomputes them from the stored stream
  (`refreshBestEfforts`), since the sport decides the distances and the cap. **Editing the
  distance** of a set with a stream, or the activity's distance unit, does too, because a stream
  without GPS is calibrated to that distance.
- **The stream backfill** (`backfillStreamDerivedData` in `database/client.go`) computes them for
  existing activities, together with the rollups (below).

Reads join the rows through the usual enabled/on filters (`GetBestEffortRowsForUser`), so a
deleted or hidden workout drops out without touching them.

### Stream-derived data and its version

`Operation.StreamDerivedVersion` records which `models.StreamDerivedVersion` an activity's
rollup columns (average and max heart rate, cadence, temperature, elevation gain, average power)
and best efforts were computed with. At startup the backfill reprocesses every stream-bearing
activity below the current version, then stamps it, so it is self-limiting. **Bump the constant
when a derivation changes** and every stored stream is reprocessed once on the next boot. It
replaced the earlier all-NULL rollup backfill, which couldn't pick up a new column such as
`avg_watts`.

| Version | Change |
|---|---|
| 1 | Rollups and best efforts |
| 2 | Best efforts on activities without GPS are calibrated to the recorded distance |

## Activity types

`GET /api/auth/actions/:action_id/statistics?start=&end=[&tag=]` → `APIGetActionStatistics`, and
`GET /api/auth/actions/:action_id/heatmap?start=&end=[&tag=]` → `APIGetActionHeatmap`. Both take whole
days (`YYYY-MM-DD`; an RFC 3339 timestamp is still accepted from older clients). The
statistics endpoint resolves the action with `GetVisibleActionByID`, so another user's
[private activity type](exercises.md#private-activity-types) is unknown (400). The numbers
are always the caller's own activities.

The type dropdown groups the types the user has logged with `<optgroup>`s: one per category,
strength split by muscle group ("Strength: Legs"), alphabetical inside each.

**Tag filter.** Next to the type, a **Tag** selector narrows the page to that type's activities
carrying one tag (Run → Treadmill, Bicycling → Virtual). It applies to the statistics, the
heatmap, the period's bests and a record's history opened from them, and is kept in the URL as
`?tag=`. The statistics response lists the tags used on the type in `available_tags` (any
period), and the selector is hidden when there are none. Choosing another type clears it. The
filter lives in `database.StatisticsFilter.Tag`: a workout counts when one of its activities of
the type carries the tag. The overview, the Records tab and Wrapped stay unfiltered; virtual
and trail activities count there under their parent type
([strava.md](strava.md#data-conversion)).

`buildActionStatistics` returns:

- **Totals**: activities, workouts, distance per unit, time and moving time, reps, and volume
  (weight × reps) per weight unit.
- **Averages per activity**, in the period's main unit.
- **Bests** (`bests`): furthest, longest, heaviest set and most reps in a set, each with its
  day. The page no longer shows these as tiles: its "Bests in this period" panel (below) covers
  them and more. MCP's `get_activity_type_statistics` still returns them.
- **Sensors** from the rollup columns: heart rate, cadence and power are averaged weighted by
  each activity's moving time (else its duration), max heart rate is the highest, elevation gain
  is summed. Cadence is in the sport's unit (steps per minute for foot sports, see
  `cadenceUnitForAction`).
- **Trend**: one point per activity (distance, durations, average heart rate, top set and the
  best one-rep max estimate), which the page charts as pace or speed, distance, one-rep max, top
  set, duration or heart rate, with a rolling average over five activities.
- **Soundtrack** (`media`), aggregated over the distinct workouts, unchanged.

Above the statistics the page shows **Bests in this period**: the type's records for the chosen
period (`/records?action_id=&start=&end=`), every key including best efforts and the one-rep
max. A tile that is also the all-time record says so; otherwise it shows the record to compare
with. With **All time** selected every tile is the all-time record, so the badges and the
comparison line are left out, and so is the **All-time records** header button (it would lead
to the same numbers); every other period, Custom included, keeps both. A tile opens the record's all-time history. The page links to `/exercises?action=<id>` (plus `&tag=` when one is chosen). The heatmap
endpoint returns only GPS tracks, so the statistics response never carries raw streams; see
[heatmap.md](heatmap.md).

## Seasons and Body

**Seasons** reads `GET /seasons/:id/weeks-personal` as before and opens on the season in
`?season=` when it is one the user joined and that has started, else the season running now
(else the latest one that has started). The `/seasons` page links each such season here with a
**Statistics** button. The figures are tiles; the weekly chart draws the
goal as a dashed line and sick-leave weeks as grey points.

**Body** reads `GET /weights`: latest weight, change over 30 and 90 days (against the last
weight logged at least that long before), the chart, and the same log modal behind
"Log weight".

## MCP

`get_personal_records`, `get_activity_type_statistics` and `get_statistics` with `period` expose
the same computations to LLM clients, and `get_activity` takes `include: ["efforts"]`; see
[mcp.md](mcp.md#statistics-and-records-get_statistics-get_personal_records-get_activity_type_statistics).

## Not yet done

Record notifications, season-aware records, grade-adjusted pace and VAM, and best efforts for
swimming and skiing are tracked in [#26](https://github.com/aunefyren/treningheten/issues/26).
