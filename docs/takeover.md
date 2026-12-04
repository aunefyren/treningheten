# Takeovers (pending flows)

Some things have to be finished before you can use the app: verifying your e-mail, setting
up a new account, or spinning the wheel for a week you missed. These are **takeovers**: a
full-screen page with no navbar, and no other page opens until it's done. Wrapped looks the
same, using the same shell, but it isn't a takeover: you can close it. Planned in #97;
onboarding in #20 ([onboarding.md](onboarding.md)).

There are two parts. The **lock** is enforced in the backend. The **shell** is the shared
frontend frame that the takeover pages (and Wrapped) are built in.

## The lock

A user has at most one **pending flow** at a time. When more than one applies, this order
decides which one is reported:

| Flow | Pending while | Page | Locks |
| --- | --- | --- | --- |
| `verify` | SMTP is on and the account isn't verified | `/verify` | every token |
| `onboarding` | `users.onboarded_at IS NULL`: a new account that hasn't finished [onboarding](onboarding.md) | `/onboarding` (and `/oauth`, for the Strava round trip) | web sessions only |
| `debt` | the user lost a week and hasn't spun yet: a debt with `loser_id` = them and `winner_id IS NULL` (`database.GetUnchosenDebtForUserByUserID`) | `/wheel` | web sessions only |

While a flow is pending, `middlewares.Auth` answers every `/api/auth/*` and `/api/admin/*`
request with

```json
403 {"error": "you must spin the wheel for your debt", "pending_flow": "debt"}
```

except for the routes listed for that flow in `middlewares.FlowAllowedRoutes` (gin
`FullPath()` values). Those are the routes the flow's page calls. The verify error text is
always `"you must verify your account"`, because older clients match on it. Verify has no
allowlist: verifying happens on open routes.

- **Only web sessions are locked by the takeovers.** These are access tokens issued to the
  first-party client (`treningheten-web`), or with no client at all. Personal access tokens
  and third-party OAuth clients (MCP among them) are exempt. An integration shouldn't stop
  working on Monday morning because its owner has a wheel to spin, and those clients couldn't
  show the wheel anyway. Verify is the exception: it locks every token type, as it always did
  (`middlewares.Authenticate` too).
- **The cost.** For a web session, each request adds one indexed query for an unchosen debt.
  The account checks (enabled, verified, onboarded) share one read of the user row.
- **`POST /api/auth/tokens/validate`** is allowed in every flow and returns `pending_flow`
  (`""` when there is none). Every page calls it on load through `get_login`.
- **When a flow ends:** it lifts as soon as its condition is gone. Spinning the wheel sets
  `winner_id`, finishing onboarding sets `onboarded_at`, and the next request goes through.

### Adding a flow

1. Add the constant and its error text in `middlewares/flow.go`, and decide it in
   `pendingTakeover`, in priority order.
2. List the routes its page calls in `FlowAllowedRoutes`. `TestFlowAllowedRoutesExist`
   fails on a path that isn't registered. A route the page calls but you forgot to list
   locks the page out of its own data: that shows up as a 403 in the harness screenshot's
   console errors.
3. Map the flow to its pages in `FLOW_PAGES` (`web/js/functions.js`). The value is a list:
   the first entry is where the user is sent, and the others are pages the flow passes
   through and that must not bounce (onboarding's `/oauth`).
4. Build the page on the shell (below).

## The frontend

- **`get_login`** (`web/js/functions.js`) reads `pending_flow` from the validate response
  (verify arrives as the 403 body). If the user isn't on that flow's page, it sends them
  there (`goToPendingFlow`). On the flow's page, it loads the page as usual.
- **Mid-session.** A flow can start while a page is open: the Monday debt arrives while
  someone is on `/statistics`. `functions.js` therefore wraps `XMLHttpRequest.prototype.send`
  once. Any API answer that is a 403 carrying `pending_flow` sends the user to that flow's
  page, whichever code made the request.
- **The flow pages:**
  - `/verify` asks for the e-mailed code. After verifying, it goes to `/`, and `get_login`
    routes on from there.
  - `/onboarding` walks a new member through the setup steps ([onboarding.md](onboarding.md)).
  - `/wheel` without `?debt_id=` opens the user's first unspun debt (`GET
    /debts/unchosen`), and goes to `/` when there is none. After the spin, Continue loads
    `/wheel` again, which moves on to the next unspun wheel or home.
  - The wheel page is also where anyone in the season replays a spun wheel. It isn't locked
    then: the way out is Close instead of Log out.
- **Pages on the shell that aren't locks:** `/register` (the way out is Log in instead) and
  `/registergoal?season_id=` (one step with the shared join form, Close, and Join season;
  an unknown, finished or closed season gets a message with a way to the front page).
- **The front page** no longer swaps its hero for a "spin the wheel" prompt. A user with an
  unspun wheel never gets that far.

## The shell

`web/css/takeover.css` and `web/js/takeover.js`. The look is described in the
[style guide](styleguide.md#takeover-shell).

A takeover page's HTML keeps the hidden `#nav` (`functions.js` looks up its elements) and
has one

```html
<main role="main" class="takeover" id="takeover" data-exit="logout|close|login"
      data-label="Verify your account" data-app="{{.appName}}"></main>
```

`takeover.js` must be the first script the page loads. Its `DOMContentLoaded` handler
builds the frame inside `<main>`: the header with the app mark and the way out, the progress,
the step area, `#response` and `#pyro`, and the action row. It runs before the page's own
bootstrap, so `info()`/`error()` work from the page's first line.

The page then calls:

- **`takeoverMessage(html, options)`**: one panel, with no progress and no action row
  (verify, the wheel).
- **`takeoverMount({steps, startAt, story, onStep, onFinish})`**: a sequence. Each step is
  `{key, html, className, top, fireworks, done, nextLabel, canSkip, back, hideActions,
  onShow(el), next(el)}`.
  - `next()` may return a promise. Continue waits for it, stays on the step when it
    rejects, and marks the step done when it resolves. Skip moves on without calling it.
  - `done` is the step's own state (onboarding's season step uses it to not join twice).
    The progress doesn't show it: it ticks the steps behind the current one and leaves the
    ones ahead empty, so a tick never sits ahead of where you are.
  - Continue on the last step calls `onFinish`.
- **`takeoverSetExit("logout" | "close" | "login")`** switches the way out at runtime. The
  wheel page uses Log out while it holds the user and Close otherwise. `login` ("Log in
  instead") is for pages built on the shell for people who aren't logged in: `/register`.

**Story mode** (`class="takeover takeover--story"`) is how Wrapped tells its year: progress
hairlines across the top, a ✕, tap zones (the left third goes back, the rest goes forward),
swipe, the arrow keys and Escape, and no action row. The slides bring their own buttons.
