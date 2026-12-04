// Takeover — the shared full-screen shell for the pages that take over the app: verify, the
// debt wheel, onboarding and the year in review. See docs/takeover.md.
//
// A takeover page's HTML holds the hidden #nav (functions.js expects it) and one
//   <main class="takeover" id="takeover" data-exit="logout|close" data-label="…"></main>
// (plus .takeover--story for a story). On DOMContentLoaded this file builds the frame inside
// it — header, progress, steps, the #response bar, the #pyro fireworks and the action row —
// before the page's own bootstrap runs, so info()/error() work from the first line. It must
// be the first script the page loads.
//
// The page then calls one of:
//   takeoverMount(options)   a sequence of steps (or story slides)
//   takeoverMessage(html)    a single panel (verify, the wheel)
//
// options:
//   steps:   [{ key, html, className, top, fireworks, done,
//               nextLabel, canSkip, back, hideActions,
//               onShow(element), next() }]
//            next() may return a promise: the shell moves on when it resolves and stays put
//            when it rejects (the step reports its own error). Skip moves on without it.
//   startAt: the index to open on (default 0).
//   story:   true for a story: tap zones, swipe, arrow keys, progress hairlines, no action row.
//   onStep(index, step):  after a step is shown.
//   onFinish():           Continue on the last step (after its next() resolved).

var takeoverState = {
    steps: [],
    index: 0,
    options: {},
    pointer: null,
    swiped: false,
    busy: false
};

function takeoverRoot() {
    return document.getElementById("takeover");
}

function takeoverIsStory() {
    var root = takeoverRoot();
    return !!root && root.classList.contains("takeover--story");
}

// takeoverBuild lays the frame out inside <main id="takeover">.
function takeoverBuild() {
    var root = takeoverRoot();
    if (!root || root.dataset.built) return;
    root.dataset.built = "true";
    var story = takeoverIsStory();
    var label = root.dataset.label || document.title;

    root.innerHTML = `
        <div class="pyro" id="pyro" aria-hidden="true">
            <div class="before"></div>
            <div class="after"></div>
        </div>
        <section class="takeover-frame" id="takeover-frame" aria-label="${escapeTakeoverText(label)}"${story ? ' aria-roledescription="story"' : ""}>
            <header class="takeover-head">
                <span class="takeover-brand"><img src="/assets/logo.svg" alt="">${escapeTakeoverText(root.dataset.app || "")}</span>
                <button type="button" class="takeover-exit" id="takeover-exit" data-action="takeoverExit"></button>
            </header>
            <div class="takeover-progress" id="takeover-progress" hidden></div>
            ${story ? `
            <button type="button" class="takeover-tap takeover-tap--back" data-action="takeoverBack" aria-label="Previous slide" hidden></button>
            <button type="button" class="takeover-tap takeover-tap--next" data-action="takeoverNext" aria-label="Next slide" hidden></button>` : ""}
            <div class="takeover-steps" id="takeover-steps" aria-live="polite"></div>
            <div class="takeover-response" id="response"></div>
            ${story ? "" : `
            <div class="takeover-actions" id="takeover-actions" hidden>
                <button type="button" class="btn btn--ghost" id="takeover-back" data-action="takeoverBack">Back</button>
                <button type="button" class="btn btn--ghost" id="takeover-skip" data-action="takeoverSkip">Skip</button>
                <button type="button" class="btn btn--primary takeover-next" id="takeover-next" data-action="takeoverNext">Continue</button>
            </div>`}
        </section>`;

    takeoverSetExit(root.dataset.exit || "close");
    takeoverBind();
}

// The app name comes from the page (data-app); labels are page-set. Escaped all the same.
function escapeTakeoverText(text) {
    return String(text).replace(/[&<>"']/g, function(c) {
        return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c];
    });
}

// takeoverSetExit sets the way out: "logout" while a flow holds the user (there is nowhere
// else to go), "login" on a page for people who aren't logged in (registering), "close"
// back to the front page otherwise.
function takeoverSetExit(mode) {
    var exit = document.getElementById("takeover-exit");
    if (!exit) return;
    exit.dataset.exit = mode;
    if (mode === "logout") {
        exit.innerHTML = `<img src="/assets/log-out.svg" alt="">Log out`;
        exit.setAttribute("aria-label", "Log out");
    } else if (mode === "login") {
        exit.textContent = "Log in instead";
        exit.setAttribute("aria-label", "Log in instead");
    } else if (takeoverIsStory()) {
        exit.innerHTML = `<img src="/assets/x.svg" alt="">`;
        exit.setAttribute("aria-label", "Close and go to the front page");
    } else {
        exit.innerHTML = `<img src="/assets/x.svg" alt="">Close`;
        exit.setAttribute("aria-label", "Close and go to the front page");
    }
}

function takeoverExit() {
    var exit = document.getElementById("takeover-exit");
    if (exit && exit.dataset.exit === "logout") {
        logout();
    } else if (exit && exit.dataset.exit === "login") {
        window.location.href = "/login";
    } else {
        window.location.href = "/";
    }
}

// takeoverMessage shows a single panel: no progress, no action row.
function takeoverMessage(html, options) {
    takeoverMount({
        steps: [Object.assign({ key: "message", html: html, hideActions: true }, options || {})]
    });
}

