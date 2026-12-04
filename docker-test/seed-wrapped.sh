#!/bin/sh
# Seeds a year of training for the year in review (docs/wrapped.md) on top of ./seed.sh, so
# /wrapped can be looked at with real-looking data:
#
#   Test Admin (admin@test.local), the data-rich user, this year up to yesterday:
#     strength on Mondays and Thursdays (three activity types, getting heavier through the
#     year), runs on Tuesdays and long runs on Saturdays (heart rate, elevation, a soundtrack),
#     rides in miles on some Sundays, swims on Wednesdays from May (a new activity), a workout
#     on 1 January, and 40 achievements (many repeats). Walks on most Fridays and now and then
#     after training, which don't count toward the goal: the "on the side" line and the silver
#     stars. Last year: runs twice a week, so the "+N% vs last year" chips show.
#   Kari Nordmann (kari@test.local) ticks days only, mostly on the admin's days (the twin).
#   Ola Nordmann (ola@test.local) ticks the odd Friday. Three active users: the group slide.
#
# Run ./seed-saved-workouts.sh first as well to get the seasons chapter. For an empty year,
# open /wrapped?year=2001.
#
# The API only logs workouts in the running week, so this writes the past straight into the
# SQLite database (the default ./setup.sh). It takes the date format from a day the API
# created, so the rows look like the app's own. Run it once; it refuses to run twice.
#
# Run from the host as ./seed-wrapped.sh — like seed.sh it re-invokes itself inside a
# one-shot alpine container on the harness network.
set -eu

if [ "${1:-}" != "--in-container" ]; then
    cd "$(dirname "$0")"
    exec docker compose --profile seed run --rm -T seed-wrapped
fi

TT=http://treningheten:8080
MAILPIT=http://mailpit:8025
DB=/tt-config/data.db

TT_EMAIL=${TT_EMAIL:-admin@test.local}
TT_PASSWORD=${TT_PASSWORD:-Password123}

fail() { echo "seed-wrapped: $*" >&2; exit 1; }

[ "$(jq -r .db_type /tt-config/config.json)" = "sqlite" ] \
    || fail "this harness doesn't use SQLite"
[ -f "$DB" ] || fail "no SQLite database at $DB (has the app started?)"

login() {
    curl -s -d grant_type=password -d client_id=treningheten-web \
        --data-urlencode "username=$1" --data-urlencode "password=$TT_PASSWORD" \
        "$TT/api/oauth/token" | jq -r '.access_token // empty'
}

api() { # api TOKEN METHOD PATH [JSON]
    if [ -n "${4:-}" ]; then
        curl -fs -X "$2" -H "Authorization: Bearer $1" -H 'Content-Type: application/json' -d "$4" "$TT/api/$3"
    else
        curl -fs -X "$2" -H "Authorization: Bearer $1" "$TT/api/$3"
    fi
}

sql() { sqlite3 -cmd '.timeout 10000' "$DB" "$1"; }

admin_token=$(login "$TT_EMAIL")
[ -n "$admin_token" ] || fail "can't log in as $TT_EMAIL; run ./seed.sh first"

[ "$(sql "SELECT count(*) FROM exercises WHERE note = 'Wrapped seed';")" = "0" ] \
    || fail "already seeded; ./clean.sh for a fresh start"

