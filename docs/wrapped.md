# Wrapped (year in review)

A look back at one calendar year, told as a story of slides. Every user gets a story, whatever
they log: someone who only ticks days on the front page gets a shorter one than someone who
imports Strava runs with heart rate or Hevy sets. The server decides which slides there are
and the page only lays them out. Planned in issue #83.

## Where it is offered

Only while an admin has Wrapped switched on (`/admin` → Features, on by default). Switched off,
every entry point below disappears, the API answers 404 and `/wrapped` redirects to the front
page; see [server-settings.md](server-settings.md).

- **Front page, 1 December to 31 January** (by the browser's date): a banner in the hero
  (`loadWrappedBanner` in `web/js/frontpage.js`). In December it offers the current year,
  labelled "so far"; in January the year that just ended. Hiding it is remembered per year
  and per device (`localStorage` key `trh_wrapped_banner_hidden_<year>`, set through
  `rememberWrappedBannerHidden` in `web/js/functions.js`), so next year's banner shows again.
  Reaching the story's last slide sets the same key for that year: someone who has seen it
  all doesn't need the banner. Only on that device, like Hide.
  - **Not for new accounts.** An account created in the offered year's December or later
    doesn't get the banner for that year (`wrappedBannerTooNew`, checked against the
    `created_at` of `GET /api/auth/users/:user_id`): someone who just registered has next to
    nothing to look back on. `/wrapped` itself stays open to them, from `/statistics`.
