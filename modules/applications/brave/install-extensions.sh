#!/bin/bash -e

# install-extensions <dir> <json> <id>...: puts a copy of <json> at <dir>/<id>.json for each id, and
# deletes the ones an earlier run put there that are no longer listed (./README.md).
if [[ $# -lt 2 ]]; then
	echo "usage: install-extensions <dir> <json> <id>..." >&2
	exit 2
fi
dir=$1
json=$2
shift 2
# Chromium reads only *.json there, so the list of what we installed can sit beside them.
installed=$dir/.installed-by-nix

if [[ -f $installed ]]; then
	while IFS= read -r id; do
		[[ -n $id && " $* " != *" $id "* ]] || continue
		rm -f "$dir/$id.json"
	done <"$installed"
fi

mkdir -p "$dir"
: >"$installed"
for id in "$@"; do
	install -m 0644 "$json" "$dir/$id.json"
	echo "$id" >>"$installed"
done
