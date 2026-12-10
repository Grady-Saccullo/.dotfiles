#!/bin/bash -e
# shellcheck source-path=SCRIPTDIR disable=SC2016

# Tests the merged-worktree cleanup (modules/applications/worktree-cleanup/README.md) on real git
# repositories with a stub gh and lsof, so GitHub is never asked. Run it as
# `/bin/bash -e tests/worktree-cleanup.sh`.
. "$(dirname "$0")/lib.sh"
trap remove_sandboxes EXIT

script=$framework_dir/modules/applications/worktree-cleanup/worktree-cleanup.sh
# The user's git config may sign commits or run hooks; these repositories use none of it.
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=test GIT_AUTHOR_EMAIL=test@example.com
export GIT_COMMITTER_NAME=test GIT_COMMITTER_EMAIL=test@example.com

# A sandbox with code/app, a repository whose main branch ignores node_modules and .env. The stub gh
# answers `pr list --head <branch>` from prs/<branch>.json and `api .../compare/<a>...<oid>` from
# compare-<oid>; the stub lsof reports each line of busy as a process's working directory.
function cleanup_sandbox() {
	new_sandbox
	sandbox=$(cd "$sandbox" && pwd -P)
	export SANDBOX=$sandbox
	mkdir "$sandbox/prs" "$sandbox/code"
	stub gh '
case "$1 $2" in
"pr list")
	while [[ $# -gt 0 ]]; do
		[[ $1 != --head ]] || branch=$2
		shift
	done
	if [[ -f "$SANDBOX/prs/${branch//\//_}.fail" ]]; then
		echo "HTTP 502" >&2
		exit 1
	fi
	cat "$SANDBOX/prs/${branch//\//_}.json" 2>/dev/null || echo "[]"
	;;
"api "*)
	oid=${2##*...}
	cat "$SANDBOX/compare-$oid" 2>/dev/null || exit 1
	;;
*) exit 1 ;;
esac'
	stub lsof 'sed "s/^/n/" "$SANDBOX/busy" 2>/dev/null || true'
	repo=$sandbox/code/app
	git init -q -b main "$repo"
	printf 'node_modules/\n.env\n.env.*\n' >"$repo/.gitignore"
	git -C "$repo" add .gitignore
	git -C "$repo" commit -qm init
}

# worktree <name> [git worktree add options]: a worktree at code/app-<name> on a new branch
# feat/<name> with one commit of its own.
function worktree() {
	local name=$1
	shift
	git -C "$repo" worktree add -q "$@" -b "feat/$name" "$sandbox/code/app-$name"
	commit "$name"
}

function commit() {
	echo "$RANDOM" >>"$sandbox/code/app-$1/file"
	git -C "$sandbox/code/app-$1" add file
	git -C "$sandbox/code/app-$1" commit -qm "change $1"
}

function head_of() { git -C "$sandbox/code/app-$1" rev-parse HEAD; }

# pr <name> <state> [oid]: the PR GitHub reports for feat/<name>, by default at its worktree's HEAD.
function pr() {
	local file="$sandbox/prs/feat_$1.json" entry
	entry=$(printf '{"number":%d,"state":"%s","headRefOid":"%s"}' "$((RANDOM % 900 + 100))" "$2" "${3:-$(head_of "$1")}")
	if [[ -f $file ]]; then
		"$real_jq" -c --argjson e "$entry" '. + [$e]' "$file" >"$file.new" && mv "$file.new" "$file"
	else
		echo "[$entry]" >"$file"
	fi
}

function cleanup() {
	PATH="$sandbox/bin:$PATH" /bin/bash -e "$script" "$@" >"$sandbox/out" 2>&1
}

function gone() { [[ ! -e "$sandbox/code/app-$1" ]]; }
function present() { [[ -d "$sandbox/code/app-$1" ]]; }
function said() { has "$sandbox/out" "$1"; }
function branch_exists() { git -C "$repo" rev-parse -q --verify "$1" >/dev/null; }

echo "removes worktrees whose merged PR holds all of their commits"
cleanup_sandbox
worktree merged
mkdir "$sandbox/code/app-merged/node_modules"
echo x >"$sandbox/code/app-merged/node_modules/dep"
pr merged MERGED

worktree behind
commit behind
pr behind MERGED
git -C "$sandbox/code/app-behind" reset -q --hard HEAD~1

worktree unfetched
missing_oid=1111111111111111111111111111111111111111
pr unfetched MERGED "$missing_oid"
echo ahead >"$sandbox/compare-$missing_oid"

