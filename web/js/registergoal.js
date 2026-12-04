// /registergoal?season_id= — joining a season, on the takeover shell (docs/takeover.md) with
// the same join form as the onboarding season step (web/js/goal-form.js). It isn't a lock:
// the way out is Close. Joining goes to the front page.

var jwt;
var user_id = 0;

function load_page(result) {
    if (result === false) {
        takeoverMessage(`
            <h1 class="takeover-title">Log in to join</h1>
            <p class="takeover-text">You need to be logged in to join a season.</p>
            <a class="btn btn--primary btn--block" href="/login">Log in</a>`);
        clearResponse();
        return;
    }
    user_id = JSON.parse(result).data.id;
    showLoggedInMenu();

    var seasonID = new URL(window.location.href).searchParams.get("season_id");
    if (!seasonID) {
        registerGoalMessage("No season chosen", "The link is missing which season to join. Pick one from the front page.");
        return;
    }
    getSeason(seasonID);
}

// registerGoalMessage is a dead end with a way back to the front page.
function registerGoalMessage(title, text) {
    clearResponse();
    takeoverMessage(`
        <h1 class="takeover-title">${escapeHTML(title)}</h1>
        <p class="takeover-text">${escapeHTML(text)}</p>
        <a class="btn btn--primary btn--block" href="/">Go to the front page</a>`);
}

function getSeason(seasonID) {
    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState != 4) {
            info("Loading season...");
            return;
        }
        var result;
        try {
            result = JSON.parse(this.responseText);
        } catch (e) {
            console.log(e + ' - Response: ' + this.responseText);
            error("Could not reach API.");
            return;
        }
        if (result.error) {
            registerGoalMessage("Season not found", result.error);
            return;
        }
        clearResponse();
        placeSeason(result.season);
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/seasons/" + seasonID);
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
}

function placeSeason(season) {
    var joined = (season.goals || []).some(function(goal) { return goal.user && goal.user.id == user_id; });
    if (joined) {
        frontPageRedirect();
        return;
    }

    var now = Date.now();
    var start = new Date(season.start).getTime();
    var end = new Date(season.end).getTime();
    if (now >= end) {
        registerGoalMessage("This season is over", season.name + " has ended.");
        return;
    }
    if (now >= start && !season.join_anytime) {
        registerGoalMessage("Too late to join", season.name + " has started, and it only takes people who join before the start.");
        return;
    }

    takeoverMount({
        steps: [{
            key: "season",
            top: true,
            nextLabel: "Join season",
            html: `
                <h1 class="takeover-title">Join a season</h1>
                <p class="takeover-text">Everyone in a season sets a weekly goal and tries to keep it every week.</p>
                ${goalFormHTML(season, 3)}`,
            next: function() { return submitGoal(season.id); }
        }],
        onFinish: function() { frontPageRedirect(); }
    });
}

document.addEventListener("DOMContentLoaded", function() {
    bindGoalFormActions(document.getElementById("takeover"));
    info("Loading...");
    showLoggedOutMenu();
    jwt = get_cookie("treningheten");
    get_login(jwt);
});
