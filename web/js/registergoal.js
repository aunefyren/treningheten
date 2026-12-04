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

    try {
        // Get parameters from URL string
        var url_string = window.location.href
        var url = new URL(url_string);
        var seasonID = url.searchParams.get("season_id");

        if(!seasonID) {
            error("Invalid season chosen...");
            return
        }
    } catch(e) {
        console.log("Invalid season chosen. Error: " + e);
        error("Invalid season chosen...");
        return
    }

    var html = `
        <div class="" id="front-page">
            <div class="module" id="registergoal" hidden>
                <div id="goal-form-slot"></div>
                <button type="submit" data-action="registerGoal" data-season-id="${seasonID}" id="register_goal_button" class="btn btn--primary btn--block u-mt-1"><img src="assets/done.svg" class="color-invert">Join season</button>
            </div>
        </div>
    `;

    document.getElementById('content').innerHTML = html;
    document.getElementById('card-header').innerHTML = 'Write every detail.';
    clearResponse();

    if(result !== false) {
        showLoggedInMenu();
        getSeason(user_id, seasonID);
    } else {
        showLoggedOutMenu();
        invalid_session();
    }
}

function getSeason(userID, seasonID){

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
            
            if(result.error == "No active or future seasons found.") {

                info(result.error);
                document.getElementById('front-page-text').innerHTML = 'An administrator must plan a new season.';

            } else if(result.error) {

                error(result.error);
                error_splash_image();

            } else {

                clearResponse();
                season = result.season;

                // Check if user has a goal
                user_found = false;
                for(var i = 0; i < season.goals.length; i++) {
                    if(season.goals[i].user.id == userID) {
                        user_found = true
                        var goal = season.goals[i].exercise_interval
                        break
                    }
                }

                var date_start = new Date(season.start);
                var date_end = new Date(season.end);
                var now = Date.now();

                if(user_found) {
                    frontPageRedirect();
                } else if((now > date_start && !season.join_anytime) && now < date_end) {
                    error("It is too late to join this season.");
                    return;
                } else if((now < date_start || season.join_anytime) && now < date_end) {
                    registerGoalModule(season)
                } else {
                    error("Logic error :/");
                    return;
                }

            }

        } else {
            info("Loading season...");
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("get", api_url + "auth/seasons/" + seasonID);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;

}

// registerGoalModule shows the shared join form (web/js/goal-form.js) for the season.
function registerGoalModule(season_object) {
    document.getElementById("goal-form-slot").innerHTML = goalFormHTML(season_object, 0);
    document.getElementById("registergoal").hidden = false;
}

function registerGoal(seasonID) {
    submitGoal(seasonID).then(function() { frontPageRedirect(); }, function() {});
}



// Page bootstrap (formerly an inline <script> in web/html/registergoal.html).
var groups;
var jwt;

// bindRegisterGoalActions wires the page's delegated handlers once (strict CSP: no inline handlers).
function bindRegisterGoalActions() {
    bindGoalFormActions(document.body);
    on_action(document.body, {
        registerGoal: function(element) { registerGoal(element.dataset.seasonId); }
    });
}

document.addEventListener('DOMContentLoaded', function() {
    bindRegisterGoalActions();
    info('Loading...');
    showLoggedOutMenu();
    jwt = get_cookie('treningheten');
    get_login(jwt);
});
