// /wrapped — the year in review, told as a story of slides (docs/wrapped.md). The server
// decides which sections exist (GET /api/auth/wrapped); this file lays out the ones that are
// present, in a fixed order, and handles moving through them: tap the left third to go back
// and the rest to go forward, swipe, or use the arrow keys. There is no autoplay.

var jwt;
var user_id = 0;

var wrappedState = {
    year: 0,
    wrapped: null,
    slides: [],   // { key, html, fireworks }
    index: 0,
    pointer: null,
    swiped: false,
    image: null   // the share image, once drawn
};

// ── Fun comparisons: display text only, so they live here ───────────────────

// Distances in kilometres, smallest first.
var wrappedDistances = [
    { km: 42.195, text: "a marathon" },
    { km: 180, text: "the road from Oslo to Lillehammer" },
    { km: 463, text: "the road from Oslo to Bergen" },
    { km: 2518, text: "Norway from Lindesnes to Nordkapp" },
    { km: 40075, text: "the way around the Earth" },
    { km: 384400, text: "the way to the Moon" }
];

// Weights in kilograms, smallest first.
var wrappedWeights = [
    { kg: 450, one: "moose", many: "moose" },
    { kg: 1500, one: "family car", many: "family cars" },
    { kg: 30000, one: "humpback whale", many: "humpback whales" },
    { kg: 150000, one: "blue whale", many: "blue whales" }
];

// Heights in metres, smallest first.
var wrappedHeights = [
    { m: 2469, text: "Galdhøpiggen" },
    { m: 8849, text: "Mount Everest" }
];

// largestReference is the biggest reference that fits at least once in the amount.
function largestReference(list, amount, key) {
    var found = null;
    list.forEach(function(reference) {
        if (amount >= reference[key]) found = reference;
    });
    return found;
}

function distanceComparison(km) {
    var reference = largestReference(wrappedDistances, km, "km");
    if (!reference) return "";
    var times = km / reference.km;
    if (times < 1.1) return "That's farther than " + reference.text + ".";
    return "That's " + formatNumber(times, times < 10 ? 1 : 0) + " times " + reference.text + ".";
}

function weightComparison(kg) {
    var reference = largestReference(wrappedWeights, kg, "kg");
    if (!reference) return "";
    var times = Math.round(kg / reference.kg);
    return "That's about " + formatNumber(times, 0) + " " + (times === 1 ? reference.one : reference.many) + ".";
}

function heightComparison(meters) {
    var reference = largestReference(wrappedHeights, meters, "m");
    if (!reference) return "";
    return "That's " + formatNumber(meters / reference.m, 1) + " times the height of " + reference.text + ".";
}

// ── Formatting ───────────────────────────────────────────────────────────────

var wrappedMonths = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];
var wrappedWeekdays = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];

function formatNumber(value, decimals) {
    return Number(value).toLocaleString("en-GB", { minimumFractionDigits: decimals, maximumFractionDigits: decimals });
}

// formatAmount is a distance: whole numbers from 100 up, otherwise one decimal at most
// (80 mi, 32.1 km, 1,205 km).
function formatAmount(value) {
    return Number(value).toLocaleString("en-GB", { maximumFractionDigits: value >= 100 ? 0 : 1 });
}

function formatDay(value) {
    return new Date(value).toLocaleDateString("en-GB", { day: "numeric", month: "short" });
}

// appName is the instance's name, read (escaped) from the page rather than templated into
// this file, where it would land unescaped inside the markup strings.
function appName() {
    var title = document.getElementById("nav-title");
    return escapeHTML(title ? title.textContent.trim() : "Treningheten");
}

function formatHours(seconds) {
    var minutes = Math.round(seconds / 60);
    if (minutes < 60) return minutes + " min";
    var hours = Math.floor(minutes / 60);
    var rest = minutes % 60;
    if (hours >= 100 || rest === 0) return formatNumber(hours, 0) + " h";
    return hours + " h " + rest + " min";
}

function formatClock(seconds) {
    seconds = Math.round(seconds);
    var hours = Math.floor(seconds / 3600);
    var minutes = Math.floor((seconds % 3600) / 60);
    var rest = seconds % 60;
    if (hours > 0) return hours + ":" + padNumber(minutes, 2) + ":" + padNumber(rest, 2);
    return minutes + ":" + padNumber(rest, 2);
}

function formatTimeOfDay(minutes) {
    return padNumber(Math.floor(minutes / 60), 2) + ":" + padNumber(minutes % 60, 2);
}

function unitLabel(unit) {
    return unit === "miles" ? "mi" : unit;
}

function isMileUnit(unit) {
    return ["mi", "mile", "miles"].indexOf(String(unit).toLowerCase()) !== -1;
}

// "a", "a and b", "a, b and c".
function listJoin(items) {
    if (items.length < 2) return items.join("");
    return items.slice(0, -1).join(", ") + " and " + items[items.length - 1];
}

function plural(count, one, many) {
    return count === 1 ? one : many;
}

// changeChip compares a value with last year's: "+23% vs 2025".
function changeChip(label, current, previous, against) {
    if (!previous) return "";
    var change = Math.round((current - previous) / previous * 100);
    var sign = change > 0 ? "+" : "";
    return `<li class="wr-chip">${label} <span class="wr-chip-change">${sign}${change}%</span> ${against}</li>`;
}

// recordValue formats a record's value for its kind.
function recordValue(record, entry) {
    switch (record.kind) {
        case "time":
        case "duration":
            return formatClock(entry.value);
        case "distance":
            return formatNumber(entry.value, entry.value >= 100 ? 0 : 1) + " " + unitLabel(entry.unit);
        case "elevation":
            return formatNumber(entry.value, 0) + " m";
        case "weight":
            return formatNumber(entry.value, entry.value % 1 === 0 ? 0 : 1) + " " + entry.unit + (record.key === "heaviest_set" && entry.reps ? " × " + formatNumber(entry.reps, 0) : "");
        case "reps":
            return formatNumber(entry.value, 0) + " reps";
    }
    return String(entry.value);
}

