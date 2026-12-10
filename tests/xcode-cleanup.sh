#!/bin/bash -e
# shellcheck source-path=SCRIPTDIR disable=SC2016

# Tests the Xcode cleanup (modules/applications/xcode/README.md) with a stub xcrun and a throwaway
# ~/Library/Developer. Run it as `/bin/bash -e tests/xcode-cleanup.sh`.
. "$(dirname "$0")/lib.sh"
trap remove_sandboxes EXIT

script=$framework_dir/modules/applications/xcode/cleanup.sh
old=202001010000

# folder <path> <file atime> <file mtime>: a folder with one file and one subfolder, all old except
# the file's times given as `touch -t` stamps or "now".
function folder() {
	local dir=$sandbox/Developer/Xcode/$1
	mkdir -p "$dir/Build"
	echo x >"$dir/info.plist"
	[[ $3 == now ]] || touch -m -t "$3" "$dir/info.plist"
	[[ $2 == now ]] || touch -a -t "$2" "$dir/info.plist"
	touch -m -t "$old" "$dir/Build" "$dir"
}

function cleanup() {
	PATH="$sandbox/bin:$PATH" XCODE_CLEANUP_DEVELOPER=$sandbox/Developer \
		/bin/bash -e "$script" "$@" >"$sandbox/out" 2>&1
}

function gone() { [[ ! -e $sandbox/Developer/Xcode/$1 ]]; }
function present() { [[ -d $sandbox/Developer/Xcode/$1 ]]; }

new_sandbox
stub xcrun '[[ ! -f $SANDBOX/xcrun-fails ]]'
folder DerivedData/Stale-abc "$old" "$old"
folder DerivedData/Opened-abc "$old" now
folder DerivedData/Built-abc now "$old"
folder DerivedData/Month-abc "$(date -v-20d +%Y%m%d%H%M)" "$old"
folder "iOS DeviceSupport/iPhone14,2 18.5 (22F76)" "$old" "$old"
folder "iOS DeviceSupport/iPhone14,2 26.0.1 (23A355)" "$(date -v-60d +%Y%m%d%H%M)" "$old"
folder "watchOS DeviceSupport/Watch7,1 11.0" "$old" "$old"
# A folder whose listing was just read, as this scan does, but whose files were not.
folder DerivedData/Listed-abc "$old" "$old"
ls "$sandbox/Developer/Xcode/DerivedData/Listed-abc" >/dev/null

cleanup 90 14 90
check "deletes simulator runtimes not used for 90 days" has "$sandbox/log" "xcrun simctl runtime delete --notUsedSinceDays 90"
check "then the simulators left without a runtime" has "$sandbox/log" "xcrun simctl delete unavailable"
check "in that order" [ "$(grep -n 'runtime delete' "$sandbox/log" | cut -d: -f1)" -lt "$(grep -n 'delete unavailable' "$sandbox/log" | cut -d: -f1)" ]
check "deletes DerivedData untouched for 14 days" gone DerivedData/Stale-abc
check "keeps DerivedData whose files changed recently" present DerivedData/Opened-abc
check "keeps DerivedData whose files were read recently" present DerivedData/Built-abc
check "deletes DerivedData last read 20 days ago" gone DerivedData/Month-abc
check "does not count a directory listing as use" gone DerivedData/Listed-abc
check "deletes DeviceSupport untouched for 90 days" gone "iOS DeviceSupport/iPhone14,2 18.5 (22F76)"
check "keeps DeviceSupport read 60 days ago" present "iOS DeviceSupport/iPhone14,2 26.0.1 (23A355)"
check "covers every platform's DeviceSupport" gone "watchOS DeviceSupport/Watch7,1 11.0"
check "keeps the DerivedData folder itself" present DerivedData
check "says what it removed" has "$sandbox/out" "removed $sandbox/Developer/Xcode/DerivedData/Stale-abc"

new_sandbox
stub xcrun '[[ ! -f $SANDBOX/xcrun-fails ]]'
touch "$sandbox/xcrun-fails"
folder DerivedData/Stale-abc "$old" "$old"
cleanup 90 14 90
check "says when simctl fails" has "$sandbox/out" "deleting unused simulator runtimes failed"
check "still cleans DerivedData" gone DerivedData/Stale-abc
cleanup 90 14 || true
check "needs all three ages" has "$sandbox/out" "usage: xcode-cleanup"

summary
