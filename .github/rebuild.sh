#!/usr/bin/env bash
# rebuild.sh <tag> [os_arch ...] — rebuild a release's oss binaries from the
# source at its tag and compare them, byte for byte, with the checksums the
# release signed. With no os_arch (linux_amd64, darwin_arm64, …) it checks
# every iris-oss binary the release carries.
#
#   git fetch origin tag v1.2.3
#   .github/rebuild.sh v1.2.3
#   .github/rebuild.sh v1.2.3 linux_amd64 windows_amd64
#
# It builds from the tag (git archive), so the checkout's own state doesn't
# matter. It needs git, go, curl, minisign, and the network for the release's
# checksums and, unless it is installed, the Go toolchain go.mod names. The
# darwin binaries also need rcodesign 0.29.0: the release ad-hoc signs them
# with it, because macOS kills an unsigned arm64 binary. Install it with
#   cargo install apple-codesign --version 0.29.0 --locked
#
# The build matches the release's: CGO off, -trimpath -buildvcs=false, the
# tag as the version, and none of your Go environment's settings.
set -euo pipefail

RCODESIGN_VERSION=0.29.0
RELEASES=https://github.com/irisbooks/iris/releases/download
ROOT="$(cd "$(dirname "$0")/.." && pwd)"

die() { echo "rebuild: $*" >&2; exit 1; }
sha256() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | awk '{print $1}'
  else shasum -a 256 "$1" | awk '{print $1}'; fi
}

TAG="${1:-}"
[[ "$TAG" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || die "usage: .github/rebuild.sh <tag, like v1.2.3> [os_arch ...]"
shift
for tool in git go curl minisign; do
  command -v "$tool" >/dev/null 2>&1 || die "needs $tool"
done
git -C "$ROOT" rev-parse -q --verify "refs/tags/$TAG^{commit}" >/dev/null ||
  die "no tag $TAG here; fetch it first: git fetch origin tag $TAG"

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

# The checksums the release signed, verified with the release key.
for name in checksums.txt checksums.txt.minisig; do
  curl -fsSL --retry 3 -o "$WORK/$name" "$RELEASES/$TAG/$name" || die "can't download $name of $TAG"
done
minisign -Vqm "$WORK/checksums.txt" -P "$(cat "$ROOT/.github/signing/minisign.pub")" ||
  die "checksums.txt of $TAG is not signed with the release key"

assets=()
while read -r _ name; do
  case "$name" in iris-oss_*.gz) ;; iris-oss_*) assets+=("$name") ;; esac
done <"$WORK/checksums.txt"
[ "${#assets[@]}" -gt 0 ] || die "$TAG carries no iris-oss binaries"
if [ "$#" -gt 0 ]; then
  wanted=()
  for target in "$@"; do
    found=""
    for asset in "${assets[@]}"; do
      [ "$asset" = "iris-oss_$target" ] || [ "$asset" = "iris-oss_$target.exe" ] && found="$asset"
    done
    [ -n "$found" ] || die "$TAG has no iris-oss_$target (it has: ${assets[*]})"
    wanted+=("$found")
  done
  assets=("${wanted[@]}")
fi

for asset in "${assets[@]}"; do
  case "$asset" in iris-oss_darwin_*)
    command -v rcodesign >/dev/null 2>&1 || die "the darwin binaries need rcodesign $RCODESIGN_VERSION (see the top of this script)"
    case "$(rcodesign --version 2>/dev/null)" in
      *" $RCODESIGN_VERSION") ;;
      *) die "the darwin binaries need rcodesign $RCODESIGN_VERSION, not $(rcodesign --version 2>/dev/null)" ;;
    esac ;;
  esac
done

mkdir "$WORK/src" "$WORK/out"
git -C "$ROOT" archive "refs/tags/$TAG" | tar -x -C "$WORK/src"
# The exact toolchain go.mod names, never a newer local one.
toolchain="$(awk '$1 == "toolchain" {print $2}' "$WORK/src/go.mod")"
[ -n "$toolchain" ] || toolchain="go$(awk '$1 == "go" {print $2}' "$WORK/src/go.mod")"
[[ "$toolchain" =~ ^go[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "go.mod names no exact Go release ($toolchain)"

failed=0
for asset in "${assets[@]}"; do
  target="${asset#iris-oss_}"; target="${target%.exe}"
  os="${target%_*}"; arch="${target#*_}"
  # GOENV=off drops the settings file; the variables that change the code
  # generated are cleared so the defaults the release used apply.
  (cd "$WORK/src" && env GOENV=off GOTOOLCHAIN="$toolchain" GOWORK=off GOFLAGS= GOEXPERIMENT= \
    GOAMD64= GOARM64= GOARM= GO386= GOFIPS140= CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" \
    go build -trimpath -buildvcs=false -ldflags "-s -w -X main.version=$TAG" -o "$WORK/out/$asset" ./cmd/iris)
  case "$os" in darwin)
    rcodesign sign "$WORK/out/$asset" "$WORK/out/$asset.signed" >"$WORK/sign.log" 2>&1 ||
      { cat "$WORK/sign.log" >&2; die "rcodesign could not sign $asset"; }
    mv "$WORK/out/$asset.signed" "$WORK/out/$asset" ;;
  esac
  want="$(awk -v name="$asset" '$2 == name {print $1}' "$WORK/checksums.txt")"
  if [ "$(sha256 "$WORK/out/$asset")" = "$want" ]; then
    echo "✓ $asset"
  else
    echo "✗ $asset differs from the release"; failed=1
  fi
done
[ "$failed" = 0 ] || die "a rebuilt binary differs from $TAG's"
echo "$TAG: every checked iris-oss binary rebuilds byte for byte from its tag."
