#!/bin/sh
# Runs the demo and rebuilds and restarts it when a source file of the root
# module changes. `make watch` runs it after the web app is built.
#
#   WATCH_BUILD='go build -o "$WATCH_OUT" ./cmd/demo' sh scripts/watch-demo.sh BINARY ARGS...
#
#   WATCH_BUILD  a shell command that writes the program to the path in
#                $WATCH_OUT
#   BINARY       where the running program is kept
#   ARGS         the arguments BINARY starts with
#
# It polls once a second with `find -newer`, so it needs no file-watching tool
# and runs the same in Git Bash on Windows. A new build goes to a file beside
# BINARY, and only a build that worked replaces the running program. A build
# that fails prints its output and leaves the old program running, until the
# next edit. Ctrl+C stops the program and the loop.
#
# Every file under cmd/, internal/, adapters/, sdk/, tools/ and config/ counts,
# and so do go.mod and go.sum, because the demo embeds non-Go files such as the
# dev tools' scripts and the API reference page. The web app is not watched, so
# a change to it needs `make embed-app` and a restart.
#
# The whole run is one function, called on the last line, so the shell parses
# this file to its end before executing any of it.
main() {

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT" || exit 1

[ -n "${WATCH_BUILD:-}" ] || { echo "FAIL  WATCH_BUILD names no build command"; exit 2; }
[ $# -gt 0 ] || { echo "FAIL  watch-demo.sh needs the program to run"; exit 2; }

BINARY=$1
shift

WATCH_OUT=$BINARY.next
export WATCH_OUT
STAMP=$BINARY.watch-stamp
PID=''

# changed prints the first watched file newer than the stamp. Every kind of file
# counts, because the demo embeds scripts, pages and version files as well as
# compiling Go. node_modules, dist, the web app copy under appdist and the
# overlay a core run writes under config/config.d are not sources.
changed() {
	find cmd internal adapters sdk tools config go.mod go.sum -type f \
		! -path '*/node_modules/*' ! -path '*/dist/*' ! -path '*/appdist/*' ! -path 'config/config.d/*' \
		! -name '*~' ! -name '*.swp' ! -name '*.swx' ! -name '.#*' \
		-newer "$STAMP" -print 2> /dev/null | head -1
}

# stop asks the running program to stop, waits up to ten seconds, then kills it.
stop() {
	[ -n "$PID" ] || return 0

	kill "$PID" 2> /dev/null
	waited=0
	while kill -0 "$PID" 2> /dev/null && [ "$waited" -lt 100 ]; do
		sleep 0.1
		waited=$((waited + 1))
	done
	kill -9 "$PID" 2> /dev/null
	wait "$PID" 2> /dev/null
	PID=''
}

cleanup() {
	stop
	rm -f "$STAMP" "$WATCH_OUT"
	exit 0
}
trap cleanup INT TERM

# build runs the build. It answers false, with the output printed, when the
# build fails.
build() {
	rm -f "$WATCH_OUT"
	sh -c "$WATCH_BUILD"
}

# start puts a built program in place of the running one and runs it.
start() {
	stop
	mv -f "$WATCH_OUT" "$BINARY"
	"$BINARY" "$@" &
	PID=$!
}

touch "$STAMP"
echo "Building the demo..."
if ! build; then
	echo "FAIL  the first build failed, so there is nothing to run."
	rm -f "$STAMP"
	exit 1
fi
start "$@"
echo "Watching for changes to source files. Ctrl+C stops the demo."

while :; do
	sleep 1

	# The program exited by itself, a crash or a normal stop: say so and wait
	# for the next edit instead of ending the loop.
	if [ -n "$PID" ] && ! kill -0 "$PID" 2> /dev/null; then
		wait "$PID" 2> /dev/null
		echo "The demo exited with status $?. Waiting for a change."
		PID=''
	fi

	file=$(changed)
	[ -n "$file" ] || continue

	# The stamp is touched before the build, so an edit saved during the build
	# is newer than it and triggers the next one.
	touch "$STAMP"
	echo "Changed: $file. Building the demo..."
	if build; then
		echo "Restarting the demo."
		start "$@"
	else
		echo "FAIL  the build failed, so the demo keeps running as it was. Waiting for the next change."
	fi
done

}

main "$@"
