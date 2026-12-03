# Code conventions

How code in this repo is written: naming, error handling, API shapes, frontend
patterns, tests, and migrations. These are **de-facto standards** extracted from the
existing code — follow them in new code. Some older code predates them; see
[Legacy & refactoring](#legacy--refactoring).

For *data-model* conventions (the `Convert*Object` read layer, durations-as-seconds,
units, soft deletes) see [data-conventions.md](data-conventions.md). For architecture
and package layout see [architecture.md](architecture.md).

## Naming

**camelCase is the target everywhere it's legal.** Go exported identifiers must be
PascalCase (language rule); unexported Go identifiers and all JavaScript identifiers
should be camelCase.

**Write `ID` (and other initialisms) in uppercase within camelCase.** So `userID`,
`seasonID`, `goalID`, `exerciseDayID` — never `userId`/`Userid`. Struct fields are
`ID`, not `Id`. This matches Go's own initialisms convention and is applied to JS too.

**Go:**

- **HTTP handlers** are `APIXxx` (e.g. `APIGetOngoingSeasons`, `APIRegisterSeason`).
  Internal helpers that aren't handlers drop the prefix (`GetOngoingSeasonsFromDBForUserID`).
- **Database accessors** (in `database/`) are verb-first and say what they do:
  `Get…`, `Create…InDB`, `Update…`, `Delete…ByID`, `Verify…`. Examples:
  `GetSeasonByID`, `GetGoalFromUserWithinSeason`, `CreateGoalInDB`,
  `VerifyUserGoalInSeason`.
- **UUID parsing** uses a `…String` → `…Parsed` (or `…Int`) pair:
  ```go
  var seasonIDString = context.Param("season_id")
  seasonIDParsed, err := uuid.Parse(seasonIDString)
  ```
- **DTOs**: request bodies are `XxxCreationRequest` / `XxxUpdateRequest`; the enriched
  read structs are `XxxObject` (see the `Convert*Object` layer in data-conventions).
- **Struct fields** are PascalCase with **snake_case JSON tags**
  (`CreatedAt time.Time `json:"created_at"``). Shared GORM fields live in
  `models.GormModel` (`ID`, `CreatedAt`, `UpdatedAt`, `DeletedAt`).

**JavaScript:** new functions and variables are camelCase. A lot of existing frontend
code is `snake_case` (`get_season`, `place_week`) or `PascalCase`
(`GetProfileImageForActivity`); that's legacy — see below.

## Go error handling

The standard idiom inside an API handler is: log at info with the wrapped error,
return a JSON error with an appropriate status, abort, and return.

```go
season, err := database.GetSeasonByID(seasonIDParsed)
if err != nil {
    logger.Log.Info("Failed to get season from database. Error: " + err.Error())
    context.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get season from database."})
    context.Abort()
    return
}
```

Rules:

- Log messages and `errors.New(...)` strings are **capitalised sentences ending in a
  period**, e.g. `"Failed to parse season ID."`. When wrapping, append
  `" Error: " + err.Error()`.
- The **client-facing** `gin.H{"error": ...}` string should not leak internals — keep
  it a short human sentence (often the same as the log message, minus the raw error).
- Always `context.Abort()` then `return` after writing an error response.
- Status codes: `http.StatusBadRequest` (400) for bad input / failed parse / not found
  from user-supplied IDs; `http.StatusInternalServerError` (500) for unexpected
  failures; `http.StatusUnauthorized` (401) / `StatusForbidden` (403) for auth (handled
  mostly in middleware). *(Current code is occasionally loose here — prefer the mapping
  above in new code.)*
- Helper/non-handler functions return `error` (usually `errors.New("Failed to …")`)
  and let the caller decide the HTTP response. Don't write to the `context` from deep
  helpers.

### Background work goes through `goSafely`, never a bare `go`

Handlers fire best-effort work into the background — achievement grants, Strava/Hevy syncs,
Ollama cache refreshes, media pulls — and deliberately ignore the outcome. A panic on such a
goroutine cannot be recovered by the handler that spawned it, so **one nil dereference in a
throwaway achievement grant takes down the whole server**, dropping every in-flight request. Use
`goSafely("what this is", func() { … })` (`controllers/background.go`), which recovers and logs
the panic with its stack:

```go
goSafely("achievement grant", func() {
    GiveUserAnAchievement(userID, uuid.MustParse("…"), time.Now(), 5)
})
```

This is not licence to swallow errors: `fn` still logs its own, and anything whose failure the
user must hear about does not belong on a background goroutine at all. CI found this the hard
way — a controller test finished, its `t.Cleanup` reset `database.Instance` to nil, and a
still-running achievement goroutine dereferenced it and killed the test binary. The same crash
was reachable in production from any panic in any of those tasks.

### A "not found" getter must return nil, and the caller must check it

Data-access getters that return a **pointer** (`GetExerciseByIDAndUserID`,
`GetExerciseDayByID`, `GetExerciseDayByIDAndUserID`) report "no such row" as `(nil, nil)` —
**not** an error, and **not** the zero-value struct. GORM's `Find` allocates the struct whether
or not a row matched, so `return exercise, nil` on a miss hands back a non-nil pointer with a
zero `ID`, and every `if x == nil` check downstream becomes dead code that never fires. Write
the miss branch explicitly:

```go
if record.Error != nil {
    return nil, record.Error
} else if record.RowsAffected != 1 {
    return nil, nil          // not `return exercise, nil`
}
```

And on the calling side, **both** branches are required — an `err != nil` check alone passes a
miss straight through:

```go
exercise, err := database.GetExerciseByIDAndUserID(exerciseID, userID)
if err != nil {
    // 500
} else if exercise == nil {
    // 404 — wrong id, or not this user's
}
```

This matters beyond tidiness: these getters are **user-scoped**, so the nil check *is* the
ownership check. `APICreateOperationForUser` tested only the error and discarded the result,
which let any authenticated user attach an activity to another user's session. Pinned by
`database.TestExerciseGettersReturnNilOnMiss` and
`controllers/operation_authz_test.go`.

## Input sanitisation

User input is normalised once, when the request is read, so handlers, lookups and the
database only ever see one form of a value. The rules live on the request struct as a
`sanitize` tag, and `internal/sanitize` applies them:

```go
type GearCreationRequest struct {
	Name     string  `json:"name" sanitize:"trim,collapse,capfirst"`
	Type     string  `json:"type" sanitize:"trim,lower"`
	Nickname *string `json:"nickname" sanitize:"trim,collapse"`
}
```

- **Read request bodies with `bindJSON(context, &request)`**, never `ShouldBindJSON`. It
  binds and then runs `sanitize.Struct`, and returns the bind error for the handler's own
  400. Don't re-trim tagged fields in the handler. Checks that need the clean value (empty
  after trimming, length limits) stay in the handler.
