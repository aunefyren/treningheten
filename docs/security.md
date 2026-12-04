# Security hardening

Cross-cutting defences that don't belong to any one feature. Feature-local security
notes live with the feature: OAuth flow properties in [oauth.md](oauth.md), token
scopes in [pat.md](pat.md), outbound-request vetting in
[media.md](media.md#outbound-request-safety), the credential-serialization rule in
[conventions.md](conventions.md#never-serialize-a-credential).

The assumed threat model is a self-hosted instance with several invited users who do
**not** fully trust each other, plus the public internet reaching `/api/open`,
`/api/oauth` and `/mcp`.

## Rate limiting and the password-hash budget

`middlewares/ratelimit.go`. All state is in-memory and per-process: Treningheten is a
single binary, so there is no second instance to share counters with, and a limiter
that survives a restart isn't worth a Redis dependency. The goal is to make credential
stuffing slow and to keep a handful of clients from burning every core — not to be an
exact accountant.

Limits are **code constants, not config**. They are generous enough that a real user
never meets them, and an operator who needs different numbers is better served by the
reverse proxy in front.

| Surface | Limit | Keyed by |
| --- | --- | --- |
| `POST /api/oauth/token` | 20 / 5 min | client IP |
| `/api/open/*` (register, reset request, reset-code check, verification) | 15 / 5 min | client IP |
| `POST /api/oauth/register` (RFC 7591 DCR) | 5 / hour | client IP |
| password grant failures | 5 / 15 min, then locked | account (submitted e-mail) |

Blocked requests get **429** with a `Retry-After` header. The account lockout is
counted per e-mail address so an attacker rotating IPs still cannot grind one account,
and it is cleared on a successful login, so a user who eventually remembers their
password is not punished. The lock lifts as failures age out of the window rather than
on a separate timer — one clock to reason about.

### The password-hash budget

bcrypt runs at cost 14 (`models/user.go`), which is deliberately about a second of a
core. That is a good property against offline cracking and a liability when it is
reachable unauthenticated: without a cap, enough simultaneous logins saturate the box
*even while every individual caller stays inside its rate limit*.

So every bcrypt hash or compare goes through `middlewares.AcquirePasswordCostSlot()`,
a semaphore sized at half the machine's cores (minimum one). A caller that cannot get
a slot within 5 seconds is shed with **503** and a `Retry-After` — the alternative is
an unbounded queue of second-long operations. Call sites: the OAuth password grant,
registration, the password reset, and the account update.

**If you add a code path that hashes or compares a password, take a slot around it.**

### Client IP trust

The limiters key on `context.ClientIP()`, and Gin trusts every proxy by default — so
without configuration a caller could send their own `X-Forwarded-For` and get a fresh
budget per request, defeating the whole thing. `main.go` therefore calls
`SetTrustedProxies(trustedProxyCIDRs)`, limiting trust to loopback and the private
ranges (the normal reverse-proxy-on-the-same-host/Docker-network deployment).

**Consequence:** a reverse proxy on a *public* address is not trusted, so every request
through it is attributed to the proxy's IP and shares one budget. Such a deployment
needs its proxy's range added to `trustedProxyCIDRs`.

## Security response headers

`middlewares/headers.go`, `SecurityHeaders(externalURL)`, sent on every response:

| Header | Value | Why |
| --- | --- | --- |
| `X-Content-Type-Options` | `nosniff` | no MIME sniffing of served files |
| `X-Frame-Options` | `DENY` | clickjacking; nothing in `web/` frames the app |
| `Content-Security-Policy` | `middlewares.ContentSecurityPolicy` | the strict policy below; structural mitigation for the `innerHTML` XSS class. Its `frame-ancestors 'none'` is the modern equivalent of `X-Frame-Options` |
| `Referrer-Policy` | `strict-origin-when-cross-origin` | no full URLs to other origins |
| `Strict-Transport-Security` | `max-age=31536000` | only when the configured external URL is `https` |

### Strict Content-Security-Policy

`middlewares.ContentSecurityPolicy` is one constant: `default-src 'self'`, `script-src 'self'`,
`style-src 'self'`, `font-src 'self'`, `img-src 'self' data: blob:`, `connect-src 'self'`,
`object-src 'none'`, `base-uri 'self'`, `form-action 'self'`, `frame-ancestors 'none'`, plus
these external origins, each really used by `web/`:

- `https://fonts.googleapis.com` (style) and `https://fonts.gstatic.com` (font): Google Fonts.
- `https://cdnjs.cloudflare.com` and `https://unpkg.com` (script, style): Chart.js and Leaflet.
- `https://*.tile.openstreetmap.org` (img): Leaflet map tiles.
- `https://i.scdn.co` (img): Spotify cover art, passed through by the API.

It is **enforced** with **no `report-uri`** (no unauthenticated write route): a blocked
handler, style or script fails silently on the page and logs a
"Content-Security-Policy" violation in the browser console. No `'unsafe-inline'` for
scripts *or* styles, so injected markup can neither run code nor restyle the page. It
shipped report-only first (#66) while every page was refactored (#67 to #70), then was
enforced (#71); [#52](https://github.com/aunefyren/treningheten/issues/52) tracks the work.

Rules for `web/` (`TestWebAssetsAreCSPClean` in `web_csp_test.go` enforces them on
`web/html` and `web/js`, skipping the vendored `Winwheel.js` and `TweenMax.min.js`):

- **Handlers:** no `on*=` attributes and no `javascript:` URLs. Use `addEventListener`, or
  for JS-built markup `data-action="..."` plus `data-*` arguments on the element, dispatched
  by `on_action(container, handlers, eventName)` in `functions.js`. Each page binds its
  actions once in a `bind<Page>Actions()` called from its `DOMContentLoaded` bootstrap, one
  `on_action(document.body, ...)` per event type (`click`, `change`, `input`, `submit`,
  `keyup`, `focusin` since `focus` doesn't bubble). Action names are per event table, so an
  input can map one name to different handlers for `input` and `change`; a `submit` or
  `href="#"` handler calls `event.preventDefault()` itself. Shared actions in
  `functions.js`, which pages must not redefine: `openURL`, `replaceURL` and `openTab`
  (target in `data-href`; `openTab` opens without an opener). `gear-shared.js` binds its
  own `createGear`/`deleteGear`/`updateGearField`.
- **Styles:** no `style=` attributes in HTML or JS-built markup, no style elements, and no
  `setAttribute('style', ...)` or `style.cssText`. Use classes (`web/css/*.css`) and the
  `hidden` attribute (a global `[hidden] { display: none !important; }` in `base.css` makes
  it win over component `display` rules). Setting `element.style.x = ...` (CSSOM) is
  allowed. Values computed per item go in typed data attributes that a `MutationObserver`
  in `functions.js` applies through the CSSOM as soon as the markup is inserted:
  `data-width` (a percentage), `data-bg-color`, `data-bg-image` (a URL) and
  `data-cat-color` (the `--cat-color` property). Add a key to `DATA_STYLES` for a new one;
  never a free-form style string.
- **Images:** no `onerror=`. `data-fallback="placeholder"` swaps in the local placeholder,
  `"hide"` hides the image and `"glyph"` replaces it with the text in `data-glyph`
  (one capturing `error` listener in `functions.js`).
- **Scripts:** no inline `<script>` blocks. A page's init lives in its own JS file and runs
  on `DOMContentLoaded`; carry template values via `data-*` or `<meta>`.
- **No `eval`:** libraries must be given functions, not code strings (Winwheel callbacks).
- **Libraries:** Chart.js would inject a style element, so `functions.js` sets
  `Chart.platform.disableCSSInjection` and the Chart.js pages link its `Chart.min.css`.
  Check a new library for injected style elements, `eval` and inline handlers.
- **Service worker:** `service-worker.js` is served with the same policy, and a worker's
  own `fetch()` calls fall under `connect-src 'self'`. Its `fetch` handler therefore
  ignores cross-origin requests and lets the browser load them under the page's policy;
  intercepting them blocked Chart.js, Leaflet, map tiles and Google Fonts in the
  installed PWA.

HSTS is conditional because sending it from a plain-HTTP instance would be meaningless
at best, and it pins browsers to HTTPS for a year once seen. It omits `includeSubDomains`
and `preload` because self-hosted instances often share a parent domain with other
services. TLS is normally terminated by a reverse proxy, which is why the decision keys
on the configured external URL rather than the request.

**Registration order matters.** Gin freezes a route's handler chain when the route is
registered, so `router.Use(SecurityHeaders(...))` sits in `initRouter` right after
`SetTrustedProxies` and above every route and group. `TestInitRouterSendsSecurityHeaders`
(`main_test.go`) checks an API route and templated pages against the real router.

## Password changes end existing sessions

`database.RevokeAllRefreshTokensForUser` revokes every live refresh token for a user in
one statement. It is called from both password-change paths:

- `APIUpdateUser` (`POST /api/auth/users/:user_id`) — only when a new password was actually
  submitted, and **before** the handler issues its fresh token set. The caller's own
  session therefore survives (the frontend stores the pair the handler returns) while
  every other session dies.
- `APIChangePassword` (`POST /api/open/users/password`, the reset-code flow) — the
  user isn't logged in here, so nothing is re-issued and every session ends.

Without this, a refresh token an attacker obtained before the change keeps minting
access tokens for its full 30-day lifetime, and "I was compromised, so I changed my
password" achieves nothing.

**Personal Access Tokens deliberately survive a password change.** They are separate,
explicitly-created credentials that a user may have wired into scripts or an MCP
client; silently breaking them on a password change would be surprising. They are
listed and revocable in the "Developer access tokens" section of `/account` — see
[pat.md](pat.md).

## Config file permissions

`config/config.json` holds the JWT signing key, the database password, the SMTP
password, `Media.TokenKey` (which decrypts every stored provider credential) and the
VAPID private key. It is written `0600` inside a `0700` directory
(`files.SaveConfig`, `configFileMode` / `configDirMode`).

`os.WriteFile` only applies its mode when it *creates* the file, and `MkdirAll` only
when it creates the directory — so `SaveConfig` also `chmod`s both explicitly on every
save. Without that, an install that predates this change would keep its world-readable
`0644` secrets forever. The chmod failures are logged, not fatal: a bind mount or a
Windows host may not honour the change, and that shouldn't stop the app from starting.

## The admin scope is reserved; DCR needs MCP (#18)

`POST /api/oauth/register` is unauthenticated, and `admin` used to be registrable, so a
third-party client could be granted `admin` if an admin approved consent. Now `admin` is
reserved for the first-party client and Personal Access Tokens: registration never grants
it, `narrowScope` drops it for any non-first-party client (even one registered earlier with
it stored), the refresh grant drops it from a non-first-party chain at its next rotation,
and discovery no longer advertises it. Dynamic client registration also returns `404`
(and the metadata omits `registration_endpoint`) unless `mcp_enabled` is on, and a daily
job deletes registrations older than 7 days with no live refresh token. See
[oauth.md](oauth.md).

## Confidential OAuth clients must present their secret

`OAuthClient.Public` is tagged `default:true`. GORM leaves a `false` zero value out of the
`INSERT`, so until 2026-09-29 every dynamically registered *confidential* client
(`token_endpoint_auth_method` other than `none`) was stored with `public = true` — and
`resolveClient` skips the secret check for public clients. Any caller knowing such a
client's id could use it with any secret or none. (PKCE was still required for the code
grant, and a valid code or refresh token was still needed, so the secret was a lost layer
rather than the only one.)

Two fixes: `database.CreateOAuthClient` writes `public` explicitly after the insert (see
[data-conventions.md](data-conventions.md)), and `resolveClient` now demands the secret
whenever a secret hash is stored, whatever `Public` says — which also covers rows written
before the fix, without a data migration. Tests: `database.TestCreateOAuthClientStoresConfidentialClientsAsConfidential`
and `controllers.TestOAuthConfidentialClientRegistration` (including a deliberately
mis-stored legacy row).

## Pending flows lock the API, not just the page (#97)

An unverified account, or a web session whose owner has a wheel to spin, gets 403 with
`pending_flow` on every `/api/auth/*` and `/api/admin/*` route except the few that the
flow's page needs (`middlewares.FlowAllowedRoutes`). The frontend redirect is only a
convenience: the lock holds against a hand-made request too.

The debt lock deliberately exempts personal access tokens and third-party OAuth clients. An
unspun wheel is a social obligation, not a security state, and breaking a user's MCP client
over it would be out of proportion. Verify keeps locking every token type. Details:
[takeover.md](takeover.md).

## Same-origin only, no CORS

The web UI is served from the same origin as the API, and MCP/OAuth clients are not
browsers, so the app registers no CORS middleware and the API sends no
`Access-Control-Allow-*` headers (`TestInitRouterSendsNoCORSHeaders`). Adding CORS later is a
deliberate design change: use an explicit origin allow-list registered above the route
groups, never a wildcard with credentials.

## Accepted risks

Deliberate trade-offs, recorded so they aren't rediscovered as findings:

- **Limiter state is in-memory.** A restart forgives every counter, and limits are code
  constants rather than config (see [Rate limiting](#rate-limiting-and-the-password-hash-budget)).
- **`media.allow_private_targets` defaults to `true`.** A LAN or loopback Plex is the
  normal deployment and `false` would break existing installs on upgrade. With it on, an
  authenticated user can still probe the host's own network — the Audiobookshelf connect
  errors stay a coarse port oracle, kept because they are useful when a URL is wrong. An
  instance with untrusted users should set it to `false`. Revisit if a guided setup ever
  ships that could ask. See [media.md](media.md#outbound-request-safety).
- **`/api/admin/exercise-days` returns every user's full day tree** — private sessions,
  notes, raw `latlng` streams and the listening timeline. An admin has direct DB access
  anyway, so withholding it at the API would be theatre. The remaining concern is size:
  the response is unbounded and inlines every stream blob, so it wants a date bound
  eventually on memory/latency grounds.
- **Achievements have no share gate** (`APIGetAchievements?user=<id>` ignores both share
  toggles). They read as public trophies.
- **Imported GPS has no privacy-zone concept.** Strava applies privacy zones to its own
  map rendering, not to the streams API, so a stored `latlng` track starts at the user's
  front door. Self-scoped everywhere today — **do not add any "share this route" feature
  without addressing this first.**

## Audited and found sound

From the 2026-08-29 security audit and the 2026-09-03 privacy audit, so a later pass
doesn't re-derive them:

- **SQL injection** — no string-built queries in `database/`; everything is GORM with bound
  parameters. The one `fmt.Sprintf` into SQL (`CREATE DATABASE` in `database/client.go`)
  takes its value from config, not a request.
- **Path traversal on images** — `safeImageFilePath` (`controllers/image.go`), with the
  filename built from the *parsed* UUID rather than the raw parameter.
- **OAuth authorization-code flow** — exact-match redirect URI, mandatory PKCE S256,
  constant-time verifier comparison, single-use codes consumed atomically, code bound to
  the issuing client, scope narrowed to the client's grant (`controllers/oauth_authorize.go`).
- **Refresh-token transport** — the first-party web client's 30-day refresh token lives only
  in the server-set `treningheten_rt` cookie (`HttpOnly; SameSite=Strict; Path=/api/oauth`,
  `Secure` on HTTPS) and is omitted from response bodies, so an XSS cannot read it. The
  1-hour access token stays in a JS-readable cookie for `<img>` requests. See
  [oauth.md](oauth.md#first-party-web-login-password-grant).
- **Refresh-token lifecycle** — rotation with reuse detection revoking the whole chain;
  admin status re-derived from the DB on each refresh (`auth/auth.go`).
- **Credential encryption at rest** — AES-256-GCM, random nonce per encryption, correct
  length checks (`utilities/crypto.go`).
- **Ownership scoping** — the `…ByIDAndUserID` pattern covers operations, operation sets,
  exercises, gear, weights, PATs and media sync. Pointer-returning getters must return
  `nil` on a miss (see [conventions.md](conventions.md#a-not-found-getter-must-return-nil-and-the-caller-must-check-it)).
- **Nil-UUID ids** (2026-11-02) — GORM drops zero-valued fields from struct conditions, so
  a nil-UUID id would erase the id filter of any `Where(&models.X{ID: id})`. No query is
  written that way, and the guard tests in
  [data-conventions.md](data-conventions.md#never-put-an-id-in-a-gorm-struct-map-or-inline-condition)
  keep it so: every route and MCP tool answers the nil UUID like any unknown id.
- **Admin enforcement** — `Auth(true)` requires both the admin scope on the token and a
  live `admin` flag on the DB row; read-only scopes are blocked from write methods
  (`middlewares/auth.go`).
- **MCP** — authenticated, scope-checked, and every tool closes over the authenticated
  `userID` rather than taking one as an argument.
- **Password reset codes** — 16 random uppercase chars (~82 bits), 24h expiry, rotated on
  use; the request endpoint answers identically whether or not the account exists.
- **CSRF** — the API authenticates from the `Authorization` header, not the cookie. The one
  cookie-accepting group, `AuthImageReadOnly`, is GET-only and `SameSite=Strict`.
- **Social feeds** — all three go through `buildActivitiesFromExerciseDays`, which drops
  private sessions, and `share_activities = true` is enforced **in SQL**
  (see [activity-feed.md](activity-feed.md)). Season activities also require the caller to
  hold a goal in the season.
- **`ShareStatistics`** is not nil-ed by `CensorUserObject`, so that gate genuinely works.
- **Ollama greeting** — generated and cached per user, served only to its subject, so the
  private-session data in its prompt never reaches anyone else.

## Shipped audit fixes

Audit findings keep their `S<n>` numbers so commit messages and code comments keep
resolving. Fixed in the 2026-09-03 privacy pass:

- **S15 — the user censor is an allowlist type.** `CensorUserObject` used to return a
  redacted `models.User`, a blocklist: every field added to `User` later reached every caller
  until someone remembered to censor it, and `BirthDate`, `MaxHeartrate`, `RestingHeartrate`
  and `ObservedMaxHeartrate` had leaked that way. It now returns `models.PublicUser`, an
  explicit allowlist of the fields the frontend reads off another user. The read DTOs
  (`GoalObject`, `ExerciseDayObject`, `Activity`, `DebtObject`, `WheelviewObject`,
  `UserWithTickets`, `InviteObject`) carry `PublicUser`; the raw GORM rows keep `models.User`
  with their `User` association marked `json:"-"`. Server-side code that genuinely needs the
  full row uses `GetAllUserInformation`. `assertOnlyPublicFields`
  (`database/user_censor_test.go`) pins the key set. Rules in
  [conventions.md](conventions.md#never-serialize-a-credential).
- **S14 — private sessions don't surface as itemised profile statistics.** Counts, sums and
  streaks still include them (so the profile agrees with the season leaderboard), but the
  **Tops**, which name one session and its date, exclude them. A window with fewer than
  `userStatisticsMinSampleSize` (3) sessions of the headline activity is withheld whole
  (`publishWindow` returns nil), since one session's distance, longest and total time are
  that workout said three ways. The headline pick falls back from the past month to all-time
  when the month is too thin (`chooseHeadlineAction`), and the client shows an explicit empty
  state. Tests in `controllers/user_statistics_privacy_test.go`; behaviour in
  [data-model.md](data-model.md).
- **S16 — the Plex artwork proxy rejects dot-segments.** `plexArtworkPathAllowed` matches
  `^/library/[A-Za-z0-9/._-]+$` and rejects any `..` outright, since Go's HTTP client doesn't
  clean request paths. The Audiobookshelf cover proxy (`APIGetAudiobookshelfCover`) takes only
  an item id matching `^[A-Za-z0-9_-]{1,64}$` and builds the one path
  `/api/items/{id}/cover` itself, so no path or query can be injected. Both proxies fetch
  from the requesting user's own stored server through the media destination policy, and
  relay only a `200` with an `image/*` content type (`streamProxiedImage`), with `nosniff`,
  so a server's HTML or JSON is never served from our origin. Tests in
  `controllers/media_api_test.go`.
- **S10 — DB and SMTP passwords no longer travel as argv.** `parseFlags` reads the
  `dbpassword` / `smtppassword` environment variables (`resolveSecret`; precedence: explicit
  flag > env var > config file). `entrypoint.sh` builds its arguments with `set --` and
  `exec "$@"` (every value quoted, so a value with spaces or `--flag` text cannot split or
  inject arguments) and no longer passes the two passwords; the inherited environment
  carries them, readable only by the same user or root, unlike `/proc/<pid>/cmdline`. The
  `--dbpassword` / `--smtppassword` flags remain for non-Docker use but are visible in the
  process list. Test: `TestResolveSecret` in `main_test.go`.
- **S11 — `GET /api/auth/users/:user_id/activities` fixed in both halves at once.** The gate
  read a censored user with `ShareActivities` nil-ed (so it 403'd everyone), and the filter
  behind it kept *other* users' days. Fixing either half alone would have turned a dead
  endpoint into a leaking one. It now uses the SQL-scoped
  `GetExerciseDaysForSharingUsersInListUsingDates` for the requested user, with the explicit
  gate kept as defence in depth.

Fixed 2026-11-02:

- **Stored XSS through action names (2026-11-02).** Any user can create a global action,
  and the exercise picker built `onclick="selectActionForOperation('…', '${action.name}')"`
  plus the visible label from the raw name, so a name like `x');alert(1);//` or an `<img
  onerror>` ran in every other user's session. The picker now escapes the label and passes
  the name through `data-action-name`; action logo paths use `encodeURIComponent`;
  `APICreateAction` refuses markup and quote characters (`models.ValidActionName`). The
  Hevy profile link got the same treatment: it is passed via `data-href`, and
  `hevyProfileURL` only stores an absolute `https` URL. Same bug class as a wish-URL
  advisory in a sibling project; rule in
  [conventions.md](conventions.md#frontend-vanilla-js-conventions).

## Toolchain patch drift (S12, #15)

Shipped binaries and images are built with a current Go patch: the `Dockerfile` builder uses
the floating `golang:1.26-alpine` (runtime `alpine:3.24`), and `release.yaml` pins the latest
1.26.x patch because `wangyoucao577/go-release-action` builds the download URL from
`goversion` verbatim, so a floating `1.26` does not resolve. Bump that pin on each Go
patch release. The `govulncheck` job in `go.yml` runs `govulncheck ./...` on Go `1.26.x` and
fails CI on any reachable vulnerability. `go.mod`'s `go 1.26.0` is only the minimum language
version, not the build toolchain.

## Still open

Tracked as GitHub issues with the
[`security` label](https://github.com/aunefyren/treningheten/issues?q=is%3Aissue+label%3Asecurity).
