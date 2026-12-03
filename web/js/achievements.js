// /achievements — the user's achievements. Ones they haven't seen yet open the page as large
// spotlight cards; below, a progress line and two grids: Earned (newest first) and Locked
// (catalog order). Every tile opens its details in the shared dialog. A push about an
// achievement opens /achievements?achievement=<id>: that achievement leads the spotlight if
// it is new, otherwise its details open. Only this page marks achievements seen, by the
// delegation ids it showed (POST auth/achievements/seen). See docs/achievements.md.

var achievementState = {
    catalog: [],     // every achievement, catalog order
    earned: {},      // achievement id → the user's own entry (description, delegations)
    linkedID: ""     // ?achievement=
};

function load_page(result) {

    if(result !== false) {
        var login_data = JSON.parse(result);
        user_id = login_data.data.id

        try {
            admin = login_data.data.admin
        } catch {
            admin = false
        }

        showAdminMenu(admin)

    } else {
        var login_data = false;
        user_id = 0
        admin = false;
    }

    document.getElementById('content').innerHTML = `
        <div class="ach-page">
            <section class="ach-spotlight" id="ach-spotlight" aria-labelledby="ach-spotlight-title" hidden>
                <h2 class="ach-heading" id="ach-spotlight-title"></h2>
                <div class="ach-spotlight-cards" id="ach-spotlight-cards"></div>
            </section>

            <section class="ach-progress" id="ach-progress" hidden>
                <p class="ach-progress-text" id="ach-progress-text"></p>
                <div class="ach-progress-track"><div class="ach-progress-fill" id="ach-progress-fill"></div></div>
            </section>

            <section class="ach-section" id="ach-earned-section" aria-labelledby="ach-earned-title" hidden>
                <h2 class="ach-heading" id="ach-earned-title">Earned</h2>
                <div class="ach-grid" id="ach-earned"></div>
            </section>

            <section class="ach-section" id="ach-locked-section" aria-labelledby="ach-locked-title" hidden>
                <h2 class="ach-heading" id="ach-locked-title">Locked</h2>
                <p class="ach-note">Most achievements are given the week after you earn them; season achievements when the season is over.</p>
                <div class="ach-grid" id="ach-locked"></div>
            </section>
        </div>
    `;
    document.getElementById('card-header').innerHTML = 'Hall of fame.';
    clearResponse();

    if(result !== false) {
        showLoggedInMenu();
        var linked = new URLSearchParams(window.location.search).get("achievement") || "";
        achievementState.linkedID = /^[0-9a-f-]{36}$/i.test(linked) ? linked.toLowerCase() : "";
        loadAchievements();
        closeNotifications("achievement");
    } else {
        showLoggedOutMenu();
        invalid_session();
    }
}

// achievementsGet is the page's GET: it parses the JSON, reports errors, and hands on.
function achievementsGet(path, onSuccess) {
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
        if (result.error) {
            error(result.error);
            return;
        }
        onSuccess(result);
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + path);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
}

function loadAchievements() {
    achievementsGet("auth/achievements", function(all) {
        achievementsGet("auth/achievements?user=" + user_id, function(own) {
            placeAchievements(all.achievements || [], own.achievements || []);
        });
    });
}

// ownDelegations is the user's own grants of one achievement, newest first.
function ownDelegations(entry) {
    return (entry.achievement_delegations || [])
        .filter(function(d) { return d.user_id == user_id && d.enabled !== false; })
        .sort(function(a, b) { return new Date(b.given_at) - new Date(a.given_at); });
}

function unseenDelegations(entry) {
    return ownDelegations(entry).filter(function(d) { return !d.seen; });
}

function achievementDay(value) {
    var date = new Date(value);
    if (isNaN(date)) {
        return "";
    }
    return date.toLocaleDateString("en-GB", { day: "numeric", month: "short", year: "numeric" });
}

function ordinal(n) {
    var rest = n % 100;
    if (rest >= 11 && rest <= 13) return n + "th";
    return n + ({ 1: "st", 2: "nd", 3: "rd" }[n % 10] || "th");
}

function categoryColor(achievement) {
    return "var(--" + (achievement.category_color || "grey") + ")";
}

