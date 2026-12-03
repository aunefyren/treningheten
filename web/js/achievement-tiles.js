// Shared achievement tiles and details dialog, used by /achievements (achievements.js) and the
// profile's achievements panel on /users/:id (user.js). Both pages render the same .ach-tile
// buttons and open the same TRModal details; the page keeps a lookup for the click handler via
// achievementTiles.register. See docs/achievements.md.
//
// "entry" is one item of GET auth/achievements?user=<owner>: the achievement plus that user's
// delegations and personal description. A missing entry means the achievement is locked.

var achievementTiles = {
    catalog: {},   // achievement id → achievement
    entries: {},   // achievement id → the owner's entry (earned only)
    ownerID: ""    // whose achievements these are
};

// achievementTilesRegister records what the tiles on the page show, so a click (or a deep link)
// can open the details without another request.
function achievementTilesRegister(ownerID, catalog, entries) {
    achievementTiles.ownerID = ownerID;
    achievementTiles.catalog = {};
    achievementTiles.entries = {};
    catalog.forEach(function(a) { achievementTiles.catalog[a.id] = a; });
    entries.forEach(function(entry) {
        if (achievementDelegations(entry).length) {
            achievementTiles.entries[entry.id] = entry;
            if (!achievementTiles.catalog[entry.id]) {
                achievementTiles.catalog[entry.id] = entry;
            }
        }
    });
}

// achievementDelegations is the owner's active grants of one achievement, newest first.
function achievementDelegations(entry) {
    if (!entry) {
        return [];
    }
    return (entry.achievement_delegations || [])
        .filter(function(d) { return d.user_id == achievementTiles.ownerID && d.enabled !== false; })
        .sort(function(a, b) { return new Date(b.given_at) - new Date(a.given_at); });
}

function achievementUnseenDelegations(entry) {
    return achievementDelegations(entry).filter(function(d) { return !d.seen; });
}

function achievementDay(value) {
    var date = new Date(value);
    if (isNaN(date)) {
        return "";
    }
    return date.toLocaleDateString("en-GB", { day: "numeric", month: "short", year: "numeric" });
}

function achievementOrdinal(n) {
    var rest = n % 100;
    if (rest >= 11 && rest <= 13) return n + "th";
    return n + ({ 1: "st", 2: "nd", 3: "rd" }[n % 10] || "th");
}

function achievementCategoryColor(achievement) {
    return "var(--" + (achievement.category_color || "grey") + ")";
}

// achievementTileHTML is one grid tile: a button that opens the achievement's details. showNew
// adds the New tag to an unseen one (only meaningful on the owner's own pages).
function achievementTileHTML(achievement, showNew) {
    var entry = achievementTiles.entries[achievement.id];
    var earned = !!entry;
    var delegations = achievementDelegations(entry);
    var isNew = earned && showNew && achievementUnseenDelegations(entry).length > 0;
    var image = earned
        ? `<img class="ach-tile-img" src="${achievementImageURL(achievement.id, true)}" alt="" data-fallback="placeholder">`
        : `<img class="ach-tile-img ach-tile-img--lock" src="/assets/lock.svg" alt="">`;
    var when = earned ? achievementDay(delegations[0].given_at) : "Locked";
    var count = delegations.length > 1 ? `<span class="ach-tile-count" aria-label="earned ${delegations.length} times">×${delegations.length}</span>` : "";
    var label = achievement.name + (earned ? ", earned " + when : ", locked") + (isNew ? ", new" : "") + ". Show details";

    return `
        <button type="button" class="ach-tile${earned ? "" : " is-locked"}${isNew ? " is-new" : ""}" data-action="openAchievement" data-achievement-id="${achievement.id}" data-cat-color="${escapeHTML(achievementCategoryColor(achievement))}" aria-label="${escapeHTML(label)}">
            <span class="ach-tile-ring">${image}${count}</span>
            <span class="ach-tile-name">${escapeHTML(achievement.name)}</span>
            <span class="ach-tile-when">${isNew ? `<span class="meta-tag meta-tag--success">New</span>` : escapeHTML(when)}</span>
        </button>`;
}

// achievementDetailsOpen shows one achievement's details in the shared dialog. "you" words the
// status for the owner's own pages; on someone else's profile it reads in the third person.
function achievementDetailsOpen(achievementID, you) {
    var achievement = achievementTiles.catalog[achievementID];
    if (!achievement) {
        return;
    }
    var entry = achievementTiles.entries[achievement.id];
    var earned = !!entry;
    var description = earned ? (entry.description || achievement.description) : achievement.description;
    if (!earned && (achievement.hidden_description || description === "Hidden")) {
        description = you ? "Hidden until you earn it." : "Hidden until it's earned.";
    }

    var status;
    if (earned) {
        var delegations = achievementDelegations(entry);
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
            <div class="ach-detail" data-cat-color="${escapeHTML(achievementCategoryColor(achievement))}">
                <div class="ach-feature-ring ach-detail-ring${earned ? "" : " is-locked"}">${image}</div>
                <p class="ach-detail-desc">${escapeHTML(description)}</p>
                <p class="ach-detail-status">${escapeHTML(status)}</p>
                ${stackable}
            </div>`
    });
}

// achievementProgressPlace fills a .ach-progress block: "4 of 33 earned" over the bar.
function achievementProgressPlace(textElement, fillElement, earnedCount, total) {
    textElement.innerHTML = `<b>${earnedCount}</b> of ${total} earned`;
    fillElement.dataset.width = String(total ? Math.round(earnedCount / total * 100) : 0);
    applyDataStyles(fillElement);
}