- **Every string field of a `*Request` struct needs a tag**, including `*string`, `[]string`
  and the strings of struct types it nests. `TestRequestStructsDeclareSanitization`
  (`controllers/sanitize_coverage_test.go`) fails on an untagged one. A struct that is sent
  to another service rather than bound from a client goes in its `outboundRequestTypes`.
- **Rules**, applied left to right: `trim` (surrounding whitespace, Unicode spaces and
  zero-width characters included), `lower`, `collapse` (also trims and squashes inner
  whitespace into one space, so single-line values only) and `capfirst` (uppercase the
  first letter, leave the rest). `-` means "kept exactly as sent". An unknown rule panics.
- **Which rule fits which field:**
  - **e-mail:** `trim,lower`
  - **people's names:** `trim`. Never change their case: title case breaks McDonald,
    van der Berg and DeShawn.
  - **short labels** (gear, season, prize and token names): `trim,collapse,capfirst`.
    Curated action names keep the full title case `APICreateAction` applies.
  - **free text** (notes, descriptions, news): `trim`
  - **enum-like values, codes, tokens, URLs, IDs:** `trim`. Add `lower` only where the
    handler already compares lowercase, so the set of accepted values doesn't change.
  - **passwords and image data:** `-`
- **Input that isn't a JSON body** calls the functions directly. Login runs
  `sanitize.Email` on the form's `username`; query parameters are trimmed where they are read.