function takeoverMount(options) {
    takeoverBuild();
    takeoverState.options = options || {};
    takeoverState.steps = takeoverState.options.steps || [];
    var steps = takeoverState.steps;
    var story = takeoverIsStory();

    var progress = document.getElementById("takeover-progress");
    progress.hidden = steps.length < 2;
    progress.setAttribute("aria-hidden", "true");
    progress.innerHTML = steps.map(function() {
        return story
            ? `<span class="takeover-segment"></span>`
            : `<span class="takeover-check"><img src="/assets/check.svg" alt=""></span>`;
    }).join("") + (story ? "" : `<span class="takeover-progress-label" id="takeover-progress-label"></span>`);

    document.getElementById("takeover-steps").innerHTML = steps.map(function(step, i) {
        var classes = "takeover-step" + (step.top ? " takeover-step--top" : "") + (step.className ? " " + step.className : "");
        var label = steps.length > 1 ? ` aria-label="Step ${i + 1} of ${steps.length}"` : "";
        return `<article class="${classes}" id="takeover-step-${i}" data-step="${escapeTakeoverText(step.key)}"${label} hidden>${step.html || ""}</article>`;
    }).join("");

    document.querySelectorAll(".takeover-tap").forEach(function(tap) { tap.hidden = steps.length < 2; });

    takeoverShow(takeoverState.options.startAt || 0, false);
}

// takeoverStepElement returns the article of step i (the current one by default).
function takeoverStepElement(i) {
    return document.getElementById("takeover-step-" + (i === undefined ? takeoverState.index : i));
}

function takeoverShow(index, back) {
    var steps = takeoverState.steps;
    if (index < 0 || index >= steps.length) return;
    takeoverState.index = index;
    var step = steps[index];

    document.querySelectorAll(".takeover-step").forEach(function(element, i) {
        var current = i === index;
        element.hidden = !current;
        element.classList.toggle("is-current", current);
        element.classList.toggle("is-back", current && !!back);
    });
    document.querySelectorAll(".takeover-check, .takeover-segment").forEach(function(mark, i) {
        // Position only: the boxes behind the current step are ticked, the ones ahead are
        // empty, even for a step that is already done (a season joined earlier). A tick
        // ahead of the current box read as a step skipped by mistake.
        mark.classList.toggle("is-done", i < index);
        mark.classList.toggle("is-current", i === index);
    });
    var label = document.getElementById("takeover-progress-label");
    if (label) label.textContent = `Step ${index + 1} of ${steps.length}`;

    var actions = document.getElementById("takeover-actions");
    if (actions) {
        actions.hidden = !!step.hideActions;
        document.getElementById("takeover-back").hidden = index === 0 || step.back === false;
        document.getElementById("takeover-skip").hidden = !step.canSkip;
        document.getElementById("takeover-next").textContent = step.nextLabel || (index === steps.length - 1 ? "Finish" : "Continue");
    }

    var pyro = document.getElementById("pyro");
    if (pyro) pyro.classList.toggle("is-on", !!step.fireworks);

    if (typeof step.onShow === "function") step.onShow(takeoverStepElement(index));
    if (typeof takeoverState.options.onStep === "function") takeoverState.options.onStep(index, step);
}

// takeoverAdvance moves past the current step: forward, or onFinish after the last.
function takeoverAdvance() {
    if (takeoverState.index >= takeoverState.steps.length - 1) {
        if (typeof takeoverState.options.onFinish === "function") takeoverState.options.onFinish();
        return;
    }
    takeoverShow(takeoverState.index + 1, false);
}

// takeoverNext runs the step's next() (if any), then advances. A rejected promise keeps the
// step open; the step has already said what went wrong.
function takeoverNext() {
    if (takeoverState.busy) return;
    var step = takeoverState.steps[takeoverState.index];
    if (!step) return;
    if (takeoverIsStory() || typeof step.next !== "function") {
        takeoverAdvance();
        return;
    }
    var nextButton = document.getElementById("takeover-next");
    takeoverState.busy = true;
    if (nextButton) nextButton.disabled = true;
    Promise.resolve()
        .then(function() { return step.next(takeoverStepElement()); })
        .then(function() {
            step.done = true;
            takeoverAdvance();
        }, function() { /* stay on the step */ })
        .then(function() {
            takeoverState.busy = false;
            if (nextButton) nextButton.disabled = false;
        });
}

function takeoverSkip() {
    if (takeoverState.busy) return;
    takeoverAdvance();
}

function takeoverBack() {
    if (takeoverState.busy) return;
    takeoverShow(takeoverState.index - 1, true);
}

// A tap that ends a swipe is ignored, so a swipe moves the story by one.
function takeoverTap(move) {
    if (takeoverState.swiped) {
        takeoverState.swiped = false;
        return;
    }
    move();
}

function takeoverBind() {
    var frame = document.getElementById("takeover-frame");
    var story = takeoverIsStory();
    on_action(frame, {
        takeoverExit: takeoverExit,
        takeoverNext: function() { story ? takeoverTap(takeoverNext) : takeoverNext(); },
        takeoverBack: function() { story ? takeoverTap(takeoverBack) : takeoverBack(); },
        takeoverSkip: takeoverSkip
    });
    if (!story) return;

    document.addEventListener("keydown", function(event) {
        if (event.key === "ArrowRight") takeoverNext();
        else if (event.key === "ArrowLeft") takeoverBack();
        else if (event.key === "Escape") takeoverExit();
    });
    frame.addEventListener("pointerdown", function(event) {
        takeoverState.pointer = { x: event.clientX, y: event.clientY };
        takeoverState.swiped = false;
    });
    frame.addEventListener("pointerup", function(event) {
        var start = takeoverState.pointer;
        takeoverState.pointer = null;
        if (!start) return;
        var dx = event.clientX - start.x;
        var dy = event.clientY - start.y;
        if (Math.abs(dx) > 50 && Math.abs(dx) > Math.abs(dy) * 1.5) {
            takeoverState.swiped = true;
            if (dx < 0) takeoverNext(); else takeoverBack();
        }
    });
}

document.addEventListener("DOMContentLoaded", takeoverBuild);
