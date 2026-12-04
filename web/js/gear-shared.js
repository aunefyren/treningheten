// Shared gear code — used by the /gear page (gear.js), which owns gear management, and the day
// page's quick-pick gear modal (exercise.js). One render + one set of CRUD calls + one `.gear-*`
// class set, so the two views can't drift. See docs/gear.md.
//
// Each page assigns `onGearChanged` to re-render its own view after a mutation. `escapeHTML`,
// `api_url`, `jwt`, `error`, `success` come from the page/functions.js (both callers define them).

var gearList = [];

// onGearChanged runs after the gear list is (re)loaded — each page renders its own view.
var onGearChanged = function() {};

// The gear controls carry data-action attributes (strict CSP: no inline handlers). One set of
// delegated listeners covers both the /gear page and the exercise-page modal; the gear* action
// names keep clear of the pages' own actions.
document.addEventListener('DOMContentLoaded', function() {
    on_action(document.body, {
        createGear: function() { createGear(); },
        deleteGear: function(element) { deleteGear(element.dataset.gearId); }
    });
    on_action(document.body, {
        updateGearField: function(element) {
            var value = element.type === "checkbox" ? element.checked : element.value;
            updateGearField(element.dataset.gearId, element.dataset.field, value);
        }
    }, 'change');
});

function gearTypeGlyph(type) {
    switch (type) {
        case "bike":  return "🚲";
        case "other": return "🎒";
        default:      return "👟";
    }
}

// The gear types in display order, with their group headings (the /gear page and the modal
// group gear by type, as each type has its own primary).
var gearTypeGroups = [
    { type: "shoe",  title: "Shoes",  singular: "shoe" },
    { type: "bike",  title: "Bikes",  singular: "bike" },
    { type: "other", title: "Other",  singular: "gear" }
];

function gearTypeSingular(type) {
    var group = gearTypeGroups.find(function(g) { return g.type === type; });
    return group ? group.singular : "gear";
}

// gearByType splits gear into the type groups, primary first, then by name. Unknown types
// fall into "other".
function gearByType(list) {
    return gearTypeGroups.map(function(group) {
        var items = list.filter(function(g) {
            var type = gearTypeGroups.some(function(known) { return known.type === g.type; }) ? g.type : "other";
            return type === group.type;
        });
        items.sort(function(a, b) {
            if (a.is_primary !== b.is_primary) return a.is_primary ? -1 : 1;
            return a.name.localeCompare(b.name);
        });
        return { type: group.type, title: group.title, items: items };
    }).filter(function(group) { return group.items.length > 0; });
}

function gearTypeOptions(selected) {
    return ["shoe", "bike", "other"].map(function(t) {
        return `<option value="${t}" ${t === selected ? "selected" : ""}>${t.charAt(0).toUpperCase() + t.slice(1)}</option>`;
    }).join("");
}

// gearTimeParts splits a gear's logged time (seconds) into a display value and unit:
// minutes under an hour, one decimal under ten hours, whole hours beyond.
function gearTimeParts(seconds) {
    var hours = seconds / 3600;
    if (hours < 1) return { value: String(Math.round(seconds / 60)), unit: "min" };
    if (hours < 10) return { value: (Math.round(hours * 10) / 10).toString(), unit: "h" };
    return { value: String(Math.round(hours)), unit: "h" };
}

function gearTimeLabel(seconds) {
    var parts = gearTimeParts(seconds);
    return parts.value + " " + parts.unit;
}

// gearUsageHTML is a gear card's usage readout. Distance leads for gear that has covered
// ground; gear used for time alone (court shoes for padel) leads with its hours instead of
// a meaningless "0.0 km". The other figure, when there is one, sits underneath.
function gearUsageHTML(gear) {
    var distance = gear.distance || 0;
    var seconds = gear.duration_seconds || 0;
    var leadsWithTime = distance < 1 && seconds > 0;
    var value, unit, detail = "";
    if (leadsWithTime) {
        var time = gearTimeParts(seconds);
        value = time.value;
        unit = time.unit;
        if (distance > 0) detail = distance.toFixed(1) + " km";
    } else {
        value = distance.toFixed(1);
        unit = "km";
        if (seconds > 0) detail = gearTimeLabel(seconds);
    }
    return `
            <div class="gear-distance" title="Total logged distance and time">
                <span class="gear-distance-value">${value}</span>
                <span class="gear-distance-unit">${unit}</span>
                ${detail ? `<span class="gear-usage-detail">${detail}</span>` : ""}
            </div>`;
}

