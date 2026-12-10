# shellcheck shell=bash
# Deletes the .direnv directory of every nix-direnv project not loaded for <days> days, so Nix can
# collect the shell it pins. Run as `bash -e prune.sh <days>`. See ./README.md.

days=${1:?usage: direnv-prune <days>}
# nix-direnv registers each project's pinned shell here, so no directory tree has to be searched.
roots=${DIRENV_PRUNE_GCROOTS:-/nix/var/nix/gcroots/auto}

echo "$(date '+%Y-%m-%d %H:%M:%S') direnv-prune: unused for $days days"
seen=$'\n'
removed=0
for root in "$roots"/*; do
	target=$(readlink "$root") || continue
	[[ $target == /*/.direnv/* ]] || continue
	dir=${target%%/.direnv/*}/.direnv
	[[ $seen != *$'\n'"$dir"$'\n'* ]] || continue
	seen+="$dir"$'\n'
	[[ -d $dir && ! -L $dir ]] || continue
	# Loading a project sources its cached *.rc, updating that file's access time. Directories'
	# access times are ignored: listing one, as this does, updates it.
	recent=$(find "$dir" -maxdepth 1 \( -type f -atime "-$days" -o -mtime "-$days" \) -print -quit)
	[[ -z $recent ]] || continue
	if rm -rf "$dir"; then
		removed=$((removed + 1))
		echo "removed $dir"
	else
		echo "failed to remove $dir"
	fi
done
echo "removed $removed"