# ensure_user FIRST LAST EMAIL: registers and verifies the user unless they can log in.
ensure_user() {
    if [ -n "$(login "$3")" ]; then
        return
    fi
    invite=$(api "$admin_token" POST admin/invites | jq -r '.invitation')
    curl -fs -H 'Content-Type: application/json' -d "{
        \"first_name\": \"$1\", \"last_name\": \"$2\", \"email\": \"$3\",
        \"password\": \"$TT_PASSWORD\", \"password_repeat\": \"$TT_PASSWORD\",
        \"invite_code\": \"$invite\"}" "$TT/api/open/users" >/dev/null || fail "registering $3 failed"
    token=$(login "$3")
    message_id=$(curl -fs "$MAILPIT/api/v1/search?query=to:$3" | jq -r '.messages[0].ID // empty')
    code=$(curl -fs "$MAILPIT/api/v1/message/$message_id" | jq -r .HTML \
        | sed -n 's/.*this code: <b>\([^<]*\)<\/b>.*/\1/p')
    api "$token" POST "open/users/verify/$code" >/dev/null || fail "verifying $3 failed"
    token=$(login "$3")
    api "$token" POST auth/onboarding/complete >/dev/null || fail "finishing onboarding for $3 failed"
    echo "Treningheten: registered and verified $3"
}
ensure_user Kari Nordmann kari@test.local
ensure_user Ola Nordmann ola@test.local

# Today's day through the API: its stored date shows this instance's format (" 00:00:00+01:00").
day_id=$(api "$admin_token" GET "auth/exercise-days/week?today=true" | jq -r '.exercise.id')
suffix=$(sql "SELECT substr(date, 11) FROM exercise_days WHERE id = '$day_id';")
[ -n "$suffix" ] || fail "couldn't read the date format of today's day"

user_id() { sql "SELECT id FROM users WHERE email = '$1';"; }
action_id() { sql "SELECT id FROM actions WHERE $1 LIMIT 1;"; }

admin=$(user_id "$TT_EMAIL")
kari=$(user_id kari@test.local)
ola=$(user_id ola@test.local)
run=$(action_id "strava_name = 'Run'")
ride=$(action_id "strava_name = 'Ride'")
walk=$(action_id "strava_name = 'Walk'")
swim=$(action_id "strava_name = 'Swim'")
curl_id=$(action_id "name = 'Bicep Curl'")
row=$(action_id "name = 'Low Row'")
pulldown=$(action_id "name = 'Vertical Pulldown'")
for value in "$admin" "$kari" "$ola" "$run" "$ride" "$walk" "$swim" "$curl_id" "$row" "$pulldown"; do
    [ -n "$value" ] || fail "a user or activity type is missing"
done

# Every day from 1 January last year to yesterday, as "YYYY-MM-DD weekday" (1 = Monday).
# Noon, so a daylight-saving change never skips or repeats a day.
year=$(date +%Y)
today=$(date +%Y-%m-%d)
t=$(date -d "$((year - 1))-01-01 12:00" +%s)
: > /tmp/days
while [ "$(date -d "@$t" +%Y-%m-%d)" != "$today" ]; do
    date -d "@$t" '+%Y-%m-%d %u' >> /tmp/days
    t=$((t + 86400))
done

awk -v year="$year" -v suffix="$suffix" -v admin="$admin" -v kari="$kari" -v ola="$ola" \
    -v run="$run" -v ride="$ride" -v walk="$walk" -v swim="$swim" -v curl_id="$curl_id" -v row="$row" -v pulldown="$pulldown" '