// gearItemHTML renders one gear card — identical on the page and in the modal. Strava-synced
// gear owns its identity (name/type/brand), so those fields are disabled; only primary/retired/
// delete stay editable.
function gearItemHTML(gear) {
    var isStrava = !!gear.strava_gear_id;
    var readonly = isStrava ? "disabled" : "";
    var stravaTag = isStrava ? `<span class="gear-badge">Strava</span>` : "";
    var brand = gear.brand || "";
    var retiredClass = gear.retired ? " gear-item-retired" : "";

    return `
        <div class="gear-item${retiredClass}" id="gear-item-${gear.id}">
            <div class="gear-glyph">${gearTypeGlyph(gear.type)}</div>
            <div class="gear-main">
                <div class="gear-row-top">
                    <input class="gear-input gear-name" type="text" value="${escapeHTML(gear.name)}" ${readonly} data-action="updateGearField" data-gear-id="${gear.id}" data-field="name" title="Name">
                    <select class="gear-select" ${readonly} data-action="updateGearField" data-gear-id="${gear.id}" data-field="type" title="Type">${gearTypeOptions(gear.type)}</select>
                    ${stravaTag}
                </div>
                <div class="gear-row-mid">
                    <input class="gear-input" type="text" value="${escapeHTML(brand)}" ${readonly} placeholder="Brand" data-action="updateGearField" data-gear-id="${gear.id}" data-field="brand">
                </div>
                <div class="gear-row-toggles">
                    <label class="gear-toggle"${gear.retired ? ` title="Retired gear can't be primary"` : ""}><input type="checkbox" ${gear.is_primary ? "checked" : ""} ${gear.retired ? "disabled" : ""} data-action="updateGearField" data-gear-id="${gear.id}" data-field="is_primary"> Primary ${gearTypeSingular(gear.type)}</label>
                    <label class="gear-toggle"><input type="checkbox" ${gear.retired ? "checked" : ""} data-action="updateGearField" data-gear-id="${gear.id}" data-field="retired"> Retired</label>
                    <img src="/assets/trash-2.svg" class="gear-del clickable" title="Delete gear" data-action="deleteGear" data-gear-id="${gear.id}">
                </div>
            </div>
            ${gearUsageHTML(gear)}
        </div>
    `;
}

// gearListHTML renders the /gear page's list: the active gear grouped by type, then the
// retired gear folded away. Or the empty state.
function gearListHTML() {
    if (!gearList.length) {
        return `<div class="gear-empty">No gear yet. Add a pair of shoes or a bike below.</div>`;
    }
    var active = gearList.filter(function(g) { return !g.retired; });
    var retired = gearList.filter(function(g) { return g.retired; });

    var html = gearByType(active).map(function(group) {
        return `
            <section class="gear-group" aria-label="${group.title}">
                <h2 class="gear-group-title">${group.title}</h2>
                ${group.items.map(gearItemHTML).join("")}
            </section>`;
    }).join("");

    if (retired.length > 0) {
        html += `
            <details class="gear-retired">
                <summary class="gear-retired-summary">Retired <span class="gear-retired-count">${retired.length}</span></summary>
                ${retired.map(gearItemHTML).join("")}
            </details>`;
    }
    return html;
}

// gearQuickListHTML is the day page modal's read-only list: active gear by type, each with its
// usage and the type's primary marked. Nothing here edits gear; /gear does that.
function gearQuickListHTML() {
    var active = gearList.filter(function(g) { return !g.retired; });
    if (!active.length) {
        return `<div class="gear-empty">No gear yet. Add a pair of shoes or a bike below.</div>`;
    }
    return gearByType(active).map(function(group) {
        return `
            <section class="gear-quick-group" aria-label="${group.title}">
                <h3 class="gear-quick-title">${group.title}</h3>
                <ul class="gear-quick-list">
                    ${group.items.map(gearQuickItemHTML).join("")}
                </ul>
            </section>`;
    }).join("");
}

