#!/usr/bin/env bash
# Print a formula for review; do not write to a tap or contact GitHub.
set -euo pipefail
version=${1:?pass a release version without the v prefix}
checksums=${2:?pass a verified checksums.txt}
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(-dev-[0-9a-f]+)?$ ]] || exit 1
cat <<EOF
class Diffmill < Formula
  desc "Run coding agents with independent review and local checks"
  homepage "https://github.com/Sergionius/diffmill"
  version "$version"
  license "MIT"

EOF
for os in darwin linux; do
  platform=macos
  if [[ $os == linux ]]; then platform=linux; fi
  echo "  on_$platform do"
  for arch in arm64 amd64; do
    file="diffmill_${version}_${os}_${arch}.tar.gz"
    hash=$(awk -v file="$file" '$2 == file { print $1 }' "$checksums")
    [[ $hash =~ ^[0-9a-f]{64}$ ]] || { echo "Missing or ambiguous checksum for $file" >&2; exit 1; }
    if [[ $arch == arm64 ]]; then echo '    if Hardware::CPU.arm?'; else echo '    else'; fi
    echo "      url \"https://github.com/Sergionius/diffmill/releases/download/v$version/$file\""
    echo "      sha256 \"$hash\""
  done
  printf '    end\n  end\n\n'
done
cat <<'EOF'
  def install
    bin.install "diffmill"
    pkgshare.install "skills", "THIRD_PARTY_NOTICES.txt"
  end

  test do
    assert_equal "diffmill #{version}", shell_output("#{bin}/diffmill --version").strip
  end
end
EOF