worktree reopened
pr reopened CLOSED
pr reopened MERGED
cleanup "$sandbox/code"
check "removes a worktree at its merged PR's head, ignored node_modules and all" gone merged
check "removes a worktree behind its merged PR's head" gone behind
check "removes a worktree GitHub says its unfetched PR head contains" gone unfetched
check "removes a worktree when any of its PRs merged" gone reopened
check "keeps the branch" branch_exists feat/merged
check "reports each removal with its PR" said "removed $sandbox/code/app-merged (feat/merged, #"
check "reports the count" said "removed 4, kept 0 with a merged PR"
check "leaves the main worktree" test -f "$repo/.gitignore"

echo "keeps worktrees with anything the merged PR lacks"
cleanup_sandbox
worktree ahead
pr ahead MERGED
commit ahead
worktree diverged
diverged_oid=2222222222222222222222222222222222222222
pr diverged MERGED "$diverged_oid"
echo diverged >"$sandbox/compare-$diverged_oid"
worktree unknown
pr unknown MERGED 3333333333333333333333333333333333333333
worktree untracked
pr untracked MERGED
echo notes >"$sandbox/code/app-untracked/notes.md"
worktree modified
pr modified MERGED
echo edit >>"$sandbox/code/app-modified/file"
worktree secrets
pr secrets MERGED
echo TOKEN=x >"$sandbox/code/app-secrets/.env.local"
worktree busy
pr busy MERGED
mkdir "$sandbox/code/app-busy/src"
echo "$sandbox/code/app-busy/src" >"$sandbox/busy"
worktree open
pr open MERGED
pr open OPEN
WORKTREE_CLEANUP_KEEP=$'.env\n.env.*' cleanup "$sandbox/code"
check "keeps a worktree with commits after its PR's head" present ahead
check "says why" said "kept $sandbox/code/app-ahead: HEAD"
check "keeps a worktree GitHub says diverged from its PR" present diverged
check "keeps a worktree whose HEAD GitHub does not have" present unknown
check "keeps a worktree with untracked files" present untracked
check "keeps a worktree with uncommitted changes" present modified
check "says why" said "kept $sandbox/code/app-modified: it has uncommitted changes or untracked files"
check "keeps a worktree holding an ignored file that matches a keep pattern" present secrets
check "names the file" said "kept $sandbox/code/app-secrets: it holds .env.local"
check "keeps a worktree a running process is inside" present busy
check "keeps a worktree whose branch also has an open PR" present open
check "reports the count" said "removed 0, kept 8 with a merged PR"

echo "leaves worktrees without a merged PR alone, silently"
cleanup_sandbox
worktree nopr
worktree openonly
pr openonly OPEN
worktree closed
pr closed CLOSED
worktree locked
pr locked MERGED
git -C "$repo" worktree lock "$sandbox/code/app-locked"
git -C "$repo" worktree add -q --detach "$sandbox/code/app-detached"
worktree jj
pr jj MERGED
mkdir "$sandbox/code/app-jj/.jj"
worktree flaky
pr flaky MERGED
touch "$sandbox/prs/feat_flaky.fail"
cleanup "$sandbox/code"
check "keeps a worktree with no PR" present nopr
check "keeps a worktree with only an open PR" present openonly
check "keeps a worktree with only a closed PR" present closed
check "keeps a locked worktree" present locked
check "keeps a detached worktree" present detached
check "keeps a jj workspace" present jj
check "keeps a worktree when gh fails" present flaky
check "says gh failed" said "skipped $sandbox/code/app-flaky: gh pr list failed: HTTP 502"
check "reports nothing else" [ "$(grep -c "^kept" "$sandbox/out")" == 0 ]

echo "--dry-run removes nothing"
cleanup_sandbox
worktree merged
pr merged MERGED
cleanup --dry-run "$sandbox/code"
check "keeps the worktree" present merged
check "says it would remove it" said "would remove $sandbox/code/app-merged (feat/merged, #"
check "reports the count" said "would remove 1, kept 0 with a merged PR"

echo "roots"
cleanup_sandbox
worktree merged
pr merged MERGED
with "HOME=$sandbox" with "WORKTREE_CLEANUP_ROOTS=~/code" cleanup
check "come from WORKTREE_CLEANUP_ROOTS when none are given, with ~ expanded" gone merged
cleanup_sandbox
with WORKTREE_CLEANUP_ROOTS= cleanup || true
check "are required" said "no roots given"
cleanup "$sandbox/missing"
check "skip one that is not a directory" said "skipped $sandbox/missing: not a directory"
worktree inside
pr inside MERGED
cleanup "$repo"
check "can be a repository itself" gone inside

summary
