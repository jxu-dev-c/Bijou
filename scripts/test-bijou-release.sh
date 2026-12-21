#!/usr/bin/env bash
set -euo pipefail

scripts=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
work=$(mktemp -d "${TMPDIR:-/tmp}/bijou-release-test.XXXXXX")
trap 'rm -rf "$work"' EXIT

fail() {
  printf 'FAIL: %s\n' "$*" >&2
  exit 1
}

expect_failure() {
  local message=$1
  shift
  if "$@" > "$work/error.log" 2>&1; then
    fail "Expected failure from $*"
  fi
  if ! grep -Fq -- "$message" "$work/error.log"; then
    cat "$work/error.log" >&2
    fail "Expected error: $message"
  fi
}

version=0.2.95-bijou.1
sha=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
cask="$work/bijou.rb"
render="$scripts/render-cask.sh"
env -u SIGN_IDENTITY -u SIGNING_MODE "$render" "$version" "$sha" > "$cask"
for line in \
  'cask "bijou" do' \
  "  version \"$version\"" \
  "  sha256 \"$sha\"" \
  '  url "https://github.com/jxu-dev-c/Bijou/releases/download/v#{version}/Bijou-#{version}.zip"' \
  '  depends_on arch: :arm64' \
  '  depends_on macos: :ventura' \
  '  app "Bijou.app"' \
  '  binary "#{appdir}/Bijou.app/Contents/Helpers/bijou"' \
  '  # signed ad hoc, not notarized' \
  '  postflight_steps do' \
  '    run "/usr/bin/xattr", args: ["-dr", "com.apple.quarantine", "{{appdir}}/Bijou.app"],' \
  '  uninstall quit: "com.jasonxu.bijou"' \
  '  zap trash: [' \
  '    "~/Library/Application Support/Bijou",' \
  '    "~/Library/Logs/Bijou",' \
  '    "~/Library/Preferences/com.jasonxu.bijou.plist",'; do
  grep -Fxq -- "$line" "$cask" || fail "Missing cask line: $line"
done
if command -v ruby >/dev/null; then
  ruby -c "$cask"
fi
env -u SIGNING_MODE SIGN_IDENTITY="Bijou Release" "$render" "$version" "$sha" > "$cask"
grep -Fxq '  # signed with a self-signed identity, not notarized' "$cask"
SIGNING_MODE=adhoc SIGN_IDENTITY="Bijou Release" "$render" "$version" "$sha" > "$cask"
grep -Fxq '  # signed ad hoc, not notarized' "$cask"
for invalid in '' '0.2.95"bad' '0.2.95 bad' '0.2.95/bad'; do
  expect_failure "Invalid cask version" "$render" "$invalid" "$sha"
done
expect_failure "Invalid SHA256" "$render" "$version" "${sha%?}"
expect_failure "Invalid SHA256" "$render" "$version" "A${sha#?}"
echo "Cask rendering checks passed"

fixture="$work/source repo"
mock_bin="$work/bin"
mkdir -p "$fixture/dist" "$fixture/build.noindex" "$mock_bin" "$work/tmp"
printf 'fixture license\n' > "$fixture/LICENSE"
touch "$fixture/uncommitted.go"
cat > "$fixture/mygo.json" <<'JSON'
{
  "name": "Fixture",
  "identifier": "test.fixture",
  "version": "0.2.95",
  "out": "build.noindex",
  "macos": {"minimumSystemVersion": "13.0", "category": "fixture"},
  "resourcesExclude": ["*.svg", "icon.png"],
  "updates": {"url": "https://updates.example", "publicKey": "fixture"}
}
JSON
git -C "$fixture" init -q
git -C "$fixture" -c core.autocrlf=false add -- mygo.json
git -C "$fixture" show :mygo.json > "$work/original.json"

cat > "$mock_bin/packaging-tool" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail

