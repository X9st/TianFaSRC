#!/bin/sh
set -eu

project_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
source_dir="$project_root/web/out"
target_dir="$project_root/internal/webui/dist"

if [ ! -f "$source_dir/index.html" ]; then
  echo "web/out/index.html 不存在，请先运行 npm run build" >&2
  exit 1
fi

# Replace the tree wholesale instead of emptying it entry by entry: find -exec
# batches arguments and overflows exec() on Windows Git Bash, which left the
# embedded UI half-copied.
rm -rf "$target_dir"
mkdir -p "$target_dir"
cp -R "$source_dir"/. "$target_dir"/

