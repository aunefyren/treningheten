function load_page(result) {

    // Reset session tokens
    clear_tokens();

    takeoverMessage(`
        <h1 class="takeover-title">Create your account</h1>
        <p class="takeover-text" id="register-intro">You need an invitation code from someone already here.</p>
        <form action="" data-action="sendRegistration">
            <div class="field">
                <label class="field-label" for="first_name">First name</label>
                <input type="text" name="first_name" id="first_name" autocomplete="given-name" required/>
            </div>
            <div class="field">
                <label class="field-label" for="last_name">Last name</label>
                <input type="text" name="last_name" id="last_name" autocomplete="family-name" required/>
            </div>
            <div class="field">
                <label class="field-label" for="email">E-mail</label>
                <input type="email" name="email" id="email" autocomplete="email" required/>
            </div>
            <div class="field">
                <label class="field-label" for="password">Password</label>
                <input type="password" name="password" id="password" autocomplete="new-password" required/>
            </div>
            <div class="field">
                <label class="field-label" for="password_repeat">Repeat the password</label>
                <input type="password" name="password_repeat" id="password_repeat" autocomplete="new-password" required/>
            </div>
            <div class="field" id="invitation-field">
                <label class="field-label" for="invitation_code">Invitation code</label>
                <input type="text" name="invitation_code" id="invitation_code" autocomplete="one-time-code" required/>
            </div>
            <div class="field-check">
                <input type="checkbox" id="confirm" name="confirm" value="confirm" required>
                <label for="confirm">I confirm that {{.appName}} can store relevant information about me and that I am at least thirteen years of age.</label>
            </div>
            <button class="btn btn--primary btn--block" id="register-button" type="submit">Create account</button>
        </form>
    `, { top: true });

    clearResponse();
    showLoggedOutMenu();
    applyInviteFromURL();
}

// applyInviteFromURL fills in the invitation code from an invite link
// (/register?invite=CODE, copied from /admin) so the new user only types their own details.
// The field stays editable in case the link was mangled.
function applyInviteFromURL() {
    var code = new URLSearchParams(window.location.search).get("invite");
    if(!code || code.trim() === "") {
        return;
    }
    document.getElementById("invitation_code").value = code.trim();
    document.getElementById("register-intro").textContent = "You've been invited. Fill in your details to join.";
    document.getElementById("first_name").focus();
}

function send_registration(){

    var user_email = document.getElementById("email").value;
    var user_password = document.getElementById("password").value;
    var user_password_repeat = document.getElementById("password_repeat").value;
    var user_first_name = document.getElementById("first_name").value;
    var user_last_name = document.getElementById("last_name").value;
    var invitation_code = document.getElementById("invitation_code").value;

    var form_obj = { 
        "email" : user_email,
        "password" : user_password,
        "password_repeat": user_password_repeat,
        "first_name": user_first_name,
        "last_name": user_last_name,
        "invite_code": invitation_code
    };

    var form_data = JSON.stringify(form_obj);

    var xhttp = new XMLHttpRequest();
    xhttp.onreadystatechange = function() {
        if (this.readyState == 4) {
            
            try {
                result = JSON.parse(this.responseText);
            } catch(e) {
                console.log(e +' - Response: ' + this.responseText);
                error("Could not reach API.");
                clear_data();
                return;
            }
            
            if(result.error) {

                error(result.error);
                clear_data();

            } else {

                // Registering logs you in: store the session and let the front page route on
                // to verify (when e-mail is on) and onboarding (docs/onboarding.md).
                disable_register_button();
                if(result.data) {
                    store_tokens(result.data.access_token, result.data.expires_in);
                    window.location = '/';
                } else {
                    success(result.message);
                }

            }

        } else {
            info("Registering...");
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "open/users");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.send(form_data);
    return false;
}

function clear_data() {
    document.getElementById("password").value = "";
    document.getElementById("password_repeat").value = ""
}

function disable_register_button() {
    document.getElementById("register-button").disabled = true;
}


// Page bootstrap (formerly an inline <script> in web/html/register.html).
var jwt;

// bindRegisterActions wires the page's delegated handlers once (strict CSP: no inline handlers).
function bindRegisterActions() {
    on_action(document.body, {
        sendRegistration: function(element, event) { event.preventDefault(); send_registration(); }
    }, 'submit');
}

document.addEventListener('DOMContentLoaded', function() {
    bindRegisterActions();
    info('Loading...');
    showLoggedOutMenu();
    jwt = get_cookie('treningheten');
    get_login(jwt);
});
