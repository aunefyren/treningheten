// /exercises — a searchable, sortable workout timeline. Backed by GET /auth/activities
// (see controllers/activity.go), which returns SESSIONS: each one carries the metrics rolled
// up across the whole workout plus the activities inside it. The session is the unit here
// because a workout logged with the front page's "+" button has no activities at all, and it
// still belongs in the timeline. Two modes off one feed: BROWSE (sort by date → grouped by
// day) and FIND (a metric sort or a type filter → flat, optionally ranked). A session with
// exactly one activity collapses into a single card — the common case shouldn't read as a
// box wrapped around one row. See docs/exercises.md.

var feedState = {
    actionID: "",
    sort: "date",
    order: "desc",
    q: "",
    hasDistance: false,
    start: "",
    end: "",
    offset: 0,
    limit: 20,
    total: 0,
    hasMore: false,
    loading: false,
    sessions: [],
    actions: [],
    tag: ""
};

var feedSearchTimer = null;

// Sort options: label → {sort, order}. The value stored on the <select> is the key.
var feedSortOptions = [
    { key: "newest",   label: "Newest first",     sort: "date",     order: "desc" },
    { key: "oldest",   label: "Oldest first",     sort: "date",     order: "asc"  },
    { key: "distance", label: "Longest distance", sort: "distance", order: "desc" },
    { key: "duration", label: "Longest time",     sort: "duration", order: "desc" },
    { key: "weight",   label: "Heaviest",         sort: "weight",   order: "desc" },
    { key: "reps",     label: "Most reps",        sort: "reps",     order: "desc" }
];

function load_page(result) {

    if (result !== false) {
        var login_data = JSON.parse(result);
        user_id = login_data.data.id;

        try {
            admin = login_data.data.admin;
        } catch {
            admin = false;
        }

        showAdminMenu(admin);
    } else {
        user_id = 0;
        admin = false;
    }

    var sortOptionsHTML = feedSortOptions.map(function(o) {
        return `<option value="${o.key}">${o.label}</option>`;
    }).join("");

    var html = `
        <div id="front-page">

            <div class="module">
                <div class="text-body u-text-center">
                    Your workout timeline. Scroll recent sessions, or filter and sort to find a
                    specific one — your longest run, a certain padel match, your oldest ride.
                </div>
                <div class="btn-group">
                    <button data-action="openURL" data-href="/gear" class="btn" type="submit">Manage gear</button>
                </div>
            </div>

            <div class="feed-panel">

                <div class="feed-controls">
                    <select id="feed-type" class="feed-input" data-action="feedApplyControls">
                        <option value="">All activity types</option>
                    </select>
                    <select id="feed-tag" class="feed-input" data-action="feedApplyControls" hidden>
                        <option value="">All tags</option>
                    </select>
                    <select id="feed-sort" class="feed-input" data-action="feedApplyControls">
                        ${sortOptionsHTML}
                    </select>
                    <input id="feed-q" class="feed-input" type="text" placeholder="Search notes & types" data-action="feedDebouncedSearch">
                </div>
                <div class="feed-controls feed-controls-secondary">
                    <label class="feed-daterange">From <input id="feed-start" class="feed-input" type="date" data-action="feedApplyControls"></label>
                    <label class="feed-daterange">To <input id="feed-end" class="feed-input" type="date" data-action="feedApplyControls"></label>
                    <label class="feed-check"><input type="checkbox" id="feed-hasdist" data-action="feedApplyControls"> With distance only</label>
                </div>

                <div class="feed-count" id="feed-count"></div>
                <div class="feed-results" id="feed-results"></div>

                <div class="feed-loading" id="feed-loading" hidden><div class="trh-spinner"></div></div>
                <div class="feed-more" id="feed-more" hidden>
                    <button class="btn" data-action="loadMore">Load more</button>
                </div>

            </div>

        </div>
    `;

    document.getElementById('content').innerHTML = html;
    document.getElementById('card-header').innerHTML = 'Everything you have logged, in one line.';
    clearResponse();

    if (result !== false) {
        showLoggedInMenu();
        readFeedURL();
        loadActions();
        loadFeed(true);
    } else {
        showLoggedOutMenu();
        invalid_session();
    }
}