// ── Slides ───────────────────────────────────────────────────────────────────

function slideIntro(w) {
    var soFar = w.so_far
        ? `<p class="wr-text">So far: every workout up to ${new Date().toLocaleDateString("en-GB", { day: "numeric", month: "long" })}.</p>`
        : "";
    return `
        <p class="wr-kicker">${appName()}</p>
        <p class="wr-year">${w.year}</p>
        <p class="wr-lead">Your year in review</p>
        ${soFar}
        <p class="wr-hint">Tap or swipe to continue</p>`;
}

function slideNumbers(w) {
    var totals = w.totals;
    var previous = w.previous;
    var lines = [];
    if (totals.workouts > 0) {
        lines.push(`on <strong>${formatNumber(totals.active_days, 0)} ${plural(totals.active_days, "day", "different days")}</strong>`);
    }
    if (totals.duration_seconds != null) {
        lines.push(`<strong>${formatHours(totals.duration_seconds)}</strong> in total`);
    }
    if (totals.distances.length) {
        lines.push(totals.distances.map(function(d) {
            return `<strong>${formatAmount(d.amount)} ${escapeHTML(unitLabel(d.unit))}</strong>`;
        }).join(" and ") + " covered");
    }

    var chips = "";
    if (previous) {
        var against = w.so_far ? "vs this time in " + (w.year - 1) : "vs " + (w.year - 1);
        chips = changeChip("Workouts", totals.workouts, previous.workouts, against)
            + changeChip("Days", totals.active_days, previous.active_days, against);
        if (totals.duration_seconds != null && previous.duration_seconds) {
            chips += changeChip("Time", totals.duration_seconds, previous.duration_seconds, against);
        }
        chips = `<ul class="wr-chips">${chips}</ul>`;
    }

    // A year with only workouts that don't count toward the goal says so, rather than
    // "0 workouts".
    var lead = totals.workouts > 0 || !w.side
        ? `${plural(totals.workouts, "workout", "workouts")} in ${w.year}`
        : `workouts toward your goal in ${w.year}`;

    return `
        <p class="wr-numeral">${formatNumber(totals.workouts, 0)}</p>
        <p class="wr-lead">${lead}</p>
        ${lines.length ? `<p class="wr-text">${lines.join(", ")}.</p>` : ""}
        ${chips}
        ${sideAside(w.side)}`;
}

// sideAside is the quiet line for workouts that don't count toward the goal (walks, say):
// they aren't part of the headline, but they aren't lost either. See docs/wrapped.md.
function sideAside(side) {
    if (!side) return "";
    var name = side.top ? escapeHTML(side.top.name) : "";
    var text;
    if (side.duration_seconds != null) {
        var hours = `<strong>${formatHours(side.duration_seconds)}</strong>`;
        if (side.top && side.other_types === 0) text = `Plus ${hours} of ${name} on the side.`;
        else if (side.top) text = `Plus ${hours} on the side, mostly ${name}.`;
        else text = `Plus ${hours} on the side.`;
    } else {
        var count = formatNumber(side.workouts, 0);
        if (side.top && side.other_types === 0) text = `Plus <strong>${count}</strong> ${name} ${plural(side.workouts, "workout", "workouts")} on the side.`;
        else if (side.top) text = `Plus <strong>${count} ${plural(side.workouts, "workout", "workouts")}</strong> on the side, mostly ${name}.`;
        else text = `Plus <strong>${count} ${plural(side.workouts, "workout", "workouts")}</strong> on the side.`;
    }
    return `<p class="wr-aside">${text}</p>`;
}

function slideCalendar(w) {
    var calendar = w.calendar;
    var today = new Date();
    var rows = "";
    var index = 0;
    var sideOnlyDays = 0;
    for (var month = 0; month < 12; month++) {
        var days = new Date(w.year, month + 1, 0).getDate();
        var stars = "";
        for (var day = 1; day <= 31; day++) {
            if (day > days) {
                stars += `<span class="wr-star is-future"></span>`;
                continue;
            }
            var count = calendar.days[index] || 0;
            var side = (calendar.side_days && calendar.side_days[index]) || 0;
            index++;
            var future = w.so_far && new Date(w.year, month, day) > today;
            // A day with only workouts that don't count toward the goal is a silver star: a
            // different kind of day, not a dimmer gold one.
            var level = count > 0 ? ` data-level="${Math.min(count, 4)}"` : side > 0 ? " data-side" : "";
            if (count === 0 && side > 0 && !future) sideOnlyDays++;
            stars += `<span class="wr-star${future ? " is-future" : ""}"${level}></span>`;
        }
        rows += `<div class="wr-sky-month"><span class="wr-sky-label" aria-hidden="true">${wrappedMonths[month].charAt(0)}</span>${stars}</div>`;
    }

    // A year with only side workouts has no busiest month or favourite day to tell.
    var facts = calendar.busiest_month ? [
        ["Busiest month", `${wrappedMonths[calendar.busiest_month - 1]}, ${calendar.busiest_month_workouts} ${plural(calendar.busiest_month_workouts, "workout", "workouts")}`],
        ["Favourite day", wrappedWeekdays[calendar.favourite_weekday] + "s"],
        ["Most days in a row", formatNumber(calendar.longest_day_streak, 0)],
        ["Most weeks in a row", formatNumber(calendar.longest_week_streak, 0)]
    ] : [];

    var label = `Your workouts in ${w.year}, by day: ${w.totals.active_days} active days`;
    var legend = "";
    if (sideOnlyDays > 0) {
        label += `, plus ${sideOnlyDays} ${plural(sideOnlyDays, "day", "days")} with only workouts you don't count toward your goal`;
        var only = w.side && w.side.top && w.side.other_types === 0
            ? escapeHTML(w.side.top.name)
            : "workouts you don't count toward your goal";
        legend = `<p class="wr-sky-legend"><span class="wr-star" data-side aria-hidden="true"></span>Silver: days with only ${only}</p>`;
    }

    return `
        <p class="wr-lead">Every star is a day you worked out</p>
        <div class="wr-sky" role="img" aria-label="${label}">${rows}</div>
        ${legend}
        ${facts.length ? `<ul class="wr-facts">${facts.map(function(fact) {
            return `<li class="wr-fact"><span>${fact[0]}</span><span class="wr-fact-value">${fact[1]}</span></li>`;
        }).join("")}</ul>` : ""}`;
}

