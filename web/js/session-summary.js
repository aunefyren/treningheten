// Shared workout metrics — read from the server's feed shapes (models.SessionFeedItem and its
// ActivityFeedItem rows, GET /auth/activities) and used by BOTH the /exercises feed
// (exercises.js) and the day page's workout scoreboard (exercise.js). One source of metric
// rules, so a card in the feed and the same workout on its day page can't disagree.
//
// Needs secondsToDurationString (functions.js) and the page's escapeHTML.

// workoutMetrics lists the metrics present on a session or activity feed item, in display
// order. Each entry carries the parts for a scoreboard figure (value + caption) and the
// feed's one-line text. `extras` adds the stream scalars (heart rate, climb) — per-activity
// readings with no meaningful session-wide sum. With `strengthSets` the set count comes along
// whenever reps were logged (a strength workout reads "4 sets, 24 reps"); otherwise it is only
// the fallback when nothing else was logged — a run's one set says nothing.
function workoutMetrics(item, extras, strengthSets) {
    var metrics = [];
    if (item.distance > 0) {
        var distanceUnit = item.distance_unit || "km";
        var distance = item.distance.toFixed(2);
        metrics.push({ key: "distance", value: distance, caption: distanceUnit, text: distance + " " + distanceUnit });
    }
    if (item.duration_seconds > 0) {
        var duration = secondsToDurationString(item.duration_seconds);
        metrics.push({ key: "duration", value: duration, caption: "time", text: duration });
    }
    if (item.repetitions > 0) {
        var reps = String(Math.round(item.repetitions));
        metrics.push({ key: "reps", value: reps, caption: "reps", text: reps + " reps" });
    }
    if (item.top_weight > 0) {
        var weightUnit = item.weight_unit || "kg";
        metrics.push({ key: "weight", value: String(item.top_weight), caption: "top " + weightUnit, text: "top " + item.top_weight + " " + weightUnit });
    }
    if (extras) {
        if (extras.avg_heartrate > 0) {
            metrics.push({ key: "heartrate", value: String(extras.avg_heartrate), caption: "avg bpm", text: extras.avg_heartrate + " bpm" });
        }
        if (extras.elevation_gain_m > 1) {
            var climb = String(Math.round(extras.elevation_gain_m));
            metrics.push({ key: "climb", value: "+" + climb, caption: "m climb", text: "+" + climb + " m" });
        }
    }
    if (item.set_count > 0 && ((strengthSets && item.repetitions > 0) || metrics.length === 0)) {
        var sets = item.set_count === 1 ? "set" : "sets";
        metrics.push({ key: "sets", value: String(item.set_count), caption: sets, text: item.set_count + " " + sets });
    }
    return metrics;
}

// feedSessionChips builds a feed card's metric list from the session totals. When the card is
// collapsed onto its single activity, that activity's stream scalars come along.
function feedSessionChips(session, activity) {
    return workoutMetrics(session, activity, false).map(function(metric) { return metric.text; });
}

// feedMetricChips builds the metric list for one activity, its stream scalars included.
function feedMetricChips(item) {
    return workoutMetrics(item, item, false).map(function(metric) { return metric.text; });
}

// workoutScoreboardHTML is the day page's workout summary: the workout's totals as a row of
// display-font figures (docs/exercises.md, "Workout summary"). A single-activity workout also
// shows that activity's heart rate and climb, as the feed does. `session` is undefined while
// the summary loads, and the board keeps its height so the card doesn't jump.
function workoutScoreboardHTML(session) {
    if (!session) {
        return `<div class="ws-board ws-board-loading" aria-hidden="true"></div>`;
    }
    var activities = session.activities || [];
    var metrics = workoutMetrics(session, activities.length === 1 ? activities[0] : null, true);
    if (activities.length > 1) {
        metrics.push({ key: "activities", value: String(activities.length), caption: "activities" });
    }
    if (metrics.length === 0) {
        return `<div class="ws-board ws-board-empty">Nothing logged yet. Add an activity and its sets to see the totals.</div>`;
    }
    return `<dl class="ws-board">${metrics.map(workoutFigureHTML).join("")}</dl>`;
}

function workoutFigureHTML(metric) {
    return `
        <div class="ws-figure ws-figure-${metric.key}">
            <dt class="ws-caption">${escapeHTML(metric.caption)}</dt>
            <dd class="ws-value">${escapeHTML(metric.value)}</dd>
        </div>`;
}

// activityMetricsLineHTML is the one-line readout on an activity card in the editor, from that
// activity's ActivityFeedItem. Empty until the activity has something logged.
function activityMetricsLineHTML(activity) {
    if (!activity) return "";
    var metrics = workoutMetrics(activity, activity, true);
    if (metrics.length === 0) return "";
    return metrics.map(function(metric) {
        return `<span class="we-op-metric"><span class="we-op-metric-value">${escapeHTML(metric.value)}</span> ${escapeHTML(metric.key === "duration" ? "" : metric.caption)}</span>`;
    }).join("");
}
