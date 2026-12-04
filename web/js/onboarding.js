// /onboarding — setting up a new account, step by step (docs/onboarding.md). It is a takeover
// (docs/takeover.md): until it is finished, every other page sends the user here. Each step
// saves through the endpoint the rest of the app uses as soon as it's answered, so leaving
// and coming back re-enters nothing. Finishing (POST auth/onboarding/complete) lifts the lock;
// every step can be passed without filling anything in.

var jwt;
var user_id = 0;
var loginData = null;
var onboarding = null;

// The step the user was on, per user and device, so a reload or the Strava round trip comes
// back to it. Cleared on finishing.
function onboardingStepKey() {
    return "trh_onboarding_step_" + user_id;
}

function rememberOnboardingStep(key) {
    try { localStorage.setItem(onboardingStepKey(), key); } catch (e) { /* private mode */ }
}

function rememberedOnboardingStep() {
    try { return localStorage.getItem(onboardingStepKey()); } catch (e) { return null; }
}

function forgetOnboardingStep() {
    try { localStorage.removeItem(onboardingStepKey()); } catch (e) { /* private mode */ }
}

function load_page(result) {
    if (result === false) {
        logInPageRedirect();
        return;
    }
    loginData = JSON.parse(result);
    // Finished already (or verify comes first): nothing to do here.
    if (loginData.pending_flow !== "onboarding") {
        frontPageRedirect();
        return;
    }
    user_id = loginData.data.id;
    showLoggedInMenu();
    loadOnboarding();
}

function loadOnboarding() {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState != 4) return;
        var result;
        try {
            result = JSON.parse(this.responseText);
        } catch (e) {
            error("Could not reach API.");
            return;
        }
        if (result.error) {
            error(result.error);
            return;
        }
        clearResponse();
        onboarding = result.onboarding;
        mountOnboarding();
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/onboarding");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
}

function mountOnboarding() {
    var steps = buildOnboardingSteps(onboarding);
    var remembered = rememberedOnboardingStep();
    var startAt = 0;
    steps.forEach(function(step, i) {
        if (step.key === remembered) startAt = i;
    });

    takeoverMount({
        steps: steps,
        startAt: startAt,
        onStep: function(index, step) { rememberOnboardingStep(step.key); },
        onFinish: function() {
            forgetOnboardingStep();
            window.location = "/";
        }
    });
}

// buildOnboardingSteps lays out the steps this user gets: the season step only when there is
// one to join (or they joined one), the import steps only when Strava or Hevy is on.
function buildOnboardingSteps(state) {
    var imports = state.strava_enabled || state.hevy_enabled;
    var steps = [welcomeStep(state)];
    var season = seasonStep(state);
    if (season) steps.push(season);
    if (imports) {
        steps.push(connectStep(state));
        steps.push(countsStep());
        steps.push(heartRateStep());
    }
    var push = notificationsStep();
    if (push) steps.push(push);
    steps.push(doneStep());
    return steps;
}

// ── Welcome ──────────────────────────────────────────────────────────────────

function welcomeStep(state) {
    return {
        key: "welcome",
        nextLabel: "Get started",
        html: `
            <h1 class="takeover-title">Welcome, ${escapeHTML(state.first_name)}</h1>
            <p class="takeover-text">Here you set a weekly workout goal, log your workouts and keep your streak going together with everyone else in the season.</p>
            <p class="takeover-text">A few quick choices and you're in. You can skip any of them and change them later under Account.</p>`
    };
}

// ── Season ───────────────────────────────────────────────────────────────────

function seasonStep(state) {
    if (state.joined_seasons && state.joined_seasons.length) {
        var names = state.joined_seasons.map(function(season) { return "<b>" + escapeHTML(season.name) + "</b>"; }).join(", ");
        return {
            key: "season",
            done: true,
            html: `
                <h1 class="takeover-title">You're in</h1>
                <p class="takeover-text">You've joined ${names}. Your weekly goal and the leaderboard are on the front page.</p>`
        };
    }

    var choices = state.joinable_seasons || [];
    if (!choices.length) {
        return null;
    }

    var invited = state.invite_season;
    var listHTML = "";
    if (!invited) {
        listHTML = `
            <div class="onb-seasons" role="radiogroup" aria-label="Seasons you can join">
                ${choices.map(function(season) {
                    return `
                    <label class="onb-season">
                        <input type="radio" name="onb-season" value="${season.id}" data-action="pickSeason">
                        <span class="onb-season-name">${escapeHTML(season.name)}</span>
                        <span class="onb-season-dates">${GetDateString(new Date(season.start), false)} to ${GetDateString(new Date(season.end), false)}</span>
                    </label>`;
                }).join("")}
            </div>`;
    }

    return {
        key: "season",
        top: true,
        canSkip: true,
        nextLabel: "Join season",
        html: `
            <h1 class="takeover-title">${invited ? "You're invited to a season" : "Join a season"}</h1>
            <p class="takeover-text">A season runs for a few weeks. Everyone in it sets a weekly goal and tries to keep it every week.</p>
            ${listHTML}
            <div id="onb-goal-form"></div>`,
        onShow: function() {
            if (invited && !document.querySelector("#onb-goal-form .goal-form")) {
                showSeasonForm(invited.id);
            }
        },
        next: function() {
            // Joined on an earlier pass (the user came Back): nothing to save twice.
            if (this.done) return Promise.resolve();
            var seasonID = invited ? invited.id : selectedSeasonID();
            if (!seasonID) {
                error("Pick a season to join, or skip it for now.");
                return Promise.reject(new Error("no season"));
            }
            return submitGoal(seasonID);
        }
    };
}