function slideMix(w) {
    var mix = w.mix;
    var longest = Math.max.apply(null, mix.top.map(function(item) { return item.duration_seconds || item.activities; }));
    var rows = mix.top.map(function(item) {
        var amount = item.duration_seconds || item.activities;
        var value = item.duration_seconds ? formatHours(item.duration_seconds) : item.activities + " " + plural(item.activities, "time", "times");
        return `
            <li class="wr-rank-row">
                <span class="wr-rank-head"><span class="wr-rank-name">${escapeHTML(item.name)}</span><span class="wr-rank-value">${value}</span></span>
                <span class="wr-rank-bar"><span class="wr-rank-fill" data-width="${longest ? Math.max(3, amount / longest * 100) : 0}"></span></span>
            </li>`;
    }).join("");
    var fresh = mix.new_activity
        ? `<p class="wr-text">New in ${w.year}: <strong>${escapeHTML(mix.new_activity.name)}</strong>, first on ${formatDay(mix.new_activity.first_date)}.</p>`
        : "";
    return `
        <p class="wr-numeral">${mix.distinct}</p>
        <p class="wr-lead">${plural(mix.distinct, "activity type", "different activity types")}</p>
        <ol class="wr-rank">${rows}</ol>
        ${fresh}`;
}

function slideDistance(w) {
    var distance = w.distance;
    var main = distance.totals[0];
    var others = distance.totals.slice(1).map(function(d) {
        return formatAmount(d.amount) + " " + escapeHTML(unitLabel(d.unit));
    });
    var km = 0;
    distance.totals.forEach(function(d) {
        if (d.unit === "km") km += d.amount;
        else if (isMileUnit(d.unit)) km += d.amount * 1.609344;
    });
    var longest = distance.longest
        ? `<p class="wr-text">Longest: <strong>${formatAmount(distance.longest.value)} ${escapeHTML(unitLabel(distance.longest.unit))}</strong>, ${escapeHTML(distance.longest.action_name)} on ${formatDay(distance.longest.date)}.</p>`
        : "";
    return `
        <p class="wr-numeral">${formatAmount(main.amount)}<span class="wr-numeral-unit">${escapeHTML(unitLabel(main.unit))}</span></p>
        <p class="wr-lead">covered in ${w.year}${others.length ? ", plus " + others.join(" and ") : ""}</p>
        ${km > 0 ? `<p class="wr-text">${distanceComparison(km)}</p>` : ""}
        ${longest}`;
}

function slideStrength(w) {
    var strength = w.strength;
    var main = strength.volume[0];
    var numeral, unit;
    if (main && main.unit === "kg" && main.amount >= 10000) {
        numeral = formatNumber(main.amount / 1000, main.amount >= 100000 ? 0 : 1);
        unit = "t";
    } else if (main) {
        numeral = formatNumber(main.amount, 0);
        unit = main.unit;
    }
    var kg = 0;
    strength.volume.forEach(function(v) {
        kg += v.unit === "lb" ? v.amount * 0.45359237 : v.amount;
    });
    var heaviest = strength.heaviest
        ? `<p class="wr-text">Heaviest set: <strong>${formatNumber(strength.heaviest.value, strength.heaviest.value % 1 === 0 ? 0 : 1)} ${escapeHTML(strength.heaviest.unit)}${strength.heaviest.reps ? " × " + formatNumber(strength.heaviest.reps, 0) : ""}</strong>, ${escapeHTML(strength.heaviest.action_name)}.</p>`
        : "";
    if (!main) {
        return `
            <p class="wr-numeral">${formatNumber(strength.repetitions, 0)}</p>
            <p class="wr-lead">reps over ${formatNumber(strength.sets, 0)} sets</p>
            ${heaviest}`;
    }
    return `
        <p class="wr-numeral">${numeral}<span class="wr-numeral-unit">${escapeHTML(unit)}</span></p>
        <p class="wr-lead">lifted in total, over ${formatNumber(strength.sets, 0)} sets and ${formatNumber(strength.repetitions, 0)} reps</p>
        <p class="wr-text">${weightComparison(kg)}</p>
        ${heaviest}`;
}

function slideRecords(w) {
    var records = w.records;
    var rows = records.top.map(function(record) {
        var badge = record.all_time_record ? `<span class="wr-badge">Still standing</span>` : "";
        var beat = record.previous ? "Beat " + escapeHTML(recordValue(record, record.previous)) + " from " + new Date(record.previous.set_at).toLocaleDateString("en-GB", { month: "short", year: "numeric" }) : "";
        return `
            <li class="wr-rank-row">
                <span class="wr-rank-head"><span class="wr-rank-name">${escapeHTML(record.label)}</span><span class="wr-rank-value">${escapeHTML(recordValue(record, record.current))}</span></span>
                <span class="wr-rank-detail">${escapeHTML(record.action_name)}${beat ? ". " + beat : ""}${badge}</span>
            </li>`;
    }).join("");
    var standing = records.all_time_count > 0
        ? `<p class="wr-text">${records.all_time_count === records.count && records.count > 1 ? "All of them" : formatNumber(records.all_time_count, 0) + " of them"} still ${records.all_time_count === 1 ? "stands" : "stand"} as your best ever.</p>`
        : "";
    return `
        <p class="wr-numeral">${formatNumber(records.count, 0)}</p>
        <p class="wr-lead">personal ${plural(records.count, "record", "records")} broken</p>
        ${standing}
        <ul class="wr-rank">${rows}</ul>`;
}

