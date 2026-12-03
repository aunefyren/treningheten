#!/usr/bin/env node
// Screenshots pages of a running Treningheten (usually this harness) with headless Chromium,
// logged in, at desktop and phone widths, and reports console errors (a blocked inline style
// or script shows up there as a CSP violation). Used to check UI changes before a PR:
// see docs/conventions.md#checking-ui-changes.
//
//   node docker-test/screenshot.js /wrapped /statistics
//   node docker-test/screenshot.js --steps 14 /wrapped          # also press → 14 times
//   node docker-test/screenshot.js --email kari@test.local --base http://localhost:18010 /
//
// Options: --base URL (default http://localhost:$TT_PORT from docker-test/.env, else 8080),
// --email / --password (default the seeded admin), --out DIR (default docker-test/data/
// screenshots), --steps N and --key KEY (press KEY N times, a screenshot after each),
// --widths desktop,phone, --motion (keep animations; by default the page gets
// prefers-reduced-motion so nothing is caught mid-animation), --full (whole page).
//
// Playwright isn't a dependency of the repo. This finds it on the machine: a normal install,
// or the npx cache (~/.npm/_npx). If its own browser build isn't downloaded, it falls back to
// the newest Chromium headless shell in ~/.cache/ms-playwright.

const fs = require("fs");
const os = require("os");
const path = require("path");

const WIDTHS = {
    desktop: { width: 1280, height: 900 },
    phone: { width: 390, height: 844 }
};

function parseArgs(argv) {
    const options = { paths: [], steps: 0, key: "ArrowRight", widths: ["desktop", "phone"], motion: false, full: false };
    for (let i = 0; i < argv.length; i++) {
        const arg = argv[i];
        const value = () => argv[++i];
        if (arg === "--base") options.base = value();
        else if (arg === "--email") options.email = value();
        else if (arg === "--password") options.password = value();
        else if (arg === "--out") options.out = value();
        else if (arg === "--steps") options.steps = parseInt(value(), 10);
        else if (arg === "--key") options.key = value();
        else if (arg === "--widths") options.widths = value().split(",");
        else if (arg === "--motion") options.motion = true;
        else if (arg === "--full") options.full = true;
        else if (arg.startsWith("--")) throw new Error("unknown option " + arg);
        else options.paths.push(arg);
    }
    return options;
}

function harnessPort() {
    try {
        const env = fs.readFileSync(path.join(__dirname, ".env"), "utf8");
        const match = env.match(/^TT_PORT=(\d+)/m);
        if (match) return match[1];
    } catch (e) {
        // no .env: the harness hasn't been set up in this checkout
    }
    return "8080";
}

function loadPlaywright() {
    try {
        return require("playwright");
    } catch (e) {
        // not installed next to the repo; look in the npx cache
    }
    const cache = path.join(os.homedir(), ".npm", "_npx");
    if (fs.existsSync(cache)) {
        for (const entry of fs.readdirSync(cache)) {
            const candidate = path.join(cache, entry, "node_modules", "playwright");
            if (fs.existsSync(candidate)) return require(candidate);
        }
    }
    throw new Error("Playwright not found. Install it once with `npx playwright install chromium` (it lands in the npx cache).");
}

function installedHeadlessShell() {
    const root = path.join(os.homedir(), ".cache", "ms-playwright");
    if (!fs.existsSync(root)) return null;
    const builds = fs.readdirSync(root)
        .filter((name) => /^chromium_headless_shell-\d+$/.test(name))
        .sort((a, b) => Number(b.split("-")[1]) - Number(a.split("-")[1]));
    for (const build of builds) {
        const binary = path.join(root, build, "chrome-headless-shell-linux64", "chrome-headless-shell");
        if (fs.existsSync(binary)) return binary;
    }
    return null;
}

async function launch(chromium) {
    try {
        return await chromium.launch();
    } catch (e) {
        if (!/Executable doesn't exist/.test(e.message)) throw e;
        const binary = installedHeadlessShell();
        if (!binary) throw e;
        return chromium.launch({ executablePath: binary });
    }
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
    const base = (options.base || "http://localhost:" + harnessPort()).replace(/\/$/, "");
    const out = options.out || path.join(__dirname, "data", "screenshots");
    fs.mkdirSync(out, { recursive: true });

    const token = await accessToken(base, options.email || "admin@test.local", options.password || "Password123");
    const { chromium } = loadPlaywright();
    const browser = await launch(chromium);
    let problems = 0;

    for (const width of options.widths) {
        const viewport = WIDTHS[width];
        if (!viewport) throw new Error("unknown width " + width + "; use desktop or phone");
        const context = await browser.newContext({ viewport, reducedMotion: options.motion ? "no-preference" : "reduce" });
        await context.addCookies([{ name: "treningheten", value: token, url: base }]);
        const page = await context.newPage();
        const errors = [];
        page.on("console", (message) => { if (message.type() === "error") errors.push(message.text()); });
        page.on("pageerror", (error) => errors.push(error.message));

        for (const pagePath of options.paths) {
            errors.length = 0;
            await page.goto(base + pagePath, { waitUntil: "networkidle" });
            await page.waitForTimeout(500);
            const shots = [fileName(pagePath, width, options.steps ? 0 : null)];
            await page.screenshot({ path: path.join(out, shots[0]), fullPage: options.full });
            for (let step = 1; step <= options.steps; step++) {
                await page.keyboard.press(options.key);
                await page.waitForTimeout(options.motion ? 1200 : 250);
                shots.push(fileName(pagePath, width, step));
                await page.screenshot({ path: path.join(out, shots[shots.length - 1]), fullPage: options.full });
            }
            console.log(`${width} ${pagePath}: ${shots.length} screenshot(s) in ${out}`);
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
