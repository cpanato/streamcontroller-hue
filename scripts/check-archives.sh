#!/usr/bin/env bash
# Checks the release archives in a folder. With a version, also checks that the
# plugin manifest declares it.
set -euo pipefail

dir=$1
version=${2:-}
plugin=io_github_cpanato_Hue
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

(cd "$dir" && sha256sum --check --strict checksums.txt)

for arch in amd64 arm64; do
  archives=("$dir"/streamcontroller-hue_*_linux_"$arch".tar.gz)
  if [[ ${#archives[@]} -ne 1 || ! -f ${archives[0]} ]]; then
    echo "expected one $arch archive" >&2
    exit 1
  fi
  mkdir "$work/$arch"
  tar -xzf "${archives[0]}" -C "$work/$arch"
  if [[ $(ls -A "$work/$arch") != "$plugin" ]]; then
    echo "$arch: the archive must hold only the folder $plugin" >&2
    exit 1
  fi
  root=$work/$arch/$plugin
  # Every tracked file that the plugin loads must be in the archive.
  while read -r file; do
    cmp "$file" "$root/$file"
  done < <(git ls-files main.py manifest.json attribution.json LICENSE huedeck assets locales store)
  test -x "$root/bin/hue-deckd"

  declared=$(python3 -c 'import json, sys; print(json.load(open(sys.argv[1]))["version"])' "$root/manifest.json")
  if [[ -n $version && $declared != "$version" ]]; then
    echo "manifest.json declares $declared, expected $version" >&2
    exit 1
  fi
done

file "$work"/*/"$plugin"/bin/hue-deckd | sed "s#$work/##"
hello=$("$work/amd64/$plugin/bin/hue-deckd" serve </dev/null)
[[ $hello == *'"event":"hello"'* ]]
echo "archives are complete"