function slideEffort(w) {
    var effort = w.effort;
    var head;
    if (effort.max_heartrate) {
        head = `
            <p class="wr-numeral">${formatNumber(effort.max_heartrate.value, 0)}<span class="wr-numeral-unit">bpm</span></p>
            <p class="wr-lead">your highest heart rate, during ${escapeHTML(effort.max_heartrate.action_name)} on ${formatDay(effort.max_heartrate.date)}</p>`;
    } else {
        head = `
            <p class="wr-numeral">${formatNumber(effort.elevation_gain_m, 0)}<span class="wr-numeral-unit">m</span></p>
            <p class="wr-lead">climbed in ${w.year}</p>`;
    }
    var climbed = effort.max_heartrate && effort.elevation_gain_m
        ? `<p class="wr-text"><strong>${formatNumber(effort.elevation_gain_m, 0)} m</strong> climbed. ${heightComparison(effort.elevation_gain_m)}</p>`
        : (effort.elevation_gain_m ? `<p class="wr-text">${heightComparison(effort.elevation_gain_m)}</p>` : "");
    var hardest = effort.hardest
        ? `<p class="wr-text">Hardest workout: <strong>${escapeHTML(effort.hardest.action_name)}</strong> on ${formatDay(effort.hardest.date)}, ${formatHours(effort.hardest.duration_seconds)} at ${effort.hardest.avg_heartrate} bpm. About ${formatNumber(effort.hardest.heartbeats, 0)} heartbeats.</p>`
        : "";
    return head + climbed + hardest;
}

function slideSeasons(w) {
    var seasons = w.seasons;
    var head = seasons.weeks_judged > 0
        ? `<p class="wr-numeral">${seasons.percent_met}<span class="wr-numeral-unit">%</span></p>
           <p class="wr-lead">of your season weeks reached the weekly goal</p>`
        : `<p class="wr-numeral">${seasons.seasons.length}</p>
           <p class="wr-lead">${plural(seasons.seasons.length, "season", "seasons")} played</p>`;
    var facts = [];
    if (seasons.weeks_judged > 0) {
        facts.push(["Weeks at the goal", seasons.weeks_met + " of " + seasons.weeks_judged]);
        facts.push(["Longest streak in a season", seasons.best_streak + " " + plural(seasons.best_streak, "week", "weeks")]);
    }
    if (seasons.sick_leave_weeks > 0) {
        facts.push(["Sick leave", seasons.sick_leave_weeks + " " + plural(seasons.sick_leave_weeks, "week", "weeks")]);
    }
    if (seasons.spins_lost > 0) {
        facts.push(["Wheel spins taken", seasons.spins_lost]);
    }
    if (seasons.spins_won > 0) {
        facts.push(["Drawn as winner", seasons.spins_won + " " + plural(seasons.spins_won, "time", "times")]);
    }
    return `
        ${head}
        <p class="wr-text">${seasons.seasons.map(escapeHTML).join(", ")}</p>
        <ul class="wr-facts">${facts.map(function(fact) {
            return `<li class="wr-fact"><span>${fact[0]}</span><span class="wr-fact-value">${fact[1]}</span></li>`;
        }).join("")}</ul>`;
}

// wrappedBadgeLimit caps the badges on the achievements slide at two rows of five: past that
// the slide turns into a wall of images. The last tile says how many more there are.
var wrappedBadgeLimit = 10;

function slideAchievements(w) {
    var achievements = w.achievements;
    var items = achievements.items;
    var shown = items.length > wrappedBadgeLimit ? items.slice(0, wrappedBadgeLimit - 1) : items;
    var badges = shown.map(function(item) {
        var times = item.times > 1 ? `<span class="wr-medal-times">×${item.times}</span>` : "";
        var label = item.times > 1 ? `${item.name}, ${item.times} times` : item.name;
        return `<li class="wr-medal"><img src="${achievementImageURL(item.id, true)}" alt="${escapeHTML(label)}" title="${escapeHTML(label)}" data-fallback="placeholder" loading="lazy">${times}</li>`;
    }).join("");
    if (shown.length < items.length) {
        badges += `<li class="wr-medal wr-medal--more"><span>+${items.length - shown.length}</span></li>`;
    }
    // Name them too: the title tooltip never shows on a phone.
    var names = items.slice(0, 3).map(function(item) {
        return `<strong>${escapeHTML(item.name)}</strong>`;
    });
    var more = items.length - names.length;
    var namesText = more > 0 ? names.join(", ") + " and " + more + " more" : listJoin(names);
    if (items.length < achievements.count) {
        namesText = `${items.length} different, led by ${listJoin(names)}`;
    }
    return `
        <p class="wr-numeral">${achievements.count}</p>
        <p class="wr-lead">${plural(achievements.count, "achievement", "achievements")} earned</p>
        <ul class="wr-badges">${badges}</ul>
        <p class="wr-text">${namesText}.</p>`;
}

// coverHTML renders a soundtrack item beside its cover. Without artwork the tile shows a glyph
// for the kind of item instead, so it doesn't read as an image that failed to load.
function coverHTML(item, sub, glyph) {
    var art = item.artwork
        ? `<span class="wr-cover-art" data-bg-image="${escapeHTML(item.artwork)}"></span>`
        : `<span class="wr-cover-art wr-cover-art--glyph" aria-hidden="true">${glyph}</span>`;
    return `
        <div class="wr-cover">
            ${art}
            <span class="wr-cover-text">
                <span class="wr-cover-title">${escapeHTML(item.title)}</span>
                <span class="wr-cover-sub">${sub}</span>
            </span>
        </div>`;
}

