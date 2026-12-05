var api_url = window.location.origin + "/api/";
var OAUTH_CLIENT_ID = "treningheten-web";

// Store the access token. It keeps the legacy cookie name so all existing Authorization
// headers keep working, and lives as long as the JWT (expires_in, seconds). The refresh
// token is never visible to script: the server keeps it in an HttpOnly cookie.
function store_tokens(access_token, expires_in) {
    if(access_token) {
        set_session_hint(true);
        set_cookie("treningheten", access_token, (expires_in || 3600) / 86400);
        jwt = access_token;
    }
}

// Clear the access token (failed refresh / login page). The HttpOnly refresh cookie can
// only be cleared by the server: logout() revokes it, a failed refresh clears it.
function clear_tokens() {
    set_session_hint(false);
    set_cookie("treningheten", "", -1);
    jwt = "";
}

// The HttpOnly refresh cookie is invisible to script, so a localStorage flag records that
// a session probably exists. The silent refresh only runs when it is set, which keeps
// logged-out page loads off the rate-limited token endpoint. It is not a credential.
var SESSION_HINT_KEY = "treningheten_session";
function set_session_hint(present) {
    try {
        if(present) {
            localStorage.setItem(SESSION_HINT_KEY, "1");
        } else {
            localStorage.removeItem(SESSION_HINT_KEY);
        }
    } catch(e) {}
}
function has_session_hint() {
    try {
        return localStorage.getItem(SESSION_HINT_KEY) === "1";
    } catch(e) {
        return false;
    }
}

// The refresh token used to be a JS-readable cookie; it is ignored by the server now,
// so delete any leftover.
if(get_cookie("treningheten_refresh")) {
    set_cookie("treningheten_refresh", "", -1);
}

// Exchange the refresh token (sent by the browser as an HttpOnly cookie) for a new
// access token. Calls back with the new access token on success, or "" on failure.
function refresh_access_token(callback) {
    var body = "grant_type=refresh_token"
        + "&client_id=" + encodeURIComponent(OAUTH_CLIENT_ID);

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if(this.readyState == 4) {
            try {
                var result = JSON.parse(this.responseText);
                if(this.status >= 200 && this.status < 300 && result.access_token) {
                    store_tokens(result.access_token, result.expires_in);
                    callback(result.access_token);
                    return;
                }
            } catch(e) {
                console.log("Failed to parse refresh response. Error: " + e);
            }
            clear_tokens();
            callback("");
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "oauth/token");
    xhttp.setRequestHeader("Content-Type", "application/x-www-form-urlencoded");
    xhttp.send(body);
}

// Load service worker
if('serviceWorker' in navigator) {
    navigator.serviceWorker.register('service-worker.js')
    .then((reg) => {
        // registration worked
        console.log('Registration succeeded. Scope is ' + reg.scope);
    }
)};

// closeNotifications closes this device's open push notifications of one category once the
// user has reached what they point at (e.g. "achievement" on /achievements). Pass
// additionalData to close only those about one item (a debt's id for "debt"). Works in the
// installed PWA as well as the browser; does nothing where notifications aren't listable.
// Notifications shown before the service worker stored their category can't be matched.
function closeNotifications(category, additionalData) {
    if(!('serviceWorker' in navigator)) return;
    navigator.serviceWorker.getRegistration().then(function(registration) {
        if(!registration || !registration.getNotifications) return;
        return registration.getNotifications().then(function(notifications) {
            notifications.forEach(function(notification) {
                var data = notification.data || {};
                if(data.category !== category) return;
                if(additionalData != null && String(data.additionalData) !== String(additionalData)) return;
                notification.close();
            });
        });
    }).catch(function(e) {
        console.log("Could not close notifications. Error: " + e);
    });
}

// Prefix of the keys that remember a hidden year-in-review banner, one per year, so next
// year's banner shows again. Per device, like the other front-page notices. Set by the
// banner's Hide button (frontpage.js) and by reaching Wrapped's last slide (wrapped.js).
const WRAPPED_BANNER_HIDDEN_KEY = 'trh_wrapped_banner_hidden_';

// rememberWrappedBannerHidden keeps the year-in-review banner hidden for that year on this device.
function rememberWrappedBannerHidden(year) {
    try {
        localStorage.setItem(WRAPPED_BANNER_HIDDEN_KEY + year, '1');
    } catch (e) {
        // localStorage unavailable; the banner returns next visit.
    }
}

window.addEventListener('offline', () => {
    window.location.href = '/offline';
});

// Leaderboard week icons, checked in the same order the server judges a week
// (models/week_result.go, nextSeasonStreak): sick leave first, then the goal (met by
// workouts, or made up with saved workouts), then a mid-week join. Shared by the front page
// and /seasons so the boards can't disagree. Each icon carries a title saying what it means.

// statusIcon wraps a leaderboard emoji in a span whose title explains it.
function statusIcon(emoji, title) {
    return `<span class="status-icon" title="${title}" aria-label="${title}">${emoji}</span>`;
}

// weekGoalMet mirrors UserWeekResults.GoalMet: the workouts reached the goal, or saved
// workouts made up the rest (the server only spends them when they cover all of it).
function weekGoalMet(result) {
    return result.week_completion >= 1 || result.carry_used > 0;
}

