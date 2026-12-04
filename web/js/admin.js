// The signed-in admin's user ID, so the user list doesn't offer to disable yourself.
var currentAdminID = null;

// Every user, disabled ones included, as served by GET admin/users.
var adminUsers = [];

function load_page(result) {

    var admin = false

    if(result !== false) {
        var login_data = JSON.parse(result);

        try {
            admin = login_data.data.admin
            currentAdminID = login_data.data.id
        } catch {
            admin = false
        }

        showAdminMenu(admin)
    }

    var html = `
                <div class="modules" id="admin-page">

                    <div class="server-info-module" id="server-info-module">

                        <div class="server-info" id="server-info">
                            <h3 id="server-info-title">Server info</h3>
                            <p class="server-info-loading">Loading...</p>
                        </div>

                    </div>

                    <div class="server-info-module" id="stats-module">

                        <div class="server-info" id="admin-stats">
                            <h3 id="admin-stats-title">Statistics</h3>
                            <p class="server-info-loading">Loading...</p>
                        </div>

                    </div>

                    <div class="admin-module" id="features-module">

                        <h3 id="features-module-title">Features:</h3>

                        <div class="field-check">
                            <input type="checkbox" id="setting-wrapped" data-action="setWrappedEnabled" disabled>
                            <label for="setting-wrapped">Wrapped (year in review)</label>
                        </div>
                        <p class="field-hint">When off, the front-page banner and the Statistics link are hidden, and Wrapped can't be opened by anyone.</p>

                    </div>

                    <div class="admin-module admin-module--wide" id="users-module">

                        <h3 id="users-module-title">Users:</h3>

                        <div class="admin-user-list" id="admin-user-list">
                            <p class="server-info-loading">Loading...</p>
                        </div>

                    </div>

                    <div class="invitation-module" id="invitation-module">

                        <div class="invites" id="invites">

                            <h3 id="invitation-module-title">Invites:</h3>

                            <div class="invite-list" id="invite-list">
                            </div>

                            <div class="field invite-season-field">
                                <label class="field-label" for="invite-season">Season to suggest</label>
                                <select id="invite-season"><option value="">No season</option></select>
                                <p class="field-hint">The new member is offered this season first while setting up their account.</p>
                            </div>

                            <button type="submit" data-action="generateInvite" id="generate_invite_button" class="btn"><img src="assets/plus.svg" class="color-invert">Generate</button>

                        </div>

                    </div>

                    <div class="admin-module admin-module--wide" id="week-fix-module">

                        <h3 id="week-fix-module-title">Fix a week:</h3>

                        <p class="field-hint week-fix-intro">Pick a finished week to see its results, debts and sick leave. Add forgotten workouts or sick leave, then apply the fix: debts and their achievements are brought in line with the week for everyone in the season. Paid and spun debts are never changed.</p>

                        <form action="" data-action="loadFixWeek">

                            <div class="field">
                                <label for="fix-week" class="field-label">A day in the week</label>
                                <input type="date" id="fix-week" name="fix-week" required>
                            </div>

                            <button type="submit" id="fix-week-button" class="btn btn--block"><img src="assets/done.svg" class="color-invert">Check week</button>

                        </form>

                        <div class="week-fix-result" id="week-fix-result" hidden></div>

                    </div>

                    <div class="prize-module" id="prize-module">

                        <div class="prize-form" id="prize-form">

                            <h3 id="prize-module-title">Prize:</h3>

                            <form action="" data-action="addPrize">

                                <div class="field">
                                    <label for="prize-name" class="field-label">Name of prize</label>
                                    <input type="text" id="prize-name" name="prize-name" autocomplete="off" required>
                                </div>

                                <div class="field">
                                    <label for="prize-quantity" class="field-label">Quantity of prize</label>
                                    <input type="number" id="prize-quantity" name="prize-quantity" value="1" min="1" required>
                                </div>

                                <button type="submit" id="add-prize-button" class="btn btn--block"><img src="assets/done.svg" class="color-invert">Add prize</button>

                            </form>

                        </div>

                    </div>

                    <div class="add-season-module" id="add-season-module">

                        <div class="season-form" id="season-form">

                            <h3 id="season-module-title">Season:</h3>

                            <form action="" data-action="addSeason">

                                <!-- min is a monday (start) or sunday (end) and step="7" counts days from
                                     it, so the browser only accepts mondays and sundays. placeSeasonLength
                                     moves the end's min to the picked start's sunday. -->
                                <div class="field-row">
                                    <div class="field">
                                        <label for="season-start" class="field-label">Start (monday)</label>
                                        <input type="date" id="season-start" name="season-start" min="2000-01-03" step="7" required>
                                    </div>
                                    <div class="field">
                                        <label for="season-end" class="field-label">End (sunday)</label>
                                        <input type="date" id="season-end" name="season-end" min="2000-01-09" step="7" required>
                                    </div>
                                </div>
                                <span class="field-hint season-length" id="season-length" aria-live="polite"></span>

                                <div class="field">
                                    <label for="season-name" class="field-label">Name</label>
                                    <input type="text" id="season-name" name="season-name" placeholder="e.g. Spring 2026" autocomplete="off" required>
                                </div>

                                <div class="field">
                                    <label for="season-desc" class="field-label">Description</label>
                                    <textarea id="season-desc" name="season-desc" placeholder="What is this season about?" autocomplete="off" required></textarea>
                                </div>

                                <div class="field-row">
                                    <div class="field">
                                        <label for="season-sickleave" class="field-label">Sick leave</label>
                                        <input type="number" id="season-sickleave" name="season-sickleave" value="0" min="0" max="99" required>
                                    </div>
                                    <div class="field">
                                        <label for="season-prize" class="field-label">Prize</label>
                                        <select id="season-prize" name="season-prize" required></select>
                                    </div>
                                </div>

                                <!-- Saved workouts (docs/flexible-workouts.md): off at 0. The line under
                                     the fields says the rule the two numbers make, as people will read it. -->
                                <div class="field-row">
                                    <div class="field">
                                        <label for="season-saved-max" class="field-label">Saved workouts per person</label>
                                        <input type="number" id="season-saved-max" name="season-saved-max" value="0" min="0" max="10" required data-action="placeSavedWorkoutsRule">
                                        <span class="field-hint">0 turns it off.</span>
                                    </div>
                                    <div class="field">
                                        <label for="season-saved-weeks" class="field-label">Weeks each one lasts</label>
                                        <input type="number" id="season-saved-weeks" name="season-saved-weeks" value="1" min="1" max="12" required data-action="placeSavedWorkoutsRule">
                                    </div>
                                </div>
                                <p class="saved-rule-preview" id="season-saved-rule" aria-live="polite"></p>

                                <div class="field-check">
                                    <input type="checkbox" id="join_anytime" name="join_anytime" value="join_anytime">
                                    <label for="join_anytime" title="Should people be able to join after season start?">Let users join the season at any point.</label>
                                </div>

                                <button type="submit" id="add-season-button" class="btn btn--block"><img src="assets/done.svg" class="color-invert">Add season</button>

                            </form>

                        </div>

                    </div>

                    <div class="admin-module" id="achievement-module">

                        <h3 id="achievement-module-title">Give achievement:</h3>

                        <form action="" data-action="giveAchievement">

                            <div class="field">
                                <label for="achievement-user" class="field-label">User</label>
                                <select id="achievement-user" class="admin-user-select" data-placeholder="Choose user" required></select>
                            </div>

                            <div class="field">
                                <label for="achievement-select" class="field-label">Achievement</label>
                                <select id="achievement-select" required></select>
                            </div>

                            <div class="field">
                                <label for="achievement-date" class="field-label">Given at <span class="field-hint">(optional, defaults to now)</span></label>
                                <input type="date" id="achievement-date" name="achievement-date">
                            </div>

                            <button type="submit" id="give-achievement-button" class="btn btn--block"><img src="assets/done.svg" class="color-invert">Give achievement</button>

                        </form>

                    </div>

                    <div class="admin-module" id="push-module">

                        <h3 id="push-module-title">Push notification:</h3>

                        <form action="" data-action="pushNotification">

                            <div class="field">
                                <label for="push-target" class="field-label">Send to</label>
                                <select id="push-target" data-action="pushTargetChanged">
                                    <option value="user">One user</option>
                                    <option value="seasons">Season participants</option>
                                </select>
                            </div>

                            <div class="field" id="push-user-field">
                                <label for="push-user" class="field-label">User</label>
                                <select id="push-user" class="admin-user-select" data-placeholder="Choose user" required></select>
                            </div>

                            <div class="field" id="push-seasons-field" role="group" aria-labelledby="push-seasons-label" hidden>
                                <p class="field-label" id="push-seasons-label">Seasons</p>
                                <div id="push-seasons" class="field-check-group"><p class="field-hint">Loading seasons...</p></div>
                                <p id="push-reach" class="field-hint"></p>
                            </div>

                            <div class="field">
                                <label for="push-title" class="field-label">Title</label>
                                <input type="text" id="push-title" name="push-title" autocomplete="off" required>
                            </div>

                            <div class="field">
                                <label for="push-body" class="field-label">Body</label>
                                <textarea id="push-body" name="push-body" autocomplete="off" required></textarea>
                            </div>

                            <div class="field">
                                <label for="push-category" class="field-label">Opens</label>
                                <select id="push-category">
                                    <option value="general">Front page</option>
                                    <option value="news">News</option>
                                    <option value="achievement">Achievements</option>
                                    <option value="account">Account</option>
                                    <option value="wrapped">Wrapped</option>
                                </select>
                            </div>

                            <button type="submit" id="push-button" class="btn btn--block"><img src="assets/done.svg" class="color-invert">Push to all devices</button>

                        </form>

                    </div>

                    <div class="admin-module" id="sync-module" hidden>

                        <h3 id="sync-module-title">Integration sync:</h3>

                        <form action="" id="strava-sync-form" hidden data-action="syncIntegration" data-integration="strava">

                            <div class="field">
                                <label for="strava-sync-user" class="field-label">Strava: re-fetch activities for</label>
                                <select id="strava-sync-user" class="admin-user-select" data-placeholder="All connected users"></select>
                            </div>

                            <button type="submit" id="strava-sync-button" class="btn btn--block"><img src="assets/done.svg" class="color-invert">Sync Strava</button>

                        </form>

                        <form action="" id="media-sync-form" hidden data-action="syncIntegration" data-integration="media">

                            <div class="field">
                                <label for="media-sync-user" class="field-label">Media: re-sync playback for</label>
                                <select id="media-sync-user" class="admin-user-select" data-placeholder="All connected users"></select>
                            </div>

                            <button type="submit" id="media-sync-button" class="btn btn--block"><img src="assets/done.svg" class="color-invert">Sync media</button>

                        </form>

                    </div>

                </div>
    `;

    document.getElementById('content').innerHTML = html;
    document.getElementById('card-header').innerHTML = 'Ultimate power.';
    clearResponse();
    placeSavedWorkoutsRule();
    document.getElementById("season-start").addEventListener("change", placeSeasonLength);
    document.getElementById("season-end").addEventListener("change", placeSeasonLength);

    if(result !== false) {
        showLoggedInMenu();

        if(!admin) {
            document.getElementById('content').innerHTML = "...";
            error("You are not an admin.")
        } else {
            getServerInfo();
            getFeatureSettings();
            getAdminStats();
            getAdminUsers();
            getInvites();
            getPrizes();
            getAchievements();
        }

    } else {
        showLoggedOutMenu();
        invalid_session();
    }
}

