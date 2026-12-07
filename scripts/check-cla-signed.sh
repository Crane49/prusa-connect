#!/usr/bin/env bash
# Fails when an author of a pull request's commits has not signed CLA.md, so
# the pipelines of an unsigned pull request stop at their first job instead of
# running for nothing.
#
# The signatures are the ones .github/workflows/cla.yml records in
# signatures/cla.json on the branch cla-signatures. That workflow is the check
# a merge waits for. This script only spends no runner time before it passes,
# and .github/workflows/cla.yml starts the failed runs again once everybody has
# signed.
#
# Usage: GH_TOKEN=... check-cla-signed.sh <owner/repo> <pull request number>
#
# An author GitHub links to no account cannot be matched to a signature, so it
# fails too. Bots sign nothing, as in cla.yml.
#
# A fork also accepts the signatures its parent repository recorded. Merging
# the parent's commits into a fork brings their authors in, and those authors
# signed CLA.md in the parent, not in the fork.
set -euo pipefail

REPO="${1:?usage: $0 <owner/repo> <pull request number>}"
PR="${2:?usage: $0 <owner/repo> <pull request number>}"

# No file yet means nobody has signed. Any other failure to read it stops the
# check, because a check that cannot read the list must not pass.
err=$(mktemp)
trap 'rm -f "$err"' EXIT

# signers prints the names signatures/cla.json on the branch cla-signatures of
# a repository holds, one to a line.
signers() {
	local json
	if ! json=$(gh api "repos/$1/contents/signatures/cla.json?ref=cla-signatures" --jq .content 2>"$err"); then
		if grep -q "Not Found" "$err"; then
			return 0
		fi
		cat "$err" >&2
		echo "::error::could not read signatures/cla.json on the branch cla-signatures of $1"
		return 1
	fi
	if [ -n "$json" ]; then
		printf '%s' "$json" | base64 -d | jq -r '.signedContributors[].name'
	fi
}

signed=$(signers "$REPO")

if ! parent=$(gh api "repos/$REPO" --jq '.parent.full_name // empty' 2>"$err"); then
	cat "$err" >&2
	echo "::error::could not ask GitHub whether $REPO is a fork"
	exit 1
fi
# A plain assignment, so that set -e stops the check when the list of the
# parent cannot be read.
if [ -n "$parent" ]; then
	parent_signed=$(signers "$parent")
	signed=$(printf '%s\n%s' "$signed" "$parent_signed")
fi

authors=$(gh api --paginate "repos/$REPO/pulls/$PR/commits" \
	--jq '.[] | .author.login // ("an unlinked author, " + .commit.author.email)' | sort -u)

missing=()
while IFS= read -r author; do
	[ -n "$author" ] || continue
	# A bot is skipped whether GitHub links its commit to the bot account or
	# leaves only the bot's noreply address, as it does for some commits that
	# github-actions[bot] makes in a workflow.
	case "$author" in
	*"[bot]") continue ;;
	"an unlinked author, "*"[bot]@users.noreply.github.com") continue ;;
	esac
	if ! grep -qxF "$author" <<<"$signed"; then
		missing+=("$author")
	fi
done <<<"$authors"

if [ "${#missing[@]}" -gt 0 ]; then
	for author in "${missing[@]}"; do
		echo "::error::$author has not signed the contributor licence agreement"
	done
	echo "Sign it in the pull request with the comment the CLA check asks for, see CONTRIBUTING.md." >&2
	echo "The pipelines start again once everybody has signed." >&2
	exit 1
fi
echo "every author of pull request #$PR has signed the contributor licence agreement"
