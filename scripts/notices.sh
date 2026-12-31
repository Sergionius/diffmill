#!/usr/bin/env bash
# Generate notices for the union of modules linked on the release targets.
set -euo pipefail
mkdir -p .release
out=$(mktemp -d .release/notices.XXXXXXXX)
trap 'rm -rf "$out"' EXIT
export CGO_ENABLED=0
for os in darwin linux; do
  for arch in amd64 arm64; do
    GOOS=$os GOARCH=$arch go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/diffmill
  done
done | LC_ALL=C sort -u > "$out/modules"
test -s "$out/modules"
go_root=$(go env GOROOT)
go_license="$go_root/LICENSE"
# Homebrew installs the license one directory above libexec.
if [[ ! -f $go_license ]]; then go_license="$go_root/../LICENSE"; fi
{
  printf 'Diffmill third-party notices\n\nGo runtime and standard library (%s)\n\n' "$(go env GOVERSION)"
  cat "$go_license"
  while read -r module version dir; do
    [[ -s $dir/LICENSE ]] || { echo "Missing license: $module" >&2; exit 1; }
    for file in "$dir"/LICENSE* "$dir"/NOTICE*; do
      [[ -f $file ]] || continue
      printf '\n\n--- %s %s (%s) ---\n\n' "$module" "$version" "${file##*/}"
      cat "$file"
    done
  done < "$out/modules"
} > "$out/notices"
mv "$out/notices" .release/THIRD_PARTY_NOTICES.txt
