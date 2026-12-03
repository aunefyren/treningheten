# Achievements (`/achievements`)

The page of a user's own achievements (`web/js/achievements.js`), and how an achievement is
announced. The catalog is code (`ValidateAchievements` in `controllers/achievement.go`); an
award is an `AchievementDelegation` (`GivenAt`, `Seen`, see [data-model.md](data-model.md)).
Who gets what, and when, is the weekly processing in
[seasons-and-goals.md](seasons-and-goals.md) and [admin-week-fix.md](admin-week-fix.md).

## The page

It reads `GET /api/auth/achievements` (the catalog, in catalog order) and
`GET /api/auth/achievements?user=<self>` (the user's own awards, each with its own
delegations and the personal description), then lays out, top to bottom:

1. **Spotlight** — every achievement with an **unseen** delegation, as a large card: the
   image in its category-coloured ring, a New tag and the category, the name, the
   description, and when it was earned ("Earned 1 Dec 2026, your 2nd time" for a stackable
   achievement earned again). One card is large; several sit side by side and wrap. The ring
   settles in and sends out one halo on arrival, and not at all under reduced motion. The
   heading counts them ("New achievement", "3 new achievements").
2. **Progress** — "4 of 33 earned" over a thin bar.
3. **Earned** — newest first, each tile with its date (or a New tag while unseen) and a ×N
   badge when earned more than once.
4. **Locked** — catalog order, a padlock in a faded category ring, with the note that most
   achievements arrive the week after.

Every tile is a button that opens the achievement's **details** in the shared dialog
(`TRModal`): the image, the description ("Hidden until you earn it." for a hidden one that is
locked), when it was earned or "Not earned yet.", and whether it can be earned again. This
replaced a hover overlay that phones couldn't reach.

## On a profile (`/users/:id`)

The profile shows off what its owner has: an **Achievements** panel with "N of M earned" and
the earned tiles, newest first. Locked ones stay on `/achievements`. The tiles open the same
details. On your own profile unseen ones carry the New tag and an "All achievements" button
links to `/achievements`, but the profile never marks anything seen.

The tiles, the details dialog and the progress line are one script,
`web/js/achievement-tiles.js`, loaded by both pages. It keeps the shown catalog and the
owner's entries (`achievementTilesRegister`), so a tile click opens details without another
request; "earned" always means the profile owner's own delegations.

## What counts as seen

A delegation is **unseen** until `/achievements` has shown it. After rendering, the page posts
the ids of the unseen delegations it put in the spotlight to
`POST /api/auth/achievements/seen` (`{"delegation_ids": [...]}`, `APISetAchievementsSeen`),
which marks those of the caller's own delegations seen and ignores the rest. The cards keep
their New look until the page is reloaded.

Reading achievements never marks anything: it used to, on any read of your own list, so
opening your profile (which reads it too) cleared "new" before you ever reached
`/achievements`. Passing ids rather than "everything" means an achievement granted while the
page is open stays new for the next visit.

## Notifications

Granting an achievement with notifications on (`grantAchievement`, `Notify`) pushes
"You earned “<name>” 🏆" with the achievement's id as `additional_data`
([push-notifications.md](push-notifications.md)). The service worker opens
`/achievements?achievement=<id>` (only a UUID goes in the URL). On the page:

- if the linked achievement is new, it **leads the spotlight**;
- otherwise (seen already, from another device or an earlier visit) its **details open**.

The page also closes any `achievement` notifications still on the device.