// earnedLine says when an earned achievement was given; a stackable one earned several
// times says which time this is.
function earnedLine(entry) {
    var delegations = ownDelegations(entry);
    if (!delegations.length) {
        return "";
    }
    var when = achievementDay(delegations[0].given_at);
    if (delegations.length > 1) {
        return "Earned " + when + ", your " + ordinal(delegations.length) + " time";
    }
    return "Earned " + when;
}

function placeAchievements(catalog, own) {
    achievementState.catalog = catalog;
    achievementState.earned = {};
    own.forEach(function(entry) {
        if (ownDelegations(entry).length) {
            achievementState.earned[entry.id] = entry;
        }
    });

    if (!catalog.length) {
        return;
    }

    var earned = catalog
        .filter(function(a) { return achievementState.earned[a.id]; })
        .sort(function(a, b) {
            return new Date(ownDelegations(achievementState.earned[b.id])[0].given_at) - new Date(ownDelegations(achievementState.earned[a.id])[0].given_at);
        });
    var locked = catalog.filter(function(a) { return !achievementState.earned[a.id]; });

    // New: the unseen ones, newest first, with a linked one leading.
    var fresh = earned.filter(function(a) { return unseenDelegations(achievementState.earned[a.id]).length; });
    var linkedIndex = fresh.findIndex(function(a) { return a.id === achievementState.linkedID; });
    if (linkedIndex > 0) {
        fresh.unshift(fresh.splice(linkedIndex, 1)[0]);
    }

    placeSpotlight(fresh);
    placeProgress(earned.length, catalog.length);

    document.getElementById("ach-earned-section").hidden = !earned.length;
    document.getElementById("ach-earned").innerHTML = earned.map(function(a) { return achievementTileHTML(a, true); }).join("");
    document.getElementById("ach-locked-section").hidden = !locked.length;
    document.getElementById("ach-locked").innerHTML = locked.map(function(a) { return achievementTileHTML(a, false); }).join("");

    // A linked achievement that isn't in the spotlight opens its details instead.
    if (achievementState.linkedID && linkedIndex === -1 && catalog.some(function(a) { return a.id === achievementState.linkedID; })) {
        openAchievement(achievementState.linkedID);
    }

    markAchievementsSeen(fresh);
}

function placeSpotlight(fresh) {
    var section = document.getElementById("ach-spotlight");
    section.hidden = !fresh.length;
    if (!fresh.length) {
        return;
    }
    document.getElementById("ach-spotlight-title").textContent = fresh.length === 1
        ? "New achievement"
        : fresh.length + " new achievements";

    var cards = document.getElementById("ach-spotlight-cards");
    cards.classList.toggle("ach-spotlight-cards--solo", fresh.length === 1);
    cards.innerHTML = fresh.map(function(achievement) {
        var entry = achievementState.earned[achievement.id];
        var category = achievement.category && achievement.category !== "Default"
            ? `<span class="meta-tag">${escapeHTML(achievement.category)}</span>` : "";
        return `
            <article class="ach-feature" data-cat-color="${escapeHTML(categoryColor(achievement))}">
                <div class="ach-feature-ring">
                    <img class="ach-feature-img" src="${achievementImageURL(achievement.id, false)}" alt="" data-fallback="placeholder">
                </div>
                <div class="ach-feature-text">
                    <div class="ach-feature-tags"><span class="meta-tag meta-tag--success">New</span>${category}</div>
                    <h3 class="ach-feature-name">${escapeHTML(achievement.name)}</h3>
                    <p class="ach-feature-desc">${escapeHTML(entry.description || achievement.description)}</p>
                    <p class="ach-feature-when">${escapeHTML(earnedLine(entry))}</p>
                </div>
            </article>`;
    }).join("");
}

function placeProgress(earnedCount, total) {
    document.getElementById("ach-progress").hidden = false;
    document.getElementById("ach-progress-text").innerHTML = `<b>${earnedCount}</b> of ${total} earned`;
    var fill = document.getElementById("ach-progress-fill");
    fill.dataset.width = String(total ? Math.round(earnedCount / total * 100) : 0);
    applyDataStyles(fill);
}

