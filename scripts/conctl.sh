#!/usr/bin/env bash
# conctl drives the servers of the Fractal test tree by hand: what their pages
# do not offer yet, and what is quicker typed than clicked. `make fractal-up`
# starts the tree it talks to.
#
#   conctl.sh urls                            where each server's pages are, and the sign-in
#   conctl.sh setup [server...]               first run: the administrator, printers ask first
#   conctl.sh status <server>                 its place in the tree, its parent and the servers below
#   conctl.sh links <server>                  GET /api/v1/links in full
#   conctl.sh pending <server>                servers below waiting for admission
#   conctl.sh approve <server> <below>        admit a waiting server below
#   conctl.sh reject <server> <below>         refuse a waiting server below
#   conctl.sh revoke <server> <below>         take an admitted server's admission away
#   conctl.sh tree <server> [path]            the nodes below as the Fractal module sees them
#   conctl.sh registrations <server>          printers waiting for approval
#   conctl.sh approve-printers <server>       approve every waiting printer
#   conctl.sh devices <server>                the printers the server has
#   conctl.sh add-printer <server> [model] [serial]   start one more simulated printer
#   conctl.sh get <server> <path>             any API call, signed in
#   conctl.sh post <server> <path> [json]     any API call, signed in
#
# A server is a name from the tree (hq, brno, praha, zabovresky, vinohrady) or
# the URL of any other Connect server. The host ports are the ones
# docker/fractal-fixture/fractal-fixture.local.yml reads, FRACTAL_<SERVER>_PORT
# included. CONCTL_USER and CONCTL_PASSWORD name another account, and
# CONCTL_PROJECT the compose project add-printer starts a printer in.
#
# It needs curl and jq, and docker for add-printer.
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)

USERNAME=${CONCTL_USER:-test}
PASSWORD=${CONCTL_PASSWORD:-tttttttt}
PROJECT=${CONCTL_PROJECT:-prusa-connect-fractal-manual}
# The first-run code the configuration in fractal-fixture.yml fixes.
SETUP_CODE=fractal-fixture-2026
FRACTAL=/api/v1/modules/com.github.aux.prusa3d.fractal-link
SERVERS=(hq brno praha zabovresky vinohrady)

die() {
	echo "conctl: $*" >&2
	exit 2
}

# base is where a server answers. A name of the tree gets a host name of its
# own: a browser keeps cookies per host and not per port, so on 127.0.0.1 the
# servers would overwrite each other's session.
base() {
	case $1 in
	http://* | https://*) echo "${1%/}" ;;
	hq) echo "http://hq.localhost:${FRACTAL_HQ_PORT:-18300}" ;;
	brno) echo "http://brno.localhost:${FRACTAL_BRNO_PORT:-18301}" ;;
	praha) echo "http://praha.localhost:${FRACTAL_PRAHA_PORT:-18302}" ;;
	zabovresky) echo "http://zabovresky.localhost:${FRACTAL_ZABOVRESKY_PORT:-18303}" ;;
	vinohrady) echo "http://vinohrady.localhost:${FRACTAL_VINOHRADY_PORT:-18304}" ;;
	*) die "'$1' is no server of the tree (${SERVERS[*]}) and no URL" ;;
	esac
}

JAR=$(mktemp)
trap 'rm -f "$JAR"' EXIT INT TERM
SIGNED_IN=

# api calls one server as the account, signing in on the first call. It prints
# the answer, and fails with the answer on stderr when it is not a success.
api() {
	local server=$1 method=$2 path=$3 body=${4:-}
	# Outside $(...), so an unknown server ends the script and not a subshell.
	base "$server" > /dev/null

	if [ "$SIGNED_IN" != "$server" ]; then
		curl -fsS -c "$JAR" -X POST "$(base "$server")/api/v1/auth/login" \
			-H 'Content-Type: application/json' \
			-d "$(jq -nc --arg u "$USERNAME" --arg p "$PASSWORD" '{username: $u, password: $p}')" > /dev/null ||
			die "signing in to $server as $USERNAME failed. Has it been set up? conctl.sh setup $server"
		SIGNED_IN=$server
	fi

	local args=(-sS -b "$JAR" -X "$method" -w '\n%{http_code}')
	if [ -n "$body" ]; then
		args+=(-H 'Content-Type: application/json' -d "$body")
	fi

	local out code
	out=$(curl "${args[@]}" "$(base "$server")$path")
	code=${out##*$'\n'}
	out=${out%$'\n'*}

	if [ "${code:0:1}" != 2 ]; then
		echo "conctl: $method $path on $server answered $code" >&2
		[ -n "$out" ] && printf '%s\n' "$out" | (jq . 2> /dev/null || cat) >&2
		return 1
	fi

	if [ -n "$out" ]; then
		printf '%s\n' "$out" | (jq . 2> /dev/null || cat)
	fi
}

setup_one() {
	local server=$1 state
	base "$server" > /dev/null

	if ! state=$(curl -fsS "$(base "$server")/api/v1/setup" 2> /dev/null | jq -r .state); then
		echo "$server: not reachable on $(base "$server"), skipped"
		return 0
	fi

	if [ "$state" = done ]; then
		echo "$server: first run already done"
		return 0
	fi

	curl -fsS -X POST "$(base "$server")/api/v1/setup" \
		-H 'Content-Type: application/json' \
		-d "$(jq -nc --arg c "$SETUP_CODE" --arg u "$USERNAME" --arg p "$PASSWORD" \
			'{code: $c, mode: "required", admission: "ask", account: {username: $u, password: $p}}')" |
		jq -r --arg s "$server" '"\($s): \(.state), printers: \(.admission)"'
}

need() {
	[ "$1" -ge "$2" ] || die "$cmd needs $3. conctl.sh help lists the commands."
}

cmd=${1:-help}
shift || true

case $cmd in
urls)
	for s in "${SERVERS[@]}"; do printf '%-11s %s\n' "$s" "$(base "$s")"; done
	echo "sign in as $USERNAME / $PASSWORD, the first-run code is $SETUP_CODE"
	;;
