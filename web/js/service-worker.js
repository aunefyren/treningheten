console.log("Service-worker loaded.");

// Incrementing OFFLINE_VERSION will kick off the install event and force
// previously cached resources to be updated from the network.
const OFFLINE_VERSION = 7;
const CACHE_NAME = 'treningheten-cache-v' + OFFLINE_VERSION;
const OFFLINE_URL = '/offline';
const urlsToCache = [
    '/',
    '/offline',
    '/manifest.json',
    '/service-worker.js',
    '/robots.txt',
    'assets/favicons/favicon.ico',
    'assets/refresh-cw.svg'
];

self.addEventListener('install', (event) => {
    event.waitUntil((async () => {
        const cache = await caches.open(CACHE_NAME);
        // Setting {cache: 'reload'} in the new request will ensure that the response
        // isn't fulfilled from the HTTP cache; i.e., it will be from the network.
        for(var i = 0; i < urlsToCache.length; i++) {
            await cache.add(new Request(urlsToCache[i], {cache: 'reload'}));
        }
    })());
});

self.addEventListener('activate', (event) => {
    event.waitUntil((async () => {
        // Enable navigation preload if it's supported.
        // See https://developers.google.com/web/updates/2017/02/navigation-preload
        if ('navigationPreload' in self.registration) {
            await self.registration.navigationPreload.enable();
        }

        // Delete old caches that don't match the current CACHE_NAME.
        const cacheNames = await caches.keys();
        await Promise.all(
            cacheNames
                .filter(name => name !== CACHE_NAME)
                .map(name => {
                    console.log('Deleting old cache:', name);
                    return caches.delete(name);
                })
        );
    })());

    // Tell the active service worker to take control of the page immediately.
    self.clients.claim();
});

self.addEventListener('fetch', (event) => {
    // Leave cross-origin requests (CDN scripts and styles, Google Fonts, map tiles) to the
    // browser. The worker runs under its own script's CSP, whose connect-src 'self' blocks a
    // fetch() to any other origin, so re-fetching them here would fail and blank the page.
    if (new URL(event.request.url).origin !== self.location.origin) {
        return;
    }

    // Navigation requests (HTML pages): network-first, fall back to offline page.
    if (event.request.mode === 'navigate') {
        event.respondWith((async () => {
            try {
                // First, try to use the navigation preload response if it's supported.
                const preloadResponse = await event.preloadResponse;
                if (preloadResponse) {
                    return preloadResponse;
                }

                const networkResponse = await fetch(event.request);
                return networkResponse;
            } catch (error) {
                console.log('Fetch failed; returning offline page instead.', error);
                const cache = await caches.open(CACHE_NAME);
                const cachedResponse = await cache.match(OFFLINE_URL);
                return cachedResponse;
            }
        })());
        return;
    }

    // Scripts and styles: network-first, fall back to cache.
    // This ensures updates are always picked up while still working offline.
    const dest = event.request.destination;
    if (dest === 'script' || dest === 'style' || dest === 'font') {
        event.respondWith((async () => {
            const cache = await caches.open(CACHE_NAME);
            try {
                const networkResponse = await fetch(event.request);
                if (networkResponse.ok) {
                    cache.put(event.request, networkResponse.clone());
                }
                return networkResponse;
            } catch (error) {
                console.log('Asset fetch failed; returning cached version.', event.request.url, error);
                const cachedResponse = await cache.match(event.request);
                if (cachedResponse) {
                    return cachedResponse;
                }
                return new Response('', { status: 408, statusText: 'Offline' });
            }
        })());
        return;
    }

    // Images: cache-first, fall back to network.
    // Stale images are less harmful and this keeps image loads fast.
    if (dest === 'image') {
        event.respondWith((async () => {
            const cache = await caches.open(CACHE_NAME);
            const cachedResponse = await cache.match(event.request);
            if (cachedResponse) {
                return cachedResponse;
            }
            try {
                const networkResponse = await fetch(event.request);
                if (networkResponse.ok) {
                    cache.put(event.request, networkResponse.clone());
                }
                return networkResponse;
            } catch (error) {
                console.log('Image fetch failed:', event.request.url, error);
                return new Response('', { status: 408, statusText: 'Offline' });
            }
        })());
    }
});

