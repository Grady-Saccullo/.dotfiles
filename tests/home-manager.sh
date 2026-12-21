#!/bin/bash -e
# shellcheck source-path=SCRIPTDIR

# Tests the home-manager settings modules/home-manager/darwin.nix gives every host. Run it as
# `/bin/bash -e tests/home-manager.sh`.
. "$(dirname "$0")/lib.sh"

echo "nix: home-manager settings (tests/hosts.nix)"
flake_url="git+file://$framework_dir"
# Assigned by capture, which shellcheck cannot follow.
hosts=
capture hosts nix eval --json --impure --expr "(import $tests_dir/hosts.nix { flake = builtins.getFlake \"$flake_url\"; }).homeManager"
# q <jq filter>: true when the filter holds for the evaluated host.
function q() { printf '%s' "$hosts" | jq -e "$1" >/dev/null; }
check "moves a file in the way of a new link to <path>.backup" q '.backupFileExtension == "backup"'
check "keeps the user's own settings" q '.xdg == true'
check "installs packages into ~/.nix-profile, with home-manager's own nixpkgs" \
	q '.useUserPackages == false and .useGlobalPkgs == false'

summary
