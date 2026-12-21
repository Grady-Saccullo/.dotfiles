#!/bin/bash -e
# shellcheck source-path=SCRIPTDIR disable=SC2016

# Tests how the brave module installs extensions (modules/applications/brave/README.md). Run it as
# `/bin/bash -e tests/brave.sh`.
. "$(dirname "$0")/lib.sh"
trap remove_sandboxes EXIT

echo "nix: brave extensions (tests/hosts.nix)"
flake_url="git+file://$framework_dir"
# Assigned by capture, which shellcheck cannot follow.
hosts=
capture hosts nix eval --json --impure --expr "(import $tests_dir/hosts.nix { flake = builtins.getFlake \"$flake_url\"; }).brave"
# q <jq filter>: true when the filter holds for the evaluated hosts.
function q() { printf '%s' "$hosts" | jq -e "$1" >/dev/null; }
check "installs into the folder Chromium reads for every user on macOS" \
	q '.on.activation | contains("/Library/Application Support/Google/Chrome/External Extensions")'
check "installs Dark Reader and YouTube Dislike" \
	q '.on.activation | contains("eimadpbcbfnmbkopoojfekhnkhdbieeh") and contains("gebbhagfogifgggkldgodflihgfeippi")'
check "installs each enabled browser.extensions.chromium entry" \
	q '.bus.activation | contains("keptkeptkeptkeptkeptkeptkeptkept")'
check "skips a disabled entry" q '.bus.activation | contains("droppeddroppeddroppeddroppeddrop") | not'
check "writes nothing into Brave's own folder, which macOS protects" q '.on.homeFiles == [] and .bus.homeFiles == []'
check "installs nothing with Brave off" q '.off.activation | contains("External Extensions") | not'

echo "install-extensions"
install_extensions=$framework_dir/modules/applications/brave/install-extensions.sh
new_sandbox
dir="$sandbox/External Extensions"
json=$sandbox/from-web-store.json
echo '{"external_update_url":"https://example.invalid/crx"}' >"$json"
# run_install <id>...: runs install-extensions on the sandbox folder.
function run_install() { /bin/bash -e "$install_extensions" "$dir" "$json" "$@"; }
# copied <id>: <dir>/<id>.json is a plain file with the JSON, readable by all, writable by its owner.
function copied() {
	[[ -f "$dir/$1.json" && ! -L "$dir/$1.json" ]] && cmp -s "$json" "$dir/$1.json" &&
		[[ $(stat -f %Lp "$dir/$1.json") == 644 ]]
}

check "exits 0" run_install aaa bbb
check "creates the folder with a copy of the JSON per id" eval 'copied aaa && copied bbb'
echo '{}' >"$dir/foreign.json"
check "exits 0 for a shorter list" run_install bbb
check "deletes an id it installed once it leaves the list" test ! -e "$dir/aaa.json"
check "keeps the ids still listed" copied bbb
check "leaves a file it did not install" test -f "$dir/foreign.json"
check "exits 0 for an empty list" run_install
check "an empty list deletes every id it installed" test ! -e "$dir/bbb.json"
check "still leaves the file it did not install" test -f "$dir/foreign.json"
check "refuses to run without a folder and a JSON file" eval '! /bin/bash -e "$install_extensions" "$dir" 2>/dev/null'

summary
