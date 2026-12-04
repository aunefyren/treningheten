# Seasons & Goals

The competitive core of Treningheten. A **season** is a time-boxed competition; a
user takes part by registering a **goal**. This document covers those two entities,
how participation works, sick leave, and the weekly processing loop that ties them
together. Streaks have their own document — see [streaks.md](streaks.md).

## Seasons

A `Season` (`models/season.go`) is a **global**, time-boxed competition. It is not
owned by a user.

| Field | Meaning |
|---|---|
| `Name`, `Description` | Display text |
| `Start`, `End` | The competition window |
| `Prize` | What the winner receives (see prizes/wheel) |
| `Sickleave` | How many weeks of sick leave each participant is allowed (see below) |
| `JoinAnytime` | If false, users may only join before/at the start; if true, they can join mid-season (never after it has ended) |
| `CarryOverMax`, `CarryOverWeeks` | **Saved workouts**: how many extra workouts a participant can hold, and how many weeks each lasts. `0` = off, the default. See [flexible-workouts.md](flexible-workouts.md) |
| `Enabled` | Soft-delete flag |

**Status** is derived from `Start`/`End` relative to now (not stored):

- `now < Start` → **upcoming**
- `Start ≤ now ≤ End` → **ongoing** ("active")
- `now > End` → **ended**

Code: `models/season.go`, `controllers/season.go`, `database/season.go`. Seasons are
created by admins (`POST /api/admin/seasons`). A season starts on a Monday and ends on a
Sunday after it, so the shortest is one week. It may lie in the past: an admin can register a
season that has already started, or even ended. Joining a started season still needs
`JoinAnytime`, and an ended season can't be joined at all (`POST /api/auth/goals` refuses
it, and the joinable-season list never offers one).

**Seasons live in the server's zone.** `APIRegisterSeason` keeps the calendar dates the admin
picked and builds `Start` (Monday 00:00) and `End` (Sunday 23:59:59) in `time.Local` — the
configured `timezone` — via `seasonBoundariesInServerZone`. The request's `timezone` field is
accepted but ignored. Weekly processing computes its Monday–Sunday windows in that same zone,
and a season stored in another one put its final Sunday outside the last window, so that
week was never processed. The admin form (`addSeason` in `web/js/admin.js`) validates the
weekday on the picked calendar date in the browser's zone (`parsePickedDate`) and sends it
as `YYYY-MM-DDT00:00:00Z`, so the date survives unchanged whatever zone the browser is in.
The date inputs carry a Monday/Sunday `min` with `step="7"`, so the browser itself only
accepts those weekdays; `placeSeasonLength` moves the end's `min` to the picked start's
Sunday and shows the season's length in weeks.

## Goals — how a user participates

A user **does not join a season directly**. They create a `Goal` (`models/goal.go`),
which is the join record. There is **one goal per user per season**.

| Field | Meaning |
|---|---|
| `SeasonID`, `UserID` | The participation link |
| `ExerciseInterval` | The user's **weekly target** — number of workouts per week |
| `Competing` | `true` = competing for the prize (and exposed to debts); `false` = participating casually |
| `Enabled` | Soft-delete flag (leaving a season; also set when an admin disables the user — see [admin-users.md](admin-users.md)) |

`GoalObject` (the enriched read form, via `ConvertGoalToGoalObject`) adds a computed
`SickleaveLeft`. Because of this indirection, **"my seasons" = "the seasons I have a
goal in"** (`database.GetGoalsForUserUsingUserID`). Joining is
`POST /api/auth/goals`; leaving is `DELETE /api/auth/goals/:goal_id`.

> See [data-conventions.md](data-conventions.md) for the `Convert*Object` read-layer
> pattern these types follow.

**Workouts are independent of seasons.** A user's workouts form one weekly stream, and a
user can be in zero, one or several ongoing seasons at once. Each season applies its *own*
goal to that same count, so one week's workouts can meet one season's goal and miss
another's. Anything that summarises progress (the AI greeting's `seasons[]`, MCP) must
therefore judge the week **per goal**, not once globally.

## Weekly completion