- **Escape on output, never on save.** Stored values are what the user typed, after the rules
  above. The frontend escapes with `escapeHTML()` (see the frontend conventions below), and HTML
  e-mails in `utilities/smtp.go` run every user value through `html.EscapeString`. Rows saved
  before this rule may still hold escaped text; that is accepted, and there is no migration.

## API response shape

Success responses are a `gin.H` with the **resource under a named key** plus a
`message`:

```go
context.JSON(http.StatusOK, gin.H{"seasons": seasonObjects, "message": "Seasons retrieved."})
```

- The resource key is named for the payload and **pluralised for lists**
  (`seasons`, `leaderboard`, `activities`); singular for one item (`exercise`,
  `image`).
- Error responses are always `gin.H{"error": "<sentence>"}` (see above).
- The frontend relies on this: every response is checked for `result.error` first,
  then reads the named key.

### Never serialize a credential

`models.User` carries a bcrypt hash, a live password-reset code, a verification code and
the Strava/Hevy credentials. All of them are `json:"-"`, so no handler can leak them by
forgetting to censor. When a page needs to know that a connection *exists*, add a derived
`gorm:"-"` boolean and set it in the handler — `HevyConnected` / `StravaConnected` in
`GetUser` are the pattern:

```go
userObject.StravaConnected = userObject.StravaCode != nil && *userObject.StravaCode != ""
```

The data-access layer reinforces this with two families of getter, and the names are the
contract:

- **Censored (default):** `GetUserInformation`, `GetUsersInformation`, `GetUsersByIDs`,
  `GetAllUsersWithSundayAlertsEnabled` — run every row through `CensorUserObject` and so
  return `models.PublicUser`. Use these for anything that reaches a response body.
- **Uncensored (explicit `All`/`Uncensored` in the name):** `GetAllUserInformation`,
  `GetAllUsersUncensored`, `GetAllUsersWithSundayAlertsEnabledUncensored` — for server-side
  jobs that genuinely need the values (the Strava sync needs `StravaCode`; the Sunday
  reminder needs the e-mail address). Never let their result reach `context.JSON`.

(The index-assign rule that used to live here is obsolete: `CensorUserObject` returns a new
value of a different type, so a censored copy cannot be silently discarded any more.)

### What one user may see of another is an allowlist type

`json:"-"` handles fields that are secret from *everyone*. It cannot express "visible to its
owner, private from their peers" — a birth date and a resting heart rate are edited by their
owner on `/account` and are nobody else's business. For those, the boundary is the **type**:

- **`models.User`** is the full row. It is what you get back from the uncensored getters and
  what a user sees of themselves.
- **`models.PublicUser`** is what one user may see of another. `CensorUserObject` returns it,
  and so do all the censored getters.

`PublicUser` is an allowlist, and that is the entire point. Its predecessor redacted named
fields and returned a `User`, which is a blocklist — so `BirthDate`, `MaxHeartrate`,
`RestingHeartrate` and `ObservedMaxHeartrate`, all added long after the censor was written,
were served to every authenticated caller (a read-only PAT included) simply by existing.
**To expose something new about a user to their peers, add it to `models.PublicUser`
deliberately.** Adding a field to `models.User` exposes it to nobody.

Do not call the reduced type `UserObject`: in this codebase the `*Object` suffix means an
*enriched* read model (`ConvertExerciseToExerciseObject` resolves relations and does real
work). This is a reduction and should not borrow that word.

### Raw GORM rows are not response shapes

A GORM row's `User` association is `json:"-"` on every model that has one (`Goal`,
`ExerciseDay`, `Debt`, `Gear`, `MediaConnection`, `Notification`, `Wheelview`,
`AchievementDelegation`, `Invite`). The read DTO beside it — `GoalObject`,
`ExerciseDayObject`, `DebtObject`, `Activity`, … — carries `models.PublicUser` instead.

This is not theoretical tidiness. `models.Week` embeds `Goals []Goal` and `APIGetWeek`
returns it straight to the client; that shipped without leaking **only** because nothing
calls `Preload("User")`, so the association marshalled as an empty object. One preload added
to fix an unrelated N+1 would have put every field of `models.User` in the week response.