function slideSoundtrack(w) {
    var s = w.soundtrack;
    var minutes = Math.round(((s.listening_time || 0) + (s.spoken_time || 0)) / 60);
    var covers = "";
    if (s.top_artist) covers += coverHTML(s.top_artist, "Top artist, " + s.top_artist.count + " " + plural(s.top_artist.count, "play", "plays"), "♫");
    if (s.top_track) covers += coverHTML(s.top_track, "Top song" + (s.top_track.artist ? ", by " + escapeHTML(s.top_track.artist) : ""), "♪");
    if (s.top_audiobook) covers += coverHTML(s.top_audiobook, "Top audiobook" + (s.top_audiobook.artist ? ", by " + escapeHTML(s.top_audiobook.artist) : ""), "📖");
    if (s.top_podcast) covers += coverHTML(s.top_podcast, "Top podcast, " + s.top_podcast.count + " " + plural(s.top_podcast.count, "episode", "episodes"), "🎙");
    var kinds = [];
    if (s.listening_time) kinds.push("music");
    if (s.audiobook_time) kinds.push("audiobooks");
    if (s.podcast_time) kinds.push("podcasts");
    return `
        <p class="wr-numeral">${formatNumber(minutes, 0)}</p>
        <p class="wr-lead">minutes of ${kinds.join(" and ") || "listening"} while you worked out</p>
        ${covers}`;
}

function funFactSentence(fact) {
    var date = fact.date ? formatDay(fact.date) : "";
    switch (fact.key) {
        case "new_years_day":
            return { text: "You started the year with a workout on 1 January.", detail: "" };
        case "christmas_eve":
            return { text: "You worked out on Christmas Eve.", detail: "" };
        case "earliest_workout":
            return { text: "Your earliest start was " + formatTimeOfDay(fact.value) + ".", detail: "On " + date };
        case "latest_workout":
            return { text: "Your latest start was " + formatTimeOfDay(fact.value) + ".", detail: "On " + date };
        case "weekday_person":
            return { text: "You're a " + wrappedWeekdays[fact.value] + " person.", detail: fact.share + "% of your workouts were on a " + wrappedWeekdays[fact.value] };
        case "longest_workout":
            return { text: "Your longest workout lasted " + formatHours(fact.value) + ".", detail: "On " + date };
        case "busiest_week":
            return { text: "Your busiest week had " + fact.value + " " + plural(fact.value, "workout", "workouts") + ".", detail: "The week of " + date };
    }
    return null;
}

function slideFunFacts(w) {
    var items = w.fun_facts.map(funFactSentence).filter(Boolean).map(function(sentence) {
        return `<li class="wr-sentence">${sentence.text}${sentence.detail ? `<span class="wr-sentence-detail">${sentence.detail}</span>` : ""}</li>`;
    }).join("");
    return `
        <p class="wr-lead">A few things we noticed</p>
        <ul class="wr-sentences">${items}</ul>`;
}

function slideGroup(w) {
    var group = w.group;
    // The percentile is only told when it is something to celebrate; otherwise the slide
    // talks about the group instead of ranking the user near the bottom. It is the share of
    // the *other* active users the user out-trained, so 100 means all of them.
    var head;
    if (group.percentile >= 100) {
        head = `<p class="wr-numeral">#1</p>
           <p class="wr-lead">You worked out more than anyone else on ${appName()} in ${w.year}</p>`;
    } else if (group.percentile >= 50) {
        head = `<p class="wr-numeral">${group.percentile}<span class="wr-numeral-unit">%</span></p>
           <p class="wr-lead">You worked out more than ${group.percentile}% of the other people on ${appName()} in ${w.year}</p>`;
    } else {
        head = `<p class="wr-numeral">${group.active_users}</p>
           <p class="wr-lead">people worked out on ${appName()} in ${w.year}, and you were one of them</p>`;
    }
    var twin = "";
    if (group.twin) {
        var name = escapeHTML(group.twin.user.first_name + " " + group.twin.user.last_name);
        twin = `
            <div class="wr-person">
                <img src="${profileImageURL(group.twin.user.id, true)}" alt="" data-fallback="placeholder">
                <p class="wr-text">Your training twin is <strong>${name}</strong>. You both worked out on ${group.twin.shared_days} of the same days.</p>
            </div>`;
    }
    return head + twin;
}

// ── The AI summary (slide 14) ────────────────────────────────────────────────

// The slide is part of the story from the start, so the progress bar never changes; its text
// is asked for when the page loads (GET /api/auth/wrapped/ai) and filled in when it arrives.
function summaryEnabled() {
    return "{{ .ollamaEnabled }}" === "true";
}

function slideSummary() {
    return `
        <p class="wr-kicker">Your year, in a few words</p>
        <div class="wr-summary" id="wrapped-summary" aria-busy="true">
            <p class="wr-summary-wait">Writing your summary<span class="wr-twinkle" aria-hidden="true"><span></span><span></span><span></span></span></p>
        </div>
        <p class="wr-note" id="wrapped-summary-note">Written from your numbers by the AI model on this server.</p>`;
}

function showSummary(html) {
    var box = document.getElementById("wrapped-summary");
    if (!box) return;
    box.innerHTML = html;
    box.setAttribute("aria-busy", "false");
}

function loadSummary(year) {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState != 4) return;
        var result = null;
        try {
            result = JSON.parse(this.responseText);
        } catch (e) {
            result = null;
        }
        if (this.status === 200 && result && result.summary) {
            // A long reply gets a smaller size so it fits the slide with the note below it.
            var long = result.summary.length > 320 ? " wr-summary-text--long" : "";
            showSummary(`<p class="wr-summary-text${long}">${escapeHTML(result.summary)}</p>`);
        } else {
            showSummary(`<p class="wr-text">The summary couldn't be written this time. Open the page again later to try again.</p>`);
            document.getElementById("wrapped-summary-note").hidden = true;
        }
    };
    xhttp.open("GET", api_url + "auth/wrapped/ai?year=" + encodeURIComponent(year));
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
}

// ── The outro and the share image ────────────────────────────────────────────