function selectedSeasonID() {
    var checked = document.querySelector("input[name='onb-season']:checked");
    return checked ? checked.value : null;
}

// showSeasonForm loads the season and shows the shared join form for it.
function showSeasonForm(seasonID) {
    var slot = document.getElementById("onb-goal-form");
    slot.innerHTML = `<p class="takeover-note">Loading the season…</p>`;
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState != 4) return;
        var result;
        try {
            result = JSON.parse(this.responseText);
        } catch (e) {
            error("Could not reach API.");
            return;
        }
        if (result.error) {
            slot.innerHTML = "";
            error(result.error);
            return;
        }
        slot.innerHTML = goalFormHTML(result.season, 3);
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/seasons/" + seasonID);
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
}

// ── Connect Strava or Hevy ───────────────────────────────────────────────────

function connectStep(state) {
    var strava = "";
    if (state.strava_enabled) {
        strava = state.strava_connected
            ? `<p class="onb-connected"><img src="/assets/check.svg" alt="">Strava is connected.</p>`
            : `<button type="button" class="btn btn--block onb-strava" data-action="connectStrava"><img src="/assets/strava-logo.svg" alt="">Connect Strava</button>`;
    }
    var hevy = "";
    if (state.hevy_enabled) {
        hevy = state.hevy_connected
            ? `<p class="onb-connected"><img src="/assets/check.svg" alt="">Hevy is connected.</p>`
            : `
            <form action="" data-action="connectHevy" class="onb-hevy">
                <div class="field">
                    <label class="field-label" for="hevy_api_key">Hevy API key</label>
                    <input type="text" id="hevy_api_key" autocomplete="off" required>
                    <p class="field-hint">Hevy PRO only. Find it in Hevy under Settings, then Developer.</p>
                </div>
                <button type="submit" class="btn btn--ghost btn--block">Connect Hevy</button>
            </form>`;
    }
    var both = state.strava_enabled && state.hevy_enabled;
    return {
        key: "connect",
        done: state.strava_connected || state.hevy_connected,
        canSkip: !(state.strava_connected || state.hevy_connected),
        html: `
            <h1 class="takeover-title">Bring in your workouts</h1>
            <p class="takeover-text">Connect ${both ? "Strava or Hevy" : (state.strava_enabled ? "Strava" : "Hevy")} and your workouts show up here by themselves. You can also log them by hand.</p>
            ${strava}
            ${hevy}`
    };
}

function stravaAuthorizeURL() {
    return "https://www.strava.com/oauth/authorize?client_id=" + encodeURIComponent(loginData.strava_client_id) +
        "&response_type=code&redirect_uri=" + encodeURIComponent(loginData.strava_redirect_uri) +
        "&approval_prompt=force&scope=activity:read_all&state=onboarding";
}

// connectStrava leaves for Strava. It comes back to /oauth, which saves the code and returns
// here; the step after Connect is where the user picks up.
function connectStrava() {
    var steps = takeoverState.steps;
    var next = steps[takeoverState.index + 1];
    if (next) rememberOnboardingStep(next.key);
    window.location = stravaAuthorizeURL();
}

function connectHevy() {
    var key = document.getElementById("hevy_api_key").value.trim();
    if (key === "") {
        error("Enter your Hevy API key.");
        return;
    }
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState != 4) {
            info("Connecting Hevy...");
            return;
        }
        var result;
        try {
            result = JSON.parse(this.responseText);
        } catch (e) {
            error("Could not reach API.");
            return;
        }
        if (result.error) {
            error(result.error);
            return;
        }
        clearResponse();
        document.querySelector("#takeover-steps .onb-hevy").outerHTML = `<p class="onb-connected"><img src="/assets/check.svg" alt="">Hevy is connected.</p>`;
        takeoverState.steps[takeoverState.index].done = true;
        document.getElementById("takeover-skip").hidden = true;
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/users/" + user_id + "/hevy");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(JSON.stringify({ hevy_api_key: key }));
}

