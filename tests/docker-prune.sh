#!/bin/bash -e
# shellcheck source-path=SCRIPTDIR disable=SC2016

# Tests the scheduled colima prune (modules/applications/docker/README.md) with a stub colima, so no
# VM is touched. Run it as `/bin/bash -e tests/docker-prune.sh`.
. "$(dirname "$0")/lib.sh"
trap remove_sandboxes EXIT

script=$framework_dir/modules/applications/docker/prune.sh

# colima_sandbox <name:status>...: a sandbox whose stub colima lists these VMs. Its `ssh` swallows
# stdin like ssh does, and fails for the command in $SANDBOX/fail.
function colima_sandbox() {
	new_sandbox
	local vm
	for vm in "$@"; do
		printf '{"name":"%s","status":"%s","runtime":"docker"}\n' "${vm%%:*}" "${vm#*:}"
	done >"$sandbox/vms"
	stub colima '
case "$1" in
list) cat "$SANDBOX/vms" ;;
ssh)
	cat >/dev/null
	[[ ! -f $SANDBOX/fail || " $* " != *" $(cat "$SANDBOX/fail") "* ]] || exit 1
	;;
*) exit 1 ;;
esac'
}

function prune() { PATH="$sandbox/bin:$PATH" /bin/bash -e "$script" "$@" >"$sandbox/out" 2>&1; }
function ran() { has "$sandbox/log" "colima ssh -p $1 -- $2"; }
function said() { has "$sandbox/out" "$1"; }

echo "prunes each running VM"
colima_sandbox default:Running scratch:Stopped work:Running
prune 168h
for vm in default work; do
	check "prunes stopped containers in $vm" ran "$vm" "docker container prune --force --filter until=168h"
	check "prunes unused images in $vm" ran "$vm" "docker image prune --all --force --filter until=168h"
	check "prunes unused networks in $vm" ran "$vm" "docker network prune --force --filter until=168h"
	check "prunes build cache in $vm" ran "$vm" "docker builder prune --force --filter until=168h"
	check "trims the disk of $vm" ran "$vm" "sudo fstrim --all --verbose"
done
check "leaves a stopped VM alone" lacks "$sandbox/log" "-p scratch"
check "never prunes volumes" lacks "$sandbox/log" "volume"
check "never uses system prune, which can take volumes" lacks "$sandbox/log" "system prune"

echo "carries on after a failure"
colima_sandbox default:Running
echo "image prune" >"$sandbox/fail"
prune 24h
check "says which command failed" said "docker image prune --all failed in default"
check "still prunes the build cache" ran default "docker builder prune --force --filter until=24h"
check "still trims the disk" ran default "sudo fstrim --all --verbose"

echo "skips when no VM runs"
colima_sandbox default:Stopped
prune 168h
check "says so" said "skipped: no colima VM is running"
check "runs nothing in a VM" lacks "$sandbox/log" "colima ssh"

echo "needs an age"
colima_sandbox default:Running
check "refuses to run without one" bash -c '! PATH="$0/bin:$PATH" /bin/bash -e "$1" >/dev/null 2>&1' "$sandbox" "$script"

summary
