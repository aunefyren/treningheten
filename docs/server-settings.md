# Server settings (admin feature switches)

Instance-wide switches an admin flips at runtime on `/admin` → **Features**. They sit beside
`config.json`, which is read once at startup and holds what must be known before the server
runs (database, keys, integrations). A setting here takes effect on the next request; no
restart.

Today there is one: **Wrapped** (year in review, [wrapped.md](wrapped.md)), on by default.

## Storage

`models.ServerSettings`, one row with the fixed id `database.ServerSettingsID`, created on the
first save. Until then there is no row and `GetServerSettings` returns the zero value, so **every
field is named so that false is the default**: `WrappedDisabled`, not `WrappedEnabled`. (A
GORM bool with `default:true` would also turn a saved `false` back into `true` on insert.) The
API words features positively (`wrapped_enabled`).

There is no cache: every check is one primary-key read, so the switch applies at once and
there is nothing to keep in step.

## API

| Route | Who | |
|---|---|---|
| `GET /api/auth/settings` | any signed-in user | `{"settings": {"wrapped_enabled": true}}` — what pages need to know to hide a feature. |
| `PUT /api/admin/settings` | admins | `{"wrapped_enabled": false}`; `400` without the field. Answers with the new settings. |

Pages read them through `getServerSettings(callback)` in `functions.js`: one request per page,
shared by every caller, and **every feature off** if the request fails, so a switched-off
feature never shows by mistake. The server fails the same way: `WrappedEnabled()` counts a
failed read as off.

## What "off" means for Wrapped

Off for everyone, admins included (no preview):

- the front-page banner is not shown (`loadWrappedBanner`);
- the "Year in review" panel on `/statistics` → Overview stays hidden;
- `GET /api/auth/wrapped` and `/api/auth/wrapped/ai` answer `404` "Wrapped is turned off.";
- the `/wrapped` page redirects to `/` (`pageGuards` in `main.go`), so old links and bookmarks
  land on the front page.

A page that a setting can switch off is added to `pageGuards`; its API handlers start with a
`require…Enabled` check like `requireWrappedEnabled`.