// escapeHTML makes user/provider text safe in HTML text and attributes.
function escapeHTML(value) {
    return String(value == null ? "" : value)
        .replace(/&/g, "&amp;")
        .replace(/</g, "&lt;")
        .replace(/>/g, "&gt;")
        .replace(/"/g, "&quot;")
        .replace(/'/g, "&#39;");
}

// readFeedURL takes the activity type filter from ?action=<id> and the tag filter from
// ?tag=<slug>, so other pages (the /statistics records and activity mix) can link straight to
// "all your runs" or "your treadmill runs".
function readFeedURL() {
    var params = new URLSearchParams(window.location.search);
    feedState.actionID = params.get("action") || "";
    feedState.tag = params.get("tag") || "";
}

// writeFeedURL keeps ?action= and ?tag= in step with the filters, so the filtered list can be
// reloaded, bookmarked or shared.
function writeFeedURL() {
    var url = new URL(window.location.href);
    [["action", feedState.actionID], ["tag", feedState.tag]].forEach(function(pair) {
        if (pair[1]) {
            url.searchParams.set(pair[0], pair[1]);
        } else {
            url.searchParams.delete(pair[0]);
        }
    });
    window.history.replaceState({}, "", url);
}

// renderTagFilter fills the tag filter with the tags the API says are used on the current
// type (available_tags), keeping the current choice listed even when it isn't, and hides the
// filter when there is nothing to choose.
function renderTagFilter(available) {
    var select = document.getElementById("feed-tag");
    if (!select) {
        return;
    }
    var tags = (available || []).slice();
    if (feedState.tag && tags.indexOf(feedState.tag) === -1) {
        tags.push(feedState.tag);
    }
    select.innerHTML = `<option value="">All tags</option>` + tags.map(function(slug) {
        return `<option value="${escapeHTML(slug)}">${escapeHTML(tagLabel(slug))}</option>`;
    }).join("");
    select.value = feedState.tag;
    select.hidden = tags.length === 0;
}

// loadActions fills the type filter with the activity types the user has actually done
// (experienced=true, like /statistics), sorted by name. The full catalogue holds hundreds of
// Hevy exercises the user has never logged, and filtering by one could only find nothing.
function loadActions() {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                return;
            }
            if (result.error || !result.actions) {
                return;
            }
            feedState.actions = result.actions;
            var select = document.getElementById("feed-type");
            if (!select) {
                return;
            }
            result.actions.sort(function(a, b) { return a.name.localeCompare(b.name); });
            result.actions.forEach(function(action) {
                var option = document.createElement("option");
                option.value = action.id;
                option.text = action.name;
                select.add(option);
            });
            select.value = feedState.actionID;
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/actions?experienced=true");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
}

// feedApplyControls reads the control values into state and reloads from the top.
function feedApplyControls() {
    var sortKey = document.getElementById("feed-sort").value;
    var sortOption = feedSortOptions.find(function(o) { return o.key === sortKey; }) || feedSortOptions[0];

    feedState.actionID = document.getElementById("feed-type").value || "";
    feedState.tag = document.getElementById("feed-tag").value || "";
    feedState.sort = sortOption.sort;
    feedState.order = sortOption.order;
    feedState.q = document.getElementById("feed-q").value.trim();
    feedState.start = document.getElementById("feed-start").value || "";
    feedState.end = document.getElementById("feed-end").value || "";
    feedState.hasDistance = document.getElementById("feed-hasdist").checked;

    writeFeedURL();
    loadFeed(true);
}

function feedDebouncedSearch() {
    if (feedSearchTimer) {
        clearTimeout(feedSearchTimer);
    }
    feedSearchTimer = setTimeout(feedApplyControls, 350);
}

// loadFeed fetches a page. reset=true clears the accumulated items and starts at offset 0
// (a filter/sort change); reset=false appends the next page (Load more).
function loadFeed(reset) {
    if (feedState.loading) {
        return;
    }
    if (reset) {
        feedState.offset = 0;
        feedState.sessions = [];
    }
    feedState.loading = true;
    document.getElementById("feed-loading").hidden = false;
    document.getElementById("feed-more").hidden = true;

    var params = [];
    params.push("sort=" + encodeURIComponent(feedState.sort));
    params.push("order=" + encodeURIComponent(feedState.order));
    params.push("limit=" + feedState.limit);
    params.push("offset=" + feedState.offset);
    if (feedState.actionID) { params.push("action_id=" + encodeURIComponent(feedState.actionID)); }
    if (feedState.tag) { params.push("tag=" + encodeURIComponent(feedState.tag)); }
    if (feedState.q) { params.push("q=" + encodeURIComponent(feedState.q)); }
    if (feedState.start) { params.push("start=" + encodeURIComponent(feedState.start)); }
    if (feedState.end) { params.push("end=" + encodeURIComponent(feedState.end)); }
    if (feedState.hasDistance) { params.push("has_distance=true"); }

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            feedState.loading = false;
            document.getElementById("feed-loading").hidden = true;

            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e + ' - Response: ' + this.responseText);
                error("Could not reach API.");
                return;
            }
            if (result.error) {
                error(result.error);
                return;
            }
            clearResponse();

            feedState.sessions = feedState.sessions.concat(result.sessions || []);
            feedState.total = result.total || 0;
            feedState.hasMore = !!result.has_more;
            feedState.offset += (result.sessions || []).length;

            renderTagFilter(result.available_tags);
            renderFeed();
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/activities?" + params.join("&"));
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
}

