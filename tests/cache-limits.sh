#!/bin/bash -e
# shellcheck source-path=SCRIPTDIR

# Tests the cache size limits (modules/applications/cache-limits/README.md) on throwaway
# directories. Run it as `/bin/bash -e tests/cache-limits.sh`.
. "$(dirname "$0")/lib.sh"
# The fixtures hold read-only directories, like a Go module cache.
trap 'chmod -R u+w "${sandboxes[@]}" 2>/dev/null; remove_sandboxes' EXIT

script=$framework_dir/modules/applications/cache-limits/cache-limits.sh

# fill <dir> <KiB>: a cache directory holding about that much data, some of it read-only like Go's.
function fill() {
	mkdir -p "$1/sub/ro"
	dd if=/dev/zero of="$1/sub/data" bs=1024 count="$2" 2>/dev/null
	echo x >"$1/sub/ro/file"
	echo x >"$1/.hidden"
	chmod -R a-w "$1/sub/ro"
}

# limits <name path KiB>...: runs the script with these caches.
function limits() {
	local lines=""
	while [[ $# -gt 0 ]]; do
		lines+="$1"$'\t'"$3"$'\t'"$2"$'\n'
		shift 3
	done
	CACHE_LIMITS=$lines /bin/bash -e "$script" >"$sandbox/out" 2>&1
}

function empty() { [[ -d $1 && -z $(ls -A "$1") ]]; }
function said() { has "$sandbox/out" "$1"; }

echo "empties a cache over its limit"
new_sandbox
fill "$sandbox/big" 2048
fill "$sandbox/small" 64
limits big "$sandbox/big" 1024 small "$sandbox/small" 1024
check "empties the cache over its limit, read-only and hidden files too" empty "$sandbox/big"
check "keeps its directory" test -d "$sandbox/big"
check "says so" said "big: emptied $sandbox/big"
check "leaves a cache under its limit alone" test -f "$sandbox/small/sub/data"
check "logs its size" said "small: 0.0 GB of 0.0 GB"

echo "expands ~"
new_sandbox
fill "$sandbox/cache" 2048
# shellcheck disable=SC2088 # the script expands ~ itself
HOME=$sandbox limits home "~/cache/" 1024
check "empties ~/cache" empty "$sandbox/cache"

echo "refuses paths it must not empty"
new_sandbox
fill "$sandbox/real" 2048
ln -s "$sandbox/real" "$sandbox/link"
HOME=$sandbox limits home "~" 1 root / 1 link "$sandbox/link" 1 missing "$sandbox/missing" 1 blank "" 1
check "keeps the home directory" test -f "$sandbox/real/sub/data"
check "says it refused home" said "home: refusing to empty '$sandbox'"
check "says it refused /" said "root: refusing to empty '/'"
check "skips a symlink" said "link: $sandbox/link is not a directory"
check "skips a missing path" said "missing: $sandbox/missing is not a directory"
check "skips an empty path" said "blank: refusing to empty ''"

summary