function r16() { return int(rand() * 65536) }
function uuid() { return sprintf("%04x%04x-%04x-4%03x-%04x-%04x%04x%04x", r16(), r16(), r16(), int(rand() * 4096), 32768 + int(rand() * 16384), r16(), r16(), r16()) }
function between(low, high) { return low + int(rand() * (high - low + 1)) }
function q(value) { return "'\''" value "'\''" }
function day(user, date,    id) {
    id = uuid()
    printf "INSERT INTO exercise_days (id, created_at, updated_at, date, note, enabled, user_id) VALUES (%s, %s, %s, %s, %s, true, %s);\n", q(id), q(date suffix), q(date suffix), q(date suffix), q(""), q(user)
    return id
}
# workout DAY DATE HOUR DURATION [SIDE]: the clock time is stored in UTC, an hour before
# Norwegian winter time. SIDE set: the workout does not count toward the goal.
function workout(dayID, date, hour, duration, side,    id) {
    id = uuid()
    printf "INSERT INTO exercises (id, created_at, updated_at, note, duration, enabled, is_on, counts_toward_goal, private, exercise_day_id, time) VALUES (%s, %s, %s, %s, %s, true, true, %s, false, %s, %s);\n", q(id), q(date suffix), q(date suffix), q("Wrapped seed"), duration, (side ? "false" : "true"), q(dayID), q(sprintf("%s %02d:%02d:00+00:00", date, hour - 1, between(0, 59)))
    return id
}
function activity(exerciseID, date, action, kind, unit, avgHR, maxHR, elevation,    id) {
    id = uuid()
    printf "INSERT INTO operations (id, created_at, updated_at, enabled, exercise_id, action_id, type, weight_unit, distance_unit, avg_heartrate, max_heartrate, elevation_gain_m) VALUES (%s, %s, %s, true, %s, %s, %s, %s, %s, %s, %s, %s);\n", q(id), q(date suffix), q(date suffix), q(exerciseID), q(action), q(kind), q("kg"), q(unit), avgHR, maxHR, elevation
    return id
}
function set(operationID, date, reps, weight, distance, seconds) {
    printf "INSERT INTO operation_sets (id, created_at, updated_at, enabled, operation_id, repetitions, weight, distance, time, moving_time) VALUES (%s, %s, %s, true, %s, %s, %s, %s, %s, %s);\n", q(uuid()), q(date suffix), q(date suffix), q(operationID), reps, weight, distance, seconds, seconds
}
function song(exerciseID, date, title, artist, minute) {
    printf "INSERT INTO media_playbacks (id, created_at, updated_at, exercise_id, provider, media_type, title, artist, started_at, track_length) VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s, %d);\n", q(uuid()), q(date suffix), q(date suffix), q(exerciseID), q("spotify"), q("song"), q(title), q(artist), q(sprintf("%s 06:%02d:00+00:00", date, minute)), between(180, 260)
}
function moving(user, date, action, unit, km, pace, hour, withMedia,    dayID, exerciseID, operationID, seconds, i) {
    dayID = day(user, date)
    exerciseID = workout(dayID, date, hour, "NULL")
    seconds = int(km * pace)
    operationID = activity(exerciseID, date, action, "moving", unit, between(138, 162), between(168, 192), between(20, 260))
    set(operationID, date, "NULL", "NULL", km, seconds)
    if (withMedia) {
        for (i = 0; i < 3; i++) {
            song(exerciseID, date, titles[i % 5 == 0 ? 0 : between(0, 4)], artists[between(0, 2)], i * 4)
        }
    }
}
function stroll(date,    dayID, exerciseID, operationID, km) {
    dayID = day(admin, date)
    km = between(4, 8)
    exerciseID = workout(dayID, date, 16, "NULL", 1)
    operationID = activity(exerciseID, date, walk, "moving", "km", "NULL", "NULL", between(10, 80))
    set(operationID, date, "NULL", "NULL", km, km * between(660, 780))
}
function strength(date, doy,    dayID, exerciseID, operationID, s) {
    dayID = day(admin, date)
    exerciseID = workout(dayID, date, 18, 3600)
    operationID = activity(exerciseID, date, curl_id, "lifting", "km", "NULL", "NULL", "NULL")
    for (s = 0; s < 4; s++) set(operationID, date, between(8, 10), 12 + int(doy / 60), "NULL", "NULL")
    operationID = activity(exerciseID, date, row, "lifting", "km", "NULL", "NULL", "NULL")
    for (s = 0; s < 4; s++) set(operationID, date, between(8, 10), 50 + int(doy / 18), "NULL", "NULL")
    operationID = activity(exerciseID, date, pulldown, "lifting", "km", "NULL", "NULL", "NULL")
    for (s = 0; s < 4; s++) set(operationID, date, between(8, 10), 45 + int(doy / 18), "NULL", "NULL")
}
function tick(user, date,    dayID) {
    dayID = day(user, date)
    workout(dayID, date, 17, "NULL")
}
BEGIN {
    srand(2026)
    titles[0] = "Eple"; titles[1] = "Poor Leno"; titles[2] = "Kontroll på kontinentet"; titles[3] = "Dans dans"; titles[4] = "Sola"
    artists[0] = "Röyksopp"; artists[1] = "Kaizers Orchestra"; artists[2] = "Aurora"
    print "BEGIN;"
}
{
    date = $1; weekday = $2
    split(date, part, "-")
    doy++
    if (part[1] != year) {
        # Last year: runs on Tuesdays and Saturdays, most weeks.
        if ((weekday == 2 || weekday == 6) && rand() < 0.6) moving(admin, date, run, "km", between(5, 10), between(320, 350), 7, 0)
        next
    }
    if (!started) { started = 1; doy = 1 }
    trained = 0
    if (date == year "-01-01") { moving(admin, date, run, "km", 5, 330, 12, 1); trained = 1 }
    else if ((weekday == 1 || weekday == 4) && rand() < 0.85) { strength(date, doy); trained = 1 }
    else if (weekday == 2 && rand() < 0.85) { moving(admin, date, run, "km", between(6, 10), between(300, 330), 7, 1); trained = 1 }
    else if (weekday == 3 && part[2] >= 5 && rand() < 0.5) { moving(admin, date, swim, "km", between(1, 2), 1500, 19, 0); trained = 1 }
    else if (weekday == 6 && rand() < 0.8) { moving(admin, date, run, "km", between(12, 21), between(310, 345), 9, 1); trained = 1 }
    else if (weekday == 7 && rand() < 0.4) { moving(admin, date, ride, "miles", between(12, 30), 180, 11, 0); trained = 1 }

    if ((weekday == 5 && rand() < 0.7) || (trained && rand() < 0.15)) stroll(date)

    if ((trained && rand() < 0.55) || (!trained && rand() < 0.12)) tick(kari, date)
    if (weekday == 5 && rand() < 0.5) tick(ola, date)
}
END { print "COMMIT;" }
' /tmp/days > /tmp/wrapped.sql