// adminRequest sends a JSON request to the API and hands the parsed result to onSuccess.
// API errors and unparseable responses are shown through the shared helpers instead.
function adminRequest(method, path, body, onSuccess) {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState != 4) {
            return;
        }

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
            return;
        }

        onSuccess(result);
    };
    xhttp.withCredentials = true;
    xhttp.open(method, api_url + path);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(body === null ? null : JSON.stringify(body));
    return false;
}

function escapeHTML(value) {
    return String(value == null ? "" : value)
        .replace(/&/g, "&amp;")
        .replace(/</g, "&lt;")
        .replace(/>/g, "&gt;")
        .replace(/"/g, "&quot;")
        .replace(/'/g, "&#39;");
}

function getServerInfo() {
    adminRequest("get", "admin/server-info", null, function(result) {
        placeServerInfo(result.server);
        placeIntegrationSync(result.server);
    });
}

function serverInfoBadge(on, onText, offText) {
    onText = onText || "Enabled";
    offText = offText || "Disabled";
    return on
        ? `<span class="info-badge info-badge--on">` + onText + `</span>`
        : `<span class="info-badge info-badge--off">` + offText + `</span>`;
}

// serverInfoRow renders a key/value row. Values are trusted markup (badges) or config
// values the admin set themselves.
function serverInfoRow(key, value) {
    if(value === undefined || value === null || value === "") {
        value = "—";
    }
    return `<div class="info-row"><span class="info-key">` + key + `</span><span class="info-value">` + value + `</span></div>`;
}

function placeServerInfo(serverInfo) {
    var s = serverInfo || {};
    var db = s.database || {};
    var smtp = s.smtp || {};
    var strava = s.strava || {};
    var hevy = s.hevy || {};
    var mcp = s.mcp || {};
    var ai = s.ai || {};
    var push = s.push || {};
    var media = s.media || {};

    var dbTarget = "—";
    if((db.type || "").toLowerCase() === "sqlite") {
        dbTarget = db.location || "—";
    } else if(db.host) {
        dbTarget = db.host + (db.port ? ":" + db.port : "") + (db.name ? " / " + db.name : "");
    }

    var environmentBadge = `<span class="info-badge info-badge--neutral">` + (s.environment || "unknown") + `</span>`;

    var html = `
        <h3 id="server-info-title">Server info</h3>
        <div class="info-sections">

            <div class="info-section">
                <div class="info-section-head">Application ` + environmentBadge + `</div>
                ` + serverInfoRow("Name", s.name) + `
                ` + serverInfoRow("Version", s.treningheten_version) + `
                ` + serverInfoRow("Timezone", s.timezone) + `
                ` + serverInfoRow("Port", s.port) + `
                ` + serverInfoRow("Log level", s.log_level) + `
                ` + serverInfoRow("External URL", s.external_url) + `
            </div>

            <div class="info-section">
                <div class="info-section-head">Database</div>
                ` + serverInfoRow("Type", db.type) + `
                ` + serverInfoRow("Target", dbTarget) + `
                ` + serverInfoRow("SSL", serverInfoBadge(db.ssl, "On", "Off")) + `
            </div>

            <div class="info-section">
                <div class="info-section-head">Email (SMTP) ` + serverInfoBadge(smtp.enabled) + `</div>
                ` + serverInfoRow("Host", smtp.host) + `
                ` + serverInfoRow("Port", smtp.port) + `
                ` + serverInfoRow("From", smtp.from) + `
            </div>

            <div class="info-section">
                <div class="info-section-head">Strava ` + serverInfoBadge(strava.enabled) + `</div>
                ` + serverInfoRow("Credentials", serverInfoBadge(strava.configured, "Configured", "Missing")) + `
                ` + serverInfoRow("Redirect URI", strava.redirect_uri) + `
            </div>

            <div class="info-section">
                <div class="info-section-head">Hevy ` + serverInfoBadge(hevy.enabled) + `</div>
            </div>

            <div class="info-section">
                <div class="info-section-head">Media ` + serverInfoBadge(media.enabled) + `</div>
                ` + serverInfoRow("Plex", serverInfoBadge(media.plex)) + `
                ` + serverInfoRow("Spotify", serverInfoBadge(media.spotify)) + `
                ` + serverInfoRow("Audiobookshelf", serverInfoBadge(media.audiobookshelf)) + `
            </div>

            <div class="info-section">
                <div class="info-section-head">MCP server ` + serverInfoBadge(mcp.enabled) + `</div>
            </div>

            <div class="info-section">
                <div class="info-section-head">AI (Ollama) ` + serverInfoBadge(ai.enabled) + `</div>
                ` + serverInfoRow("URL", ai.url) + `
                ` + serverInfoRow("Model", ai.model) + `
                ` + serverInfoRow("API key", serverInfoBadge(ai.api_key_set, "Set", "None")) + `
            </div>

            <div class="info-section">
                <div class="info-section-head">Push (VAPID) ` + serverInfoBadge(push.configured, "Configured", "Missing") + `</div>
                ` + serverInfoRow("Contact", push.contact) + `
            </div>

        </div>
    `;

    document.getElementById('server-info').innerHTML = html;
}

function getAdminStats() {
    adminRequest("get", "admin/stats", null, function(result) {
        placeAdminStats(result.stats);
    });
}

function adminStatsMetric(key, count, total, pct) {
    var value = count;
    if(total !== undefined && total !== null) {
        value += " / " + total;
    }
    if(pct !== undefined && pct !== null) {
        value += ` <span class="info-badge info-badge--neutral">` + pct + `%</span>`;
    }
    return serverInfoRow(key, value);
}

function placeAdminStats(stats) {
    var s = stats || {};

    var html = `
        <h3 id="admin-stats-title">Statistics</h3>
        <div class="info-sections">

            <div class="info-section">
                <div class="info-section-head">Users</div>
                ` + serverInfoRow("Total users", s.total_users) + `
                ` + adminStatsMetric("In a season now", s.users_in_season_now, s.total_users, s.users_in_season_now_pct) + `
                ` + adminStatsMetric("Notifications enabled", s.users_with_notifications, s.total_users, s.users_with_notifications_pct) + `
                ` + adminStatsMetric("Strava connected", s.users_with_strava, s.total_users, s.users_with_strava_pct) + `
            </div>

            <div class="info-section">
                <div class="info-section-head">Achievements</div>
                ` + serverInfoRow("Total achievements", s.achievements_total) + `
                ` + serverInfoRow("Avg. completion", `<span class="info-badge info-badge--neutral">` + s.avg_achievement_completion_pct + `%</span>`) + `
            </div>

        </div>
    `;

    document.getElementById('admin-stats').innerHTML = html;
}

function getAdminUsers() {
    adminRequest("get", "admin/users", null, function(result) {
        adminUsers = result.users || [];
        placeAdminUsers();
        placeUserSelects();
    });
}

function adminUserName(user) {
    return user.first_name + " " + user.last_name;
}

function placeAdminUsers() {
    var html = "";

    for(var i = 0; i < adminUsers.length; i++) {
        var user = adminUsers[i];

        var badges = "";
        if(user.admin) {
            badges += `<span class="info-badge info-badge--neutral">Admin</span>`;
        }
        if(!user.verified) {
            badges += `<span class="info-badge info-badge--off">Unverified</span>`;
        }
        if(!user.enabled) {
            badges += `<span class="info-badge info-badge--off">Disabled</span>`;
        }

        var action = "";
        if(user.id !== currentAdminID) {
            action = user.enabled
                ? `<button type="button" class="btn" data-action="setUserEnabled" data-user-id="` + user.id + `" data-enabled="false">Disable</button>`
                : `<button type="button" class="btn" data-action="setUserEnabled" data-user-id="` + user.id + `" data-enabled="true">Enable</button>`;
        }

        html += `
            <div class="admin-user` + (user.enabled ? `` : ` admin-user--disabled`) + `">
                <div class="admin-user-identity">
                    <div class="admin-user-name">` + escapeHTML(adminUserName(user)) + ` ` + badges + `</div>
                    <div class="admin-user-email">` + escapeHTML(user.email) + `</div>
                </div>
                ` + action + `
            </div>
        `;
    }

    document.getElementById("admin-user-list").innerHTML = html || "No users.";
}

// placeUserSelects fills every user picker on the page with the enabled users, keeping
// each picker's placeholder option and current choice.
function placeUserSelects() {
    var selects = document.getElementsByClassName("admin-user-select");

    for(var i = 0; i < selects.length; i++) {
        var select = selects[i];
        var previous = select.value;

        var options = `<option value="">` + escapeHTML(select.dataset.placeholder) + `</option>`;
        for(var j = 0; j < adminUsers.length; j++) {
            if(adminUsers[j].enabled) {
                options += `<option value="` + adminUsers[j].id + `">` + escapeHTML(adminUserName(adminUsers[j])) + `</option>`;
            }
        }

        select.innerHTML = options;
        select.value = previous;
        if(select.value !== previous) {
            select.value = "";
        }
    }
}

// setUserEnabled disables or re-enables a user. Disabling cuts off their access at once and
// takes them out of every ongoing and upcoming season; re-enabling restores access only.
function setUserEnabled(userID, enabled) {
    var user = adminUsers.find(function(candidate) { return candidate.id === userID; });
    var name = user ? adminUserName(user) : "this user";

    var question = enabled
        ? "Re-enable " + name + "? They regain access, but must rejoin seasons themselves."
        : "Disable " + name + "? They lose access immediately and leave all ongoing and upcoming seasons. Finished seasons are kept.";
    if(!confirm(question)) {
        return false;
    }

    return adminRequest("put", "admin/users/" + userID + "/enabled", { "enabled": enabled }, function(result) {
        success(result.message);
        for(var i = 0; i < adminUsers.length; i++) {
            if(adminUsers[i].id === result.user.id) {
                adminUsers[i] = result.user;
            }
        }
        placeAdminUsers();
        placeUserSelects();
    });
}

function getInvites() {
    adminRequest("get", "admin/invites", null, function(result) {
        placeInvites(result.invites);
    });
    getInviteSeasons();
}

// getInviteSeasons fills the "Season to suggest" picker with the seasons that aren't over.
function getInviteSeasons() {
    adminRequest("get", "auth/seasons", null, function(result) {
        var now = Date.now();
        var options = (result.seasons || []).filter(function(season) {
            return new Date(season.end).getTime() > now;
        }).map(function(season) {
            return `<option value="${season.id}">${escapeHTML(season.name)}</option>`;
        }).join("");
        document.getElementById("invite-season").innerHTML = `<option value="">No season</option>` + options;
    });
}

function placeInvites(invitesArray) {
    var html = ``;

    for(var i = 0; i < invitesArray.length; i++) {
        html += `
            <div id="" class="invitation-object">
                <div class="leaderboard-object-code">
                    Code: ` + escapeHTML(invitesArray[i].code) + `
                </div>
        `;

        if(invitesArray[i].season) {
            html += `
                    <div class="leaderboard-object-user">
                        Suggests: ` + escapeHTML(invitesArray[i].season.name) + `
                    </div>
                `;
        }

        if(invitesArray[i].used) {
            html += `
                    <div class="leaderboard-object-user">
                        Used by: ` + escapeHTML(invitesArray[i].recipient.first_name + ` ` + invitesArray[i].recipient.last_name) + `
                    </div>
                `;
        } else {
            html += `
                    <div class="leaderboard-object-user">
                        Not used
                    </div>
                    <button type="button" class="btn btn--ghost btn--sm" data-invite-code="` + escapeHTML(invitesArray[i].code) + `" data-action="copyInviteLink">Copy link</button>
                    <img class="btn btn--icon clickable" data-action="deleteInvite" data-invite-id="` + invitesArray[i].id + `" src="/assets/trash-2.svg"></img>
                `;
        }

        html += `</div>`;
    }

    document.getElementById("invite-list").innerHTML = html;
}

// inviteLink is the register link that fills in an invite code for the recipient.
function inviteLink(code) {
    return window.location.origin + "/register?invite=" + encodeURIComponent(code);
}

// copyInviteLink copies an unused invite's register link. The clipboard needs a secure
// context, so where it is unavailable the link is shown to copy by hand instead.
function copyInviteLink(button) {
    var link = inviteLink(button.getAttribute("data-invite-code"));
    if(!navigator.clipboard) {
        window.prompt("Copy this invite link:", link);
        return;
    }
    navigator.clipboard.writeText(link).then(function() {
        success("Invite link copied.");
    }, function() {
        window.prompt("Copy this invite link:", link);
    });
}

function generateInvite() {
    var seasonID = document.getElementById("invite-season").value;
    return adminRequest("post", "admin/invites", seasonID ? { season_id: seasonID } : null, function(result) {
        success(result.message);
        placeInvites(result.invites);
    });
}

// deleteInvite withdraws an unused invite. The route is DELETE; a used invite is refused
// with a 409 and its message shown.
function deleteInvite(inviteID) {
    if(!confirm("Are you sure you want to delete this invite?")) {
        return false;
    }

    return adminRequest("delete", "admin/invites/" + inviteID, null, function(result) {
        success(result.message);
        placeInvites(result.invites);
    });
}

// --- Fix a week (docs/admin-week-fix.md) ---------------------------------------------------

// The day (YYYY-MM-DD) of the week the panel shows, once one is loaded.
var fixWeekDate = null;

// loadFixWeek shows the picked week: GET admin/weeks is a dry run of the fix, so the panel
// lists what applying it would change.
function loadFixWeek(day) {
    day = day || document.getElementById("fix-week").value;
    if(!parsePickedDate(day)) {
        error("Pick a day in the week.");
        return false;
    }

    return adminRequest("get", "admin/weeks?date=" + encodeURIComponent(day), null, function(result) {
        fixWeekDate = day;
        clearResponse();
        placeFixWeek(result.reports || [], result.message);
    });
}

// fixWeekDay cuts a server timestamp down to its day as the server wrote it (the server's
// zone, not the browser's).
function fixWeekDay(timestamp) {
    return String(timestamp || "").slice(0, 10);
}

function fixWeekUserName(user) {
    return escapeHTML(((user && user.first_name) || "") + " " + ((user && user.last_name) || ""));
}

// fixWeekDebtText describes a debt as the report shows it.
function fixWeekDebtText(debt) {
    if(!debt) {
        return "No debt";
    }
    var text = debt.winner ? "Debt to " + fixWeekUserName(debt.winner) : "Debt for the wheel";
    if(debt.paid) {
        text += " (paid)";
    } else if(debt.spun) {
        text += " (spun)";
    }
    return text;
}

function fixWeekStatusBadges(entry) {
    var badges = [];
    if(!entry.competing) {
        badges.push(`<span class="info-badge info-badge--neutral">Not competing</span>`);
    } else if(entry.sick_leave) {
        badges.push(`<span class="info-badge info-badge--neutral">Sick leave</span>`);
    } else if(entry.won_week) {
        badges.push(`<span class="info-badge info-badge--on">Won</span>`);
    } else if(entry.owes_spin) {
        badges.push(`<span class="info-badge info-badge--alert">Owes a spin</span>`);
    } else if(!entry.full_week_participation) {
        badges.push(`<span class="info-badge info-badge--off">Joined this week</span>`);
    } else {
        badges.push(`<span class="info-badge info-badge--off">Missed</span>`);
    }
    if(entry.carry_used > 0) {
        badges.push(`<span class="info-badge info-badge--neutral">Saved workouts</span>`);
    }
    return badges.join(" ");
}

// fixWeekList renders a list of report lines (changes, warnings, achievements) under a label.
function fixWeekList(label, items, modifier) {
    if(!items || items.length === 0) {
        return "";
    }
    var html = `<div class="week-fix-list week-fix-list--` + modifier + `"><span class="week-fix-list-label">` + label + `</span><ul>`;
    for(var i = 0; i < items.length; i++) {
        html += `<li>` + escapeHTML(items[i]) + `</li>`;
    }
    return html + `</ul></div>`;
}

function fixWeekAchievementNames(achievements) {
    return (achievements || []).map(function(achievement) { return achievement.name; });
}

function placeFixWeekUser(report, entry) {
    var weekStart = fixWeekDay(report.week_start);
    var weekEnd = fixWeekDay(report.week_end);
    var dryRun = report.dry_run;
    var debtLine = fixWeekDebtText(entry.debt_before);
    if(JSON.stringify(entry.debt_before) !== JSON.stringify(entry.debt_after)) {
        debtLine += " → " + fixWeekDebtText(entry.debt_after);
    }

    return `
        <div class="week-fix-user">
            <div class="week-fix-user-head">
                <span class="admin-user-name">` + fixWeekUserName(entry.user) + `</span>
                <span class="week-fix-badges">` + fixWeekStatusBadges(entry) + `</span>
            </div>
            <div class="week-fix-user-facts">
                <span>` + entry.workouts + ` of ` + entry.goal + ` workouts</span>
                <span>` + entry.sickleave_left + ` sick leave left</span>
                <span>` + debtLine + `</span>
            </div>
            ` + fixWeekList(dryRun ? "Will change:" : "Changed:", entry.changes, "changes") + `
            ` + fixWeekList(dryRun ? "Will give:" : "Gave:", fixWeekAchievementNames(entry.achievements_granted), "changes") + `
            ` + fixWeekList(dryRun ? "Will take back:" : "Took back:", fixWeekAchievementNames(entry.achievements_revoked), "changes") + `
            ` + fixWeekList("Check:", entry.warnings, "warnings") + `
            <div class="week-fix-actions">
                <form action="" class="week-fix-action" data-action="addFixWorkout" data-user-id="` + escapeHTML(entry.user.id) + `">
                    <input type="date" name="date" aria-label="Workout day" min="` + weekStart + `" max="` + weekEnd + `" value="` + weekStart + `" required>
                    <input type="text" name="note" aria-label="Workout note" placeholder="Added by admin" maxlength="255" autocomplete="off">
                    <button type="submit" class="btn week-fix-action-button">Add workout</button>
                </form>
                <form action="" class="week-fix-action" data-action="grantFixSickleave" data-user-id="` + escapeHTML(entry.user.id) + `" data-season-id="` + escapeHTML(report.season_id) + `">
                    <input type="number" name="count" aria-label="Weeks of sick leave" min="1" max="10" value="1" required>
                    <button type="submit" class="btn week-fix-action-button">Grant sick leave</button>
                </form>
            </div>
        </div>
    `;
}

function placeFixWeek(reports, message) {
    var container = document.getElementById("week-fix-result");
    container.hidden = false;

    if(reports.length === 0) {
        container.innerHTML = `<p class="server-info-loading">` + escapeHTML(message || "No season ran that week.") + `</p>`;
        return;
    }

    var html = "";
    var anyChange = false;
    for(var i = 0; i < reports.length; i++) {
        var report = reports[i];
        anyChange = anyChange || report.changed;

        html += `
            <div class="week-fix-season">
                <div class="info-section-head">` + escapeHTML(report.season_name) + `
                    <span class="info-badge info-badge--neutral">Week ` + report.week_number + `</span>
                </div>
                <p class="field-hint">` + fixWeekDay(report.week_start) + ` – ` + fixWeekDay(report.week_end) + ` · ` + report.winners + ` won, ` + report.losers + ` owe a spin</p>
                ` + fixWeekList("Check:", report.warnings, "warnings") + `
                <div class="week-fix-users">`;
        for(var j = 0; j < report.users.length; j++) {
            html += placeFixWeekUser(report, report.users[j]);
        }
        html += `</div></div>`;
    }

    if(anyChange) {
        html += `
            <div class="week-fix-apply">
                <div class="field-check"><input type="checkbox" id="fix-week-notify"><label for="fix-week-notify">Notify affected users</label></div>
                <button type="button" class="btn btn--block" data-action="applyFixWeek"><img src="assets/done.svg" class="color-invert">Apply fix</button>
            </div>`;
    } else {
        html += `<p class="week-fix-settled">Nothing to fix: the stored debts match the week.</p>`;
    }

    container.innerHTML = html;
}

function applyFixWeek() {
    if(!fixWeekDate) {
        return false;
    }
    var notify = document.getElementById("fix-week-notify").checked;
    var question = "Apply the fix for this week? Debts and their achievements are changed as listed" + (notify ? ", and affected users are notified." : ". Nobody is notified.");
    if(!confirm(question)) {
        return false;
    }

    return adminRequest("post", "admin/weeks/reconcile", { "date": fixWeekDate, "notify": notify }, function(result) {
        success(result.message);
        loadFixWeek(fixWeekDate);
    });
}

function addFixWorkout(form) {
    var body = {
        "date": form.querySelector("input[name=date]").value,
        "note": form.querySelector("input[name=note]").value
    };
    return adminRequest("post", "admin/users/" + form.dataset.userId + "/exercises", body, function(result) {
        success(result.message);
        loadFixWeek(fixWeekDate);
    });
}

function grantFixSickleave(form) {
    var count = parseInt(form.querySelector("input[name=count]").value, 10);
    if(!confirm("Grant " + count + " more week(s) of sick leave? The user registers them as usual.")) {
        return false;
    }
    return adminRequest("post", "admin/users/" + form.dataset.userId + "/sickleave", { "season_id": form.dataset.seasonId, "count": count }, function(result) {
        success(result.message + " " + result.sickleave_left + " left.");
        loadFixWeek(fixWeekDate);
    });
}

function getPrizes() {
    adminRequest("get", "admin/prizes", null, function(result) {
        placePrizes(result.prizes);
    });
}

function placePrizes(prizesArray) {
    var selectObject = document.getElementById("season-prize");

    for(var i = selectObject.options.length-1; i >= 0; i--) {
        selectObject.remove(i)
    }

    for(var i = 0; i < prizesArray.length; i++) {
        var option = document.createElement("option");
        option.text = prizesArray[i].quantity + " " + prizesArray[i].name;
        option.value = prizesArray[i].id;
        selectObject.add(option);
    }
}

// parsePickedDate turns an <input type="date"> value ("YYYY-MM-DD") into a Date at local
// midnight on that calendar day. new Date("YYYY-MM-DD") would be UTC midnight instead, so
// getDay() west of UTC lands on the day before; returns null for a malformed value.
function parsePickedDate(value) {
    var parts = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value);
    if(!parts) {
        return null;
    }
    return new Date(parseInt(parts[1], 10), parseInt(parts[2], 10) - 1, parseInt(parts[3], 10));
}

// placeSeasonLength keeps the season end's min on the sunday of the picked start's week, so
// the browser only offers sundays after the start, and says how many weeks the dates make.
function placeSeasonLength() {
    var startInput = document.getElementById("season-start");
    var endInput = document.getElementById("season-end");
    var hint = document.getElementById("season-length");

    var start = parsePickedDate(startInput.value);
    var startIsMonday = start !== null && start.getDay() == 1;
    if(startIsMonday) {
        var firstSunday = new Date(start.getFullYear(), start.getMonth(), start.getDate() + 6);
        endInput.min = toLocalISOString(firstSunday).substring(0, 10);
    } else {
        endInput.min = "2000-01-09";
    }

    var end = parsePickedDate(endInput.value);
    hint.textContent = "";
    if(startIsMonday && end !== null && end.getDay() == 0 && end > start) {
        // Counted in UTC so a daylight-saving change in between doesn't shave off an hour.
        var days = (Date.UTC(end.getFullYear(), end.getMonth(), end.getDate()) - Date.UTC(start.getFullYear(), start.getMonth(), start.getDate())) / 86400000 + 1;
        var weeks = Math.round(days / 7);
        hint.textContent = weeks + (weeks == 1 ? " week" : " weeks") + ", " + shortDateString(start) + " – " + shortDateString(end) + ".";
    }
}

// addSeason validates the season form and posts it. The weekday checks run on the picked
// calendar dates in the browser's zone; the dates are sent as UTC midnight of the same
// calendar day, and the server builds the boundaries in its own zone from that date. A season
// may already have started or ended.
function addSeason() {
    clearResponse();

    var seasonStartValue = document.getElementById("season-start").value;
    var seasonEndValue = document.getElementById("season-end").value;
    var seasonJoinAnytime = document.getElementById("join_anytime").checked;
    var seasonName = document.getElementById("season-name").value;
    var seasonDescription = document.getElementById("season-desc").value;
    var seasonSickleave = parseInt(document.getElementById("season-sickleave").value);
    var savedMax = parseInt(document.getElementById("season-saved-max").value) || 0;
    var savedWeeks = savedMax > 0 ? (parseInt(document.getElementById("season-saved-weeks").value) || 0) : 0;

    var seasonPrize;
    try {
        var seasonPrizeSelect = document.getElementById("season-prize");
        seasonPrize = seasonPrizeSelect[seasonPrizeSelect.selectedIndex].value;
    } catch(e) {
        console.log("Failed to parse prize. Error: " + e);
        error("Failed to parse prize.");
        return false;
    }

    var seasonStart = parsePickedDate(seasonStartValue);
    var seasonEnd = parsePickedDate(seasonEndValue);
    if(!seasonStart || !seasonEnd) {
        error("Failed to parse date object.");
        return false;
    }

    if(seasonStart.getDay() != 1) {
        error("Season start must be a monday.");
        return false;
    }

    if(seasonEnd.getDay() != 0) {
        error("Season end must be a sunday.");
        return false;
    }

    if(seasonEnd < seasonStart) {
        error("Season end must be a sunday after the start.");
        return false;
    }

    if(savedMax < 0 || savedMax > 10) {
        error("Saved workouts per person must be between 0 and 10.");
        return false;
    }

    if(savedMax > 0 && (savedWeeks < 1 || savedWeeks > 12)) {
        error("A saved workout must last between 1 and 12 weeks.");
        return false;
    }

    var form = {
        "start": seasonStartValue + "T00:00:00Z",
        "end": seasonEndValue + "T00:00:00Z",
        "name": seasonName,
        "description": seasonDescription,
        "prize_id": seasonPrize,
        "sickleave": seasonSickleave,
        "join_anytime": seasonJoinAnytime,
        "carry_over_max": savedMax,
        "carry_over_weeks": savedWeeks
    };

    return adminRequest("post", "admin/seasons", form, function(result) {
        success(result.message);
        document.getElementById("season-name").value = "";
        document.getElementById("season-desc").value = "";
        document.getElementById("season-sickleave").value = 0;
        document.getElementById("season-saved-max").value = 0;
        document.getElementById("season-saved-weeks").value = 1;
        placeSavedWorkoutsRule();
    });
}

// placeSavedWorkoutsRule says, as one sentence, the saved-workouts rule the two fields make —
// the same sentence people see when they join — and greys out the lifetime while it is off.
function placeSavedWorkoutsRule() {
    var maxInput = document.getElementById("season-saved-max");
    var weeksInput = document.getElementById("season-saved-weeks");
    var preview = document.getElementById("season-saved-rule");
    if(!maxInput || !weeksInput || !preview) {
        return;
    }

    var max = parseInt(maxInput.value) || 0;
    weeksInput.disabled = max <= 0;
    var rule = savedWorkoutsRule(max, parseInt(weeksInput.value) || 0);

    preview.classList.toggle("is-off", !rule);
    if(rule) {
        preview.innerHTML = `<span class="saved-chip-dot" aria-hidden="true"></span><span>${rule} Workouts beyond someone's weekly goal are saved, and they can choose to use them to make up a short week.</span>`;
    } else if(max > 0) {
        preview.textContent = "Choose how many weeks a saved workout lasts (1 or more).";
    } else {
        preview.textContent = "Off. Extra workouts aren't saved in this season.";
    }
}

function addPrize() {
    var form = {
        "name": document.getElementById("prize-name").value,
        "quantity": parseInt(document.getElementById("prize-quantity").value)
    };

    return adminRequest("post", "admin/prizes", form, function(result) {
        success(result.message);
        document.getElementById("prize-name").value = "";
        document.getElementById("prize-quantity").value = "";
        getPrizes();
    });
}

function getAchievements() {
    adminRequest("get", "auth/achievements", null, function(result) {
        placeAchievements(result.achievements || []);
    });
}

function placeAchievements(achievements) {
    achievements.sort(function(a, b) { return a.name.localeCompare(b.name); });

    var options = `<option value="">Choose achievement</option>`;
    for(var i = 0; i < achievements.length; i++) {
        options += `<option value="` + achievements[i].id + `">` + escapeHTML(achievements[i].name) + `</option>`;
    }

    document.getElementById("achievement-select").innerHTML = options;
}

function giveAchievement() {
    var userID = document.getElementById("achievement-user").value;
    var achievementID = document.getElementById("achievement-select").value;
    var givenAtValue = document.getElementById("achievement-date").value;

    var form = { "achievement_id": achievementID };
    if(givenAtValue) {
        var givenAt = parsePickedDate(givenAtValue);
        if(!givenAt) {
            error("Failed to parse date.");
            return false;
        }
        form.given_at = givenAt.toISOString();
    }

    return adminRequest("post", "admin/users/" + userID + "/achievement-delegations", form, function(result) {
        success(result.message);
        document.getElementById("achievement-date").value = "";
    });
}

// The seasons and who joined them, as served by GET admin/notifications/seasons, once the
// push form has been switched to season participants.
var pushSeasons = null;

// pushTargetChanged switches the push form between one user and season participants.
function pushTargetChanged() {
    var seasons = document.getElementById("push-target").value === "seasons";
    document.getElementById("push-user-field").hidden = seasons;
    document.getElementById("push-user").required = !seasons;
    document.getElementById("push-seasons-field").hidden = !seasons;
    if(seasons && pushSeasons === null) {
        loadPushSeasons();
    }
}

function loadPushSeasons() {
    adminRequest("get", "admin/notifications/seasons", null, function(result) {
        pushSeasons = result;
        placePushSeasons();
    });
}

// pushSeasonSpan reads "Mar–May 2026" (or "Nov 2025–Jan 2026") from a season's dates.
function pushSeasonSpan(season) {
    var months = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
    var start = calendarDate(season.start);
    var end = calendarDate(season.end);
    if(start.getFullYear() === end.getFullYear()) {
        return months[start.getMonth()] + "–" + months[end.getMonth()] + " " + end.getFullYear();
    }
    return months[start.getMonth()] + " " + start.getFullYear() + "–" + months[end.getMonth()] + " " + end.getFullYear();
}

// placePushSeasons lists the seasons as checkboxes, newest first.
function placePushSeasons() {
    var seasons = pushSeasons.seasons || [];
    var html = seasons.map(function(season) {
        var id = "push-season-" + season.id;
        return `
            <div class="field-check">
                <input type="checkbox" id="${id}" value="${season.id}" data-action="placePushReach">
                <label for="${id}">${escapeHTML(season.name)} <span class="admin-push-season-meta">${pushSeasonSpan(season)} · ${season.user_ids.length} joined</span></label>
            </div>`;
    }).join("");
    document.getElementById("push-seasons").innerHTML = html || `<p class="field-hint">No seasons yet.</p>`;
    placePushReach();
}

function checkedPushSeasonIDs() {
    return Array.prototype.map.call(document.querySelectorAll("#push-seasons input:checked"), function(input) {
        return input.value;
    });
}

// placePushReach says how many people the ticked seasons reach, and how many of them have a
// device to push to. Each person counts once, however many of the seasons they joined.
function placePushReach() {
    var reach = document.getElementById("push-reach");
    var checked = checkedPushSeasonIDs();
    if(checked.length === 0) {
        reach.textContent = "Tick the seasons whose participants should get it. People who left a season count too.";
        return;
    }
    var people = {};
    (pushSeasons.seasons || []).forEach(function(season) {
        if(checked.indexOf(season.id) === -1) return;
        season.user_ids.forEach(function(userID) { people[userID] = true; });
    });
    var total = Object.keys(people).length;
    var withDevices = (pushSeasons.subscribed_user_ids || []).filter(function(userID) { return people[userID]; }).length;
    reach.textContent = total + (total === 1 ? " person, " : " people, ") + withDevices + " with notifications on.";
}

function pushNotification() {
    if(document.getElementById("push-target").value === "seasons") {
        return pushNotificationToSeasons();
    }

    var form = {
        "user": document.getElementById("push-user").value,
        "title": document.getElementById("push-title").value,
        "body": document.getElementById("push-body").value,
        "category": document.getElementById("push-category").value
    };

    return adminRequest("post", "admin/notifications/push/all-devices", form, function(result) {
        if(result.amount === 0) {
            info("The user has no devices subscribed to notifications.");
            return;
        }
        success("Pushed to " + result.amount + " device(s).");
        document.getElementById("push-title").value = "";
        document.getElementById("push-body").value = "";
    });
}

// pushNotificationToSeasons sends to everyone who joined a ticked season, after a confirm:
// unlike a one-user push it can reach the whole server at once.
function pushNotificationToSeasons() {
    var seasonIDs = checkedPushSeasonIDs();
    if(seasonIDs.length === 0) {
        error("Tick at least one season.");
        return;
    }
    if(!confirm("Push this to the participants of " + seasonIDs.length + (seasonIDs.length === 1 ? " season? " : " seasons? ") + document.getElementById("push-reach").textContent)) {
        return;
    }

    var form = {
        "season_ids": seasonIDs,
        "title": document.getElementById("push-title").value,
        "body": document.getElementById("push-body").value,
        "category": document.getElementById("push-category").value
    };

    return adminRequest("post", "admin/notifications/push/seasons", form, function(result) {
        if(result.devices === 0) {
            info("None of the " + result.people + " participants have a device subscribed to notifications.");
            return;
        }
        success("Pushed to " + result.users + " of " + result.people + " people, on " + result.devices + " device(s).");
        document.getElementById("push-title").value = "";
        document.getElementById("push-body").value = "";
    });
}

// placeIntegrationSync shows a sync form for each integration the server has switched on,
// and hides the module entirely when none are.
function placeIntegrationSync(serverInfo) {
    var stravaEnabled = !!(serverInfo && serverInfo.strava && serverInfo.strava.enabled);
    var mediaEnabled = !!(serverInfo && serverInfo.media && serverInfo.media.enabled);

    document.getElementById("strava-sync-form").hidden = !stravaEnabled;
    document.getElementById("media-sync-form").hidden = !mediaEnabled;
    document.getElementById("sync-module").hidden = !(stravaEnabled || mediaEnabled);
}

// syncIntegration starts a background re-sync for one user, or for every connected user
// when none is picked. The server answers as soon as the sync is queued.
function syncIntegration(integration) {
    var paths = {
        "strava": "admin/strava/sync-activities-for-users",
        "media": "admin/media/sync-for-users"
    };

    var userID = document.getElementById(integration + "-sync-user").value;
    if(!userID && !confirm("Sync every connected user? This can take a while.")) {
        return false;
    }

    return adminRequest("post", paths[integration], { "user_ids": userID ? [userID] : [] }, function(result) {
        success(result.message);
    });
}


// getFeatureSettings fills the Features switches (docs/server-settings.md).
function getFeatureSettings() {
    getServerSettings(function(settings) {
        var wrapped = document.getElementById("setting-wrapped");
        wrapped.checked = !!settings.wrapped_enabled;
        wrapped.disabled = false;
    });
}

// setWrappedEnabled saves the Wrapped switch at once; on failure the box goes back.
function setWrappedEnabled(checkbox) {
    var wanted = checkbox.checked;
    checkbox.disabled = true;
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState != 4) {
            return;
        }
        checkbox.disabled = false;
        var result;
        try {
            result = JSON.parse(this.responseText);
        } catch (e) {
            console.log(e + ' - Response: ' + this.responseText);
            checkbox.checked = !wanted;
            error("Could not reach API.");
            return;
        }
        if (result.error) {
            checkbox.checked = !wanted;
            error(result.error);
            return;
        }
        checkbox.checked = !!result.settings.wrapped_enabled;
        success(result.settings.wrapped_enabled ? "Wrapped is on." : "Wrapped is off.");
    };
    xhttp.withCredentials = true;
    xhttp.open("put", api_url + "admin/settings");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(JSON.stringify({ wrapped_enabled: wanted }));
}