// findMode: a metric sort, an activity-type filter or a tag filter means the user is hunting
// a specific workout, so we show a flat (optionally ranked) list rather than day groups.
function feedIsFindMode() {
    return feedState.sort !== "date" || !!feedState.actionID || !!feedState.tag;
}

// feedHasFilters reports whether anything is narrowing the feed, so an empty result can tell
// the difference between "nothing matched" and "nothing logged yet".
function feedHasFilters() {
    return !!(feedState.actionID || feedState.tag || feedState.q || feedState.start || feedState.end || feedState.hasDistance);
}

function renderFeed() {
    var resultsEl = document.getElementById("feed-results");
    var countEl = document.getElementById("feed-count");
    var moreEl = document.getElementById("feed-more");

    if (feedState.total === 0) {
        resultsEl.innerHTML = feedHasFilters()
            ? `<div class="feed-empty">No workouts match. Try clearing the filters.</div>`
            : `<div class="feed-empty">Nothing logged yet. Tick a day on the front page and it shows up here.</div>`;
        countEl.textContent = "";
        moreEl.hidden = true;
        return;
    }

    countEl.textContent = "Showing " + feedState.sessions.length + " of " + feedState.total
        + (feedState.total === 1 ? " workout" : " workouts");

    if (feedState.sort !== "date") {
        resultsEl.innerHTML = feedState.sessions.map(function(session, i) {
            return feedSessionCard(session, { showDate: true, rank: i + 1 });
        }).join("");
    } else if (feedIsFindMode()) {
        // Type-filtered but chronological: flat list, no rank.
        resultsEl.innerHTML = feedState.sessions.map(function(session) {
            return feedSessionCard(session, { showDate: true });
        }).join("");
    } else {
        resultsEl.innerHTML = renderBrowseGroups(feedState.sessions);
    }

    moreEl.hidden = !feedState.hasMore;
}

// renderBrowseGroups groups the (date-descending) sessions under day headers.
function renderBrowseGroups(sessions) {
    var html = "";
    var currentDay = null;
    var openDay = false;

    sessions.forEach(function(session) {
        var dayKey = feedDayKey(session.date);
        if (dayKey !== currentDay) {
            if (openDay) { html += `</div>`; }
            currentDay = dayKey;
            html += `<div class="feed-day"><div class="feed-day-header">${feedDayLabel(session.date)}</div>`;
            openDay = true;
        }
        html += feedSessionCard(session, { showDate: false });
    });

    if (openDay) { html += `</div>`; }
    return html;
}

