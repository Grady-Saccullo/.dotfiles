# shellcheck shell=bash
# Deletes unused simulator runtimes, simulators left without a runtime, and unused DerivedData and
# DeviceSupport folders. Run as `bash -e cleanup.sh <runtime days> <DerivedData days> <DeviceSupport days>`.

runtime_days=${1:?usage: xcode-cleanup <runtime days> <DerivedData days> <DeviceSupport days>}
derived_data_days=${2:?usage: xcode-cleanup <runtime days> <DerivedData days> <DeviceSupport days>}
device_support_days=${3:?usage: xcode-cleanup <runtime days> <DerivedData days> <DeviceSupport days>}
developer=${XCODE_CLEANUP_DEVELOPER:-$HOME/Library/Developer}

echo "$(date '+%Y-%m-%d %H:%M:%S') xcode-cleanup"
xcrun simctl runtime delete --notUsedSinceDays "$runtime_days" || echo "deleting unused simulator runtimes failed"
# Runs after the runtime cleanup, so it also removes the simulators that just lost theirs.
xcrun simctl delete unavailable || echo "deleting unavailable simulators failed"

# prune <days> <dir>...: deletes each dir in which nothing changed, and no file was read, for <days>.
# Directories' access times are ignored: listing one, as this does, updates it.
function prune() {
	local days=$1 dir recent
	shift
	for dir in "$@"; do
		dir=${dir%/}
		[[ -d $dir && ! -L $dir ]] || continue
		recent=$(find "$dir" -maxdepth 2 \( -type f -atime "-$days" -o -mtime "-$days" \) -print -quit)
		[[ -z $recent ]] || continue
		if rm -rf "$dir"; then
			echo "removed $dir"
		else
			echo "failed to remove $dir"
		fi
	done
}

prune "$derived_data_days" "$developer/Xcode/DerivedData"/*/
prune "$device_support_days" "$developer/Xcode/"*DeviceSupport/*/
