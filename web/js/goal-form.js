// The "join a season" form: the season's details, the weekly goal stepper, the compete
// choice and the prize. Shared by /registergoal and the onboarding season step
// (docs/onboarding.md), so both ask the same questions in the same words.
//
//   goalFormHTML(season, initialGoal)  the form's markup for a season (from GET seasons/:id)
//   bindGoalFormActions(container)     wires the − / + stepper inside container
//   submitGoal(seasonID)               POST auth/goals with the form's values; a promise
//                                      that resolves on success and rejects (after showing
//                                      the error) otherwise
//
// The stepper is #commitment and the checkbox #compete: one form per page.

function goalFormHTML(season, initialGoal) {
    var start = new Date(season.start);
    var end = new Date(season.end);
    var joinText = season.join_anytime
        ? "You can join at any point in the season."
        : "You must join before the start date.";

    // Saved workouts: the season's rule in plain words, and nothing when it doesn't have them.
    var savedRule = savedWorkoutsRule(season.carry_over_max, season.carry_over_weeks);
    var savedHTML = savedRule
        ? `<p class="saved-rule-preview"><span class="saved-chip-dot" aria-hidden="true"></span><span><b>Saved workouts.</b> ${savedRule} Do more than your weekly goal and the extras are saved. If a later week falls short, you can use them to make it up.</span></p>`
        : "";

    return `
        <div class="goal-form">
            <div class="goal-form-season">
                <h2 class="goal-form-name">${escapeHTML(season.name)}</h2>
                <p class="goal-form-dates">${GetDateString(start, true)} to ${GetDateString(end, true)}</p>
                ${season.description ? `<p class="goal-form-desc">${escapeHTML(season.description)}</p>` : ""}
                <p class="goal-form-join"><b>${joinText}</b></p>
                ${savedHTML}
            </div>

            <div class="goal-form-goal">
                <label for="commitment" class="field-label" title="How many days a week are you going to work out?">Weekly goal</label>
                <div class="goal-form-stepper">
                    <button type="button" class="btn btn--icon" data-action="decreaseCommitment" aria-label="Fewer workouts a week"><img src="/assets/minus.svg" alt=""></button>
                    <div class="number-box" id="commitment" aria-live="polite">${initialGoal || 0}</div>
                    <button type="button" class="btn btn--icon" data-action="increaseCommitment" aria-label="More workouts a week"><img src="/assets/plus.svg" alt=""></button>
                </div>
                <p class="field-hint">Workouts a week, from 1 to 21.</p>
            </div>

            <div class="field-check">
                <input type="checkbox" id="compete" name="compete" value="compete">
                <label for="compete" title="If I fail to complete my goal, I must spin a wheel of fortune and provide a prize to the winner.">I want to compete with others to uphold my workout streak.</label>
            </div>
            <p class="goal-form-prize">If you compete and miss a week, you spin the wheel and owe the prize: <b>${season.prize ? escapeHTML(season.prize.quantity + " " + season.prize.name) : "none set"}</b>.</p>
        </div>`;
}

function bindGoalFormActions(container) {
    on_action(container, {
        decreaseCommitment: function() { DecreaseNumberInput('commitment', 1, 21); },
        increaseCommitment: function() { IncreaseNumberInput('commitment', 1, 21); }
    });
}

function submitGoal(seasonID) {
    var body = JSON.stringify({
        "exercise_interval": Number(document.getElementById("commitment").textContent),
        "competing": document.getElementById("compete").checked,
        "season_id": seasonID
    });

    return new Promise(function(resolve, reject) {
        var xhttp = new XMLHttpRequest();
        xhttp.onreadystatechange = function() {
            if (this.readyState != 4) {
                info("Saving goal...");
                return;
            }
            var result;
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                error("Could not reach API.");
                reject(e);
                return;
            }
            if (result.error) {
                error(result.error);
                reject(new Error(result.error));
                return;
            }
            clearResponse();
            resolve(result);
        };
        xhttp.withCredentials = true;
        xhttp.open("post", api_url + "auth/goals");
        xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
        xhttp.setRequestHeader("Authorization", jwt);
        xhttp.send(body);
    });
}
