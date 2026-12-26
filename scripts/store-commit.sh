#!/usr/bin/env bash
# Creates the commit that the StreamController store installs and prints its ID.
# It holds the release archives of a folder merged into one tree, with one binary
# for each architecture. It changes no branch.
#
# Usage: store-commit.sh ARCHIVES VERSION [PARENT]
set -euo pipefail

dir=$1
version=$2
parent=${3:-}
plugin=io_github_cpanato_Hue
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

for arch in amd64 arm64; do
  mkdir "$work/$arch"
  tar -xzf "$dir"/streamcontroller-hue_*_linux_"$arch".tar.gz -C "$work/$arch"
  mv "$work/$arch/$plugin/bin/hue-deckd" "$work/hue-deckd-$arch"
done
diff -r "$work/amd64" "$work/arm64" >&2

tree=$work/amd64/$plugin
mv "$work"/hue-deckd-* "$tree/bin/"

export GIT_INDEX_FILE=$work/index
export GIT_AUTHOR_NAME="github-actions[bot]"
export GIT_AUTHOR_EMAIL="41898282+github-actions[bot]@users.noreply.github.com"
export GIT_COMMITTER_NAME=$GIT_AUTHOR_NAME GIT_COMMITTER_EMAIL=$GIT_AUTHOR_EMAIL
git --work-tree="$tree" add --all --force -- :/
git commit-tree "$(git write-tree)" ${parent:+-p "$parent"} \
  -m "Release $version for the StreamController store" \
  -m "Built from the archives of https://github.com/cpanato/streamcontroller-hue/releases/tag/v$version"
