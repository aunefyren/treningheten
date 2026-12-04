// What counts toward the weekly goal: the activity-type exclusion picker. Shared by the
// /account Training section and the onboarding "What counts" step (docs/onboarding.md).
//
// The page provides an element #goal-counting-body, calls renderGoalCountingSection() to fill
// it (pass {intro: false} to leave out the explanation), and calls
// bindGoalCountingActions(container) once to wire its controls.

// Everything imported counts toward the goal by default; the user picks the exceptions. The UI
// is an exclusion multi-select: a search box + dropdown to add an activity type, and the chosen
// exclusions shown as removable chips. Storage is still per-type (counts_toward_goal=false), so
// an excluded type is simply a stored `false`.

// Latest activity-type list from the API: {action_id, action_name, counts_toward_goal}.
var goalCountingSettings = [];
var goalExcludeOutsideCloseRegistered = false;

// renderGoalCountingSection fetches the per-activity-type preferences and renders the exclusion
// multi-select into the Training section. Excluded types (counts_toward_goal=false) don't count toward the weekly goal for
// new Strava/Hevy imports; existing sessions keep whatever they were.
function renderGoalCountingSection(options) {
    if(options && options.intro === false) {
        goalCountingIntro = false;
    }
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            var result;
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e + ' - Response: ' + this.responseText);
                return;
            }
            if(result.error) {
                return;
            }
            goalCountingSettings = result.activity_goal_settings || [];
            placeGoalCountingSection();
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/activity-goal-settings");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
}

// goalCountingIntro: whether the picker opens with its explanation. Onboarding writes its own.
var goalCountingIntro = true;

function placeGoalCountingSection() {
    var intro = goalCountingIntro ? `
        <p class="settings-text">
            Everything you import counts toward your weekly goal by default. Add any activity types below that should <strong>not</strong> count — they still show up in your history, they just don't move the needle. This only affects future Strava/Hevy imports; change an existing workout on its day page.
        </p>` : "";
    var html = `${intro}
        <div class="goal-exclude">
            <div class="goal-exclude-input-wrap">
                <input type="text" id="goal-exclude-search" autocomplete="off" aria-label="Search activity types to exclude" placeholder="Search activity types to exclude…" data-action="goalExcludeSearch">
                <div id="goal-exclude-dropdown" class="goal-exclude-dropdown" hidden></div>
            </div>
            <div id="goal-exclude-chips" class="goal-exclude-chips"></div>
        </div>
    `;

    var body = document.getElementById("goal-counting-body");
    if(!body) return;
    body.innerHTML = html;
    renderGoalExcludeChips();
    renderGoalExcludeOptions("");
    registerGoalExcludeOutsideClose();
}

// renderGoalExcludeChips renders the currently-excluded types as removable chips.
function renderGoalExcludeChips() {
    var container = document.getElementById("goal-exclude-chips");
    if(!container) return;

    var excluded = goalCountingSettings.filter(function(setting) { return !setting.counts_toward_goal; });
    if(excluded.length === 0) {
        container.innerHTML = '<span class="goal-exclude-none">All activity types count toward your goal.</span>';
        return;
    }
    container.innerHTML = excluded.map(function(setting) {
        return `<span class="goal-exclude-chip">${escapeHTML(setting.action_name)}<button type="button" title="Count this type again" data-action="includeGoalActivity" data-action-id="${setting.action_id}" aria-label="Count ${escapeHTML(setting.action_name)} again"><img src="/assets/x.svg" alt=""></button></span>`;
    }).join("");
}

// renderGoalExcludeOptions fills the dropdown with the not-yet-excluded types matching the search.
function renderGoalExcludeOptions(filterText) {
    var dropdown = document.getElementById("goal-exclude-dropdown");
    if(!dropdown) return;

    var term = (filterText || "").trim().toLowerCase();
    var available = goalCountingSettings.filter(function(setting) {
        return setting.counts_toward_goal && (term === "" || setting.action_name.toLowerCase().indexOf(term) !== -1);
    });

    if(available.length === 0) {
        dropdown.innerHTML = '<div class="goal-exclude-empty">No matching activity types.</div>';
        return;
    }
    dropdown.innerHTML = available.map(function(setting) {
        return `<div class="goal-exclude-option clickable" data-action="excludeGoalActivity" data-action-id="${setting.action_id}">${escapeHTML(setting.action_name)}</div>`;
    }).join("");
}

function filterGoalExcludeOptions() {
    var input = document.getElementById("goal-exclude-search");
    showGoalExcludeDropdown(true);
    renderGoalExcludeOptions(input ? input.value : "");
}

function showGoalExcludeDropdown(show) {
    var dropdown = document.getElementById("goal-exclude-dropdown");
    if(dropdown) dropdown.hidden = !show;
}

function excludeGoalActivity(actionID) { updateGoalCounting(actionID, false); }
function includeGoalActivity(actionID) { updateGoalCounting(actionID, true); }

// updateGoalCounting persists one type's preference and re-renders from the authoritative list
// the API returns. The search is cleared and the dropdown closed after a change.
function updateGoalCounting(actionID, countsTowardGoal) {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            var result;
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e + ' - Response: ' + this.responseText);
                error("Could not reach API.");
                return;
            }
            if(result.error) {
                error(result.error);
                renderGoalCountingSection();
                return;
            }
            goalCountingSettings = result.activity_goal_settings || [];
            var input = document.getElementById("goal-exclude-search");
            if(input) input.value = "";
            showGoalExcludeDropdown(false);
            renderGoalExcludeChips();
            renderGoalExcludeOptions("");
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("put", api_url + "auth/activity-goal-settings");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(JSON.stringify({ "action_id": actionID, "counts_toward_goal": countsTowardGoal }));
}

function registerGoalExcludeOutsideClose() {
    if(goalExcludeOutsideCloseRegistered) return;
    goalExcludeOutsideCloseRegistered = true;
    document.addEventListener('click', function(e) {
        if(!e.target.closest('.goal-exclude-input-wrap')) {
            showGoalExcludeDropdown(false);
        }
    });
}

// bindGoalCountingActions wires the picker's delegated handlers inside container.
function bindGoalCountingActions(container) {
    on_action(container, {
        includeGoalActivity: function(element) { includeGoalActivity(element.dataset.actionId); },
        excludeGoalActivity: function(element) { excludeGoalActivity(element.dataset.actionId); }
    });
    on_action(container, {
        goalExcludeSearch: function() { filterGoalExcludeOptions(); }
    }, 'keyup');
    on_action(container, {
        goalExcludeSearch: function() { showGoalExcludeDropdown(true); }
    }, 'focusin');
}