// weekStatusIcon marks how a week went for one member.
function weekStatusIcon(result) {
    if(result.sick_leave) return statusIcon("🤢", "Sick leave");
    if(result.week_completion >= 1) return statusIcon("✅", "Goal met");
    if(result.carry_used > 0) return statusIcon("💾", "Goal met with " + countLabel(result.carry_used, "saved workout", "saved workouts"));
    if(!result.full_week_participation) return statusIcon("🕙", "Joined during the week");
    return statusIcon("❌", "Goal missed");
}

// streakStatusIcon marks the streak a member carries in the current week.
function streakStatusIcon(result) {
    if(result.sick_leave) return statusIcon("🤢", "Sick leave, streak kept");
    if(!result.full_week_participation && !weekGoalMet(result)) return statusIcon("🕙", "Joined during the week");
    if(result.current_streak > 0) return statusIcon("🔥", "On a streak");
    return statusIcon("💀", "No streak yet");
}

// countLabel writes a count with the right form of its noun: "1 saved workout", "2 saved workouts".
function countLabel(count, singular, plural) {
    return count + " " + (count == 1 ? singular : plural);
}

// savedWorkoutsRule is a season's saved-workouts rule as one plain sentence, or "" when the
// season doesn't save workouts. Worded like savedWorkoutsRule in controllers/carryover.go.
function savedWorkoutsRule(max, weeks) {
    if(!(max > 0) || !(weeks > 0)) {
        return "";
    }
    var lasts = countLabel(weeks, "week", "weeks");
    if(max == 1) {
        return "1 extra workout can be saved, for " + lasts + ".";
    }
    return "Up to " + max + " extra workouts can be saved, each for " + lasts + ".";
}

// calendarDate reads the calendar day out of an API timestamp ("2026-11-08T00:00:00+01:00")
// as a local date, so a day stamped at the server's midnight doesn't slide to the day
// before in a browser further west.
function calendarDate(timestamp) {
    var parts = String(timestamp).substring(0, 10).split("-");
    return new Date(Number(parts[0]), Number(parts[1]) - 1, Number(parts[2]));
}

// shortDateString formats a date as "Sun 9 Nov", for saved workouts' use-by days.
function shortDateString(dateTime) {
    var weekDays = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
    var months = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
    return weekDays[dateTime.getDay()] + " " + dateTime.getDate() + " " + months[dateTime.getMonth()];
}

// profileImageURL returns the URL of a user's profile image for direct use in an <img src>.
// The image endpoint accepts the session cookie, so no Authorization header is needed and
// the browser caches/dedupes these automatically. Pass thumbnail=true for the small size.
function profileImageURL(userID, thumbnail) {
    var url = api_url + "auth/users/" + userID + "/image";
    if (thumbnail) {
        url += "?thumbnail=true";
    }
    return url;
}

// achievementImageURL is the achievement equivalent of profileImageURL.
function achievementImageURL(achievementID, thumbnail) {
    var url = api_url + "auth/achievements/" + achievementID + "/image";
    if (thumbnail) {
        url += "?thumbnail=true";
    }
    return url;
}

// Image fallbacks without inline onerror handlers (strict CSP). An <img> opts in with
// data-fallback; error events don't bubble, so one capturing listener sees them all:
//   data-fallback="placeholder": swap in the local placeholder once (profile/achievement
//     images whose request fails, e.g. on an expired session).
//   data-fallback="hide": hide the image (an action logo with no SVG).
//   data-fallback="glyph": replace the image with the text in data-glyph.
document.addEventListener('error', function(event) {
    var image = event.target;
    if (!(image instanceof HTMLImageElement) || !image.dataset.fallback) {
        return;
    }
    var fallback = image.dataset.fallback;
    delete image.dataset.fallback;
    if (fallback === 'placeholder') {
        image.src = '/assets/images/barbell.gif';
    } else if (fallback === 'hide') {
        image.hidden = true;
    } else if (fallback === 'glyph') {
        image.replaceWith(document.createTextNode(image.dataset.glyph || ''));
    }
}, true);

