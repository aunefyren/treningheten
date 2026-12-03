// /achievements — the user's achievements. Ones they haven't seen yet open the page as large
// spotlight cards; below, a progress line and two grids: Earned (newest first) and Locked
// (catalog order). Every tile opens its details in the shared dialog. A push about an
// achievement opens /achievements?achievement=<id>: that achievement leads the spotlight if
// it is new, otherwise its details open. Only this page marks achievements seen, by the
// delegation ids it showed (POST auth/achievements/seen). The tiles and the dialog are shared
// with the profile page (achievement-tiles.js). See docs/achievements.md.

var achievementLinkedID = ""; // ?achievement=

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
        achievementLinkedID = /^[0-9a-f-]{36}$/i.test(linked) ? linked.toLowerCase() : "";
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

// earnedLine says when an earned achievement was given; a stackable one earned several
// times says which time this is.
function earnedLine(entry) {
    var delegations = achievementDelegations(entry);
    if (!delegations.length) {
        return "";
    }
    var when = achievementDay(delegations[0].given_at);
    if (delegations.length > 1) {
        return "Earned " + when + ", your " + achievementOrdinal(delegations.length) + " time";
    }
    return "Earned " + when;
}

function placeAchievements(catalog, own) {
    achievementTilesRegister(user_id, catalog, own);
    var entries = achievementTiles.entries;

    if (!catalog.length) {
        return;
    }

    var earned = catalog
        .filter(function(a) { return entries[a.id]; })
        .sort(function(a, b) {
            return new Date(achievementDelegations(entries[b.id])[0].given_at) - new Date(achievementDelegations(entries[a.id])[0].given_at);
        });
    var locked = catalog.filter(function(a) { return !entries[a.id]; });

    // New: the unseen ones, newest first, with a linked one leading.
    var fresh = earned.filter(function(a) { return achievementUnseenDelegations(entries[a.id]).length; });
    var linkedIndex = fresh.findIndex(function(a) { return a.id === achievementLinkedID; });
    if (linkedIndex > 0) {
        fresh.unshift(fresh.splice(linkedIndex, 1)[0]);
    }

    placeSpotlight(fresh);
    document.getElementById("ach-progress").hidden = false;
    achievementProgressPlace(document.getElementById("ach-progress-text"), document.getElementById("ach-progress-fill"), earned.length, catalog.length);

    document.getElementById("ach-earned-section").hidden = !earned.length;
    document.getElementById("ach-earned").innerHTML = earned.map(function(a) { return achievementTileHTML(a, true); }).join("");
    document.getElementById("ach-locked-section").hidden = !locked.length;
    document.getElementById("ach-locked").innerHTML = locked.map(function(a) { return achievementTileHTML(a, false); }).join("");

    // A linked achievement that isn't in the spotlight opens its details instead.
    if (achievementLinkedID && linkedIndex === -1 && achievementTiles.catalog[achievementLinkedID]) {
        achievementDetailsOpen(achievementLinkedID, true);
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
        var entry = achievementTiles.entries[achievement.id];
        var category = achievement.category && achievement.category !== "Default"
            ? `<span class="meta-tag">${escapeHTML(achievement.category)}</span>` : "";
        return `
            <article class="ach-feature" data-cat-color="${escapeHTML(achievementCategoryColor(achievement))}">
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

// markAchievementsSeen tells the server which new achievements the page has shown. They keep
// their New look until the page is reloaded.
function markAchievementsSeen(fresh) {
    var ids = [];
    fresh.forEach(function(achievement) {
        achievementUnseenDelegations(achievementTiles.entries[achievement.id]).forEach(function(d) { ids.push(d.id); });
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
        openAchievement: function(element) { achievementDetailsOpen(element.dataset.achievementId, true); }
    });
    info('Loading...');
    showLoggedOutMenu();
    jwt = get_cookie('treningheten');
    get_login(jwt);
});
