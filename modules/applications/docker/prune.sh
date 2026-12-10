# shellcheck shell=bash
# Prunes Docker in every running colima VM, keeping volumes, then trims the VM's disk so macOS gets
# the space back. Run as `bash -e prune.sh <older-than>`. See ./README.md.

until=${1:?usage: docker-prune <older-than, a Go duration such as 168h>}
echo "$(date '+%Y-%m-%d %H:%M:%S') docker-prune: older than $until"

if ! profiles=$(colima list --json | jq -r 'select(.status == "Running") | .name'); then
	echo "skipped: colima list failed"
	exit 0
fi
if [[ -z $profiles ]]; then
	echo "skipped: no colima VM is running"
	exit 0
fi

# colima ssh reads stdin, which here is the list of profiles still to do.
while IFS= read -r profile; do
	echo "== $profile"
	for command in "container prune" "image prune --all" "network prune" "builder prune"; do
		# shellcheck disable=SC2086 # $command is several words
		colima ssh -p "$profile" -- docker $command --force --filter "until=$until" </dev/null ||
			echo "docker $command failed in $profile"
	done
	colima ssh -p "$profile" -- sudo fstrim --all --verbose </dev/null || echo "fstrim failed in $profile"
done <<<"$profiles"