// Page bootstrap (formerly an inline <script> in web/html/admin.html).
var groups;
var jwt;

// bindAdminActions wires the page's delegated handlers once (strict CSP: no inline handlers).
function bindAdminActions() {
    var body = document.body;
    on_action(body, {
        generateInvite: function() { generateInvite(); },
        setUserEnabled: function(element) { setUserEnabled(element.dataset.userId, element.dataset.enabled === "true"); },
        copyInviteLink: function(element) { copyInviteLink(element); },
        deleteInvite: function(element) { deleteInvite(element.dataset.inviteId); },
        applyFixWeek: function() { applyFixWeek(); }
    });
    on_action(body, {
        placeSavedWorkoutsRule: function() { placeSavedWorkoutsRule(); }
    }, 'input');
    on_action(body, {
        setWrappedEnabled: function(element) { setWrappedEnabled(element); },
        pushTargetChanged: function() { pushTargetChanged(); },
        placePushReach: function() { placePushReach(); }
    }, 'change');
    on_action(body, {
        loadFixWeek: function(element, event) { event.preventDefault(); loadFixWeek(); },
        addFixWorkout: function(element, event) { event.preventDefault(); addFixWorkout(element); },
        grantFixSickleave: function(element, event) { event.preventDefault(); grantFixSickleave(element); },
        addPrize: function(element, event) { event.preventDefault(); addPrize(); },
        addSeason: function(element, event) { event.preventDefault(); addSeason(); },
        giveAchievement: function(element, event) { event.preventDefault(); giveAchievement(); },
        pushNotification: function(element, event) { event.preventDefault(); pushNotification(); },
        syncIntegration: function(element, event) { event.preventDefault(); syncIntegration(element.dataset.integration); }
    }, 'submit');
}

document.addEventListener('DOMContentLoaded', function() {
    bindAdminActions();
    info('Loading...');
    showLoggedOutMenu();
    jwt = get_cookie('treningheten');
    get_login(jwt);
});