// feedSessionCard renders one workout. A session with a single activity collapses — the card
// takes that activity's icon and name and draws no breakdown, so the common case (one
// imported run) reads as one line. Two or more activities get the breakdown underneath.
// opts.showDate shows the full date on the right (find mode); opts.rank prepends a rank badge.
function feedSessionCard(session, opts) {
    opts = opts || {};
    var activities = session.activities || [];
    var collapsed = activities.length === 1;

    // Several activities take the glyph of the session's dominant category (the server's
    // headline); a genuinely mixed or empty session keeps the generic one.
    var title = feedSessionTitle(session);
    var icon = collapsed ? feedActionIcon(activities[0]) : feedActionGlyph(session.headline ? session.headline.category : "");
    var chips = feedSessionChips(session, collapsed ? activities[0] : null).join(" · ");

    // An imported session's note is its title, so the note marker only shows for a real note.
    var noteText = (session.note || "").trim();
    var note = noteText && noteText !== title
        ? `<span class="feed-note" title="${escapeHTML(session.note)}">📝</span>`
        : "";
    var count = activities.length > 1
        ? `<span class="feed-session-count">${activities.length} activities</span>`
        : "";
    var noCount = session.counts_toward_goal ? ""
        : `<span class="feed-nocount" title="Logged but doesn't count toward your weekly goal">Doesn't count</span>`;
    var hidden = session.private
        ? `<span class="feed-nocount" title="Only you can see this session. It still counts toward your weekly goal">Hidden</span>`
        : "";

    var when = opts.showDate ? feedWhenLabel(session) : feedTimeOnly(session.time);
    var rank = opts.rank ? `<div class="feed-rank">${opts.rank}</div>` : "";

    var breakdown = collapsed || activities.length === 0 ? "" : feedActivitiesHTML(session);
    // A collapsed card is its one activity, so that activity's tags go under its metrics.
    var tags = collapsed ? feedTagChipsHTML(activities[0].tags) : "";

    // The title is the real link (keyboard focus, middle-click, a new tab); a click anywhere
    // else on the card is a shortcut to the same place (feedSessionClick).
    return `
        <div class="feed-session clickable" data-action="feedSessionClick" data-exercise-day-id="${session.exercise_day_id}">
            <div class="feed-session-head">
                ${rank}
                <div class="feed-row-icon">${icon}</div>
                <div class="feed-row-body">
                    <div class="feed-row-title"><a class="feed-title-name feed-session-link" href="/exercises/${session.exercise_day_id}">${escapeHTML(title)}</a>${note}${count}${noCount}${hidden}</div>
                    <div class="feed-row-metrics">${chips || "&nbsp;"}</div>
                    ${tags ? `<div class="feed-row-tags">${tags}</div>` : ""}
                </div>
                ${when ? `<div class="feed-row-when">${when}</div>` : ""}
            </div>${breakdown}
        </div>
    `;
}

// feedSessionTitle names the workout. The server's headline is authoritative (the source's own
// title, else one generated from the activity categories — see docs/exercises.md); the local
// fallback only covers a response without one: the distinct activity types (two, then
// "+N more"), or "Workout" for a session without activities.
function feedSessionTitle(session) {
    if (session.headline && session.headline.title) {
        return session.headline.title;
    }
    var activities = session.activities || [];
    if (activities.length === 0) {
        return "Workout";
    }

    var names = [];
    activities.forEach(function(activity) {
        var name = activity.action_name || "Activity";
        if (names.indexOf(name) === -1) {
            names.push(name);
        }
    });

    if (names.length <= 2) {
        return names.join(" + ");
    }
    return names.slice(0, 2).join(" + ") + " + " + (names.length - 2) + " more";
}