- **A push from the admin**: "Opens: Wrapped" in `/admin` → Push notification sends people to
  `/wrapped`, for instance to everyone who joined the last two seasons
  ([push-notifications.md](push-notifications.md#sending-to-season-participants)). Opening
  the story closes that notification.
- **Statistics, any time**: a "Year in review" panel on the Overview tab links to `/wrapped`.
- **`/wrapped?year=YYYY`** works for any year. Without `?year=` the page shows the year that
  just ended in January and the current year otherwise.

## The page

`web/html/wrapped.html`, `web/js/wrapped.js`, `web/css/wrapped.css`, served at `/wrapped` like
every page in `web/html`.

- **A full-screen story,** built on the story mode of the shared takeover shell
  ([takeover.md](takeover.md#the-shell)). Wrapped is not a takeover itself: it never locks
  anything. On a phone the story fills the screen. On a larger screen it is a phone-shaped
  frame in the middle of the night sky. Progress segments run along the top, and a close
  button leads back to the front page. `wrapped.css` re-themes the shell through
  `.takeover--night`. The navbar is in the markup, because the shared login code expects it,
  but it is hidden.
- **Moving through it.** Tap the left third to go back and anywhere else to go forward. You
  can also swipe sideways (pointer events) or use the arrow keys; Escape closes the story.
  There is no autoplay. The tap zones are two real buttons under the slide content. The
  content lets taps through (`pointer-events: none`), except on its own links and buttons.
- **Slides, in this order**, each only when its section is in the response: intro, big
  numbers (with the "+23% vs 2025" chips when `previous` is present), calendar, activity mix,
  distance, strength, records, effort, seasons, achievements, soundtrack, fun facts, group,
  AI summary (when Ollama is enabled), outro. An empty year gets a single slide that links to
  the other years. The outro offers the share image, then links to the other years, the front
  page and the statistics page.
- **The group slide only celebrates.** The percentile is shown when it is 50% or more, and 100% reads "#1 … more than anyone else".
  Below that, the slide says how many people worked out in the year and that the user was one
  of them, rather than ranking them near the bottom.
- **Fun comparisons** are display text, so they live in `wrapped.js`, not in the API:
  distances (a marathon, Oslo to Lillehammer, Oslo to Bergen, Lindesnes to Nordkapp, around
  the Earth, to the Moon; km and miles only), lifted weight (moose, family cars, humpback and
  blue whales), and elevation (Galdhøpiggen, Mount Everest). The page picks the largest one
  that fits at least once.
- **The instance name** is read from the hidden navbar rather than templated into the JS file.
  `/js/*.js` is rendered with `text/template`, which does no escaping, so a templated name
  would land unescaped inside the markup strings.

### Theme

A New Year night sky: midnight navy with champagne gold, from the `--night-*`, `--gold*` and
`--frost*` tokens in `tokens.css`. This is a deliberate exception to the light system,
recorded in [styleguide.md](styleguide.md#wrapped-year-in-review).

- **Type:** the display font is used only for the one big numeral per slide and the year.
  Everything else uses the body font, left-aligned.
- **The calendar is a starfield.** There is one row per month and one star per day, and a
  day with workouts lights up gold, brighter with more workouts. The stars light up month by
  month when the slide opens. That is the page's one orchestrated animation.
- **Side days are silver.** A day with only workouts that don't count toward the goal is a
  silver star: a different kind of day, not a dimmer gold one. When there is one, a legend line
  under the sky explains it ("Silver: days with only Walking", or "…only workouts you don't count
  toward your goal" for several types), and the sky's `aria-label` counts those days.
- **The side line.** Under the big numbers, a quiet `.wr-aside` sums up the side workouts:
  "Plus 90 h of Walking on the side." With several types it says "Plus 90 h on the side, mostly
  Walking."; without durations it counts workouts ("Plus 85 Walking workouts on the side.").
- **Other motion:** a slide fades in when you move to it. The existing `.pyro` fireworks play
  on the intro and outro only.
- `prefers-reduced-motion` turns off all of it.

### AI summary

When Ollama is enabled (`{{ .ollamaEnabled }}`), the story gets a summary slide before the
outro: one paragraph about the year, written by the instance's own model.

- **It never holds the story up.** The page asks for it (`GET /api/auth/wrapped/ai`, below)
  right after the story loads, and the slide says "Writing your summary…" until it arrives.
  The slide is in the story from the start, so the progress bar never changes. If generation
  fails, the slide says so and suggests opening the page again later.
- **The slide says where the words come from**: "Written from your numbers by the AI model on
  this server."

### Share image

The outro draws a 1080×1920 card (a phone story's size) on a canvas: the instance name, the
year, the starfield of active days (side days in silver), the headline numbers (workouts, active
days, top activity, then distance or time, all goal-counting) and one fun fact. Colours and fonts are read from `tokens.css`, and the
fonts are loaded before drawing, because a canvas uses whatever is loaded at that moment.

- **Where the browser can share files** (`navigator.canShare({files})`, most phones), the
  outro shows "Share image", which opens the system share sheet, and a "Download" button.
  Elsewhere it shows only "Download image". The card is drawn once and kept.
- **No AI text and no server address on the card.** The summary is too long and is the model's
  words rather than facts, and the address of a self-hosted server shouldn't travel with a
  shared picture.

## Checking it

Check it in the harness ([conventions → Checking UI changes](conventions.md#checking-ui-changes)).
`docker-test/seed-wrapped.sh` seeds every case:

```bash
cd docker-test
./seed.sh && ./seed-saved-workouts.sh && ./seed-wrapped.sh
./screenshot.sh --steps 14 /wrapped                                  # data-rich (the admin)
./screenshot.sh --email kari@test.local --steps 8 /wrapped           # only ticks days
./screenshot.sh "/wrapped?year=2001" "/wrapped?year=2025"            # empty year, past year
./screenshot.sh --full / /statistics                                 # banner and stats panel
```

For the summary slide, start the harness with `--profile ollama` and switch Ollama on (see the
[harness README](../docker-test/README.md#with-ollama)). The share image comes from the outro's
"Download image" button, which a short Playwright script can press and save. The share sheet
itself only exists on a real phone, so the maintainer checks that by hand.

`TestWebAssetsAreCSPClean` and `TestInitRouterServesEveryWebFile` cover the assets.

## Endpoint

`GET /api/auth/wrapped?year=YYYY` → `APIGetWrapped` (`controllers/wrapped.go`) returns
`{wrapped: WrappedYear, message}` (`models/wrapped.go`).

- `year` defaults to the current year. It must be a whole number from 2000 up to the current
  year; anything else is a 400.
- A year without workouts is still a 200, with `empty: true` and every section `null`.
  `available_years` (newest first) lists the years that do have workouts, for the empty state
  and the year picker.
- `so_far` is true for the current year, which has not ended yet.

`GET /api/auth/wrapped/ai?year=YYYY` → `APIGetWrappedAI` (`controllers/wrapped_ai.go`) returns
`{summary, message}`: the AI summary of the same year.

- It is a separate request so that slow generation never blocks the story. The page only
  calls it when Ollama is enabled. With Ollama off it is a 404, a bad year is a 400, and a
  failed or empty model answer is a 502.
- An empty year has no summary: `summary` is `""` and the model isn't called.
- **The payload** (`buildWrappedAIPayload`) is the user's first name, the year, `period` ("the
  whole of 2025 (the year is over)" or "2026 so far (the year isn't over yet)", a phrase because
  small models ignored a boolean), and `facts`: the year as finished sentences written to the user, most important first
  ("Your busiest month was November, with 29 workouts."). Units are attached, dates written out
  and changes already phrased ("workouts up 20%"). This goes one step further than the
  front-page message ([ollama.md](ollama.md)): with nested numbers, small models flipped
  meanings, reading a percentile of 100 as "everyone trained more than you", so nothing is left
  for the model to interpret. The prompt asks it to pick three facts and phrase them.
- **Side workouts come last.** When `side` is present, the facts end with one sentence about
  them, the lowest priority, worded so a small model can't fold it into the training totals:
  "Separately from your training, you also logged 90 h of Walking, which you don't count toward
  your goal." (`wrappedAISideFact`).
- **What it sees.** The facts include the training twin's first name. The model runs on the
  instance, so nothing leaves the server. The group standing is told only when it is 50% or
  more, like on the slide.
- **Model size.** Tried in the harness in December 2026: `llama3.2:3b` stays faithful to the facts
  in about 10–25 s on a CPU. `llama3.2:1b` is faster, but it still invents now and then (a
  heart rate called a "fastest time"). A 3B-class model or larger is recommended.
- **The reply is tidied** (`tidySummary`): cut after 5 sentences, because small models ignore
  length limits, and each sentence starts with a capital letter. Asking for capitals in the
  prompt made `llama3.2:1b` write in all capitals.
- **Cached per user and year** in memory (`wrappedAICache`), keyed on a hash of the prompt and the payload.
  A finished year is written once. The running year is written again only when its facts
  change. Failures aren't cached. One generation may take up to `wrappedAITimeout` (2 minutes).
- The HTTP call is the shared `ollamaChat` (`controllers/ollama.go`), which the front-page
  message uses too.

`APIGetWrapped` gathers the inputs (`loadWrappedInputs`). The pure
`buildWrapped(year, now, inputs)` computes everything, so most of the rules are tested
without a database (`controllers/wrapped_test.go`).

## What counts

Wrapped tells the story of the training the user counts: the workouts that count toward the
goal (`Exercise.CountsTowardGoal`). The rest, typically imported walks a user excluded on the
settings page, are summed up **on the side**: one line on the big-numbers slide and silver stars
on the calendar. Planned in issue #92, after one user's 130 hours of walking swamped their
headline numbers.

- **No setting of its own.** The goal flag already says what the user thinks of as training. A
  user who counts walks keeps them in the story, and one who doesn't sees them moved aside.
- **Goal-counting workouts only:** `totals`, `previous`, `calendar` (`days`, busiest month,
  favourite weekday, the day and week runs), `mix`, `distance`, `strength`, `fun_facts` and
  `group`.
- **Every visible workout:** `records`, `effort`, `seasons` (goal-based already),
  `achievements`, `soundtrack`, `available_years` and `empty`. A long walk is still a fair
  personal best, and the heart rate it reached is still real.
- **The split** (`wrappedSplitCounted`) only drops rows of a *known* non-counting workout:
  activities by their workout ID, sets through their activity (set rows carry no workout ID). A
  row whose workout isn't among the sessions counts, as unknown types do at import.
- **A year with only side workouts isn't empty.** Its counted sections are null or zero, and the
  page shows "0 workouts toward your goal", the side line and the silver starfield.
- **This differs from [statistics](statistics.md#what-counts) on purpose.** Statistics is the
  full record and counts everything. Wrapped is the story people share.
- **The flag is a snapshot.** It is copied from the per-type setting at import, so walks
  imported before a user switched walking off still count until they are toggled one by one.
  That matches the leaderboard.

Days are calendar days in the server zone (`localDay`), from 1 January to 31 December. Distances and weights stay
per unit (`[]UnitAmount`) and are never summed across units.

The workout, activity and set rows are read for **all time** and filtered in memory, so last
year and "first time ever" can be read from the same rows.

## Sections and when they appear

Each section is a pointer left `null` when the data doesn't support it. The thresholds are
named constants at the top of `controllers/wrapped.go`.

| Field | Shown when | Content |
|---|---|---|
| `totals` | always | Goal-counting workouts, active days, distances. `duration_seconds` is only set when at least half the workouts carry a duration (`wrappedMinDurationShare`). Otherwise the total would undercount badly. |
| `side` | the year has workouts that don't count toward the goal | `workouts`, `duration_seconds` (the same 50% rule as `totals`, over the side workouts), `top` (the side activity type with the most time, then the most activities, then by name; null when none has a type) and `other_types` (how many other side types). |
| `previous` | last year has ≥ 10 goal-counting workouts in the compared span (`wrappedComparisonMinWorkouts`) | The same totals for the same span of last year: the whole year, or 1 January up to today's date while this year is `so_far`. Its duration is left out whenever this year's is. The page turns it into "+23% vs 2025" chips. |
| `calendar` | ≥ 1 workout | Goal-counting workouts per day (`days[0]` is 1 January; 365 or 366 entries), the other workouts per day in the parallel `side_days`, the busiest month, the favourite weekday (0 = Sunday, as in JS; ties go to the earlier weekday, Monday first), and the longest runs of active days and weeks inside the year. |
| `mix` | an activity with a type | The top 5 types by time (then by count), the number of distinct types, and `new_activity`: the type most recently tried for the first time ever. It is only named for users who trained before the year, because for a new user every type is new. |
| `distance` | ≥ 3 activities with a distance | Totals per unit, and the longest activity (compared in metres). |
| `strength` | ≥ 10 lifting sets | Volume (weight × reps) per weight unit, reps, sets, and the heaviest set (more reps break a tie). |
| `records` | a record was broken during the year | See below. |
| `effort` | a max heart rate or any elevation gain | The highest max heart rate, the total elevation, and `hardest`: the activity with the most heartbeats (average heart rate × minutes). |
| `seasons` | the user had a season week, sick-leave week or wheel spin in the year | See below. |
| `achievements` | an achievement was given during the year | `count` is every time one was given; `items` lists each achievement once (`unique` of them) with `times` and its first `given_at`, the most given first, then the earliest. Stackable achievements are given again and again, so a flat list was mostly repeats. The slide shows at most 10 badges (the last one "+N"), with "×N" on repeats. |
| `soundtrack` | media is enabled and playback was matched to the year's workouts | The same block as the per-type soundtrack (`computeActionMediaStatistics`): top artist, track, audiobook and podcast, plus listening times. |
| `fun_facts` | always (≥ 1 workout) | Up to 4 facts, see below. |
| `group` | ≥ 3 active users (`wrappedGroupMinUsers`) | See below. |

`data_quality` (`has_durations`, `has_distance`, `has_sets`, `has_heartrate`, `has_media`)
tells the page what kind of data the year has, so it can word its copy.

### Records

For each record key (the same keys and candidates as [personal records](statistics.md)), the
history up to 31 December is replayed. If the latest improvement in that history falls inside
the year, that is the year's record:

- `previous` is the best it beat, which may be from an earlier year.
- `improvements` counts how many times it improved during the year.
- `all_time_record` is true when nothing has beaten it since.
- A first attempt beats nothing, so it is not counted as a record.

`count` and `all_time_count` cover all of them. `top` holds 3 records: all-time records first,
then the most improved.

### Seasons

The user's weeks in every season that overlaps the year, from the same week walk as the
leaderboard (`RetrieveWeekResultsFromSeasonWithinTimeframe`). A week belongs to the year by
its Monday.

- Weeks before the user joined are skipped.
- A sick-leave week is counted in `sick_leave_weeks` and is not judged. It freezes the streak,
  as on the leaderboard.
- The running week is judged only once its goal is met, so a week that isn't over yet never
  counts as missed.
- `percent_met` is `weeks_met / weeks_judged`, rounded. `best_streak` is the longest run of met
  weeks inside the year, counted per season (a streak never carries from one season into the
  next), so the page labels it "Longest streak in a season".
- `spins_lost` are the wheel spins the user had to take, and `spins_won` those they were drawn
  as winner of. Both count debts dated in the year.

### Fun facts

Each fact has a `key`, and the page writes the sentence. The candidates, in order:

1. `new_years_day`: a workout on 1 January.
2. `christmas_eve`: a workout on 24 December.
3. `earliest_workout` and `latest_workout`: the earliest and latest start time, in minutes after
   midnight. They need at least 5 workouts with a start time (`Exercise.Time`). A time of exactly
   midnight in UTC, in local time or in its own offset means a date without a time, so it is
   ignored (`isDateOnly`): imports stamp UTC midnight, which reads as 01:00 or 02:00 in Oslo and
   would otherwise be the year's earliest workout. Production data had one at 02:00:00 and one at
   23:00:00 among ~2,500 timed workouts, beside 499 at local midnight.
4. `weekday_person`: the favourite weekday, when it holds at least 30% of at least 10 workouts.
   `share` is that percentage.
5. `longest_workout`: the longest workout duration, in seconds.
6. `busiest_week`: the most workouts in one week (`date` is its Monday). It always applies.

The first four that apply are returned.

### Group

The group section compares the user with every enabled user who logged a goal-counting workout
in the year (`GetWorkoutDaysForAllUsersBetweenDates`). Like the leaderboard, it compares like with
like, so one person's walks don't push everyone else down. It is shown only when there are at least 3
active users and the user is one of them.

- `percentile` is the share of the *other* active users with fewer workouts. It is anonymous.
- `twin` is the user the caller most often logged a workout on the same calendar day as. It
  needs at least 3 shared days (`wrappedTwinMinSharedDays`). Ties go to the lowest user ID, so
  the answer is stable.
- `ShareStatistics` is not involved: it only governs the activities pane for single
  activities.
- Body weight is not part of Wrapped. It is too personal for something designed to be shared.

Manual days are stamped at local midnight and imported days at UTC midnight (see
[data-conventions](data-conventions.md#date-range-bounds-are-strings--never-add-000-to-the-lower-bound)).
For that reason the query returns one row per exercise day, and "the same day" is decided in
Go with `localDay`, never by comparing stored dates in SQL.

## Queries

- `database.GetStatisticsSessionRows` / `GetStatisticsActivityRows` / `GetStatisticsSetRows`
  and `GetBestEffortRowsForUser`, all time. Session rows carry the workout's start time
  (`e.time`) for the time-of-day facts.
- `database.GetMediaPlaybackForUserBetweenDates`: the playback matched to the year's visible
  workouts, in one query. Each workout's soundtrack is counted once.
- `database.GetWorkoutDaysForAllUsersBetweenDates`: every enabled user's workout days in the
  year, with the number of workouts on each, for the group section.
- Seasons: `GetGoalsForUserUsingUserID`, the season week walk, and
  `GetDebtInSeasonLostByUserID` / `GetDebtInSeasonWonByUserID`.
- Achievements: `GetDelegatedAchievementsByUserID`, filtered on `GivenAt`.