// Dynamic styles without style attributes (strict CSP blocks those, not the CSSOM). JS-built
// markup carries one of these data attributes, applied as soon as the markup is inserted:
//   data-width="42": width as a percentage (progress, split and zone bars).
//   data-bg-color="#4363d8": background colour (wheel swatches).
//   data-bg-image="https://...": background image URL (soundtrack cover art).
//   data-cat-color="#e6194b": the --cat-color custom property (achievement category ring).
var DATA_STYLES = {
    width: function(style, value) { style.width = parseFloat(value) + '%'; },
    bgColor: function(style, value) { style.backgroundColor = value; },
    bgImage: function(style, value) { style.backgroundImage = 'url("' + value.replace(/["\\\n]/g, '\\$&') + '")'; },
    catColor: function(style, value) { style.setProperty('--cat-color', value); }
};
var DATA_STYLES_SELECTOR = '[data-width], [data-bg-color], [data-bg-image], [data-cat-color]';

function applyDataStyles(element) {
    for (var key in DATA_STYLES) {
        if (element.dataset[key] !== undefined) {
            DATA_STYLES[key](element.style, element.dataset[key]);
        }
    }
}

new MutationObserver(function(mutations) {
    mutations.forEach(function(mutation) {
        mutation.addedNodes.forEach(function(node) {
            if (node.nodeType !== Node.ELEMENT_NODE) {
                return;
            }
            if (node.matches(DATA_STYLES_SELECTOR)) {
                applyDataStyles(node);
            }
            node.querySelectorAll(DATA_STYLES_SELECTOR).forEach(applyDataStyles);
        });
    });
}).observe(document.documentElement, { childList: true, subtree: true });

// Make XHTTP requests
function makeRequest (method, url, data) {
    return new Promise(function (resolve, reject) {
    var xhr = new XMLHttpRequest();
    xhr.open(method, url);
    xhr.onload = function () {
      if (this.status >= 200 && this.status < 300) {
        resolve(xhr.response);
      } else {
        reject({
          status: this.status,
          statusText: xhr.statusText
        });
      }
    };
    xhr.onerror = function () {
      reject({
        status: this.status,
        statusText: xhr.statusText
      });
    };
    if(method=="POST" && data){
        xhr.send(data);
    }else{
        xhr.send();
    }
    });
}

// Set new browser cookie
function set_cookie(cname, cvalue, exdays) {
    var d = new Date();
    d.setTime(d.getTime() + (exdays*24*60*60*1000));
    var expires = "expires="+ d.toUTCString();
    // Secure only over HTTPS: browsers drop Secure cookies on plain-HTTP installs
    var secure = window.location.protocol === "https:" ? "; secure" : "";
    document.cookie = cname + "=" + cvalue + "; " + expires + "; path=/; samesite=strict" + secure + ";";
}

// Get cookie from browser
function get_cookie(cname) {
    var name = cname + "=";
    var decodedCookie = decodeURIComponent(document.cookie);
    var ca = decodedCookie.split(';');
    for(var i = 0; i <ca.length; i++) {
        var c = ca[i];
        while (c.charAt(0) == ' '){
            c = c.substring(1);
        }

        if (c.indexOf(name) == 0) {
            return c.substring(name.length, c.length);
        }
    }
    return "";
}

// Validate login token and get login details
function get_login(cookie, triedRefresh) {

    if(jwt == "") {
        // No access token: try to silently refresh before giving up.
        if(!triedRefresh && has_session_hint()) {
            refresh_access_token(function(newToken) {
                if(newToken) {
                    get_login(newToken, true);
                } else {
                    load_page(false);
                }
            });
            return;
        }
        load_page(false);
        return
    }

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {

        if (this.readyState == 4) {

            if (this.status === 0) {
                // status 0 = network failure, no response received
                if(!navigator.onLine && window.location.pathname != "/offline") {
                    window.location.href = '/offline';
                    return;
                } else if ( window.location.pathname == "/offline") {
                    load_page(false);
                    return;
                }
            }

            // Try to parse API response
            var result;
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log("Failed to parse JSON. Error: " + e);
                error("Could not reach API.");
                load_page(false);
            }
            
            // A pending flow (docs/takeover.md) holds the user on its page: verify answers
            // 403, the others a valid session that names the flow. The flow's own page loads.
            if(result.pending_flow) {
                if(goToPendingFlow(result.pending_flow)) {
                    return;
                }
                load_page(this.responseText);
                return;
            } else if(result.error) {
                // Access token rejected: attempt a single silent refresh before
                // bouncing the user to the login page.
                if(!triedRefresh && has_session_hint()) {
                    refresh_access_token(function(newToken) {
                        if(newToken) {
                            get_login(newToken, true);
                        } else {
                            clear_tokens();
                            if(window.location.pathname !== "/login") {
                                logInPageRedirect(result.error);
                            } else {
                                load_page(false);
                            }
                        }
                    });
                    return;
                }

                error(result.error)
                clear_tokens();
                if(window.location.pathname !== "/login") {
                    console.log("login page redirect")
                    logInPageRedirect(result.error);
                    return;
                } else {
                    console.log("loading page")
                    load_page(false);
                }
            } else {
                // Load page
                load_page(this.responseText)
            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/tokens/validate");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", cookie);
    xhttp.send();
    return;
}

// Called when login session was rejected, showing no content and an error
function invalid_session() {
    showLoggedOutMenu();
    document.getElementById('content').innerHTML = `
    <div class="" id="front-page">
        <div class="module">
            <div class="text-body u-text-center" id="front-page-text">
                Log in to use the platform.
            </div>
            <div id="log-in-button" class="login-cta login-cta--flex">
                <button class="btn" id="update-button" type="submit" href="#" data-action="openURL" data-href="/login">Log in</button>
            </div>
        </div>
    </div>
    `;
    document.getElementById('card-header').innerHTML = 'Log in...';
    error('No access.');
}

// Call given URL, get image from API, call place_image() which is a local function, not here
function get_image(url, cookie, info, iteration) {

    if(iteration > 5) {
        return;
    }
    if (iteration != null) {
        iteration++;
    }

    var json_jwt = JSON.stringify({});
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4 && this.status == 200) {
            var result;
            if(result = JSON.parse(this.responseText)) { 
                place_image(result.image, info);
            } else {
                place_image(false);
            }
        } else if(this.readyState == 4 && this.status == 404) {
            console.log('Image returned 404. Info: ' . info);

            setTimeout(() => {
                get_image(url, cookie, info, iteration);
            }, 5000);

        } else if(this.readyState == 4 && this.status !== 200 && this.status !== 404) {
            place_image(false);
        }
    };
    xhttp.withCredentials = false;
    xhttp.open("post", url);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", "Bearer " + cookie);
    xhttp.send(json_jwt);
    return;
}

/// receives file and returns Base64 string of file
function get_base64(file, onLoadCallback) {
    return new Promise(function(resolve, reject) {
        var reader = new FileReader();
        reader.onload = function() { resolve(reader.result); };
        reader.onerror = reject;
        reader.readAsDataURL(file);
    });
}

// Show options that can be access when logged in
function showLoggedInMenu() {
    document.getElementById('login').classList.add('disabled');
    document.getElementById('login').classList.remove('enabled');

    document.getElementById('logout').classList.add('enabled');
    document.getElementById('logout').classList.remove('disabled');

    document.getElementById('news').classList.add('enabled');
    document.getElementById('news').classList.remove('disabled');

    document.getElementById('seasons').classList.add('enabled');
    document.getElementById('seasons').classList.remove('disabled');

    document.getElementById('exercises-tab').classList.add('enabled');
    document.getElementById('exercises-tab').classList.remove('disabled');

    document.getElementById('statistics-tab').classList.add('enabled');
    document.getElementById('statistics-tab').classList.remove('disabled');

    document.getElementById('achievements-tab').classList.add('enabled');
    document.getElementById('achievements-tab').classList.remove('disabled');

    document.getElementById('account').classList.add('enabled');
    document.getElementById('account').classList.remove('disabled');

    document.getElementById('register').classList.add('disabled');
    document.getElementById('register').classList.remove('enabled');

    markActiveNavItem();
}

// Remove options not accessable when not logged in
function showLoggedOutMenu() {
    document.getElementById('login').classList.add('enabled');
    document.getElementById('login').classList.remove('disabled');

    document.getElementById('logout').classList.add('disabled');
    document.getElementById('logout').classList.remove('enabled');

    document.getElementById('news').classList.add('disabled');
    document.getElementById('news').classList.remove('enabled');

    document.getElementById('seasons').classList.add('disabled');
    document.getElementById('seasons').classList.remove('enabled');

    document.getElementById('exercises-tab').classList.add('disabled');
    document.getElementById('exercises-tab').classList.remove('enabled');

    document.getElementById('statistics-tab').classList.add('disabled');
    document.getElementById('statistics-tab').classList.remove('enabled');

    document.getElementById('achievements-tab').classList.add('disabled');
    document.getElementById('achievements-tab').classList.remove('enabled');

    document.getElementById('account').classList.add('disabled');
    document.getElementById('account').classList.remove('enabled');

    document.getElementById('register').classList.add('enabled');
    document.getElementById('register').classList.remove('disabled');

    markActiveNavItem();
}

function showAdminMenu(admin) {
    if(admin) {
        document.getElementById('admin').classList.add('enabled');
        document.getElementById('admin').classList.remove('disabled');
    } else {
        document.getElementById('admin').classList.add('disabled');
        document.getElementById('admin').classList.remove('enabled');
    }
}

// Open/close the mobile nav dropdown, keeping the toggle's aria-expanded in sync.
function toggle_navbar() {
    var navbar = document.getElementById("navbar");
    var open = navbar.classList.toggle("nav-open");
    var toggle = document.getElementById("nav-toggle");
    if (toggle) {
        toggle.setAttribute("aria-expanded", open ? "true" : "false");
    }
}

// Mark the nav link for the current page with the accent "you are here" state.
function markActiveNavItem() {
    var items = document.getElementsByClassName('nav-item');
    for (var i = 0; i < items.length; i++) {
        var href = items[i].getAttribute('href');
        if (!href || href.charAt(0) === '#') {
            continue;
        }
        var path = new URL(href, window.location.origin).pathname;
        if (path === window.location.pathname) {
            items[i].classList.add('nav-item-active');
        } else {
            items[i].classList.remove('nav-item-active');
        }
    }
}

// The <nav> element; clicks inside it never close the mobile dropdown. Set on DOMContentLoaded.
var ignoreNav = null;

// Bind the shared nav handlers (every page has the same nav markup), so the templates need
// no inline onclick attributes: the burger button toggles the dropdown, "Log out" logs out.
document.addEventListener('DOMContentLoaded', function() {
    ignoreNav = document.getElementById('nav');

    var navToggle = document.getElementById('nav-toggle');
    if (navToggle) {
        navToggle.addEventListener('click', toggle_navbar);
    }

    var logoutLink = document.getElementById('logout');
    if (logoutLink) {
        logoutLink.addEventListener('click', function(event) {
            event.preventDefault();
            logout();
        });
    }
});

// on_action wires event delegation for markup without inline handlers: one listener on a
// stable container dispatches on the closest [data-action] element to handlers[action].
// A handler is called as handler(element, event); read its arguments from element.dataset.
//   container: element or element id; handlers: { actionName: function(element, event) {} }
//   eventName: defaults to 'click'.
// getServerSettings calls back with the instance's feature switches (GET auth/settings,
// docs/server-settings.md), fetched once per page. On any failure it calls back with every
// feature off, so a switched-off feature never shows by mistake.
var serverSettingsWaiters = null;
var serverSettingsResult = null;
function getServerSettings(callback) {
    if (serverSettingsResult) {
        callback(serverSettingsResult);
        return;
    }
    if (serverSettingsWaiters) {
        serverSettingsWaiters.push(callback);
        return;
    }
    serverSettingsWaiters = [callback];
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState != 4) {
            return;
        }
        var settings = { wrapped_enabled: false };
        try {
            var result = JSON.parse(this.responseText);
            if (!result.error && result.settings) {
                settings = result.settings;
            }
        } catch (e) {
            // Unreachable API: keep everything off.
        }
        serverSettingsResult = settings;
        var waiters = serverSettingsWaiters;
        serverSettingsWaiters = null;
        waiters.forEach(function(waiter) { waiter(settings); });
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/settings");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
}

