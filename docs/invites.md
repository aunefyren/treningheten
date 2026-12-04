# Invites

Registration needs an invite code. Admins generate codes on `/admin` (the **Invites**
module: `POST /api/admin/invites`, listed by `GET /api/admin/invites`, withdrawn with
`DELETE` while unused). There is no invite e-mail; the admin shares the code or link
themselves.

## Invite links

`/register?invite=CODE` fills in the code on the register page (`applyInviteFromURL` in
`web/js/register.js`), changes the intro to "You've been invited…", and focuses the e-mail
field. The code stays editable in case a link was mangled.

- On `/admin`, each **unused** invite has a **Copy link** button (`copyInviteLink`), built
  from the page's own origin. Where the clipboard isn't available (a non-HTTPS origin), the
  link is shown in a prompt to copy by hand.
- `--generateinvite true` logs the new code on startup and, when
  `treningheten_external_url` is configured, the ready-made link too
  (`utilities.InviteLink`).

## A season to suggest

An invite can suggest a season. On `/admin`, **Season to suggest** lists the seasons that
aren't over; the pick is sent as `POST /api/admin/invites {"season_id": "…"}` (the body is
optional, and without it the invite suggests nothing). The season must exist, be enabled and
not be over, or the request is refused with `400`. The list shows "Suggests: <season>" on
such invites, and the invite object carries `season: {id, name}`.

The suggestion is used after registering: [onboarding](onboarding.md) preselects that season
in its season step, as long as the new member can still join it. Registering logs the new
member in and starts onboarding.
