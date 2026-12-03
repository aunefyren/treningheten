# The harness's headless browser: Microsoft's Playwright image (Chromium, its system
# libraries and fonts, emoji included) plus the matching Playwright npm package, which the
# image doesn't ship. Both versions are pinned here and must stay equal: the package only
# drives the browser build it was released with. Upgrade by bumping both in one PR.
FROM mcr.microsoft.com/playwright:v1.65.2-noble

RUN npm install -g playwright@1.65.2 && npm cache clean --force

# Global packages aren't on require()'s path by default.
ENV NODE_PATH=/usr/lib/node_modules
