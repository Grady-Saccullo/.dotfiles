# shellcheck shell=bash
# Removes linked git worktrees whose branch has a merged GitHub PR and that hold nothing the PR lacks.
# Run as `bash -e worktree-cleanup.sh [--dry-run] [root...]`. See ./README.md for the rules.

function usage() {
	cat <<'EOF'
Usage: worktree-cleanup [--dry-run] [root...]

Removes the linked worktrees of every git repository in each root (the root itself and the
directories directly in it) whose branch has a merged GitHub PR, when the worktree has no
uncommitted or untracked files, no ignored file matching $WORKTREE_CLEANUP_KEEP, no running
process inside it, and its HEAD is part of the merged PR. Branches are kept.

  -n, --dry-run   print what would be removed, remove nothing
  root...         directories to scan; defaults to $WORKTREE_CLEANUP_ROOTS (one per line)
EOF
}

dry_run=false
roots=()
for arg in "$@"; do
	case $arg in
	-n | --dry-run) dry_run=true ;;
	-h | --help)
		usage
		exit 0
		;;
	-*)
		echo "worktree-cleanup: unknown option $arg" >&2
		usage >&2
		exit 2
		;;
	*) roots+=("$arg") ;;
	esac
done
if [[ ${#roots[@]} == 0 ]]; then
	while IFS= read -r root; do
		[[ -z $root ]] || roots+=("$root")
	done <<<"${WORKTREE_CLEANUP_ROOTS:-}"
fi
if [[ ${#roots[@]} == 0 ]]; then
	echo "worktree-cleanup: no roots given" >&2
	exit 2
fi

keep=()
while IFS= read -r pattern; do
	[[ -z $pattern ]] || keep+=("$pattern")
done <<<"${WORKTREE_CLEANUP_KEEP:-}"

export GH_NO_UPDATE_NOTIFIER=1
status_file=$(mktemp "${TMPDIR:-/tmp}/worktree-cleanup.XXXXXX")
error_file=$(mktemp "${TMPDIR:-/tmp}/worktree-cleanup.XXXXXX")
trap 'rm -f "$status_file" "$error_file"' EXIT

# The working directory of every running process: a shell, editor or agent may still be inside one.
busy=$(lsof -w -d cwd -Fn 2>/dev/null | sed -n 's/^n//p' || true)

if $dry_run; then verb="would remove"; else verb="removed"; fi
removed=0
kept=0

function in_use() {
	local dir
	while IFS= read -r dir; do
		[[ $dir != "$1" && $dir != "$1"/* ]] || return 0
	done <<<"$busy"
	return 1
}

# contained <repo> <head> <oid>: <head> is <oid> or one of its ancestors.
function contained() {
	local repo=$1 head=$2 oid=$3 status
	[[ $head != "$oid" ]] || return 0
	if git -C "$repo" cat-file -e "$oid^{commit}" 2>/dev/null; then
		git -C "$repo" merge-base --is-ancestor "$head" "$oid"
		return
	fi
	# The PR head was never fetched here, so GitHub compares; a HEAD it does not have fails too.
	status=$(cd "$repo" && gh api "repos/{owner}/{repo}/compare/$head...$oid" --jq .status 2>/dev/null) || return 1
	[[ $status == identical || $status == ahead ]]
}

# blocker <worktree>: prints why the worktree's files must stay, or nothing.
function blocker() {
	local record path name pattern
	if ! git -C "$1" status --porcelain -z --ignored --untracked-files=normal >"$status_file" 2>/dev/null; then
		echo "git status failed"
		return
	fi
	while IFS= read -r -d '' record; do
		if [[ $record != '!! '* ]]; then
			echo "it has uncommitted changes or untracked files"
			return
		fi
		path=${record#!! }
		path=${path%/}
		name=${path##*/}
		for pattern in "${keep[@]}"; do
			# shellcheck disable=SC2053 # the pattern is a glob
			if [[ $path == $pattern || $name == $pattern ]]; then
				echo "it holds $path"
				return
			fi
		done
	done <"$status_file"
}

function keep_worktree() {
	kept=$((kept + 1))
	echo "kept $1: $2"
}

function check_worktree() {
	local repo=$1 path=$2 head=$3 branch=$4 flag=$5 prs open merged number oid found='' reason
	[[ -n $branch && -z $flag && -d $path && ! -e $path/.jj ]] || return 0
	if ! prs=$(cd "$repo" && gh pr list --head "$branch" --state all --limit 100 --json number,state,headRefOid 2>"$error_file"); then
		echo "skipped $path: gh pr list failed: $(head -n 1 "$error_file")"
		return 0
	fi
	open=$(jq '[.[] | select(.state == "OPEN")] | length' <<<"$prs")
	merged=$(jq -r '.[] | select(.state == "MERGED") | "\(.number) \(.headRefOid)"' <<<"$prs")
	[[ -n $merged ]] || return 0
	if [[ $open != 0 ]]; then
		keep_worktree "$path" "$branch also has an open PR"
		return 0
	fi
	while read -r number oid; do
		if contained "$repo" "$head" "$oid"; then
			found=$number
			break
		fi
	done <<<"$merged"
	if [[ -z $found ]]; then
		keep_worktree "$path" "HEAD ${head:0:12} has commits that are not in a merged PR"
		return 0
	fi
	reason=$(blocker "$path")
	if [[ -n $reason ]]; then
		keep_worktree "$path" "$reason"
	elif in_use "$path"; then
		keep_worktree "$path" "a running process is inside it"
	elif $dry_run || git -C "$repo" worktree remove "$path"; then
		removed=$((removed + 1))
		echo "$verb $path ($branch, #$found)"
	else
		keep_worktree "$path" "git worktree remove failed"
	fi
}

function clean_repo() {
	local repo=$1 entries line path='' head='' branch='' flag='' n=0
	entries=$(git -C "$repo" worktree list --porcelain) || return 0
	while IFS= read -r line; do
		case $line in
		"worktree "*) path=${line#worktree } ;;
		"HEAD "*) head=${line#HEAD } ;;
		"branch refs/heads/"*) branch=${line#branch refs/heads/} ;;
		locked* | prunable*) flag=${line%% *} ;;
		"")
			n=$((n + 1))
			# The first entry is the repository's main worktree.
			[[ $n == 1 || -z $path ]] || check_worktree "$repo" "$path" "$head" "$branch" "$flag"
			path='' head='' branch='' flag=''
			;;
		esac
	done <<<"$entries"$'\n'
}

echo "$(date '+%Y-%m-%d %H:%M:%S') worktree-cleanup$($dry_run && echo ' --dry-run')"
for root in "${roots[@]}"; do
	root=${root/#\~/$HOME}
	if [[ ! -d $root ]]; then
		echo "skipped $root: not a directory"
		continue
	fi
	for repo in "$root" "$root"/*/; do
		repo=${repo%/}
		[[ ! -d $repo/.git ]] || clean_repo "$repo"
	done
done
echo "$verb $removed, kept $kept with a merged PR"
