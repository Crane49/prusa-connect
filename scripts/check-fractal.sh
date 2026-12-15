#!/bin/sh
# The Fractal suites: tests over trees of Connect servers joined by Fractal,
# each server in a container, with simulated printers, driven in a real
# Chromium.
#
# A suite is a folder in frontend/test/fractal/suites/, and the tree it runs
# over is its own business: its suite.ts names it. SUITE=<suite> runs one
# suite, SUITE=<suite>,<suite> several, and with no SUITE every suite runs.
# The suites run at the same time, each over a tree of its own.
#
# What it does, in order:
#
#   1. builds the server image of this checkout, which every server of every
#      tree runs as it is
#   2. builds the three packages the tests import and installs the
#      application's dependencies, which carry vitest and Playwright
#   3. runs the suites in frontend/test/fractal. The global setup builds the
#      rest of the trees, starts and prepares a tree for each suite, and
#      removes them after the last test. Each server of a tree is in a site of
#      its own, behind a router that drops whatever the rules of the tree do
#      not allow, and a test fails when a router dropped anything it did not
#      expect
#
# The tree of a suite runs under the compose project
# prusa-connect-fractal-<suite>, and Docker picks free host ports for its
# servers. PCL_FRACTAL_KEEP=1 leaves the trees running after the run, to look
# at them in a browser: `docker compose -p prusa-connect-fractal-<suite> port
# fractal-hq 8080` says where hq answers, and `docker compose -p
# prusa-connect-fractal-<suite> down -v` removes the tree. PCL_FRACTAL_PROJECT
# names another prefix for the projects, so two runs can stand beside each
# other.
#
# The tree a test left behind is the tree after the tests. `make fractal-up`
# starts the basic tree with nothing set up and nothing run over it, to click
# through by hand, and `make fractal-down` removes it.
#
# It needs Docker with compose, pnpm and node. It starts nothing outside the
# compose projects it names.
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

echo "=== The Fractal trees ==="

step "the server image builds" \
	docker compose -f docker-compose.yml build prusa-connect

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

# Each suite named in SUITE is a project of the vitest config.
set --
SUITE=${SUITE:-}
if [ -n "$SUITE" ]; then
	echo "=== The suites $SUITE ==="
	OLD_IFS=$IFS
	IFS=,
	for suite in $SUITE; do
		set -- "$@" --project "$suite"
	done
	IFS=$OLD_IFS
else
	echo "=== Every suite ==="
fi
cd "$APP_DIR"
pnpm exec vitest run --config test/fractal/vitest.config.ts "$@"