function gearQuickItemHTML(gear) {
    var nick = gear.nickname ? ` <span class="gear-quick-nick">${escapeHTML(gear.nickname)}</span>` : "";
    var primary = gear.is_primary ? `<span class="meta-tag gear-quick-primary">Primary</span>` : "";
    var distance = gear.distance || 0;
    var seconds = gear.duration_seconds || 0;
    var usage = distance >= 1 ? distance.toFixed(1) + " km" : (seconds > 0 ? gearTimeLabel(seconds) : "Unused");
    return `
        <li class="gear-quick-item">
            <span class="gear-quick-glyph" aria-hidden="true">${gearTypeGlyph(gear.type)}</span>
            <span class="gear-quick-name">${escapeHTML(gear.name)}${nick}</span>
            ${primary}
            <span class="gear-quick-usage">${usage}</span>
        </li>`;
}

// gearQuickAddHTML is the modal's short add form: name and type. Brand and the rest are on /gear.
function gearQuickAddHTML() {
    return `
        <div class="gear-quick-add">
            <label class="trm-label" for="new-gear-name">Add gear</label>
            <div class="gear-quick-add-fields">
                <input class="trm-input" type="text" id="new-gear-name" placeholder="e.g. Nike Pegasus">
                <select class="trm-select" id="new-gear-type" aria-label="Type">${gearTypeOptions("shoe")}</select>
                <button class="btn btn--primary" type="submit" data-action="createGear"><img src="/assets/plus.svg" class="color-invert">Add</button>
            </div>
        </div>
    `;
}

// gearAddFormHTML renders the "Add gear" block (shared by page + modal).
function gearAddFormHTML() {
    return `
        <div class="gear-add">
            <div class="gear-add-title">Add gear</div>
            <div class="gear-add-fields">
                <input class="gear-input" type="text" id="new-gear-name" placeholder="e.g. Nike Pegasus">
                <select class="gear-select" id="new-gear-type">${gearTypeOptions("shoe")}</select>
                <input class="gear-input" type="text" id="new-gear-brand" placeholder="Brand (optional)">
                <button class="btn btn--primary" type="submit" data-action="createGear"><img src="/assets/plus.svg" class="color-invert">Add gear</button>
            </div>
        </div>
    `;
}

// getGear loads the list, then hands off to the page's onGearChanged to render its view.
function getGear() {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState != 4) {
            return;
        }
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
        gearList = result.gear || [];
        onGearChanged();
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/gear");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
}

function createGear() {
    var name = document.getElementById("new-gear-name").value.trim();
    if (name === "") {
        error("Gear must have a name.");
        return;
    }
    // The modal's quick add has no brand field.
    var brandEl = document.getElementById("new-gear-brand");
    var brand = brandEl ? brandEl.value.trim() : "";
    var form_obj = {
        "name": name,
        "type": document.getElementById("new-gear-type").value,
        "brand": brand !== "" ? brand : null
    };

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState != 4) {
            return;
        }
        try {
            result = JSON.parse(this.responseText);
        } catch(e) {
            error("Could not reach API.");
            return;
        }
        if (result.error) {
            error(result.error);
            return;
        }
        success("Gear added.");
        // Clear the add fields (the page keeps its static add form; the modal re-renders it anyway).
        try {
            document.getElementById("new-gear-name").value = "";
            var brandField = document.getElementById("new-gear-brand");
            if (brandField) brandField.value = "";
        } catch (e) { /* fields already gone if the view re-rendered */ }
        getGear();
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/gear");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(JSON.stringify(form_obj));
}

function updateGearField(gearID, field, value) {
    var form_obj = {};
    form_obj[field] = value;

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState != 4) {
            return;
        }
        try {
            result = JSON.parse(this.responseText);
        } catch(e) {
            error("Could not reach API.");
            return;
        }
        if (result.error) {
            error(result.error);
            return;
        }
        success("Gear updated.");
        // Setting one gear primary demotes the other of its type, and retiring clears the
        // primary, so reload the whole list.
        getGear();
    };
    xhttp.withCredentials = true;
    xhttp.open("put", api_url + "auth/gear/" + gearID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(JSON.stringify(form_obj));
}

function deleteGear(gearID) {
    if (!confirm("Delete this gear? Its logged distance history stays on the workouts it was assigned to.")) {
        return;
    }

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState != 4) {
            return;
        }
        try {
            result = JSON.parse(this.responseText);
        } catch(e) {
            error("Could not reach API.");
            return;
        }
        if (result.error) {
            error(result.error);
            return;
        }
        success("Gear deleted.");
        getGear();
    };
    xhttp.withCredentials = true;
    xhttp.open("delete", api_url + "auth/gear/" + gearID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
}