// shareFilesSupported is true where the browser can hand an image to the system share sheet
// (most phones). Elsewhere the image is downloaded instead.
function shareFilesSupported() {
    try {
        return !!(navigator.canShare && navigator.canShare({ files: [new File([""], "year.png", { type: "image/png" })] }));
    } catch (e) {
        return false;
    }
}

function slideOutro(w) {
    var top = w.mix && w.mix.top.length ? w.mix.top[0].name : "";
    var facts = [
        ["Workouts", formatNumber(w.totals.workouts, 0)],
        ["Active days", formatNumber(w.totals.active_days, 0)]
    ];
    if (top) facts.push(["Top activity", escapeHTML(top)]);
    var share = shareFilesSupported()
        ? `<button type="button" class="btn" data-action="shareImage">Share image</button>
           <button type="button" class="btn btn--ghost" data-action="downloadImage">Download</button>`
        : `<button type="button" class="btn" data-action="downloadImage">Download image</button>`;
    return `
        <p class="wr-kicker">That was</p>
        <p class="wr-year">${w.year}</p>
        <ul class="wr-facts">${facts.map(function(fact) {
            return `<li class="wr-fact"><span>${fact[0]}</span><span class="wr-fact-value">${fact[1]}</span></li>`;
        }).join("")}</ul>
        <div class="btn-group">${share}</div>
        ${otherYearsHTML(w)}
        <div class="btn-group">
            <a class="btn btn--ghost" href="/">Back to the front page</a>
            <a class="btn btn--ghost" href="/statistics">See all statistics</a>
        </div>`;
}

// The share image is a 1080×1920 portrait card (a phone story's size) drawn on a canvas: the
// year, the starfield of active days, the headline numbers and one fun fact. Colours and
// fonts come from tokens.css, so the card matches the page.
var SHARE_WIDTH = 1080;
var SHARE_HEIGHT = 1920;
var SHARE_MARGIN = 96;

function cssToken(name) {
    return getComputedStyle(document.documentElement).getPropertyValue(name).trim();
}

// canvasLines splits text into the lines it needs to fit width in the context's current font.
function canvasLines(context, text, width) {
    var lines = [];
    var line = "";
    text.split(" ").forEach(function(word) {
        var attempt = line ? line + " " + word : word;
        if (line && context.measureText(attempt).width > width) {
            lines.push(line);
            line = word;
        } else {
            line = attempt;
        }
    });
    if (line) lines.push(line);
    return lines;
}

// The card has room for one fun fact: the most personal one there is.
var SHARE_FACT_ORDER = ["new_years_day", "christmas_eve", "weekday_person", "busiest_week", "longest_workout", "earliest_workout", "latest_workout"];

function shareFunFact(w) {
    var facts = (w.fun_facts || []).slice().sort(function(a, b) {
        var rank = function(fact) {
            var i = SHARE_FACT_ORDER.indexOf(fact.key);
            return i < 0 ? SHARE_FACT_ORDER.length : i;
        };
        return rank(a) - rank(b);
    });
    for (var i = 0; i < facts.length; i++) {
        var sentence = funFactSentence(facts[i]);
        if (sentence) return sentence.text;
    }
    return "";
}

function drawShareStars(context, w, colours, top) {
    var left = SHARE_MARGIN;
    var columnWidth = (SHARE_WIDTH - 2 * SHARE_MARGIN) / 31;
    var rowHeight = 38;
    var radius = [2.5, 4.5, 5.5, 6.5, 7.5];
    var index = 0;
    var today = new Date();
    for (var month = 0; month < 12; month++) {
        var days = new Date(w.year, month + 1, 0).getDate();
        for (var day = 1; day <= days; day++) {
            var count = w.calendar.days[index] || 0;
            var side = (w.calendar.side_days && w.calendar.side_days[index]) || 0;
            index++;
            if (w.so_far && new Date(w.year, month, day) > today) continue;
            var level = Math.min(count, 4);
            var silver = level === 0 && side > 0;
            context.beginPath();
            context.arc(left + (day - 0.5) * columnWidth, top + month * rowHeight, silver ? radius[1] - 1 : radius[level], 0, Math.PI * 2);
            context.fillStyle = silver ? colours.dim : level === 0 ? colours.unlit : level >= 3 ? colours.pale : colours.gold;
            context.shadowColor = colours.gold;
            context.shadowBlur = level >= 3 ? 14 : 0;
            context.globalAlpha = silver ? 0.9 : level === 1 ? 0.75 : 1;
            context.fill();
        }
    }
    context.shadowBlur = 0;
    context.globalAlpha = 1;
    return top + 12 * rowHeight;
}

function shareFacts(w) {
    var facts = [
        ["Workouts", formatNumber(w.totals.workouts, 0)],
        ["Active days", formatNumber(w.totals.active_days, 0)]
    ];
    if (w.mix && w.mix.top.length) facts.push(["Top activity", w.mix.top[0].name]);
    if (w.totals.distances && w.totals.distances.length) {
        var distance = w.totals.distances[0];
        facts.push(["Distance", formatAmount(distance.amount) + " " + unitLabel(distance.unit)]);
    } else if (w.totals.duration_seconds) {
        facts.push(["Time", formatHours(w.totals.duration_seconds)]);
    }
    return facts;
}

