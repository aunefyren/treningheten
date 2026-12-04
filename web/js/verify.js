function load_page(result) {

    // Only an account waiting for verification belongs here (docs/takeover.md).
    if(result === false) {
        logInPageRedirect();
        return;
    }
    var login_data = JSON.parse(result);
    if(login_data.pending_flow !== "verify") {
        frontPageRedirect();
        return;
    }

    takeoverMessage(`
        <h1 class="takeover-title">Check your e-mail</h1>
        <p class="takeover-text">We sent you a code to confirm this is your e-mail address. Enter it here to finish setting up your account.</p>
        <form action="" data-action="verifyAccount">
            <div class="field">
                <label class="field-label" for="email_code">Code</label>
                <input type="text" name="email_code" id="email_code" autocomplete="one-time-code" required />
            </div>
            <button class="btn btn--primary btn--block" id="verify-button" type="submit">Verify</button>
        </form>
        <p class="takeover-note">No e-mail? Check your spam folder, or <a class="u-pointer" data-action="newCode" href="#">send a new code</a>.</p>
    `);

    clearResponse();
    showLoggedInMenu();
    document.getElementById("email_code").focus();
}

function verifyAccount(){

    var email_code = document.getElementById("email_code").value;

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

                // store the OAuth token pair (auto-login after verification)
                if(result.data) {
                    store_tokens(result.data.access_token, result.data.expires_in);
                }
                frontPageRedirect();

            }

        } else {
            info("Verifying account...");
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "open/users/verify/" + email_code);
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
    
}

function newCode(){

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

                success(result.message)

            }

        } else {
            info("Sending new code...");
        }
    };
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "open/users/verification");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send();
    return false;
    
}

// Page bootstrap (formerly an inline <script> in web/html/verify.html).
var jwt;
var fireworks_int = 0;
var user_id = 0;

// bindVerifyActions wires the page's delegated handlers once (strict CSP: no inline handlers).
function bindVerifyActions() {
    on_action(document.body, {
        newCode: function(element, event) { event.preventDefault(); newCode(); }
    });
    on_action(document.body, {
        verifyAccount: function(element, event) { event.preventDefault(); verifyAccount(); }
    }, 'submit');
}

document.addEventListener('DOMContentLoaded', function() {
    bindVerifyActions();
    info('Loading...');
    showLoggedOutMenu();
    jwt = get_cookie('treningheten');
    get_login(jwt);
});