setup)
	targets=("$@")
	[ ${#targets[@]} -eq 0 ] && targets=("${SERVERS[@]}")
	for s in "${targets[@]}"; do setup_one "$s"; done
	;;
links)
	need $# 1 "a server"
	api "$1" GET /api/v1/links
	;;
status)
	need $# 1 "a server"
	api "$1" GET /api/v1/links | jq -r '
		.items[] |
		"link \(.name): \(if .running then "running" else "NOT running" end), \(.mode // "-"), enrolment \(.enrolment // "-")",
		"  place in tree: \(.node_path // "(not joined yet)")",
		(if .uplink then
			"  parent:        \(.uplink.state) \(.uplink.address // "")\(if .uplink.reason then " (" + .uplink.reason + ")" else "" end)"
		else
			"  parent:        none (root)"
		end),
		([.nodes[]? | select(.role == "child")] as $below |
		if ($below | length) == 0 then
			"  below:         none"
		else
			"  below:",
			($below[] |
				"    \(.path // .id)  \(.admission)  \(if .alive then "alive" else "NOT alive" end)\(if .latency_ms then "  \(.latency_ms)ms" else "" end)")
		end)'
	;;
pending)
	need $# 1 "a server"
	api "$1" GET /api/v1/links | jq '[.. | objects | select(.admission? == "pending")]'
	;;
approve | reject | revoke)
	need $# 2 "a server and the server below it"
	api "$1" POST "/api/v1/links/fractal/nodes/$2/$cmd"
	;;
tree)
	need $# 1 "a server"
	if [ -n "${2:-}" ]; then
		api "$1" GET "$FRACTAL/nodes/$(jq -rn --arg p "$2" '$p | @uri')?limit=500"
	else
		api "$1" GET "$FRACTAL/nodes"
	fi
	;;
registrations)
	need $# 1 "a server"
	api "$1" GET /api/v1/registrations
	;;
approve-printers)
	need $# 1 "a server"
	codes=$(api "$1" GET /api/v1/registrations | jq -r '.. | objects | select(has("code")) | .code' | sort -u)
	[ -z "$codes" ] && echo "$1: no printer is waiting"
	for c in $codes; do
		api "$1" POST "/api/v1/registrations/$c/approve" > /dev/null && echo "$1: approved $c"
	done
	;;
devices)
	need $# 1 "a server"
	api "$1" GET /api/v1/devices
	;;
add-printer)
	need $# 1 "a server of the tree"
	server=$1
	base "$server" > /dev/null
	case $server in http*) die "add-printer starts a printer in the tree, so it takes a server's name" ;; esac
	model=${2:-MK4S}
	serial=${3:-$(printf '%s' "$server" | tr '[:lower:]' '[:upper:]')-$(date +%H%M%S)}
	# The printer service of the server's site, which every site has and
	# which runs nothing until it is given these arguments. Each server of
	# the tree is in a site named after it.
	docker compose -p "$PROJECT" -f "$ROOT/docker-compose.fractal.yml" run -d --rm --no-deps \
		"fractal-printer-in-$server" \
		-url "http://fractal-$server:8080" -model "$model" -serial "$serial" -cameras=false
	echo "started $model $serial-0000 on $server. Approve it on $(base "$server")/printers/add or: conctl.sh approve-printers $server"
	;;
get)
	need $# 2 "a server and a path"
	api "$1" GET "$2"
	;;
post)
	need $# 2 "a server and a path"
	api "$1" POST "$2" "${3:-}"
	;;
help | -h | --help)
	awk 'NR > 1 && !/^#/ { exit } NR > 1 { sub(/^# ?/, ""); print }' "$0"
	;;
*)
	die "unknown command '$cmd'. conctl.sh help lists the commands."
	;;
esac