function on_action(container, handlers, eventName) {
    var root = (typeof container === 'string') ? document.getElementById(container) : container;
    if (!root) {
        return;
    }
    root.addEventListener(eventName || 'click', function(event) {
        var element = event.target.closest('[data-action]');
        if (!element || !root.contains(element)) {
            return;
        }
        var handler = handlers[element.dataset.action];
        if (typeof handler === 'function') {
            handler(element, event);
        }
    });
}

// Navigation actions shared by every page's JS-built markup, in place of inline onclick
// navigation: data-action="openURL" (same tab), "replaceURL" (replaces the history entry) or
// "openTab" (new tab, without an opener), each with the target in data-href. Pages must not
// reuse these names.
document.addEventListener('DOMContentLoaded', function() {
    // Chart.js would inject its own style element, which the strict CSP blocks; pages that
    // load Chart.js link its Chart.min.css instead.
    if (window.Chart && Chart.platform) {
        Chart.platform.disableCSSInjection = true;
    }
    on_action(document.body, {
        openURL: function(element) { window.location.href = element.dataset.href; },
        replaceURL: function(element) { window.location.replace(element.dataset.href); },
        openTab: function(element) { window.open(element.dataset.href, '_blank', 'noopener'); }
    });
});

// Close the open mobile dropdown when clicking outside the nav (modal backdrop
// dismissal is handled by TRModal).
document.addEventListener('click', function(event) {
    var isClickInsideElement = ignoreNav && ignoreNav.contains(event.target);
    if (!isClickInsideElement) {
        var nav_classlist = document.getElementById('navbar').classList;
        if (nav_classlist.contains('nav-open')) {
            toggle_navbar();
        }
    }
});