function drawShareImage(w) {
    var display = cssToken("--font-display");
    var body = cssToken("--font-body");
    var colours = {
        top: cssToken("--night-950"), bottom: cssToken("--night-900"), unlit: cssToken("--night-700"),
        gold: cssToken("--gold"), pale: cssToken("--gold-pale"), frost: cssToken("--frost"), dim: cssToken("--frost-dim")
    };
    // A canvas draws with whatever font is loaded at that moment, so load them first.
    var fonts = document.fonts
        ? Promise.all([document.fonts.load("700 300px " + display), document.fonts.load("500 40px " + body), document.fonts.load("600 40px " + body)])
        : Promise.resolve();
    return fonts.catch(function() {}).then(function() {
        var canvas = document.createElement("canvas");
        canvas.width = SHARE_WIDTH;
        canvas.height = SHARE_HEIGHT;
        var context = canvas.getContext("2d");
        var right = SHARE_WIDTH - SHARE_MARGIN;
        var width = right - SHARE_MARGIN;

        var sky = context.createLinearGradient(0, 0, 0, SHARE_HEIGHT);
        sky.addColorStop(0, colours.top);
        sky.addColorStop(1, colours.bottom);
        context.fillStyle = sky;
        context.fillRect(0, 0, SHARE_WIDTH, SHARE_HEIGHT);

        context.textBaseline = "alphabetic";
        context.fillStyle = colours.dim;
        context.font = "600 40px " + body;
        context.fillText(appName(), SHARE_MARGIN, 190);

        context.fillStyle = colours.gold;
        context.font = "700 330px " + display;
        context.fillText(String(w.year), SHARE_MARGIN - 12, 500);

        context.fillStyle = colours.frost;
        context.font = "500 60px " + body;
        context.fillText(w.so_far ? "My year so far" : "My year in review", SHARE_MARGIN, 600);

        var starsBottom = w.calendar ? drawShareStars(context, w, colours, 720) : 720;

        // The numbers and the fact sit at the bottom of the card; a short year leaves the
        // room under the starfield rather than a hole between the numbers and the fact.
        var facts = shareFacts(w);
        var fact = shareFunFact(w);
        context.font = "500 46px " + body;
        var factLines = fact ? canvasLines(context, fact, width) : [];
        var blockHeight = facts.length * 118 + (fact ? 90 + factLines.length * 62 : 0);
        var y = Math.max(starsBottom + 40, SHARE_HEIGHT - 110 - blockHeight);

        facts.forEach(function(row) {
            context.strokeStyle = colours.unlit;
            context.lineWidth = 2;
            context.beginPath();
            context.moveTo(SHARE_MARGIN, y);
            context.lineTo(right, y);
            context.stroke();
            y += 78;
            context.textAlign = "left";
            context.fillStyle = colours.dim;
            context.font = "500 44px " + body;
            context.fillText(row[0], SHARE_MARGIN, y);
            context.textAlign = "right";
            context.fillStyle = colours.frost;
            context.font = "600 48px " + body;
            context.fillText(row[1], right, y);
            y += 40;
        });
        context.textAlign = "left";

        if (fact) {
            context.fillStyle = colours.pale;
            context.font = "500 46px " + body;
            factLines.forEach(function(line, i) {
                context.fillText(line, SHARE_MARGIN, y + 90 + i * 62);
            });
        }

        return new Promise(function(resolve, reject) {
            canvas.toBlob(function(blob) {
                if (blob) resolve(blob); else reject(new Error("The image could not be made."));
            }, "image/png");
        });
    });
}

function shareImageName() {
    return appName().toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "") + "-" + wrappedState.wrapped.year + ".png";
}

// withShareImage draws the card once (it is kept for the next tap) and hands it to use, with
// the buttons disabled meanwhile.
function withShareImage(use) {
    var buttons = document.querySelectorAll('[data-action="shareImage"], [data-action="downloadImage"]');
    buttons.forEach(function(button) { button.disabled = true; });
    var image = wrappedState.image
        ? Promise.resolve(wrappedState.image)
        : drawShareImage(wrappedState.wrapped).then(function(blob) { wrappedState.image = blob; return blob; });
    image.then(use).catch(function(problem) {
        if (problem && problem.name === "AbortError") return; // the share sheet was closed
        error("The image could not be made. Try again.");
    }).then(function() {
        buttons.forEach(function(button) { button.disabled = false; });
    });
}

function shareImage() {
    withShareImage(function(blob) {
        var file = new File([blob], shareImageName(), { type: "image/png" });
        return navigator.share({ files: [file], title: "My " + wrappedState.wrapped.year + " in review" });
    });
}

function downloadImage() {
    withShareImage(function(blob) {
        var url = URL.createObjectURL(blob);
        var link = document.createElement("a");
        link.href = url;
        link.download = shareImageName();
        document.body.appendChild(link);
        link.click();
        link.remove();
        setTimeout(function() { URL.revokeObjectURL(url); }, 10000);
    });
}

function otherYearsHTML(w) {
    var years = (w.available_years || []).filter(function(year) { return year !== w.year; });
    if (!years.length) return "";
    return `
        <p class="wr-text">Look back at another year</p>
        <div class="btn-group">${years.map(function(year) {
            return `<a class="btn btn--ghost btn--sm" href="/wrapped?year=${year}">${year}</a>`;
        }).join("")}</div>`;
}

function slideEmpty(w) {
    var others = otherYearsHTML(w);
    return `
        <p class="wr-year">${w.year}</p>
        <p class="wr-lead">No workouts logged in ${w.year}${w.so_far ? " yet" : ""}.</p>
        <p class="wr-text">${w.so_far ? "Log a workout on the front page and your year in review starts here." : "Your year in review is built from the workouts you log."}</p>
        ${others}
        <div class="btn-group"><a class="btn" href="/">Go to the front page</a></div>`;
}

// buildSlides turns the response into the story. The order is fixed; a slide is only made
// for a section the server sent.
function buildSlides(w) {
    if (w.empty) {
        return [{ key: "empty", html: slideEmpty(w) }];
    }
    var slides = [
        { key: "intro", html: slideIntro(w), fireworks: true },
        { key: "numbers", html: slideNumbers(w) }
    ];
    var optional = [
        ["calendar", slideCalendar, true],
        ["mix", slideMix],
        ["distance", slideDistance],
        ["strength", slideStrength],
        ["records", slideRecords],
        ["effort", slideEffort],
        ["seasons", slideSeasons],
        ["achievements", slideAchievements],
        ["soundtrack", slideSoundtrack]
    ];
    optional.forEach(function(entry) {
        if (w[entry[0]]) {
            slides.push({ key: entry[0], html: entry[1](w), top: entry[2] });
        }
    });
    if (w.fun_facts && w.fun_facts.length) {
        slides.push({ key: "fun_facts", html: slideFunFacts(w) });
    }
    if (w.group) {
        slides.push({ key: "group", html: slideGroup(w) });
    }
    if (summaryEnabled()) {
        slides.push({ key: "summary", html: slideSummary() });
    }
    slides.push({ key: "outro", html: slideOutro(w), fireworks: true });
    return slides;
}

