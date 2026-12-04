// register_push subscribes this device and saves the subscription. It returns a promise of
// true (subscribed) or false (it failed, and said so).
function register_push(jwtToken, appPubkey, sunday_alert, achievement_alert, news_alert, accountAlert) {

    settings = {
        "sunday_alert": sunday_alert,
        "achievement_alert": achievement_alert,
        "news_alert": news_alert,
        "account_alert": accountAlert
    }

    console.log("VAPID public key: " + appPubkey)

    if (!("serviceWorker" in navigator)) {
        error("This browser can't receive notifications.");
        return Promise.resolve(false);
    }

    return navigator.serviceWorker.ready.then(function(registration) {

        return registration.pushManager.getSubscription()
            .then(function(subscription) {
                if (subscription) {
                    return subscription;
                }

                return registration.pushManager.subscribe({
                    userVisibleOnly: true,
                    applicationServerKey: urlBase64ToUint8Array(appPubkey)
                });
            }) 
            .then(function(subscription) {
                //console.log(JSON.stringify({ subscription: subscription }));
                //document.getElementById('notification_button_div').style.display = 'none';
                return fetch(api_url + "auth/notifications/subscribe", {
                  method: "POST",
                  headers: {"Content-Type": "application/json", "Authorization": jwtToken},
                  body: JSON.stringify({"subscription": subscription, "settings": settings})
                });
            })
            .then(function(response) {
                if (response && !response.ok) {
                    throw new Error("the server answered " + response.status);
                }
                success("Subscription created.")
                return true;
            })
            .catch(function(e) {
                console.log("Failed to register push subscription. Error: " + e);
                error("Could not enable notifications. Please allow notifications for this site and try again.");
                return false;
            });
    });
}

function urlBase64ToUint8Array(base64String) {
    var padding = '='.repeat((4 - base64String.length % 4) % 4);
    var base64 = (base64String + padding)
        .replace(/\-/g, '+')
        .replace(/_/g, '/');

    var rawData = window.atob(base64);
    var outputArray = new Uint8Array(rawData.length);

    for (var i = 0; i < rawData.length; ++i)  {
        outputArray[i] = rawData.charCodeAt(i);
    }

    return outputArray;
}

function create_push(vapid_public_key) {

    navigator.serviceWorker.ready.then(function(registration) {
        return registration.pushManager.getSubscription()
            .then(function(subscription) {
                if (subscription) {
                    update_subscription(vapid_public_key, subscription);
                } else {
                    create_new_subscription(vapid_public_key);
                }
            }
        )
    });

}

function create_new_subscription(vapid_public_key) {

    var sunday_alert = document.getElementById("notification-reminder-toggle").checked;
    var achievement_alert = document.getElementById("notification-achievement-toggle").checked;
    var news_alert = document.getElementById("notification-news-toggle").checked;
    var accountAlert = document.getElementById("notification-account-toggle").checked;

    register_push(jwt, vapid_public_key, sunday_alert, achievement_alert, news_alert, accountAlert);

}

function update_subscription(vapid_public_key, subscription) {

    var sunday_alert = document.getElementById("notification-reminder-toggle").checked;
    var achievement_alert = document.getElementById("notification-achievement-toggle").checked;
    var news_alert = document.getElementById("notification-news-toggle").checked;
    var accountAlert = document.getElementById("notification-account-toggle").checked;
    
    var form_obj = { 
        "endpoint" : subscription.endpoint,
        "sunday_alert": sunday_alert,
        "achievement_alert": achievement_alert,
        "news_alert": news_alert,
        "account_alert": accountAlert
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
                return;
            }
            
            if(result.error) {

                error(result.error);

            } else {
                
                success(result.message);
                
            }

        } else {
            // info("");
        }
    };
    
    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/notifications/subscription/update");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;
    
}

function CheckForSubscription() {

    // No service workers (an insecure origin, or a browser without them): nothing to check,
    // and throwing here would stop the rest of the caller's page load.
    if (!("serviceWorker" in navigator)) {
        return;
    }

    navigator.serviceWorker.ready.then(function(registration) {
        return registration.pushManager.getSubscription()
            .then(function(subscription) {
                if (subscription) {
                    GetSubscriptionSettings(subscription.endpoint);
                }
            }
        )
    });

}

function GetSubscriptionSettings(endpoint) {

    var form_obj = { 
        "endpoint" : endpoint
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
                return;
            }
            
            if(result.error == "No subscription found.") {

                DeregisterPush()
                
            } else if(result.error) {

                error(result.error);

            } else {
                
                PlaceSubscriptionData(result.subscription);
                
            }

        } else {
            // info("");
        }
    };

    xhttp.withCredentials = true;
    xhttp.open("post", api_url + "auth/notifications/subscription");
    xhttp.setRequestHeader("Content-Type", "application/json;charset=UTF-8");
    xhttp.setRequestHeader("Authorization", jwt);
    xhttp.send(form_data);
    return false;

}

function DeregisterPush() {
    navigator.serviceWorker.ready.then(function(registration) {
        return registration.pushManager.getSubscription()
            .then(function(subscription) {
                if (subscription) {
                    console.log("Unsubscribing push subscription.")
                    // Unsubscribe only the push subscription; do NOT unregister the whole
                    // service worker (that would also disable offline caching). The server
                    // disables its stale row automatically on the next push (404/410).
                    return subscription.unsubscribe();
                }
            })
            .catch(function(e) {
                console.log("Failed to unsubscribe push subscription. Error: " + e);
            });
    });
}