// Function for checking file extension of file
function return_file_extension(filename) {
    return (/[.]/.exec(filename)) ? /[^.]+$/.exec(filename) : undefined;
}

// Removes notification from response bar
function clearResponse(){
    document.getElementById("response").innerHTML = '';
}

// Displays a blue notification
function info(message) {
    document.getElementById("response").innerHTML = "<div class='alert alert-info'>" + message + "</div>";
    window.scrollTo(0, 0);
}

// Displays a green notification
function success(message) {
    document.getElementById("response").innerHTML = "<div class='alert alert-success'>" + message + "</div>";
    window.scrollTo(0, 0);
}

// Displays a red notification
function error(message) {
    document.getElementById("response").innerHTML = "<div class='alert alert-danger'>" + message + "</div>";
    window.scrollTo(0, 0);
}

// When log out button is pressed, remove cookie and redirect to home page
function logout() {
    // Revoke the HttpOnly refresh cookie server-side; script cannot clear it.
    var done = function() {
        clear_tokens();
        window.location.href = '/';
    };
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if(this.readyState == 4) {
            done();
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "oauth/revoke");
    xhttp.setRequestHeader("Content-Type", "application/x-www-form-urlencoded");
    xhttp.send("client_id=" + encodeURIComponent(OAUTH_CLIENT_ID));
}

// Return GET parameters in a given URL
function get_url_parameters(url) {
    
    const parameters = {}
    try {
        let paramString = url.split('?')[1];
        let params_arr = paramString.split('&');
        for(let i = 0; i < params_arr.length; i++) {
            let pair = params_arr[i].split('=');
            parameters[pair[0]] = pair[1];
        }
    }
    catch {
        return false
    }

    return parameters;
}

function trigger_fireworks(number) {
    if(number > 0) {
        document.getElementById('pyro').style.display = 'block';
        setTimeout(function () {
            trigger_fireworks(number-1);
        }, 5000);
    } else {
        document.getElementById('pyro').style.display = 'none';
    }
}

function error_splash_image() {
    try {
        var html = `
            <div class="module">
                <img src="/assets/images/barbell.gif">
            </div>
        `;

        document.getElementById("content").innerHTML = html;
    } catch(e) {
        console.log("Failed to add splash error. Error: " + e)
    }
}

function padNumber(num, size) {
    var s = "000000000" + num;
    return s.substr(s.length-size);
}

function gcdOfArray(input) {
    if (toString.call(input) !== "[object Array]")  
        return  false;  
    var len, a, b;
    len = input.length;
    if ( !len ) {
        return null;
    }
    a = input[ 0 ];
    for ( var i = 1; i < len; i++ ) {
        b = input[ i ];
        a = gcdOfTwoNumbers( a, b );
    }
    return a;
}