// achievementTileHTML is one grid tile: a button that opens the achievement's details.
function achievementTileHTML(achievement, earned) {
    var entry = achievementState.earned[achievement.id];
    var delegations = earned ? ownDelegations(entry) : [];
    var isNew = earned && unseenDelegations(entry).length > 0;
    var image = earned
        ? `<img class="ach-tile-img" src="${achievementImageURL(achievement.id, true)}" alt="" data-fallback="placeholder">`
        : `<img class="ach-tile-img ach-tile-img--lock" src="/assets/lock.svg" alt="">`;
    var when = earned ? achievementDay(delegations[0].given_at) : "Locked";
    var count = delegations.length > 1 ? `<span class="ach-tile-count" aria-label="earned ${delegations.length} times">×${delegations.length}</span>` : "";
    var label = achievement.name + (earned ? ", earned " + when : ", locked") + (isNew ? ", new" : "") + ". Show details";

    return `
        <button type="button" class="ach-tile${earned ? "" : " is-locked"}${isNew ? " is-new" : ""}" data-action="openAchievement" data-achievement-id="${achievement.id}" data-cat-color="${escapeHTML(categoryColor(achievement))}" aria-label="${escapeHTML(label)}">
            <span class="ach-tile-ring">${image}${count}</span>
            <span class="ach-tile-name">${escapeHTML(achievement.name)}</span>
            <span class="ach-tile-when">${isNew ? `<span class="meta-tag meta-tag--success">New</span>` : escapeHTML(when)}</span>
        </button>`;
}

// openAchievement shows one achievement's details in the shared dialog.
function openAchievement(achievementID) {
    var achievement = achievementState.catalog.find(function(a) { return a.id === achievementID; });
    if (!achievement) {
        return;
    }
    var entry = achievementState.earned[achievement.id];
    var earned = !!entry;
    var description = earned ? (entry.description || achievement.description) : achievement.description;
    if (!earned && (achievement.hidden_description || description === "Hidden")) {
        description = "Hidden until you earn it.";
    }

    var status;
    if (earned) {
        var delegations = ownDelegations(entry);
        status = delegations.length > 1
            ? "Earned " + delegations.length + " times, most recently " + achievementDay(delegations[0].given_at) + "."
            : "Earned " + achievementDay(delegations[0].given_at) + ".";
    } else {
        status = "Not earned yet.";
    }
    var stackable = achievement.multiple_delegations ? `<p class="ach-detail-note">Can be earned more than once.</p>` : "";
    var image = earned
        ? `<img class="ach-feature-img" src="${achievementImageURL(achievement.id, false)}" alt="" data-fallback="placeholder">`
        : `<img class="ach-feature-img ach-tile-img--lock" src="/assets/lock.svg" alt="">`;

    TRModal.open({
        eyebrow: achievement.category && achievement.category !== "Default" ? achievement.category : "Achievement",
        title: achievement.name,
        body: `
            <div class="ach-detail" data-cat-color="${escapeHTML(categoryColor(achievement))}">
                <div class="ach-feature-ring ach-detail-ring${earned ? "" : " is-locked"}">${image}</div>
                <p class="ach-detail-desc">${escapeHTML(description)}</p>
                <p class="ach-detail-status">${escapeHTML(status)}</p>
                ${stackable}
            </div>`
    });
}

// markAchievementsSeen tells the server which new achievements the page has shown. They keep
// their New look until the page is reloaded.
function markAchievementsSeen(fresh) {
    var ids = [];
    fresh.forEach(function(achievement) {
        unseenDelegations(achievementState.earned[achievement.id]).forEach(function(d) { ids.push(d.id); });
    });
    if (!ids.length) {
        return;
    }
    var xhttp = new XMLHttpRequest();
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/achievements/seen");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(JSON.stringify({ delegation_ids: ids }));
}

// Page bootstrap (formerly an inline <script> in web/html/achievements.html).
var groups;
var jwt;

document.addEventListener('DOMContentLoaded', function() {
    on_action(document.body, {
        openAchievement: function(element) { openAchievement(element.dataset.achievementId); }
    });
    info('Loading...');
    showLoggedOutMenu();
    jwt = get_cookie('treningheten');
    get_login(jwt);
});