// ── The story ────────────────────────────────────────────────────────────────

function placeStory(slides) {
    wrappedState.slides = slides;
    wrappedState.index = 0;
    document.getElementById("wrapped-progress").innerHTML = slides.map(function() {
        return `<span class="wrapped-progress-segment"></span>`;
    }).join("");
    document.getElementById("wrapped-slides").innerHTML = slides.map(function(slide, i) {
        return `<article class="wrapped-slide${slide.top ? " wrapped-slide--top" : ""}" id="wrapped-slide-${i}" data-slide="${slide.key}" aria-label="Slide ${i + 1} of ${slides.length}" hidden>${slide.html}</article>`;
    }).join("");
    var single = slides.length < 2;
    document.querySelectorAll(".wrapped-step").forEach(function(step) { step.hidden = single; });
    showSlide(0, false);
}

function showSlide(index, back) {
    var slides = wrappedState.slides;
    if (index < 0 || index >= slides.length) return;
    wrappedState.index = index;

    document.querySelectorAll(".wrapped-slide").forEach(function(element, i) {
        var current = i === index;
        element.hidden = !current;
        element.classList.toggle("is-current", current);
        element.classList.toggle("is-back", current && !!back);
    });
    document.querySelectorAll(".wrapped-progress-segment").forEach(function(segment, i) {
        segment.classList.toggle("is-seen", i < index);
        segment.classList.toggle("is-current", i === index);
    });
    document.getElementById("pyro").classList.toggle("is-on", !!slides[index].fireworks);
    // Seen to the end: the front-page banner has done its job for this year on this device.
    if (slides.length > 1 && index === slides.length - 1) {
        rememberWrappedBannerHidden(wrappedState.year);
    }
}

function nextSlide() {
    showSlide(wrappedState.index + 1, false);
}

function previousSlide() {
    showSlide(wrappedState.index - 1, true);
}

// A horizontal swipe moves the story; the tap it ends with is then ignored.
function bindSwipe() {
    var story = document.getElementById("wrapped-story");
    story.addEventListener("pointerdown", function(event) {
        wrappedState.pointer = { x: event.clientX, y: event.clientY };
        wrappedState.swiped = false;
    });
    story.addEventListener("pointerup", function(event) {
        var start = wrappedState.pointer;
        wrappedState.pointer = null;
        if (!start) return;
        var dx = event.clientX - start.x;
        var dy = event.clientY - start.y;
        if (Math.abs(dx) > 50 && Math.abs(dx) > Math.abs(dy) * 1.5) {
            wrappedState.swiped = true;
            if (dx < 0) nextSlide(); else previousSlide();
        }
    });
}

function bindWrappedActions() {
    on_action(document.getElementById("wrapped-story"), {
        nextSlide: function() {
            if (wrappedState.swiped) { wrappedState.swiped = false; return; }
            nextSlide();
        },
        previousSlide: function() {
            if (wrappedState.swiped) { wrappedState.swiped = false; return; }
            previousSlide();
        },
        closeWrapped: function() { window.location.href = "/"; },
        shareImage: shareImage,
        downloadImage: downloadImage
    });
    document.addEventListener("keydown", function(event) {
        if (event.key === "ArrowRight") nextSlide();
        else if (event.key === "ArrowLeft") previousSlide();
        else if (event.key === "Escape") window.location.href = "/";
    });
    bindSwipe();
}

// ── Loading ──────────────────────────────────────────────────────────────────

// wrappedDefaultYear is the year the story is about without ?year=: in January the year
// that just ended, otherwise this one.
function wrappedDefaultYear(now) {
    return now.getMonth() === 0 ? now.getFullYear() - 1 : now.getFullYear();
}

function messageSlide(text, actionsHTML) {
    placeStory([{ key: "message", html: `<p class="wr-lead">${text}</p>${actionsHTML || ""}` }]);
}

function loadWrapped(year) {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState != 4) return;
        clearResponse();
        var result;
        try {
            result = JSON.parse(this.responseText);
        } catch (e) {
            messageSlide("The year in review could not be loaded. Check your connection and reload the page.");
            return;
        }
        if (result.error) {
            messageSlide(escapeHTML(result.error), `<div class="btn-group"><a class="btn" href="/wrapped">Show this year</a></div>`);
            return;
        }
        wrappedState.wrapped = result.wrapped;
        // The "Wrapped is out" push points here: it has been answered.
        closeNotifications("wrapped");
        placeStory(buildSlides(result.wrapped));
        if (summaryEnabled() && !result.wrapped.empty) {
            loadSummary(result.wrapped.year);
        }
    };
    xhttp.open("GET", api_url + "auth/wrapped?year=" + encodeURIComponent(year));
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
}

function load_page(result) {
    if (result === false) {
        clearResponse();
        messageSlide("Log in to see your year in review.", `<div class="btn-group"><a class="btn" href="/login">Log in</a></div>`);
        return;
    }
    var login = JSON.parse(result);
    user_id = login.data.id;
    showLoggedInMenu();

    var parameters = get_url_parameters(window.location.search);
    var year = parameters && parameters.year ? parseInt(parameters.year, 10) : wrappedDefaultYear(new Date());
    wrappedState.year = year;
    loadWrapped(year);
}

document.addEventListener("DOMContentLoaded", function() {
    bindWrappedActions();
    info("Loading your year...");
    showLoggedOutMenu();
    jwt = get_cookie("treningheten");
    get_login(jwt);
});