function gcdOfTwoNumbers(x, y) {
    if ((typeof x !== 'number') || (typeof y !== 'number')) 
      return false;
    x = Math.abs(x);
    y = Math.abs(y);
    while(y) {
      var t = y;
      y = x % y;
      x = t;
    }
    return x;
}

// joinNames lists names as prose: "A", "A and B", "A, B and C". It doesn't escape them.
function joinNames(names) {
    if (names.length <= 1) return names.join("");
    return names.slice(0, -1).join(", ") + " and " + names[names.length - 1];
}

function GetDateString(dateTime, giveWeekday) {

    try {

        var weekDayArray = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"]
        var monthArray = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"]
        var weekDay = "";
        var month = "";
        var day = "";
        var year = "";

        var weekDayInt = dateTime.getDay();
        var monthInt = dateTime.getMonth();
        var dayInt = dateTime.getDate();
        var yearInt = dateTime.getYear();

        weekDay = weekDayArray[weekDayInt]
        month = monthArray[monthInt]
        day = padNumber(dayInt, 2)

        if(yearInt >= 100) {
            year = yearInt + 1900
        } else {
            year = 1900 + yearInt
        }

        if(giveWeekday) {
            return weekDay + ", " + day + ". " + month + ", " + year;
        } else {
            return day + ". " + month + ", " + year;
        }

    } catch(e) {
        console.log("Failed to generate string for date time. Error: " + e)
        return "Error"
    }

}

function GetDayOfTheWeek(dateTime) {

    try {

        var weekDayArray = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"]
        var weekDayInt = dateTime.getDay();
        weekDay = weekDayArray[weekDayInt]

        return weekDay

    } catch(e) {
        console.log("Failed to generate string for date time. Error: " + e)
        return "Error"
    }

}

function GetShortDate(dateTime) {

    try {

        var month = "";
        var day = "";
        var year = "";

        var monthInt = dateTime.getMonth()+1;
        var dayInt = dateTime.getDate();
        var yearInt = dateTime.getYear();

        day = padNumber(dayInt, 2)
        month = padNumber(monthInt, 2)

        if(yearInt >= 100) {
            year = yearInt + 1900
        } else {
            year = 1900 + yearInt
        }

        return year + "-" + month + "-" + day;


    } catch(e) {
        console.log("Failed to generate string for date time. Error: " + e)
        return "Error"
    }

}

/**
 * Returns the week number for this date.  dowOffset is the day of week the week
 * "starts" on for your locale - it can be from 0 to 6. If dowOffset is 1 (Monday),
 * the week returned is the ISO 8601 week number.
 * @param int dowOffset
 * @return int
 */
Date.prototype.getWeek = function (dowOffset) {
    /*getWeek() was developed by Nick Baicoianu at MeanFreePath: http://www.meanfreepath.com */
    
    dowOffset = typeof(dowOffset) == 'number' ? dowOffset : 0; //default dowOffset to zero
    var newYear = new Date(this.getFullYear(),0,1);
    var day = newYear.getDay() - dowOffset; //the day of week the year begins on
    day = (day >= 0 ? day : day + 7);
    var daynum = Math.floor((this.getTime() - newYear.getTime() - 
    (this.getTimezoneOffset()-newYear.getTimezoneOffset())*60000)/86400000) + 1;
    var weeknum;
    //if the year starts before the middle of a week
    if(day < 4) {
        weeknum = Math.floor((daynum+day-1)/7) + 1;
        if(weeknum > 52) {
            nYear = new Date(this.getFullYear() + 1,0,1);
            nday = nYear.getDay() - dowOffset;
            nday = nday >= 0 ? nday : nday + 7;
            /*if the next year starts before the middle of
                the week, it is week #1 of that year*/
            weeknum = nday < 4 ? 1 : 53;
        }
    }
    else {
        weeknum = Math.floor((daynum+day-1)/7);
    }
    return weeknum;
};

Date.prototype.addDays = function(days) {
    var date = new Date(this.valueOf());
    date.setDate(date.getDate() + days);
    return date;
}

// Activity tag vocabulary (mirrors models/tag.go). Strava owns Race, Long Run, Workout,
// Commute (commute + workout_type) and Virtual, Trail, Gravel, MTB (the sport-type variants);
// it adds Treadmill and Indoor Trainer (trainer on foot / on a bike) without ever removing
// them; the rest are user-only because Strava's public API does not expose them.
var ACTIVITY_TAGS = [
    { slug: "race", label: "Race" },
    { slug: "long-run", label: "Long Run" },
    { slug: "workout", label: "Workout" },
    { slug: "commute", label: "Commute" },
    { slug: "treadmill", label: "Treadmill" },
    { slug: "indoor-trainer", label: "Indoor Trainer" },
    { slug: "virtual", label: "Virtual" },
    { slug: "trail", label: "Trail" },
    { slug: "gravel", label: "Gravel" },
    { slug: "mtb", label: "MTB" },
    { slug: "for-a-cause", label: "For a Cause" },
    { slug: "recovery", label: "Recovery" },
    { slug: "with-pet", label: "With Pet" },
    { slug: "with-kid", label: "With Kid" },
];

function tagLabel(slug) {
    const tag = ACTIVITY_TAGS.find(t => t.slug === slug);
    return tag ? tag.label : slug;
}