// A long session (a Hevy push day lists every lift) shows its first feedVisibleActivities rows
// and folds the rest behind a "Show N more" row. Folding starts at feedCollapseFrom, so the
// toggle always hides at least two rows — a "Show 1 more" row would take the space it saves.
const feedCollapseFrom = 5;
const feedVisibleActivities = 3;

// feedActivitiesHTML renders a session's breakdown, folded when it is long. Rows matching the
// current exercise filter or search are never folded away (they are what the user looked
// for), and both parts keep the workout's own order.
function feedActivitiesHTML(session) {
    var activities = session.activities || [];
    if (activities.length < feedCollapseFrom) {
        return `<div class="feed-activities">${activities.map(feedActivityRow).join("")}</div>`;
    }

    var shown = [];
    activities.forEach(function(item, index) {
        if (feedActivityMatchesFilter(item)) { shown.push(index); }
    });
    for (var i = 0; i < activities.length && shown.length < feedVisibleActivities; i++) {
        if (shown.indexOf(i) === -1) { shown.push(i); }
    }
    var visibleRows = "", foldedRows = "", foldedCount = 0;
    activities.forEach(function(item, index) {
        if (shown.indexOf(index) !== -1) {
            visibleRows += feedActivityRow(item);
        } else {
            foldedRows += feedActivityRow(item);
            foldedCount++;
        }
    });

    var foldID = "feed-more-" + session.exercise_id;
    return `
        <div class="feed-activities">
            ${visibleRows}
            <div class="feed-activities-folded" id="${foldID}" hidden>${foldedRows}</div>
            <button type="button" class="feed-activity feed-activities-toggle" aria-expanded="false" aria-controls="${foldID}"
                data-folded-count="${foldedCount}" data-action="toggleFeedActivities">
                <span class="feed-activity-icon"><img src="/assets/chevron-down.svg" alt=""></span>
                <span class="feed-activities-toggle-label">Show ${foldedCount} more</span>
            </button>
        </div>`;
}

// feedActivityMatchesFilter reports whether an activity is what the current exercise filter,
// tag filter or search asked for, mirroring the server's match (the action and the tag on the
// same activity, or the action name / activity note containing the search text).
function feedActivityMatchesFilter(item) {
    if (feedState.actionID || feedState.tag) {
        var actionMatches = !feedState.actionID || item.action_id === feedState.actionID;
        var tagMatches = !feedState.tag || (item.tags || []).indexOf(feedState.tag) !== -1;
        if (actionMatches && tagMatches) {
            return true;
        }
    }
    var q = (feedState.q || "").toLowerCase();
    if (!q) {
        return false;
    }
    return (item.action_name || "").toLowerCase().indexOf(q) !== -1
        || (item.note || "").toLowerCase().indexOf(q) !== -1;
}

// toggleFeedActivities folds or unfolds a long session's remaining rows in place.
function toggleFeedActivities(button) {
    var folded = document.getElementById(button.getAttribute("aria-controls"));
    var expand = button.getAttribute("aria-expanded") !== "true";
    folded.hidden = !expand;
    button.setAttribute("aria-expanded", expand ? "true" : "false");
    button.querySelector(".feed-activities-toggle-label").textContent = expand
        ? "Show fewer"
        : "Show " + button.getAttribute("data-folded-count") + " more";
}

// feedSessionClick opens the session from a click anywhere on its card, except on the title
// link (which navigates itself) and on buttons inside the card (the fold toggle).
function feedSessionClick(event, exerciseDayID) {
    if (event.target.closest("a, button")) {
        return;
    }
    exerciseRedirect(exerciseDayID);
}

