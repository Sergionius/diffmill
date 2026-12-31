#!/usr/bin/env bash
set -euo pipefail
cd dist
if command -v sha256sum >/dev/null; then
  sha256sum -c checksums.txt
else
  shasum -a 256 -c checksums.txt
fi
files=(diffmill_*_darwin_arm64.tar.gz)
[[ ${#files[@]} == 1 && -f ${files[0]} ]]
version=${files[0]#diffmill_}
version=${version%_darwin_arm64.tar.gz}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
for os in darwin linux; do
  for arch in amd64 arm64; do
    archive="diffmill_${version}_${os}_${arch}.tar.gz"
    tar -tzf "$archive" > "$work/list"
    for file in diffmill LICENSE THIRD_PARTY_NOTICES.txt SECURITY.md CHANGELOG.md README.md skills/diffmill/SKILL.md; do
      grep -Fxq "$file" "$work/list" || { echo "$file missing from $archive" >&2; exit 1; }
    done
    [[ $(wc -l < "$work/list") -eq 7 ]]
    tar -xzf "$archive" -C "$work" diffmill THIRD_PARTY_NOTICES.txt
    grep -Fq 'modernc.org/sqlite' "$work/THIRD_PARTY_NOTICES.txt"
    go version -m "$work/diffmill" > "$work/build"
    grep -Fq "GOOS=$os" "$work/build"
    grep -Fq "GOARCH=$arch" "$work/build"
    grep -Fq -- '-trimpath=true' "$work/build"
    grep -Fq 'CGO_ENABLED=0' "$work/build"
    if [[ $os/$arch == "$(go env GOHOSTOS)/$(go env GOHOSTARCH)" ]]; then
      [[ $("$work/diffmill" --version) == "diffmill $version" ]]
      "$work/diffmill" --help >/dev/null
    fi
  done
done
bash ../scripts/homebrew.sh "$version" checksums.txt > diffmill.rb
if command -v ruby >/dev/null; then ruby -c diffmill.rb; fi
