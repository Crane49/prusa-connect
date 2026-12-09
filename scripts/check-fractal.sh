#!/bin/sh
# The Fractal lane: several Connect servers joined by Fractal, each in a
# container, with simulated printers, driven in a real Chromium.
#
# What it does, in order:
#
#   1. builds the server image of this checkout, which every server of the
#      tree in docker-compose.fractal.yml runs as it is, and the image of the
#      printer simulator
#   2. builds the three packages the tests import and installs the
#      application's dependencies, which carry vitest and Playwright
#   3. runs frontend/test/fractal. Its global setup starts the tree once,
#      prepares it, and removes it after the last test. Each server of the
#      tree is in a site of its own, behind a router that drops whatever the
#      rules in docker/fractal-fixture/fractal-fixture.yml do not allow, and
#      a test fails when a router dropped anything it did not expect
#
# PCL_FRACTAL_KEEP=1 leaves the tree running after the lane, to look at it in a
# browser. `docker compose -p prusa-connect-fractal -f docker-compose.fractal.yml
# --profile later down -v` removes it then. PCL_FRACTAL_PROJECT names another
# compose project, and FRACTAL_<SERVER>_PORT another host port, so two runs can
# stand beside each other.
#
# The tree a test left behind is the tree after the tests. `make fractal-up`
# starts it with nothing set up and nothing run over it, to click through by
# hand, and `make fractal-down` removes it.
#
# It needs Docker with compose, pnpm and node. It starts nothing outside the
# compose project it names.
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT" || exit 1

APP_DIR=frontend
LIBRARY_DIR=packages/svelte
CLIENT_SDK_DIR=packages/typescript
FRACTAL_CLIENT_DIR=packages/fractal/client

CI=true
export CI

for tool in docker pnpm node; do
	if ! command -v "$tool" > /dev/null 2>&1; then
		echo "FAIL  $tool is not on PATH, and this lane needs it."
		exit 1
	fi
done

WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT INT TERM

STEPS=0
step() {
	WHAT=$1
	shift
	STEPS=$((STEPS + 1))

	printf '%2d. %s...\n' "$STEPS" "$WHAT"

	if "$@" > "$WORK/step.log" 2>&1; then
		return 0
	fi

	echo "FAIL  $WHAT"
	cat "$WORK/step.log"
	exit 1
}

echo "=== The Fractal tree ==="

step "the server image builds" \
	docker compose -f docker-compose.yml build prusa-connect

step "the images of the tree build" \
	docker compose -f docker-compose.fractal.yml --profile later build

# The tests import the SDK and the Fractal module's client through their dist
# folders. They are built every time, because an old dist would test old code.
step "the client SDK builds" sh -c \
	"cd '$CLIENT_SDK_DIR' && pnpm install --frozen-lockfile && pnpm run build"

step "the component library installs" sh -c \
	"cd '$LIBRARY_DIR' && pnpm install --frozen-lockfile"

step "the Fractal module's client builds" sh -c \
	"cd '$FRACTAL_CLIENT_DIR' && pnpm install --frozen-lockfile && pnpm run build"

step "the application installs" sh -c \
	"cd '$APP_DIR' && pnpm install --frozen-lockfile"

step "the Chromium the tests drive is there" sh -c \
	"cd '$APP_DIR' && pnpm exec playwright install chromium"

echo "=== The tests, over one tree ==="
cd "$APP_DIR"
pnpm exec vitest run --config test/fractal/vitest.config.ts