case "${0##*/}" in
  go)
    if [[ "$1" == build ]]; then
      [[ $# == 7 && "$2" == -trimpath && "$3 $4" == '-ldflags -s -w' && "$5" == -o && "$7" == ./cmd/bijou ]]
      [[ "$CGO_ENABLED/$GOOS/$GOARCH" == 0/darwin/arm64 && "$PWD" != "$BIJOU_REPO" && -f uncommitted.go ]]
      [[ "$6" == */Bijou.app/Contents/Helpers/bijou ]]
      printf 'fixture command\n' > "$6"
      chmod +x "$6"
      exit 0
    fi
    [[ $# == 10 && "${*:1:9}" == 'tool mygo build -platform darwin/arm64 -skip-dmg -sign - -o' ]]
    [[ "$PWD" != "$BIJOU_REPO" && ! -e .git && ! -e dist && ! -e build.noindex ]]
    [[ -f uncommitted.go && ! ${MYGO_UPDATER_PRIVATE_KEY+x} ]]
    python3 - "${10}/darwin-arm64/Bijou.app" <<'PY'
import json
import os
import plistlib
import sys
from pathlib import Path

config = json.loads(Path("mygo.json").read_text())
assert config == {
    "name": "Bijou",
    "identifier": "com.jasonxu.bijou",
    "version": "0.2.95-bijou.1",
    "out": "build.noindex",
    "macos": {"minimumSystemVersion": "13.0", "category": "fixture"},
    "resourcesExclude": ["*.svg", "icon.png"],
}
contents = Path(sys.argv[1]) / "Contents"
binary = contents / "MacOS" / "Bijou"
binary.parent.mkdir(parents=True)
payload = b"fixture binary\0"
if os.environ.get("MOCK_UPDATER_LEAK") == "1":
    payload += b"update-darwin-arm64.json"
binary.write_bytes(payload)
with (contents / "Info.plist").open("wb") as stream:
    plistlib.dump({
        "CFBundleName": config["name"],
        "CFBundleIdentifier": config["identifier"],
        "CFBundleShortVersionString": config["version"],
        "LSMinimumSystemVersion": config["macos"]["minimumSystemVersion"],
    }, stream)
PY
    ;;
  codesign)
    case "$1" in
      --force)
        if [[ "$2" == --sign ]]; then
          [[ $# == 6 && "$4" == --identifier && "$5" == com.jasonxu.bijou.cli && "$6" == */Contents/Helpers/bijou && -x "$6" ]]
          exit 0
        fi
        [[ -x "$7/Contents/Helpers/bijou" ]]
        [[ $# == 7 && "$2" == --deep && "$3" == --sign &&
          "$5" == --identifier && "$6" == com.jasonxu.bijou ]]
        cmp "$BIJOU_REPO/LICENSE" "$7/Contents/Resources/LICENSE"
        printf '%s\n' "$4" >> "$MOCK_SIGN_LOG"
        ;;
      --verify)
        [[ $# == 3 && "$2" == --strict && -e "$3" ]]
        ;;
      -dvv)
        [[ $# == 2 && -d "$2" ]]
        printf '%s\n' 'Authority=Bijou Release' >&2
        ;;
      *) exit 1 ;;
    esac
    ;;
  lipo)
    [[ $# == 2 && "$1" == -archs && -f "$2" ]]
    echo arm64
    ;;
  plutil)
    [[ $# == 2 && "$1" == -lint && -f "$2" ]]
    ;;
  security)
    [[ $# == 3 && "$*" == 'find-identity -p codesigning' ]]
    echo '  1) CA215101 "Bijou Release"'
    ;;
  *) exit 1 ;;
esac
MOCK
chmod +x "$mock_bin/packaging-tool"
for tool in go codesign lipo plutil security; do
  ln -s packaging-tool "$mock_bin/$tool"
done

package="$scripts/bijou-package"
fixture_package() {
  env PATH="$mock_bin:$PATH" TMPDIR="$work/tmp" BIJOU_REPO="$fixture" \
    BIJOU_SKIP_HOST_CHECK=1 MOCK_SIGN_LOG="$work/sign.log" MOCK_UPDATER_LEAK=0 MYGO_UPDATER_PRIVATE_KEY=fixture \
    "$@"
}

out="$fixture/build.noindex/bijou"
fixture_package env -u OUT_DIR -u SIGN_IDENTITY VERSION="$version" "$package"
cmp "$work/original.json" "$fixture/mygo.json"
cmp "$fixture/LICENSE" "$out/Bijou.app/Contents/Resources/LICENSE"
[[ -x "$out/Bijou.app/Contents/Helpers/bijou" ]] || fail "The bijou command is not in the app"
touch "$out/Bijou.app/replaced"
fixture_package env OUT_DIR=build.noindex/bijou SIGN_IDENTITY="Bijou Release" VERSION="$version" "$package"
[[ ! -e "$out/Bijou.app/replaced" ]] || fail "Previous bundle was not replaced"
printf '%s\n' '-' 'Bijou Release' > "$work/expected-sign.log"
cmp "$work/expected-sign.log" "$work/sign.log"

expect_failure "contains the updater feed" fixture_package env OUT_DIR="$out" SIGN_IDENTITY= \
  MOCK_UPDATER_LEAK=1 VERSION="$version" "$package"
expect_failure "Code-signing identity not found" fixture_package env SIGN_IDENTITY="Missing Identity" VERSION="$version" "$package"
expect_failure "VERSION is required" fixture_package env -u VERSION "$package"
expect_failure "VERSION is required" fixture_package env VERSION="0.2.95/bijou.1" "$package"
cmp "$work/original.json" "$fixture/mygo.json"
cmp "$fixture/LICENSE" "$out/Bijou.app/Contents/Resources/LICENSE"
[[ -z $(find "$work/tmp" "$out" -name 'bijou-package.*' -o -name '.bijou-package.*') ]] ||
  fail "Temporary packaging directories were left behind"
echo "Mocked packaging checks passed"

check_tag() {
  local tag=$1 requested=$2 expected=$3 actual
  actual=$(BIJOU_REPO="$fixture" "$package" --resolve-tag "$tag" "$requested")
  [[ "$actual" == "$(printf 'VERSION=%s\nIS_PRERELEASE=%s' "${tag#v}" "$expected")" ]] ||
    fail "Unexpected release metadata for $tag: $actual"
}
check_tag v0.2.95-bijou.1 false false
check_tag v0.2.95-bijou.1-rc.1 false true
check_tag v0.2.95-bijou.1 true true
expect_failure "base version 0.2.94" env BIJOU_REPO="$fixture" "$package" --resolve-tag v0.2.94-bijou.1 false
expect_failure "Expected a tag" env BIJOU_REPO="$fixture" "$package" --resolve-tag v0.2.95 false
echo "Tag resolution checks passed"

mkdir "$work/Casks"
tap_cask="$work/Casks/bijou.rb"
"$package" --check-tap-version "$tap_cask" "$version"
SIGNING_MODE=adhoc "$render" 0.2.95-bijou.2 "$sha" > "$tap_cask"
"$package" --check-tap-version "$tap_cask" 0.2.96-bijou.1
"$package" --check-tap-version "$tap_cask" 0.2.95-bijou.2
"$package" --check-tap-version "$tap_cask" 0.2.95-bijou.10
expect_failure "Refusing to downgrade Casks/bijou.rb from 0.2.95-bijou.2 to 0.2.94-bijou.10" \
  "$package" --check-tap-version "$tap_cask" 0.2.94-bijou.10
expect_failure "Refusing to downgrade Casks/bijou.rb from 0.2.95-bijou.2 to 0.2.95-bijou.1" \
  "$package" --check-tap-version "$tap_cask" 0.2.95-bijou.1
expect_failure "Malformed new Bijou version" "$package" --check-tap-version "$tap_cask" 0.2.95-bijou.3-rc.1
printf 'cask "bijou" do\n  version "0.2.95"\nend\n' > "$tap_cask"
expect_failure "Missing or malformed Bijou version" "$package" --check-tap-version "$tap_cask" "$version"
printf 'cask "bijou" do\nend\n' > "$tap_cask"
expect_failure "Missing or malformed Bijou version" "$package" --check-tap-version "$tap_cask" "$version"
echo "Homebrew tap version checks passed"
echo "All Bijou release checks passed"