// ── What counts ──────────────────────────────────────────────────────────────

function countsStep() {
    var loaded = false;
    return {
        key: "counts",
        top: true,
        html: `
            <h1 class="takeover-title">Anything that shouldn't count?</h1>
            <p class="takeover-text">Every workout you import counts toward your weekly goal, except the kinds you leave out here. Walks are left out to start with; remove them if yours should count. Left-out workouts still show up in your history.</p>
            <div id="goal-counting-body"><p class="takeover-note">Loading activity types…</p></div>`,
        onShow: function() {
            if (loaded) return;
            loaded = true;
            renderGoalCountingSection({ intro: false });
        }
    };
}

// ── Heart rate ───────────────────────────────────────────────────────────────

// heartRateStep sets the training profile behind the heart-rate zones on imported workouts:
// birth date, max and resting heart rate, and the zone system (web/js/hr-zones.js, shared
// with /account → Training). The per-sport maxes stay on /account. Continue saves only when
// something was filled in or changed, so passing through leaves everything automatic.
function heartRateStep() {
    var loaded = false;
    var initialSystem = null;
    return {
        key: "heartrate",
        top: true,
        html: `
            <h1 class="takeover-title">Your heart rate</h1>
            <p class="takeover-text">Workouts with heart-rate data are split into zones. These help them fit you. Leave them blank and the zones are worked out from your workouts.</p>
            <div class="field">
                <label for="birth_date" class="field-label">Birth date</label>
                <input type="date" id="birth_date" data-action="hrFieldInput">
            </div>
            <div class="field">
                <label for="max_heartrate" class="field-label">Max heart rate</label>
                <input type="number" id="max_heartrate" min="100" max="240" inputmode="numeric" placeholder="Automatic" data-action="hrFieldInput">
                <span class="field-hint">If you know it from a test. Otherwise the highest heart rate in your workouts is used, or an estimate from your age.</span>
            </div>
            <div class="field">
                <label for="resting_heartrate" class="field-label">Resting heart rate</label>
                <input type="number" id="resting_heartrate" min="25" max="120" inputmode="numeric" placeholder="e.g. 50" data-action="hrFieldInput">
                <span class="field-hint">Only the heart-rate reserve zone system uses it.</span>
            </div>
            <div class="field">
                <label for="hr_zone_system" class="field-label">Zone system</label>
                <select id="hr_zone_system" data-action="hrFieldInput"></select>
                <span class="field-hint" id="hr_zone_system_description"></span>
                <div class="hr-zone-preview" id="hr_zone_preview"></div>
            </div>`,
        onShow: function() {
            if (loaded) return;
            loaded = true;
            hrZoneUserLoaded = true;
            loadHRZoneSystems();
        },
        next: function() {
            var birth = document.getElementById("birth_date").value;
            var max = document.getElementById("max_heartrate").value;
            var rest = document.getElementById("resting_heartrate").value;
            var system = document.getElementById("hr_zone_system").value;
            if (initialSystem === null) initialSystem = hrZoneSystems.length ? hrZoneSystems[0].key : "";
            if (birth === "" && max === "" && rest === "" && (system === "" || system === initialSystem)) {
                return Promise.resolve();
            }
            return saveOnboardingTrainingProfile({
                "birth_date": birth === "" ? null : new Date(birth).toISOString(),
                "max_heartrate": max === "" ? null : parseInt(max, 10),
                "resting_heartrate": rest === "" ? null : parseInt(rest, 10),
                "hr_zone_system": system === "" ? null : system,
                "sport_max_heartrates": []
            });
        }
    };
}

// hrFieldInput keeps the zone preview in step with the form: the age estimate follows the
// birth date.
function hrFieldInput() {
    hrAgeEstimate = ageBasedMaxHR(document.getElementById("birth_date").value || null);
    updateHRZonePreview();
}

function saveOnboardingTrainingProfile(profile) {
    return new Promise(function(resolve, reject) {
        var xhttp = new XMLHttpRequest();
        xhttp.onreadystatechange = function() {
            if (this.readyState != 4) {
                info("Saving...");
                return;
            }
            var result;
            try {
                result = JSON.parse(this.responseText);
            } catch (e) {
                error("Could not reach API.");
                reject(e);
                return;
            }
            if (result.error) {
                error(result.error);
                reject(new Error(result.error));
                return;
            }
            clearResponse();
            resolve();
        };
        xhttp.withCredentials = true;
        xhttp.open("put", api_url + "auth/users/" + user_id + "/training-profile");
        xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
        xhttp.setRequestHeader("Authorization", jwt);
        xhttp.send(JSON.stringify(profile));
    });
}