So: when a raw row must be reachable from a response, mark its associations `json:"-"` and
put the public data on the DTO. Regression tests live in `database/user_censor_test.go`
(`assertOnlyPublicFields` pins the exact key set that may go out) and
`models/user_serialization_test.go`.

## Frontend (vanilla JS) conventions

There is no build step or framework — `web/js/*.js` is served through Go templates
(so `{{ .appVersion }}`-style variables work). See [architecture.md](architecture.md#frontend-serving).

- **API calls** use `XMLHttpRequest` against `api_url` (`window.location.origin +
  "/api/"`, defined in `functions.js`), with `Authorization: jwt` and
  `withCredentials = true`. The first thing the `readyState == 4` handler does is
  `JSON.parse` inside try/catch, then check `result.error`.
- **User feedback** goes through the shared helpers in `functions.js`: `error(msg)`,
  `info(msg)`, `success(msg)`, `clearResponse()` — don't roll your own alert markup.
- **Auth/token plumbing** (`get_login`, `refresh_access_token`, `store_tokens`,
  cookies) lives in `functions.js`; reuse it rather than re-implementing token refresh.
- **No inline handlers, styles or scripts** (the strict CSP is enforced, see
  [security.md](security.md#strict-content-security-policy)). No `on*=` attributes,
  `javascript:` URLs, `style=` attributes, style elements or inline `<script>` blocks, in
  templates or in JS-built markup; the browser silently blocks them and
  `TestWebAssetsAreCSPClean` fails. Put `data-action` + `data-*` arguments on the element
  and add the action to the page's `bind<Page>Actions()` (`on_action(document.body,
  handlers, eventName)` in `functions.js`); links use the shared `openURL` / `replaceURL` /
  `openTab` actions with `data-href`. Show/hide with the `hidden` attribute
  (`element.style.x = ...` is fine too). Per-item values (bar widths, colours, cover art) go
  in `data-width` / `data-bg-color` / `data-bg-image` / `data-cat-color`; image fallbacks
  in `data-fallback`. A page's init goes in its JS file inside a `DOMContentLoaded`
  listener, with the page globals (`var jwt;` ...) declared at the top level of that file.
  Never pass a string to `setTimeout`/`setInterval`/library callbacks (no `eval`).
- **Escape every value you interpolate into HTML.** Markup is built as template strings
  and assigned with `innerHTML`, so any value that originated outside the page — a user's
  name, a note, a gear or action name, a track title, a Strava description — must go through
  `escapeHTML()` (shared in `functions.js`; some pages still keep an identical local copy).
  The server stores input as typed, only trimmed and normalised and never HTML-escaped
  ([Input sanitisation](#input-sanitisation)), so the page is the only place escaping happens. That includes values inside a `<textarea>`: a `</textarea>` in the
  content closes the element and everything after it is parsed as markup. Attribute values
  need it too (the helper escapes `"`, so keep attributes double-quoted). This is not
  theoretical — an unescaped day note plus a missing ownership check on its write endpoint
  was a stored-XSS path to another user's session tokens, which are readable from
  `document.cookie` by design.
- **Pass values to handlers through escaped `data-*` attributes.** Inline handlers are
  gone, and they were never safe for free text anyway: the browser HTML-decodes an
  attribute before running it, so `onclick="f('${escapeHTML(name)}')"` was injectable
  (`&#39;` turns back into `'`). The `on_action` handler reads `element.dataset.name`. Values
  built into URLs (`src`, `href`) go through `encodeURIComponent`, and an external link
  stored from a third party is checked for an `https` scheme server-side before it is saved.
- **Avoid `innerHTML +=` inside loops** — accumulate a string and assign once (repeated
  `+=` reparses the DOM each iteration).
- **Images load via `<img src>`, not XHR.** Profile/achievement images are served as raw
  bytes from cookie-authenticated endpoints, so embed them directly:
  `<img src="${profileImageURL(userID, true)}" data-fallback="placeholder">`
  (helpers in `functions.js`). The browser caches and dedupes them for free — don't
  re-introduce XHR→base64→`set .src` plumbing. See [image-serving.md](image-serving.md).
- **Modals use the shared `TRModal`** (`web/js/modal.js` + `web/css/modal.css`, the dark
  "telemetry panel"). Don't hand-render `#myModal` markup. Open with
  `TRModal.open({ eyebrow, title, body, onClose })`, swap content with `TRModal.setBody(html)`,
  dismiss with `TRModal.close()`. The legacy `toggleModal(html?)` / `closeModal()` globals are
  shims over it. Body content can use the shared `.trm-field` / `.trm-label` / `.trm-input` /
  `.trm-select` / `.trm-textarea` / `.trm-btn` / `.trm-divider` classes; un-classed elements
  (`label`, `input`, `button`, `hr`, headings) are themed for the dark panel automatically.
  Include `modal.css` + `modal.js` on the page (`modal.js` **after** `functions.js`).
  Don't *also* tag a modal control with a legacy app class (e.g. an old in-page form
  class): `modal.css` themes controls via `#trm-root .trm-body` specificity, but any
  `!important` rule in `main.css` beats that regardless of specificity — which once
  forced an eggshell background under the dark panel's light text (white-on-white inputs
  in the "Add exercise" modal). Use the `.trm-*` classes only.

