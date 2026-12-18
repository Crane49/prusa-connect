#!/bin/sh
# Runs a build only when something it reads is newer than the last build that
# worked. The Makefile calls it for the client SDK, the component library, the
# Fractal client, the web app and the embedded copy of the web app, so a second
# `make demo` does not build all five again.
#
#   sh scripts/build-if-stale.sh [-x PATTERN]... [-e OUTPUT]... LABEL STAMP INPUT... -- COMMAND...
#
#   LABEL    what is built, in a sentence: "the client SDK"
#   STAMP    a file this script writes after COMMAND succeeds
#   INPUT    a file or a directory the build reads. node_modules is never searched
#   -x       a `find -path` pattern for a file to leave out, such as an output
#            the build writes inside an input directory
#   -e       a file the build writes. The build runs when one is missing, so a
#            deleted dist/ is built again even though the stamp is there
#   COMMAND  the build, run from the repository root
#
# The build runs when the stamp is missing, when an output is missing, when any
# input is newer than the stamp, when the list of input files changed, or when
# FORCE=1. The stamp is touched before COMMAND starts, so a file saved while
# the build runs is newer than the stamp and the next run builds again. A failed
# build deletes the stamp. Beside the stamp, STAMP.files holds the sorted list
# of input files the build started with.
#
# The inputs have to be every file the build reads. A file left out here is a
# file whose edit gives a stale build and no warning, so name a whole directory
# and exclude the outputs with -x.
#
# The whole run is one function, called on the last line, so the shell parses
# this file to its end before executing any of it.
main() {

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT" || exit 1

IGNORE=''
OUTPUTS=''
NL='
'

while [ $# -gt 0 ]; do
	case $1 in
		-x) IGNORE="$IGNORE$2$NL"; shift 2 ;;
		-e) OUTPUTS="$OUTPUTS$2$NL"; shift 2 ;;
		*) break ;;
	esac
done

LABEL=$1
STAMP=$2
shift 2

INPUTS=''
while [ $# -gt 0 ] && [ "$1" != -- ]; do
	INPUTS="$INPUTS$1$NL"
	shift
done
[ "$1" = -- ] || { echo "FAIL  build-if-stale.sh: no -- before the command"; exit 2; }
shift

# keep reads file names and prints those no -x pattern excludes. The globs in
# IGNORE are matched by `case`, so globbing is off while the list is split.
keep() {
	set -f
	IFS=$NL
	while IFS= read -r file; do
		skip=0
		for pattern in $IGNORE; do
			case $file in
				$pattern) skip=1; break ;;
			esac
		done
		[ "$skip" = 0 ] && echo "$file"
	done
}

# inputs prints every input file, sorted. node_modules is never entered.
inputs() {
	(
		set -f
		IFS=$NL
		for input in $INPUTS; do
			find "$input" -name node_modules -prune -o -type f -print 2> /dev/null
		done
	) | keep | LC_ALL=C sort
}

# why prints the first reason the build has to run, and nothing when it does
# not. A file newer than the stamp covers an edit. The saved list of input
# files covers what a timestamp cannot see: a deleted file, a renamed one, and
# a file that arrives with an old modification time, as a checkout does.
why() {
	[ "${FORCE:-0}" = 1 ] && { echo "FORCE=1"; return; }
	[ -f "$STAMP" ] || { echo "no earlier build"; return; }
	[ -f "$STAMP.files" ] || { echo "no list of inputs from an earlier build"; return; }

	(
		set -f
		IFS=$NL
		for output in $OUTPUTS; do
			[ -e "$output" ] || { echo "$output is missing"; exit; }
		done
		for input in $INPUTS; do
			[ -e "$input" ] || { echo "$input is missing"; exit; }
		done
	) | head -1 | grep . && return

	for input in $INPUTS; do
		newer=$(find "$input" -name node_modules -prune -o -type f -newer "$STAMP" -print 2> /dev/null |
			keep | head -1)
		[ -n "$newer" ] && { echo "$newer changed"; return; }
	done

	inputs > "$STAMP.now"
	if ! cmp -s "$STAMP.now" "$STAMP.files"; then
		rm -f "$STAMP.now"
		echo "the list of input files changed"
		return
	fi
	rm -f "$STAMP.now"
}

REASON=$(why)
if [ -z "$REASON" ]; then
	echo "OK    $LABEL is up to date, FORCE=1 builds it anyway"
	exit 0
fi

echo "Building $LABEL ($REASON)..."
mkdir -p "$(dirname "$STAMP")"
rm -f "$STAMP" "$STAMP.files"
touch "$STAMP.start"
inputs > "$STAMP.files.start"

if ! "$@"; then
	rm -f "$STAMP.start" "$STAMP.files.start"
	exit 1
fi

mv "$STAMP.files.start" "$STAMP.files"
mv "$STAMP.start" "$STAMP"
echo "OK    $LABEL built"

}

main "$@"
