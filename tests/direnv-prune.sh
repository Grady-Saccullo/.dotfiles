#!/bin/bash -e
# shellcheck source-path=SCRIPTDIR disable=SC2016

# Tests pruning unused nix-direnv shells (modules/applications/direnv/README.md) with throwaway
# projects and garbage collector roots. Run it as `/bin/bash -e tests/direnv-prune.sh`.
. "$(dirname "$0")/lib.sh"
trap remove_sandboxes EXIT

script=$framework_dir/modules/applications/direnv/prune.sh
old=202001010000

# project <name> <rc atime> <rc mtime>: a project whose .direnv holds a cached shell (flake-profile.rc)
# and two roots pointing into it, the way nix-direnv registers them; times are `touch -t` stamps or
# "now".
function project() {
	local dir=$sandbox/code/$1/.direnv
	mkdir -p "$dir/flake-inputs"
	echo "export PATH=..." >"$dir/flake-profile.rc"
	ln -s /nix/store/fake-profile "$dir/flake-profile"
	ln -s "$dir/flake-profile" "$sandbox/roots/$1-profile"
	ln -s "$dir/flake-inputs/source" "$sandbox/roots/$1-input"
	[[ $3 == now ]] || touch -m -t "$3" "$dir/flake-profile.rc"
	[[ $2 == now ]] || touch -a -t "$2" "$dir/flake-profile.rc"
	touch -h -m -t "$old" "$dir/flake-profile"
	touch -m -t "$old" "$dir/flake-inputs" "$dir"
}

function prune() {
	DIRENV_PRUNE_GCROOTS=$sandbox/roots /bin/bash -e "$script" "$@" >"$sandbox/out" 2>&1
}

function pruned() { [[ ! -e $sandbox/code/$1/.direnv && -d $sandbox/code/$1 ]]; }
function kept() { [[ -d $sandbox/code/$1/.direnv ]]; }
function said() { has "$sandbox/out" "$1"; }

new_sandbox
mkdir "$sandbox/roots" "$sandbox/code"
project stale "$old" "$old"
project loaded now "$old"
project rebuilt "$old" now
# A shell whose directory listing was just read, as this scan does, but whose files were not.
project listed "$old" "$old"
ls "$sandbox/code/listed/.direnv" >/dev/null
mkdir -p "$sandbox/code/elsewhere/result"
ln -s "$sandbox/code/elsewhere/result" "$sandbox/roots/elsewhere-result"
ln -s /nix/store/gone/.direnv/x "$sandbox/roots/dangling"
mkdir -p "$sandbox/real/.direnv"
touch -m -t "$old" "$sandbox/real/.direnv"
mkdir -p "$sandbox/code/linked"
ln -s "$sandbox/real/.direnv" "$sandbox/code/linked/.direnv"
ln -s "$sandbox/code/linked/.direnv/flake-profile" "$sandbox/roots/linked-profile"

prune 30
check "deletes the .direnv of a project not loaded for 30 days" pruned stale
check "keeps the project itself" test -d "$sandbox/code/stale"
check "says so" said "removed $sandbox/code/stale/.direnv"
check "keeps a project loaded recently" kept loaded
check "keeps a project whose shell was rebuilt recently" kept rebuilt
check "does not count a directory listing as a load" pruned listed
check "ignores roots outside a .direnv" test -d "$sandbox/code/elsewhere/result"
check "ignores a root whose project is gone" lacks "$sandbox/out" "gone"
check "does not follow a .direnv that is a symlink" test -d "$sandbox/real/.direnv"
check "reports the count" said "removed 2"

new_sandbox
mkdir "$sandbox/roots" "$sandbox/code"
project month "$old" "$old"
touch -a -t "$(date -v-40d +%Y%m%d%H%M)" "$sandbox/code/month/.direnv/flake-profile.rc"
prune 60
check "uses the number of days it is given" kept month
prune 30
check "deletes it once the days have passed" pruned month

check "needs a number of days" bash -c '! /bin/bash -e "$0" >/dev/null 2>&1' "$script"

summary
