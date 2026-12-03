#!/bin/sh
# Screenshots pages of this harness in the pinned Playwright container (screenshot/), at
# desktop and phone widths, logged in as the seeded admin. PNGs land in data/screenshots/.
# See docs/conventions.md#checking-ui-changes.
#
#   ./docker-test/screenshot.sh /wrapped /statistics
#   ./docker-test/screenshot.sh --steps 14 /wrapped        # also press → and shoot each step
#   ./docker-test/screenshot.sh --email kari@test.local --widths phone /
#
# Options are documented at the top of screenshot/screenshot.js.
set -eu
cd "$(dirname "$0")"

[ -f .env ] || { echo "screenshot: no .env; run ./setup.sh and start the harness first" >&2; exit 1; }
mkdir -p data/screenshots

# Run as the invoking user so the PNGs aren't root-owned. On a rootless daemon setup.sh
# sets TT_CONTAINER_USER=0:0, where container root already is the invoking user.
user=$(sed -n 's/^TT_CONTAINER_USER=//p' .env)
[ -n "$user" ] || user="$(id -u):$(id -g)"

status=0
docker compose --profile screenshot run --rm -T --build --quiet-build --quiet-pull --user "$user" screenshot "$@" || status=$?
echo "Screenshots in docker-test/data/screenshots/"
exit "$status"