Each week, a goal is evaluated against its target:

```
WeekCompletion = exercises_done_that_week / ExerciseInterval
```

The week's **goal is met when `WeekCompletion ≥ 1`**, or when saved workouts make up the rest
(in a season that has them, see [flexible-workouts.md](flexible-workouts.md)). This per-week
pass/fail is what drives season streaks, debts, and the leaderboard. The computation lives in
`GetWeekResultForGoal` (`controllers/season.go`). `WeekCompletion` itself stays the raw
`workouts / goal`.

A subtlety: `FullWeekParticipation` is `false` when the goal was created in or after
the week being evaluated (i.e. you joined mid-week), which keeps a just-joined user
from being penalised for a week they couldn't fully take part in.

## Sick leave

Sick leave lets a participant **miss a week without breaking their season streak**.

- The season grants an allowance: `Season.Sickleave` weeks.
- A `Sickleave` row (`models/sickleave.go`) belongs to a **goal** and a week; it has a
  `Used` flag and a `Date`. `SickleaveLeft` on `GoalObject` is the count of the
  participant's unused sick-leave rows.
- When a week is covered by **used** sick leave, the season streak is **frozen**
  (preserved, not incremented and not reset) and the week result's `SickLeave` flag is
  set.

Sick leave does **not** block logging: workouts are shared across seasons, so a workout
logged (or imported from Strava) during a sick-leave week still counts in any other season
the user is in. On the front page a sick-leave week in the viewed season shows as a resting
hero ring and a one-line note; "Use sick leave" only appears while it can be used (not
already used this week, at least one left). The AI greeting is told about it too (see
[ollama.md](ollama.md)).

Sick leave takes precedence over **saved workouts** ([flexible-workouts.md](flexible-workouts.md)):
a sick-leave week neither uses nor earns them, and "Use saved workouts" is refused in it.

