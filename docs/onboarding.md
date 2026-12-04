# Onboarding

A new member is walked through setting up their account before the app opens: joining a
season, bringing in workouts, leaving out activities that shouldn't count toward the goal,
heart rate, and notifications.
Onboarding is a [takeover](takeover.md): until it's finished, every page sends the user to
`/onboarding` and the API answers other routes with `403 {"pending_flow": "onboarding"}`.
Planned in #20.

## From invite to front page

1. **The invite.** An admin generates an invite on `/admin` and can pick a season for it to
   suggest ([invites.md](invites.md)). The link is `/register?invite=CODE`.
2. **Registering logs you in.** `POST /api/open/users` answers `201` with a token set, the
   same shape as login (`data.access_token`, `expires_in`, …) and the refresh cookie.
   `register.js` stores the session and goes to `/`.
3. **Verify, if e-mail is on.** `get_login` sees `pending_flow: "verify"` and sends the user
   to `/verify`. After verifying they go to `/` again.
4. **Onboarding.** `pending_flow: "onboarding"` sends them to `/onboarding`.
5. **Done.** The last step calls `POST /api/auth/onboarding/complete`, which sets
   `users.onboarded_at`, and goes to `/`. From then on, a debt is the only takeover left.
   The front page doesn't offer Wrapped to an account this new
   ([wrapped.md](wrapped.md#where-it-is-offered)).

Every step can be passed without filling anything in. Finishing never depends on what was
answered.

## Who goes through it

`users.onboarded_at` decides: `NULL` means onboarding is pending.

- **New accounts** start with `NULL`.
- **Existing accounts** were marked onboarded when the column was added: `Migrate()` checks
  for the column before `AutoMigrate`, and only on the boot that adds it sets
  `onboarded_at = created_at` for every user (`backfillOnboardedAt`). A later boot never
  touches it, so someone who registers and leaves halfway is still in onboarding after a
  restart.
- **Only web sessions are held.** Personal access tokens and third-party OAuth clients are
  exempt, as for every takeover ([takeover.md](takeover.md#the-lock)).

## API

| Route | What |
| --- | --- |
| `GET /api/auth/onboarding` | Where the user stands: `first_name`, `onboarded_at`, `invite_season`, `joinable_seasons`, `joined_seasons` (not over yet), `strava_enabled`/`strava_connected`, `hevy_enabled`/`hevy_connected`. |
| `POST /api/auth/onboarding/complete` | Ends onboarding. Calling it again keeps the first time. |

`invite_season` is the season the user's invite suggested, but only while it is one they can
still join (it's taken from `joinable_seasons`). Once they've joined it, or it has started and
doesn't allow late joining, it is `null`.

The steps save through the endpoints the rest of the app uses. Those routes are in the
onboarding allowlist (`middlewares.FlowAllowedRoutes`): validate, settings, the two
onboarding routes, `GET users/:user_id`, `GET seasons/:season_id`, `POST goals`,
`activity-goal-settings`, the Strava and Hevy connect routes, `PUT
users/:user_id/training-profile`, `GET hr-zone-systems`, and `POST notifications/subscribe`.

## The steps

`web/html/onboarding.html` and `web/js/onboarding.js`, built with `takeoverMount`. Which steps
appear depends on the state:

| Step | Shown when | Saves through |
| --- | --- | --- |
| Welcome | always | — |
| Season | there's a season to join, or the user has joined one | `POST /api/auth/goals` |
| Bring in your workouts | Strava or Hevy is enabled on the server | Strava's authorize round trip; `POST users/:id/hevy` |
| Anything that shouldn't count? | Strava or Hevy is enabled | `activity-goal-settings` |
| Your heart rate | Strava or Hevy is enabled | `PUT users/:id/training-profile` |
| Notifications | the browser supports push | `POST notifications/subscribe` |
| You're all set | always | `POST onboarding/complete` |

- **Season.** The invite's season is preselected. Without one, the joinable seasons are a
  list to pick from. The form below it (weekly goal, compete, the prize and the saved-workouts
  rule) is `web/js/goal-form.js`, shared with `/registergoal`. "Join season" posts the goal;
  Skip leaves without one. Once joined, the step says "You're in" and Back no longer
  re-submits.
- **Bring in your workouts.** Only the integrations the server has enabled. Connecting Strava
  leaves for Strava's authorize page with `state=onboarding`, and the callback
  (`web/js/oauth.js`) returns to `/onboarding` instead of `/`
  ([strava.md](strava.md#connecting-an-account-oauth-login)). `/oauth` is therefore one of onboarding's pages in
  `FLOW_PAGES`, so the lock doesn't bounce the callback.
- **Anything that shouldn't count?** The activity-type exclusions from `/account`, shared
  through `web/js/goal-counting.js`. The step is worded around leaving things out: everything
  counts unless the member removes it.
  - **Walks start out excluded.** Registering stores a "Walking doesn't count" goal setting
    (`excludeWalksByDefault` in `controllers/user.go`), so the step opens with Walking as a
    chip the member can remove. It is an ordinary setting, the same as one made on
    `/account`. When the Walking activity type can't be found, the default is skipped and
    logged; registration doesn't fail over it.
- **Your heart rate.** Birth date, max and resting heart rate, and the zone system with its
  zone preview (`web/js/hr-zones.js`, shared with `/account` → Training). Continue saves only
  when something was filled in or the zone system was changed, so passing through leaves the
  zones automatic. The per-sport maxes stay on `/account`. The step comes with the import
  steps, since imported workouts are where heart-rate data comes from.
- **Notifications.** The permission request is made inside the button's click, as browsers
  require. Permission belongs to the browser, not the account: a browser that already allowed
  notifications for another account still offers "Turn on notifications", which subscribes
  this account (`POST notifications/subscribe` stores a row per account and endpoint). The step
  only counts as done once this account has subscribed. Showing the step marks the front page's push prompt as dismissed on this device,
  since the question has been asked. When permission was denied, the step explains where to
  allow it.

**Resuming.** The current step is stored in `localStorage` under
`trh_onboarding_step_<userID>` and cleared on finishing. A reload, or the Strava round trip,
comes back to the same step. Since every step has already saved, nothing has to be entered
again.

## Tests

- `controllers/onboarding_test.go`: register through an invite with a season, the lock and
  validate, the state before and after joining, finishing and finishing again; an invite
  without a season; invite creation with a nil, unknown or finished season.
- `database/onboarding_test.go`: the backfill runs only on the boot that adds the column; the
  invite's season and recipient.
- `middlewares/flow_test.go` (`TestOnboardingTakeover`): onboarding outranks a debt, only web
  sessions are held, and the debt takes over once onboarded.
- The test harnesses create users who are already onboarded (`makeAuthUser`, `h.user`), so
  existing tests aren't held. A test that registers through the API calls
  `/onboarding/complete` first. The Docker seed scripts do the same.