### Checking UI changes

**Every change a user can see is confirmed in a headless browser before the PR**: CSS, HTML,
frontend JS, and backend changes that alter what a page shows. Reasoning about the CSS isn't
enough, and the Go tests don't render anything. Look at the real pages at desktop and phone
widths, go through each state the change touches (empty, little data, lots of data, errors),
and fix what you see. Say in the PR what you checked. The screenshots stay out of the repo.

**The tool is the Playwright container in the [live harness](../docker-test/README.md)**, started
with `docker-test/screenshot.sh`. Docker is the only thing it needs on the host. Don't install
Playwright, Chromium or Puppeteer on the host, and don't drive a browser from the host's Node:
host installs drift (with nvm, global npm packages belong to one Node version, and a
Playwright package only drives the browser build it was released with).

- `docker-test/screenshot/Dockerfile` pins Microsoft's Playwright image
  (`mcr.microsoft.com/playwright:v1.65.2-noble`: Chromium, its libraries and fonts, emoji
  included) and the matching `playwright` npm package. The two versions must stay equal, so
  upgrade them together in one PR.
- The `screenshot` service (compose profile `screenshot`) runs on the harness network and
  reaches the app as `treningheten:8080`, so it doesn't matter which host ports this worktree's
  harness got. `screenshot.sh` runs it as your user, so the PNGs aren't root-owned.
- `docker-test/screenshot/screenshot.js` is mounted into the container, so editing it needs no
  rebuild. The image builds on the first run (a one-time pull of about 1.5 GB).

If it doesn't work on your machine, ask the maintainer rather than skipping the check.

The usual loop:

```bash
cd docker-test
./setup.sh && docker compose up -d --build && ./seed.sh   # first time; picks free ports
./seed-wrapped.sh                                         # optional: a year of varied data
./screenshot.sh /                                         # desktop + phone, logged in as admin
./screenshot.sh --steps 14 /wrapped                       # also press → and shoot each step
docker compose up -d --build treningheten                 # after each change: rebuild, shoot again
```

`screenshot.sh` logs in with the password grant, sets the session cookie, and writes PNGs to
`docker-test/data/screenshots/` (gitignored). Then open the PNGs and look at them. It also
prints every browser console error, which is where a CSP violation (an inline style or handler
that the strict policy blocked) shows up, and it exits non-zero when there is one. Other
options: `--email` for another user, `--widths phone`, `--full` for the whole page, and
`--motion` to keep animations (by default the page gets `prefers-reduced-motion`). They're all
listed at the top of `screenshot.js`. For a click-through flow, extend `screenshot.js` or
run your own script in the same service:
`docker compose --profile screenshot run --rm -v "$PWD/my-flow.js:/flow.js:ro" --entrypoint node screenshot /flow.js`.

## Tests