An admin can top up the allowance of someone who has used it up: **Grant sick leave** in the
admin **Fix a week** module (`POST /api/admin/users/:user_id/sickleave`, 1–10 unused weeks on
the user's goal; see [admin-week-fix.md](admin-week-fix.md)).

Registered via `POST /api/auth/sickleave/:season_id`. Code: `models/sickleave.go`,
`database/sickleave.go` (`GetUsedSickleaveForGoalWithinWeek`,
`GetUnusedSickleaveForGoalWithinWeek`).

## The weekly processing loop

Two scheduled jobs (cron via `codnect.io/chrono`, registered in `main.go`) run the
weekly rhythm:

| Job | Schedule | What it does |
|---|---|---|
| `SendSundayReminders` | 18:00 Sunday (`0 0 18 * * 7`) | Nudges users who haven't hit their goal yet; in a season with saved workouts, the e-mail says when they would make up the week |
| `ProcessLastWeek` | 08:00 Monday (`0 0 8 * * 1`) | Finalises the finished week for each ongoing season (`ProcessWeekOfSeason`, which runs the week **reconciliation** `ReconcileWeekOfSeason` with notifications on): writes the week's **debts** and awards weekly/season **achievements**. Week results — including streaks — are computed as part of this; they are not stored on their own. |

The reconciliation compares the debts a week calls for with the debts stored for it. It
creates the missing ones, switches off the ones no longer owed, re-assigns wrong winners and
collapses duplicates. It never touches a paid or spun debt. Weekly achievements are granted
once per day, so **re-running a week is idempotent**. The admin **Fix a week** tool runs the
same reconciliation after correcting a week. The rules are in
[admin-week-fix.md](admin-week-fix.md).

A participant whose debt can't be checked or written doesn't stop the others. The
reconciliation attempts everyone, then returns the collected failures wrapped in
`ErrDebtPartiallyGenerated`. It still runs the achievements (the week's results are sound)
and then returns that error. The cron logs it, and the admin action answers 500 instead of
claiming success.

For display, the leaderboard rebuilds week results on demand via
`RetrieveWeekResultsFromSeasonWithinTimeframe`, which walks the season's weeks calling
`GetWeekResultForGoal` and threading each goal's running streak and saved workouts through
(`seasonWalk`). **Season streaks and saved workouts are therefore recomputed, not stored** — see
[streaks.md](streaks.md#season-streaks) and [flexible-workouts.md](flexible-workouts.md). The
day header on `/exercises/:id` walks the season the same way, up to the week it shows.

## Consequences: debts, leaderboard, prizes

Missing a week while `Competing` can create a **debt**; the season leaderboard ranks
participants; the season `Prize` is awarded through the wheel-of-fortune, whose ticket
count is tied to the season streak. These mechanics are adjacent to this document; the key
cross-cutting concept is the season streak, documented next.

### The weekly outcome rules

How a finished week turns out for one participant is decided by methods on
`models.UserWeekResults` (`models/week_result.go`), so debt generation, the wheel, the
achievements and the AI greeting can't judge the same week differently:

| Method | True when |
|---|---|
| `GoalMet()` | `WeekCompletion ≥ 1`, or saved workouts made up the rest (`CarryUsed > 0`) — on its own, says nothing about sick leave or competing |
| `WonWeek()` | competing, goal met, **not** on sick leave — earns a place on the wheel |
| `OwesSpin()` | competing, goal missed, **not** on sick leave, in the season the whole week — owes a spin (a debt) |
| `WheelTickets()` | `CurrentStreak + 1`: one entry plus one per streak week carried into the week (meaningful when `WonWeek`) |

**Who spins, and who wins.** Spinning is only ever a penalty: the competitor who *missed*
spins. The wheel is filled with that week's `WonWeek` members, each holding `WheelTickets()`
entries, and whoever it lands on wins the prize. So tickets are earned by *hitting* the goal —
a long streak makes you more likely to win when a rival fails. (The AI payload field is named
`prize_entries_to_win_if_a_rival_fails` for this reason: an earlier
`wheel_tickets_if_you_hit_goal` made the model think hitting the goal meant spinning.)

The streak itself advances by `nextSeasonStreak` ([streaks.md](streaks.md#season-streaks)).
The "only one to hit the goal" achievement counts **competing** members only: its winners are
`WonWeek`, its losers competing members who missed without sick leave (a mid-week joiner who
missed still counts there, though they owe no spin). The leaderboards on the front page and
`/seasons` draw their icons from the same order through `weekStatusIcon` /
`streakStatusIcon` (`web/js/functions.js`): sick leave first, then the goal (✅ on workouts,
💾 made up with saved workouts), then a mid-week join. Each icon has a title saying what it
means. On `/seasons`, a season the user joined and that has started also gets a
**Statistics** button to `/statistics?tab=seasons&season=<id>`, their own weeks of it
([statistics.md](statistics.md#seasons-and-body)).

**The spin can't wait.** An unspun debt is a takeover ([takeover.md](takeover.md)). Until the
loser spins, their web session only reaches `/wheel` and the few routes it needs. Every other
page and API route sends them there.

**Who can see a debt.** A wheel spin is a season-social event, not a private one: the week
table on the front page and `/seasons` links every participant's debt, so
`GET /api/auth/debts/:debt_id` is scoped to **season membership** — the caller must hold a
`Goal` in the debt's season (`database.VerifyUserGoalInSeason`), otherwise 403. Acting on a
debt is narrower still: only the loser may spin it (`APIChooseWinnerForDebt` checks
`debt.LoserID`). The winner is saved before anything announces it, with a
`winner_id IS NULL` condition (`database.UpdateDebtWinner`) so two concurrent spins can't both
land; a failed save answers 500 and creates no wheel views, so the loser can simply spin again. The candidate list returned alongside a debt is built from the **censored**
user getter — it is a response body, so it must never carry credentials (see
[conventions.md](conventions.md#never-serialize-a-credential)).

## Related

- [flexible-workouts.md](flexible-workouts.md) — saved workouts: making up a short week
- [streaks.md](streaks.md) — personal vs season streaks, in detail
- [data-conventions.md](data-conventions.md) — the `Convert*Object` read layer, units, durations
- [mcp.md](mcp.md) — how seasons/goals are exposed (read-only, personal) to LLM clients