// feedActivityRow renders one activity inside a session's breakdown. It is deliberately
// unboxed — the session card is the frame, and a second border system inside it would fight
// the panel (see docs/styleguide.md).
function feedActivityRow(item) {
    var chips = feedMetricChips(item).join(" · ");
    var note = (item.note && item.note.trim())
        ? `<span class="feed-note" title="${escapeHTML(item.note)}">📝</span>`
        : "";

    var tags = feedTagChipsHTML(item.tags);

    return `
        <div class="feed-activity">
            <div class="feed-activity-icon">${feedActionIcon(item)}</div>
            <div class="feed-activity-name">${escapeHTML(item.action_name || "Activity")}${note}</div>
            ${tags ? `<div class="feed-activity-tags">${tags}</div>` : ""}
            <div class="feed-activity-metrics">${chips}</div>
        </div>
    `;
}

// feedTagChipsHTML renders an activity's tags (Treadmill, Trail, …) as small outlined chips,
// or "" without any.
function feedTagChipsHTML(tags) {
    return (tags || []).map(function(slug) {
        return `<span class="feed-tag">${escapeHTML(tagLabel(slug))}</span>`;
    }).join("");
}

// feedActionIcon prefers the action's SVG logo, falling back to a type-based glyph.
function feedActionIcon(item) {
    if (item.action_has_logo && item.action_name) {
        return `<img src="/assets/actions/${encodeURIComponent(item.action_name)}.svg" class="feed-logo" data-fallback="glyph" data-glyph="${feedActionGlyph(item.action_type)}">`;
    }
    return feedActionGlyph(item.action_type);
}

function feedActionGlyph(type) {
    switch ((type || "").toLowerCase()) {
        case "cardio":   return "🏃";
        case "sport":    return "🎾";
        case "strength":
        case "lifting":  return "🏋";
        case "swimming": return "🏊";
        case "cycling":  return "🚴";
        default:         return "🏅";
    }
}

// feedSessionChips / feedMetricChips live in session-summary.js, shared with the day page.

function feedDayKey(dateString) {
    var d = new Date(dateString);
    return d.getFullYear() + "-" + d.getMonth() + "-" + d.getDate();
}

function feedDayLabel(dateString) {
    try {
        var d = new Date(dateString);
        return GetDayOfTheWeek(d) + " · " + GetDateString(d, false);
    } catch {
        return "Unknown date";
    }
}

function feedWhenLabel(item) {
    try {
        var d = new Date(item.date);
        var label = GetDayOfTheWeek(d) + "<br>" + GetDateString(d, false);
        var t = feedTimeOnly(item.time);
        return t ? label + " · " + t : label;
    } catch {
        return "";
    }
}

// feedTimeOnly formats a session time (HH:MM) or returns "" when the session has no clock
// time (a date-only entry).
function feedTimeOnly(timeString) {
    if (!timeString) {
        return "";
    }
    try {
        var d = new Date(timeString);
        if (isNaN(d.getTime())) {
            return "";
        }
        // Midnight almost always means "no real time set" rather than an actual 00:00 session.
        if (d.getHours() === 0 && d.getMinutes() === 0) {
            return "";
        }
        return ("0" + d.getHours()).slice(-2) + ":" + ("0" + d.getMinutes()).slice(-2);
    } catch {
        return "";
    }
}

function exerciseRedirect(exerciseDayID) {
    window.location = '/exercises/' + exerciseDayID;
}


// Page bootstrap (formerly an inline <script> in web/html/exercises.html).
var groups;
var jwt;

// bindExercisesActions wires the page's delegated handlers once (strict CSP: no inline handlers).
function bindExercisesActions() {
    var body = document.body;
    on_action(body, {
        loadMore: function() { loadFeed(false); },
        feedSessionClick: function(element, event) { feedSessionClick(event, element.dataset.exerciseDayId); },
        toggleFeedActivities: function(element) { toggleFeedActivities(element); }
    });
    on_action(body, {
        feedApplyControls: function() { feedApplyControls(); }
    }, 'change');
    on_action(body, {
        feedDebouncedSearch: function() { feedDebouncedSearch(); }
    }, 'input');
}

document.addEventListener('DOMContentLoaded', function() {
    bindExercisesActions();
    info('Loading...');
    showLoggedOutMenu();
    jwt = get_cookie('treningheten');
    get_login(jwt);
});