A suite is grown incrementally; run it with `go test ./...`. Coverage is concentrated
in the `database/` layer, the `models/` value types, `auth/` (scopes + token
handling), the outbound integration clients, and pure-logic helpers in
`controllers/`, plus request-level flow tests for the main `APIXxx` handlers (seasons
and goals, workout logging, accounts, admin, weekly debts and the wheel, push
notifications, the integrations against fake backends, OAuth, MCP) and the fault
sweeps below. Total statement coverage is about 90%.

- Test files are `*_test.go` next to the code, `package controllers` / `package
  database` etc. (white-box).
- Prefer **table-driven** tests (`cases := map[...]...` or `[]struct{...}`) with
  `t.Run(name, …)` subtests. See `controllers/hevy_test.go`,
  `controllers/strava_test.go`.
- **Pure functions** (image encode/resize, tag derivation, week/date math) are the
  easiest wins — test them directly with no DB. See `controllers/image_test.go`.
- **Frontend CSP guard:** `TestWebAssetsAreCSPClean` (`web_csp_test.go`, package `main`)
  scans `web/html` and `web/js` line by line and fails on inline handlers, `style=`
  attributes, style elements, `javascript:` URLs, `<script>` without `src`,
  `setAttribute('style'` and `cssText`. Whole-line comments are skipped and the vendored
  `Winwheel.js` / `TweenMax.min.js` are exempt. `TestCSPViolationPatterns` keeps the
  patterns honest; extend both when you add a pattern.
- **`database/` tests** use the in-memory SQLite harness `newTestDB(t)` (in
  `database/setup_test.go`): isolated `:memory:` DB, real `Migrate()`, discarding
  logger, cleanup on `t.Cleanup`. Reuse its helpers (`makeTestUser`, `boolPtr`,
  `strPtr`) instead of reinventing setup.
- **`controllers/` tests** that touch any logging need `logger.Log` set, or they
  nil-panic. The package's `TestMain` (in `controllers/setup_test.go`) stubs it with a
  discarding logger once for the whole package. That file also has
  `newControllerTestDB(t)` — the same in-memory harness pointed at
  `database.Instance`, for controller logic that reads or writes — plus
  `createTestUser` / `seedExerciseDayWithExercises`.
- **HTTP handler tests** go through `newAPIHarness(t)` (`controllers/api_harness_test.go`):
  a real gin router with the real `Auth` middleware, the in-memory DB, the curated
  actions and OAuth client seeded, and a signing key installed. `h.user(email, admin)`
  creates a verified user and mints its access token; `h.expect(status, method, path,
  token, body)` / `h.ok(…)` send a request and decode the JSON; `field`/`idOf` dig into
  the response. The route table **mirrors `initRouter`** (which lives in `package main`
  and can't be called from here), minus the rate limiters (their state is
  process-global) — add a route there when a test needs it. Write these as **flows**
  (create → read → update → someone else tries → delete) and assert the actual status
  codes: several handlers answer a GET with 201, so don't assume.
- **Mail** is tested against `internal/smtptest`, an in-process SMTP server that records
  messages (`withFakeSMTP` in `utilities`, `withControllerSMTP` in `controllers`) — the
  real `go-mail` dialer runs, and a test can read the verification or reset code out of
  the mail it just triggered. **Web push** is tested against an `httptest` push endpoint
  with real VAPID keys and a real P-256 subscription (`notification_api_test.go`).
- **Integrations** are tested end to end against fake `httptest` backends that speak just
  enough of the real API: `withStrava`/`fakeStrava`, `fakeHevyAPI`, `fakeAudiobookshelf`,
  `stubSpotify`, a fake plex.tv + Plex Media Server pair, `withOllama`, and MCP through
  the official go-sdk client (`mcpSession`/`callTool`). Background work an endpoint
  starts with `goSafely` races with assertions — test the connect endpoint against an
  empty account and drive the sync function synchronously, or `quiesceBackgroundWork(t)`
  before asserting on what it wrote.
