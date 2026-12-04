// Screenshots pages of the harness with headless Chromium, logged in, at desktop and phone
// widths, and reports browser console errors (a blocked inline style or script shows up there
// as a CSP violation). It runs inside the pinned Playwright container: start it with
// ../screenshot.sh, not with node on the host. See docs/conventions.md#checking-ui-changes.
//
//   ./docker-test/screenshot.sh /wrapped /statistics
//   ./docker-test/screenshot.sh --steps 14 /wrapped          # also press → 14 times
//
// Options:
//   --steps N, --key KEY   press KEY (default ArrowRight) N times, a screenshot after each
//   --email, --password    log in as someone else (default the seeded admin)
//   --widths desktop,phone which viewports (default both)
//   --full                 the whole page, not just the viewport
//   --motion               keep animations (by default the page gets prefers-reduced-motion,
//                          so nothing is caught mid-animation)
//   --base URL             another server (default the harness app, $TT_BASE)
//   --select SEL=VALUE     pick VALUE in the <select> SEL before shooting (repeatable)
//   --check SEL            tick the checkbox SEL before shooting (repeatable)
//   --click SEL            click SEL before shooting (repeatable), e.g. to open an editor or
//                          a modal; the actions run in the order given, after the page loads
//   --element SEL          shoot only that element (scrolled into view), not the viewport
//   --slow TEXT=MS         hold back responses whose URL contains TEXT by MS milliseconds
//                          (repeatable), to see a page settle when its parts load out of order
//
//   ./docker-test/screenshot.sh --select '#push-target=seasons' --check '#push-seasons input' \
//       --element '#push-module' /admin
//
// Exits non-zero when a page logged a console error.

const fs = require("fs");
const path = require("path");
const { chromium } = require("playwright");

const OUT = "/screenshots";
const WIDTHS = {
    desktop: { width: 1280, height: 900 },
    phone: { width: 390, height: 844 }
};

function parseArgs(argv) {
    const options = {
        paths: [], steps: 0, key: "ArrowRight", widths: ["desktop", "phone"], motion: false, full: false,
        actions: [], element: null, slow: [],
        base: process.env.TT_BASE || "http://treningheten:8080",
        email: process.env.TT_EMAIL || "admin@test.local",
        password: process.env.TT_PASSWORD || "Password123"
    };
    for (let i = 0; i < argv.length; i++) {
        const arg = argv[i];
        const value = () => argv[++i];
        if (arg === "--base") options.base = value();
        else if (arg === "--email") options.email = value();
        else if (arg === "--password") options.password = value();
        else if (arg === "--steps") options.steps = parseInt(value(), 10);
        else if (arg === "--key") options.key = value();
        else if (arg === "--widths") options.widths = value().split(",");
        else if (arg === "--motion") options.motion = true;
        else if (arg === "--full") options.full = true;
        else if (arg === "--select") {
            const [selector, choice] = value().split(/=(?=[^=]*$)/);
            options.actions.push({ kind: "select", selector, choice });
        }
        else if (arg === "--check") options.actions.push({ kind: "check", selector: value() });
        else if (arg === "--click") options.actions.push({ kind: "click", selector: value() });
        else if (arg === "--element") options.element = value();
        else if (arg === "--slow") {
            const [text, ms] = value().split(/=(?=[^=]*$)/);
            options.slow.push({ text, ms: parseInt(ms, 10) });
        }
        else if (arg.startsWith("--")) throw new Error("unknown option " + arg);
        else options.paths.push(arg);
    }
    options.base = options.base.replace(/\/$/, "");
    return options;
}

async function accessToken(base, email, password) {
    const body = new URLSearchParams({ grant_type: "password", client_id: "treningheten-web", username: email, password });
    const response = await fetch(base + "/api/oauth/token", { method: "POST", body });
    const result = await response.json();
    if (!result.access_token) throw new Error("login failed for " + email + ": " + JSON.stringify(result));
    return result.access_token;
}

function fileName(pagePath, width, step) {
    const slug = pagePath.replace(/^\//, "").replace(/[^a-z0-9]+/gi, "-").replace(/-$/, "") || "front-page";
    return `${slug}-${width}${step === null ? "" : "-" + String(step).padStart(2, "0")}.png`;
}

async function main() {
    const options = parseArgs(process.argv.slice(2));
    if (!options.paths.length) throw new Error("give at least one path, e.g. /wrapped");
    for (const width of options.widths) {
        if (!WIDTHS[width]) throw new Error("unknown width " + width + "; use desktop or phone");
    }
    fs.mkdirSync(OUT, { recursive: true });

    const token = await accessToken(options.base, options.email, options.password);
    const browser = await chromium.launch();
    let problems = 0;

    for (const width of options.widths) {
        const context = await browser.newContext({
            viewport: WIDTHS[width],
            reducedMotion: options.motion ? "no-preference" : "reduce"
        });
        // The frontend keeps its access token in this cookie (web/js/functions.js).
        await context.addCookies([{ name: "treningheten", value: token, url: options.base }]);
        const page = await context.newPage();
        for (const rule of options.slow) {
            await page.route((url) => url.href.includes(rule.text), async (route) => {
                await new Promise((resolve) => setTimeout(resolve, rule.ms));
                await route.continue();
            });
        }
        const errors = [];
        page.on("console", (message) => { if (message.type() === "error") errors.push(message.text()); });
        page.on("pageerror", (error) => errors.push(error.message));

        for (const pagePath of options.paths) {
            errors.length = 0;
            await page.goto(options.base + pagePath, { waitUntil: "networkidle" });
            await page.waitForTimeout(500);
            for (const action of options.actions) {
                if (action.kind === "select") await page.selectOption(action.selector, action.choice);
                // .first(): a selector may match a list (the first checkbox of a group).
                else if (action.kind === "click") await page.locator(action.selector).first().click();
                else await page.locator(action.selector).first().check();
                await page.waitForLoadState("networkidle");
                await page.waitForTimeout(300);
            }
            const shoot = async (file) => {
                if (options.element) await page.locator(options.element).screenshot({ path: path.join(OUT, file) });
                else await page.screenshot({ path: path.join(OUT, file), fullPage: options.full });
            };
            const shots = [fileName(pagePath, width, options.steps ? 0 : null)];
            await shoot(shots[0]);
            for (let step = 1; step <= options.steps; step++) {
                await page.keyboard.press(options.key);
                await page.waitForTimeout(options.motion ? 1200 : 250);
                shots.push(fileName(pagePath, width, step));
                await shoot(shots[shots.length - 1]);
            }
            console.log(`${width} ${pagePath}: ${shots.join(", ")}`);
            for (const error of errors) {
                problems++;
                console.log(`  console error: ${error}`);
            }
        }
        await context.close();
    }
    await browser.close();
    if (problems) process.exitCode = 1;
}

main().catch((error) => {
    console.error("screenshot: " + error.message);
    process.exit(1);
});