// ── Notifications ────────────────────────────────────────────────────────────

function pushSupported() {
    return "serviceWorker" in navigator && "PushManager" in window && "Notification" in window;
}

// notificationsStep is left out where this browser can't do push at all.
// Whether this account was subscribed on this device during onboarding. Permission is per
// browser, not per account: a browser that already allowed notifications for someone else
// still has to subscribe this account, so a granted permission alone isn't "done".
var pushSubscribed = false;

function notificationsStep() {
    if (!pushSupported()) return null;
    return {
        key: "notifications",
        canSkip: true,
        html: `
            <h1 class="takeover-title">Get a nudge</h1>
            <p class="takeover-text">Notifications remind you on Sunday if your week isn't done yet, and tell you about new achievements and news.</p>
            <div id="onb-push">${pushStateHTML()}</div>`,
        // Asked here, the front page doesn't need to ask again on this device.
        onShow: function() {
            try { localStorage.setItem(PUSH_PROMPT_DISMISSED_KEY, "true"); } catch (e) { /* private mode */ }
        }
    };
}

function pushStateHTML() {
    if (pushSubscribed) {
        return `<p class="onb-connected"><img src="/assets/check.svg" alt="">Notifications are on for this device.</p>`;
    }
    if (Notification.permission === "denied") {
        return `<p class="takeover-note">Notifications are blocked for this site. Allow them in your browser's site settings, then turn them on under Account.</p>`;
    }
    return `<button type="button" class="btn btn--block" data-action="enablePush"><img src="/assets/bell.svg" alt="" class="color-invert">Turn on notifications</button>`;
}

// enablePush asks inside the click (browsers require a user gesture), then subscribes.
function enablePush() {
    Notification.requestPermission().then(function(permission) {
        if (permission !== "granted") {
            document.getElementById("onb-push").innerHTML = pushStateHTML();
            return;
        }
        register_push(jwt, "{{ .vapidPublicKey }}", true, true, true, true).then(function(subscribed) {
            document.getElementById("onb-push").innerHTML = pushStateHTML();
            if (subscribed) {
                pushSubscribed = true;
                document.getElementById("onb-push").innerHTML = pushStateHTML();
                takeoverState.steps[takeoverState.index].done = true;
                document.getElementById("takeover-skip").hidden = true;
            }
        });
    });
}

// ── Done ─────────────────────────────────────────────────────────────────────

function doneStep() {
    return {
        key: "done",
        nextLabel: "Go to the front page",
        html: `
            <h1 class="takeover-title">You're all set</h1>
            <p class="takeover-text">Log a workout from the front page whenever you've trained. Your week, your streak and the season's leaderboard are all there.</p>`,
        next: function() {
            return completeOnboarding();
        }
    };
}

function completeOnboarding() {
    return new Promise(function(resolve, reject) {
        var xhttp = new XMLHttpRequest();
        xhttp.onreadystatechange = function() {
            if (this.readyState != 4) return;
            var result;
            try {
                result = JSON.parse(this.responseText);
            } catch (e) {
                error("Could not reach API.");
                reject(e);
                return;
            }
            if (result.error) {
                error(result.error);
                reject(new Error(result.error));
                return;
            }
            resolve();
        };
        xhttp.withCredentials = true;
        xhttp.open("post", api_url + "auth/onboarding/complete");
        xhttp.setRequestHeader("Authorization", jwt);
        xhttp.send();
    });
}

// ── Bootstrap ────────────────────────────────────────────────────────────────

function bindOnboardingActions() {
    var frame = document.getElementById("takeover-frame");
    on_action(frame, {
        connectStrava: connectStrava,
        enablePush: enablePush
    });
    on_action(frame, {
        pickSeason: function(element) { showSeasonForm(element.value); },
        hrFieldInput: hrFieldInput
    }, "change");
    on_action(frame, {
        hrFieldInput: hrFieldInput
    }, "input");
    on_action(frame, {
        connectHevy: function(element, event) { event.preventDefault(); connectHevy(); }
    }, "submit");
    bindGoalFormActions(frame);
    bindGoalCountingActions(frame);
}

document.addEventListener("DOMContentLoaded", function() {
    bindOnboardingActions();
    info("Loading...");
    showLoggedOutMenu();
    jwt = get_cookie("treningheten");
    get_login(jwt);
});