sqlite3 -cmd '.timeout 10000' "$DB" < /tmp/wrapped.sql
workouts=$(sql "SELECT count(*) FROM exercises WHERE note = 'Wrapped seed';")
echo "Treningheten: seeded $workouts workouts since 1 January $((year - 1))"

# 40 achievements for the admin this year, one a week, from 14 different ones: the first comes
# back every third week and the second every fifth (stackable ones are given again and again),
# so the achievements slide shows its "×N" chips and "+N" tile.
sql "WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 40),
    a AS (SELECT id, row_number() OVER (ORDER BY name) - 1 AS k FROM achievements WHERE enabled = true),
    g AS (SELECT i, date('$year-01-01', '+' || (i * 7 - 6) || ' days') AS d,
        CASE WHEN i % 3 = 0 THEN 0 WHEN i % 5 = 0 THEN 1 ELSE 2 + i % 12 END AS k FROM n)
    INSERT INTO achievement_delegations (id, created_at, updated_at, enabled, user_id, achievement_id, given_at, seen)
    SELECT lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-a'
        || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))), g.d || '$suffix', g.d || '$suffix', true,
        '$admin', a.id, g.d || '$suffix', true
    FROM g JOIN a ON a.k = g.k WHERE g.d < '$today';"
echo "Treningheten: gave $(sql "SELECT count(*) FROM achievement_delegations WHERE user_id = '$admin' AND given_at >= '$year';") achievements this year"

cat <<EOF

Ready. Log in at http://${PUBLIC_HOST:-localhost}:${TT_PORT:-8080}/wrapped
  $TT_EMAIL / $TT_PASSWORD   the data-rich year
  kari@test.local / $TT_PASSWORD   ticked days only (the admin's training twin)
  /wrapped?year=2001   an empty year
EOF