// escapeHTML makes a value safe to interpolate into markup, attributes included (keep them
// double-quoted). Every user-supplied value goes through it: the server stores input as typed.
// Some pages still define an identical local copy.
function escapeHTML(value) {
    return String(value == null ? "" : value)
        .replace(/&/g, "&amp;")
        .replace(/</g, "&lt;")
        .replace(/>/g, "&gt;")
        .replace(/"/g, "&quot;")
        .replace(/'/g, "&#39;");
}

function HTMLDecode(text) {
    var txt = document.createElement("textarea");
    txt.innerHTML = text;
    return txt.value
}

function HTMLAddNewLines(text) {
    return text.replace('\n', "<br>")
}

function IncreaseNumberInput(input_id, min, max) {
    var input_element = document.getElementById(input_id)
    var old_number = Number(input_element.innerHTML)
    var new_number = old_number + 1
    if(new_number <= max && new_number >= min) {
        input_element.innerHTML = new_number
    }
}

function DecreaseNumberInput(input_id, min, max) {
    var input_element = document.getElementById(input_id)
    var old_number = Number(input_element.innerHTML)
    var new_number = old_number - 1
    if(new_number <= max && new_number >= min) {
        input_element.innerHTML = new_number
    }
}

function getDebtOverview() {

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                error("Could not reach API.");
                return;
            }
            
            if(result.error) {

                error(result.error);

            } else {

                // An unspun wheel (debt_lost) never reaches here: it is a takeover, and
                // get_login has already sent the user to /wheel (docs/takeover.md).
                if(result.overview.debt_unviewed.length > 0 || result.overview.debt_won.length > 0 || result.overview.debt_unpaid.length > 0) {

                    placeDebtOverview(result.overview);

                } else {

                    document.getElementById("debt-module").style.display = "none";

                }

            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/debts");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;

}

function setPrizeReceived(debt_id) {

    if(!confirm("Are you sure?")) {
        return;
    }

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                error("Could not reach API.");
                return;
            }
            
            if(result.error) {

                error(result.error);

            } else {

                getDebtOverview();

            }

        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/debts/" + debt_id + "/received");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
}

function weeksBetween(dt2, dt1) {

    var startYear = dt2.getFullYear()
    var startWeek = dt2.getWeek(1)
    const endYear = dt1.getFullYear()
    const endWeek = dt1.getWeek(1)

    let weeksBetween = 1;

    while(startYear < endYear || startWeek < endWeek) {
        dt2 = dt2.addDays(7);

        startYear = dt2.getFullYear()
        startWeek = dt2.getWeek(1)

        weeksBetween += 1;
    }

    return weeksBetween;
}

function secondsToDurationString(originalSeconds) {
    var hourString = '';
    var minutes = originalSeconds
    var hours = Math.floor(originalSeconds / 3600)
    if(hours != 0) {
        hourString = padNumber(hours, 2) + ":"
        minutes = originalSeconds % 3600
    }

    var minutesString = padNumber(Math.floor(minutes / 60), 2)
    var secondsString = padNumber((originalSeconds % 60), 2)
    var time = hourString + minutesString + ':' + secondsString

    return time
}

function parseDurationStringToSeconds(duration) {
    timeFinal = null
    try {
        if(duration.includes(':')) {
            timeArray = duration.split(':')
            
            if(timeArray.length == 2) {
                var minutes = parseFloat(timeArray[0])
                var seconds = parseFloat(timeArray[1])
                timeFinal = (minutes * 60) + seconds
            } else if (timeArray.length == 3){
                var hours = parseFloat(timeArray[0])
                var minutes = parseFloat(timeArray[1])
                var seconds = parseFloat(timeArray[2])
                timeFinal = (hours * 3600) + (minutes * 60) + seconds
            }

        } else if(duration != ''){
            timeFinal = parseFloat(duration)
        }
    } catch (e) {
        console.log("Failed to parse time. Error: " + e)
    }
    return timeFinal
}

function showSelectDropdown(operationID, toggle) {
    document.getElementById("operation-action-text-list-" + operationID).hidden = !toggle;
    filterFunction(operationID);
}

function filterFunction(operationID) {
    var input, filter, ul, li, a, i;
    input = document.getElementById("operation-action-text-" + operationID);
    filter = input.value.toUpperCase();
    div = document.getElementById("operation-action-text-list-" + operationID);
    a = div.getElementsByTagName("a");

    for (i = 0; i < a.length; i++) {
        txtValue = a[i].textContent || a[i].innerText;
        if (txtValue.toUpperCase().indexOf(filter) > -1) {
            a[i].style.display = "";
        } else {
            a[i].style.display = "none";
        }
    }
    markActionInvalid(operationID, false);
}

function logInPageRedirect(errorMessage) {
    if(window.location.pathname !== "/login") {
        url = '/login'
        if(errorMessage) {
            url += '?error=' + encodeURI(errorMessage)
        }

        window.location = url;
        return true
    }
    return false
}

// The front page's "turn on notifications" prompt stays away once this is set (per device,
// like push itself). The prompt sets it on Not now; onboarding's notifications step sets it
// once the user has answered there.
var PUSH_PROMPT_DISMISSED_KEY = 'trh_push_prompt_dismissed';

// The pages of each takeover flow (docs/takeover.md), the flow's own page first. While a
// flow is pending the API only answers the routes those pages need, so every other page
// sends the user to the first one. Onboarding also allows /oauth, where Strava sends the
// user back after they connect from the onboarding page.
var FLOW_PAGES = {
    verify: ["/verify"],
    onboarding: ["/onboarding", "/oauth"],
    debt: ["/wheel"]
};

// goToPendingFlow sends the user to the page of a pending flow, unless they are on one of
// its pages. Returns true when it navigated away.
function goToPendingFlow(flow) {
    var pages = FLOW_PAGES[flow];
    if(!pages || pages.indexOf(window.location.pathname) !== -1) {
        return false;
    }
    window.location = pages[0];
    return true;
}

// A flow can start while a page is open (the Monday debt, say): any API call answered with
// 403 + pending_flow sends the user to that flow's page, whichever page made the call.
(function watchPendingFlows() {
    var send = XMLHttpRequest.prototype.send;
    XMLHttpRequest.prototype.send = function() {
        this.addEventListener('load', function() {
            if(this.status !== 403) {
                return;
            }
            try {
                var result = JSON.parse(this.responseText);
                if(result && result.pending_flow) {
                    goToPendingFlow(result.pending_flow);
                }
            } catch(e) {
                // Not JSON: not a flow answer.
            }
        });
        return send.apply(this, arguments);
    };
})();

function frontPageRedirect(refresh) {
    if(window.location.pathname !== "/" || refresh) {
        window.location = '/';
        return true
    }
    return false
}

// toggleModal()/closeModal() now live in web/js/modal.js (TRModal), which is
// loaded after this file so its definitions win. freezerScrolling stays here
// because TRModal reuses it for the body scroll-lock.

function freezerScrolling(freeze) {
    if(freeze) {
        document.getElementsByTagName("BODY")[0].style.overflow = 'hidden';
    } else {
        document.getElementsByTagName("BODY")[0].style.overflow = 'scroll';
    }
}

function toLocalISOString(date) {
    const pad = n => String(n).padStart(2, '0');
    const offset = -date.getTimezoneOffset(); // in minutes
    const sign = offset >= 0 ? '+' : '-';
    const absH = pad(Math.floor(Math.abs(offset) / 60));
    const absM = pad(Math.abs(offset) % 60);

    return `${date.getFullYear()}-${pad(date.getMonth()+1)}-${pad(date.getDate())}` +
           `T${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}` +
           `${sign}${absH}:${absM}`;
}

// formatZoneRange renders one zone's bounds for a legend: "under 140 bpm", "140–160 bpm" or
// "179+ bpm". A 0 max means the open-ended top zone; a 0 min the open bottom. A unit starting
// with "%" sits flush against the number ("under 72% of max").
function formatZoneRange(min, max, unit) {
    var suffix = (unit.charAt(0) === "%" ? "" : " ") + unit;
    if (!max) return `${min}+${suffix}`;
    if (!min) return `under ${max}${suffix}`;
    return `${min}–${max}${suffix}`;
}

// Integration health notices: one wording for a connected service that has stopped
// working, shared by the /account sections and the front-page banner so the two can't
// drift. health carries status / status_reason / failing_since — a media connection, an
// entry of the user's integration_health, or one of /auth/integrations/health (see
// docs/integration-health.md).

// integrationNoticeText returns { severity, summary, detail, fixable } for a broken
// connection, or null when it is fine. fixHint is how to fix a rejected credential where
// the notice is shown ("Reconnect below"); setupHint how to finish an incomplete setup.
// fixable is false when nothing the user does in settings will help.
function integrationNoticeText(providerName, health, fixHint, setupHint) {
    if(!health || !health.status || health.status == "ok") {
        return null;
    }

    var since = "";
    if(health.failing_since) {
        since = " since " + GetDateString(new Date(health.failing_since), false);
    }

    if(health.status_reason == "not_allowlisted") {
        return {
            severity: "error",
            summary: `${providerName} doesn't allow this account yet${since}.`,
            detail: `Ask the admin to add it to the ${providerName} app. Reconnecting won't help.`,
            fixable: false
        };
    }
    if(health.status_reason == "setup_incomplete") {
        return {
            severity: "error",
            summary: `${providerName} isn't fully set up${since}: no server or account was found.`,
            detail: setupHint || "Finish setting it up to start syncing.",
            fixable: true
        };
    }
    if(health.status == "auth_failed") {
        return {
            severity: "error",
            summary: `${providerName} stopped accepting the connection${since}.`,
            detail: `${fixHint || "Reconnect it"}, and the history missed in the meantime is fetched automatically.`,
            fixable: true
        };
    }
    return {
        severity: "warning",
        summary: `${providerName} hasn't responded${since}.`,
        detail: "History will catch up once it's reachable again.",
        fixable: false
    };
}

// integrationNoticeHTML renders a notice from integrationNoticeText, with optional
// action buttons beside it.
function integrationNoticeHTML(text, actionsHTML) {
    return `
        <div class="integration-notice integration-notice--${text.severity}" role="status">
            <div class="integration-notice-text">
                <p class="integration-notice-summary">${text.summary}</p>
                <p class="integration-notice-detail">${text.detail}</p>
            </div>
            ${actionsHTML ? `<div class="integration-notice-actions">${actionsHTML}</div>` : ""}
        </div>
    `;
}
