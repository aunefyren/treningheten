// Heart-rate zone systems: the zone-system select, its description and the zone preview,
// plus the age-based max estimate. Shared by /account (Training) and the onboarding
// heart-rate step (docs/onboarding.md). The page provides the inputs #birth_date,
// #max_heartrate, #resting_heartrate, #hr_zone_system, #hr_zone_system_description and
// #hr_zone_preview, calls loadHRZoneSystems(), and sets hrZoneUserLoaded (and
// hrZoneSystemStored, hrObservedMax, hrAgeEstimate) once it knows the user.

// What "automatic" would resolve to, captured from the loaded user so the anchor status
// can name the alternative (observed max from activities, else the age-based estimate).
var hrObservedMax = null;
var hrAgeEstimate = null;

// ageBasedMaxHR estimates 220 − age from an ISO birth date, or null when unknown. This is
// only illustrative for the account hint; the actual zones compute age per activity date.
function ageBasedMaxHR(birthDateISO) {
    if (!birthDateISO) return null;
    var b = new Date(birthDateISO);
    if (isNaN(b.getTime())) return null;
    var now = new Date();
    var age = now.getFullYear() - b.getFullYear();
    if (now.getMonth() < b.getMonth() || (now.getMonth() === b.getMonth() && now.getDate() < b.getDate())) age--;
    if (age <= 0 || age > 120) return null;
    return 220 - age;
}

// Selectable zone systems from the API ({key, label, description, uses_resting, bounds,
// codes, names}) and the user's stored choice (null = never chosen). The select is only
// filled once both the systems and the user have loaded, whichever lands last.
var hrZoneSystems = [];
var hrZoneSystemStored = null;
var hrZoneUserLoaded = false;

function loadHRZoneSystems() {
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
            hrZoneSystems = result.hr_zone_systems || [];
            placeHRZoneSystemOptions();
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/hr-zone-systems");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
}

// placeHRZoneSystemOptions fills the zone-system select and picks the system currently in
// effect. A user who never chose one gets what the server applies for them: reserve when a
// resting HR is set, otherwise the first (default) system.
function placeHRZoneSystemOptions() {
    var select = document.getElementById("hr_zone_system");
    if (!select || !hrZoneUserLoaded || hrZoneSystems.length === 0) return;

    select.innerHTML = hrZoneSystems.map(function(system) {
        return `<option value="${escapeHTML(system.key)}">${escapeHTML(system.label)}</option>`;
    }).join("");

    var effective = hrZoneSystems[0].key;
    if (hrZoneSystems.some(function(system) { return system.key === hrZoneSystemStored; })) {
        effective = hrZoneSystemStored;
    } else if (document.getElementById("resting_heartrate").value !== "") {
        effective = "reserve";
    }
    select.value = effective;
    updateHRZonePreview();
}

// updateHRZonePreview describes the selected system and lists each zone's range for the
// values currently in the form — bpm when a max is known (entered, observed or age-based),
// otherwise the system's percentages.
function updateHRZonePreview() {
    var select = document.getElementById("hr_zone_system");
    var preview = document.getElementById("hr_zone_preview");
    var description = document.getElementById("hr_zone_system_description");
    if (!select || !preview || !description) return;
    var system = hrZoneSystems.find(function(candidate) { return candidate.key === select.value; });
    if (!system) {
        preview.innerHTML = "";
        description.innerHTML = "";
        return;
    }

    var maxValue = parseInt(document.getElementById("max_heartrate").value, 10);
    var max = maxValue > 0 ? maxValue : (hrObservedMax || hrAgeEstimate || 0);
    var restValue = parseInt(document.getElementById("resting_heartrate").value, 10);
    var rest = restValue > 0 ? restValue : 0;

    var note = "";
    if (system.uses_resting && !(rest > 0 && (max === 0 || rest < max))) {
        note = " Enter a resting heart rate below your max to use it.";
    }
    description.innerHTML = escapeHTML(system.description + note);

    var useBpm = max > 0 && (!system.uses_resting || (rest > 0 && rest < max));
    var edges = system.bounds.map(function(fraction) {
        if (!useBpm) return Math.round(fraction * 100);
        if (system.uses_resting) return Math.round(rest + fraction * (max - rest));
        return Math.round(fraction * max);
    });
    var unit = useBpm ? "bpm" : (system.uses_resting ? "% of reserve" : "% of max");
    var floor = useBpm && system.uses_resting ? rest : 0;

    preview.innerHTML = system.codes.map(function(code, i) {
        var min = i === 0 ? floor : edges[i - 1];
        var upper = i < edges.length ? edges[i] : 0;
        return `<span class="hr-zone-preview-row"><i class="wv-zone-dot wv-zone-${i + 1}"></i>${escapeHTML(code)} ${escapeHTML(system.names[i])}<span class="hr-zone-preview-range">${formatZoneRange(min, upper, unit)}</span></span>`;
    }).join("");
}