self.addEventListener('notificationclose', event => {

    try {

        const notification = event.notification;
        const primaryKey = notification.data.primaryKey;

        console.log('Closed notification: ' + primaryKey);

    } catch(e) {
        console.log("Failed to click notification. Error: " + e)
    }
});

self.addEventListener('notificationclick', event => {

    try {
        
        const notification = event.notification;
        const primaryKey = notification.data.primaryKey;
        const url = notification.data.url;
        const action = event.action;

        if (action === 'close') {
            notification.close();
        } else {
            const promiseChain = clients.openWindow(url);
            event.waitUntil(promiseChain);
            notification.close();
        }

        console.log('Clicked notification: ' + primaryKey);
    
    } catch(e) {
        console.log("Failed to click notification. Error: " + e)
    }

    // TODO 5.3 - close all notifications when one is clicked

});




// notificationTag groups notifications on the device: a debt push per debt, the rest per
// category. A Sunday reminder is thus no longer replaced by Monday's wheel spin.
function notificationTag(jsonData) {
    const category = jsonData.category || "general";
    if (category === "debt" && jsonData.additional_data) {
        return "debt-" + jsonData.additional_data;
    }
    if (category === "partner" && jsonData.additional_data) {
        return "partner-" + jsonData.additional_data;
    }
    return category;
}

self.addEventListener('push', function(event) {
    if (!(self.Notification && self.Notification.permission === "granted")) {
        console.log("Notification permission not given.")
        return;
    }
    
    console.log("Pushing notification.")
    
    try {

        let jsonData = event.data?.json() ?? {
            category: "general",
            title: "Error",
            body: "An error occurred"
        };

        console.log("JSON: " + JSON.stringify(jsonData));

        let url;
        let action;

        if(jsonData.category == "achievement") {
            // additional_data is the achievement's id: the page opens on it. Only a UUID is
            // put in the URL.
            url = "/achievements"
            if(/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(jsonData.additional_data || "")) {
                url += "?achievement=" + jsonData.additional_data
            }
            action = "Check out"
        } else if(jsonData.category == "news") {
            url = "/news"
            action = "Read"
        } else if(jsonData.category == "account") {
            // additional_data names the account section to open (e.g. "plex"); only a
            // plain section key is used as the fragment.
            url = "/account"
            if(/^[a-z]+$/.test(jsonData.additional_data || "")) {
                url += "#" + jsonData.additional_data
            }
            action = "Fix"
        } else if(jsonData.category == "debt") {
            url = "/wheel?debt_id=" + jsonData.additional_data
            action = "Spin"
        } else if(jsonData.category == "partner") {
            // Someone tagged you on their workout. additional_data, when set, is the workout's
            // id: the front page opens on its prompt (docs/partners.md). Only a UUID is put in
            // the URL.
            url = "/"
            action = "See it"
            if(/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(jsonData.additional_data || "")) {
                url += "?partner_tag=" + jsonData.additional_data
                action = "Answer"
            }
        } else if(jsonData.category == "wrapped") {
            // The year in review; the page picks the year (docs/wrapped.md).
            url = "/wrapped"
            action = "See your year"
        } else {
            url = "/"
            action = "Visit"
        }

        const options = {
            body: jsonData.body,
            icon: '/assets/logos/logo-384x384.png',
            badge: '/assets/logos/logo-mono-96x96.png',
            vibrate: [100, 50, 100],
            // category / additionalData let a page close the notifications it has just
            // answered (closeNotifications in functions.js) — e.g. opening /achievements.
            data: {
                dateOfArrival: Date.now(),
                primaryKey: 1,
                url: url,
                category: jsonData.category,
                additionalData: jsonData.additional_data
            },
            actions: [
                {action: 'explore', title: action,
                    icon: '/assets/check.svg'
                },
                {action: 'close', title: 'Close',
                    icon: '/assets/x.svg'
                },
            ],
            // One tag per kind (and per debt), so a new push replaces an older one of the
            // same kind instead of every push wiping out whatever was shown before.
            tag: notificationTag(jsonData)
        };

        event.waitUntil(
            self.registration.showNotification(jsonData.title, options)
        );

    } catch(e) {
        console.log("Failed to push notification. Error: " + e)
    }
});