- **Background work never outlives its test.** `goSafely` counts its tasks in flight, and
  `waitForBackgroundWork` waits for them. Every cleanup that restores package state
  (`database.Instance`, `files.ConfigFile`, a stubbed URL or client) goes through
  `restoreAfterBackgroundWork(t, restore)` rather than `t.Cleanup`, and a helper that
  changes that state calls `quiesceBackgroundWork(t)` first. Otherwise a leftover task
  reads the next test's database or half-restored config ("relation does not exist"
  errors in the sweeps). All background work goes through
  `goSafely`, never a bare `go`; a task still running after 60s fails the test, naming
  it. Pauses in background work are vars the tests zero (`achievementPushDelayUnit`), so
  waiting stays cheap.
- **Robustness sweep** (`controllers/robustness_test.go`): every routed handler is called
  with random ids, then again with the database closed, and must not panic. It found the
  missing `return` in `APIRegisterSickleave`; keep new routes in the harness so they're
  swept too.
- **Nil-UUID sweep** (`controllers/nil_uuid_test.go`): every harness route (as an anonymous
  caller, a user and an admin) and every id-taking MCP tool is called once with a random
  UUID and once with the nil UUID, in the path, the query and the body, over a world where
  three users own a row of every kind. Both must give the same status, the nil UUID must
  not return another user's data, and it must not write tables the random id didn't. With
  the source guard `TestNoStructConditions` it holds the rule in
  [data-conventions.md](data-conventions.md#never-put-an-id-in-a-gorm-struct-map-or-inline-condition).
  A new user-owned model belongs in `seedNilUUIDWorld`.
- **Fault-injection sweep** (`controllers/fault_test.go`, scenarios in
  `fault_scenarios*_test.go`): `installFaultInjector` registers GORM callbacks that fail
  exactly the Nth database operation. Each scenario runs once cleanly to count its
  operations, then once per operation with that one failing, on a fresh harness. A
  panic fails the test; a 2xx answer despite the failure is *reported* (logged at the
  end), not failed, because many reads deliberately degrade; one that probably shouldn't
  deserves an issue. Scenarios are either HTTP requests or direct `call`s
  for background entry points (syncs, cron jobs). Each run drains the background work it
  started before the injector is disarmed, so the operation count includes it and faults
  land there too; a fault in background work (after the answer was given) is only
  checked for panics. The sweep is skipped under `-short`.
- **Upstream fault sweep** (`controllers/upstream_fault_test.go`): every fake provider
  handler calls `injectUpstreamFault` first, which fails exactly the Nth upstream request
  as a 500, a non-JSON 200, or a dropped connection. `TestUpstreamFaultSweep` replays each
  integration scenario once per request and mode; it must never panic. New fakes must
  call the hook. Fakes that talk to rate-limited providers must reset the client-side
  limiter (see `withStrava`), or a long run blocks in `stravaWait`.
- **Closed-database sweep** (`database/closed_db_test.go`): every exported function in
  `database/` is called with zero-value arguments against a closed database and must
  return an error, never panic. The call list is generated —
  `go generate ./database` runs `gen_closed_db_calls.go` (a `//go:build ignore` file).
  Regenerate after adding a function.
- **bcrypt cost** is `models.PasswordHashCost` (14), a var solely so the `controllers`
  tests can drop it to `bcrypt.MinCost` in `TestMain`; the password flows hash hundreds
  of times.
- **`auth/` tests** must install a **valid base64** signing key (see `withSigningKey`
  in `auth/auth_test.go`). `files.GetPrivateKey` regenerates *and persists* a key when
  it fails to decode, so a junk key makes a test write to the real config file.
- **`middlewares/` tests** use `gin.CreateTestContext` + `httptest.NewRecorder` (and
  `gin.SetMode(gin.TestMode)` in `TestMain`) to assert status codes, `WWW-Authenticate`
  challenges and abort behaviour without standing up the app.
- **Integration clients** (Strava, Hevy, Spotify) keep their endpoints in package-level
  **`var`s, not consts, purely so tests can point them at an `httptest` server** —
  nothing in the app reassigns them. Each provider has a stub helper that swaps the
  URLs (and any app credentials), captures the requests, and restores everything on
  `t.Cleanup`: `stubStrava`, `stubHevyAPI`, `stubSpotify`. Plex and Audiobookshelf
  need no such swap — their server URL is already a function argument. Test both what
  the client *sends* (auth header shape, paths, query params) and how it maps
  responses, especially the status codes that carry meaning: Strava's 400/401 →
  `ErrStravaSessionInvalid` (marks the connection broken) vs a transient 429/5xx, Hevy's
  401/403 → "key rejected", Spotify's 403 → `ErrSpotifyForbidden` (reason
  `not_allowlisted`). Every provider tags these as `ErrIntegrationAuth` vs
  `ErrIntegrationUnavailable`, so assert on `integrationErrorStatus(err)` too (see
  [integration-health.md](integration-health.md#classifying-failures)).
- **Password tests are slow** outside `controllers/`: bcrypt runs at cost 14, so each
  hash *and each comparison* costs about a second. `controllers/` lowers
  `models.PasswordHashCost` in `TestMain`; elsewhere keep the case list short and put
  anything extravagant behind `testing.Short()`.
- Add tests when finishing or refactoring a feature; for risky refactors, write a
  **characterization test** that pins current behaviour first. When fixing a bug,
  first confirm the new test **fails** against the unfixed code — a persistence bug
  like the dropped `false` in
  [data-conventions.md](data-conventions.md#gorm-drops-a-false-on-insert-when-the-field-has-default-true)
  passes a naive test that never reloads the row.

## Migrations

- **Schema** changes are applied at startup by GORM `AutoMigrate` — there are **no
  migration files**. Register every new model in `database.Migrate()`
  (`database/client.go`); that's the canonical list.
- **Data** migrations (backfills, format changes, clean-ups) are functions in the
  `database` package called at the end of `Migrate()`, after the `AutoMigrate`s. They
  must be self-limiting: safe to run on every boot. (`utilities/migrate.go` is the
  legacy MySQL-dump importer, not the place for new ones.)

## Portable SQL

Three backends must keep working: `sqlite`, `mysql` and `postgres`. Hand-written SQL
fragments (`Where`, `Joins`, `Select`, `Order`, `Group`) must run on all of them:

- **No identifier quoting.** Write `exercise_days.user_id`, not backtick- or
  double-quoted names. Every table and column is lowercase snake_case, which all three
  accept unquoted. A column named after a reserved word (`seasons.end`) is fine when
  qualified with its table.
- **Booleans are `true`/`false`**, never `1`/`0`: `Where("enabled = ?", true)`,
  `Update("used", true)`, `COALESCE(a.has_logo, false)`. Postgres rejects
  `boolean = integer`.
- **Parameters match the column type.** A text column takes a string
  (`strconv.Itoa(stravaID)` for `strava_id`); Postgres won't compare text with an
  integer.
- **No dialect-specific functions or column types.** Unbounded text is
  `size:4294967295` (longtext on MySQL, text elsewhere), not `type:longtext`. Custom
  `Valuer` types return a `string`, not `[]byte` (Postgres reads that as `bytea`).
- **`RowsAffected` counts matched rows**, on every backend: an UPDATE that writes the
  values already stored still reports 1. MySQL only does so because `Connect` (and
  `internal/testdb`) set `clientFoundRows=true`; by default it counts *changed* rows, and
  a re-save within the same millisecond of `updated_at` would fail every
  `RowsAffected != 1` check. Keep the flag on any new MySQL connection.
- **Whole-day date bounds are strings in the server zone**; see
  [data-conventions.md](data-conventions.md#date-range-bounds-are-strings--never-add-000-to-the-lower-bound).

The test suite runs on SQLite by default. Set `TRENINGHETEN_TEST_POSTGRES_DSN` (e.g.
`postgres://postgres:test@localhost:5432/treningheten?sslmode=disable`) or
`TRENINGHETEN_TEST_MYSQL_DSN` (e.g. `root:test@tcp(localhost:3306)/`) to run
`./database/` and `./controllers/` against a real server; each test gets its own schema
or database (`internal/testdb`). CI does both.

## Legacy & refactoring

Older code predates some of these conventions — most visibly `snake_case`/`PascalCase`
JS function names and a few loose HTTP status choices. Don't do sweeping renames for
their own sake. **When you meaningfully touch a function, bring it up to standard**
(camelCase, the error/response idioms above), and fix call sites in the same change.
Leave untouched legacy alone unless it's in scope.
