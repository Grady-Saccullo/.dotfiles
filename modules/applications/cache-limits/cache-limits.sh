# shellcheck shell=bash
# Empties each cache in $CACHE_LIMITS ("name<TAB>limit in KiB<TAB>path" lines) that has grown past
# its limit. Run as `bash -e cache-limits.sh`. See ./README.md.

function size() { printf '%d.%d GB' $(($1 / 1048576)) $(($1 % 1048576 * 10 / 1048576)); }

echo "$(date '+%Y-%m-%d %H:%M:%S') cache-limits"
while IFS=$'\t' read -r name limit path; do
	[[ -n $name ]] || continue
	path=${path/#\~/$HOME}
	[[ $path == / ]] || path=${path%/}
	case $path in
	"" | / | "$HOME")
		echo "$name: refusing to empty '$path'"
		continue
		;;
	esac
	if [[ ! -d $path || -L $path ]]; then
		echo "$name: $path is not a directory"
		continue
	fi
	used=$(du -sk "$path" 2>/dev/null | cut -f1)
	if ((${used:-0} <= limit)); then
		echo "$name: $(size "$used") of $(size "$limit")"
		continue
	fi
	# Go makes its module cache read-only, which stops rm.
	chmod -R u+w "$path" 2>/dev/null || true
	if find "$path" -mindepth 1 -maxdepth 1 -exec rm -rf {} +; then
		echo "$name: emptied $path, $(size "$used") over the $(size "$limit") limit"
	else
		echo "$name: could not empty all of $path"
	fi
done <<<"${CACHE_LIMITS:-}"
