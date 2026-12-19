#!/bin/bash
set -euo pipefail

script_dir=$(cd "$(dirname "$0")" && pwd)
build_script="$script_dir/build-release.sh"

tmp=$(mktemp -d "${TMPDIR:-/tmp}/bijou-test-build-release.XXXXXX")
trap 'rm -rf "$tmp"' EXIT

repo="$tmp/repo"
mkdir -p "$repo"
git -C "$repo" init -q
git -C "$repo" config user.name test
git -C "$repo" config user.email test@example.com
cat >"$repo/mygo.json" <<'EOF'
{
  "name": "Bijou",
  "identifier": "com.jasonxu.bijou",
  "version": "0.2.99",
  "out": "build.noindex"
}
EOF
git -C "$repo" add mygo.json
git -C "$repo" commit -qm "init"

fake_bin="$tmp/bin"
mkdir -p "$fake_bin"
cat >"$fake_bin/go" <<'EOF'
#!/bin/bash
set -euo pipefail
out=""
prev=""
for arg in "$@"; do
  if [[ $prev == "-o" ]]; then
    out=$arg
    break
  fi
  prev=$arg
done
if [[ ${MOCK_GO_FAIL:-0} == 1 ]]; then
  mkdir -p "$out/windows-amd64"
  echo partial >"$out/windows-amd64/partial.bin"
  exit 1
fi
# Verify no external FFmpeg binaries are staged for Windows builds.
[[ ! -e resources/windows-amd64/ffmpeg.exe ]] || { echo "unexpected ffmpeg.exe in snapshot" >&2; exit 2; }
mkdir -p "$out/windows-amd64" "$out/darwin-arm64"
printf 'ok\n' >"$out/windows-amd64/Bijou.exe"
printf 'ok\n' >"$out/darwin-arm64/Bijou.app"
EOF
chmod +x "$fake_bin/go"

# Seed 3 old releases (one with a leftover src/ dir) plus an unrelated darwin-arm64 dir.
mkdir -p "$repo/build.noindex/darwin-arm64" \
         "$repo/build.noindex/release-0.2.20/src" \
         "$repo/build.noindex/release-0.2.21/src" \
         "$repo/build.noindex/release-0.2.22/src"
touch -t 202611240100 "$repo/build.noindex/release-0.2.20"
touch -t 202611240200 "$repo/build.noindex/release-0.2.21"
touch -t 202611240300 "$repo/build.noindex/release-0.2.22"

# 1. --prune-only --keep 2 keeps 0.2.21 and 0.2.22, removes 0.2.20, strips leftover src/, leaves darwin-arm64.
BIJOU_REPO="$repo" "$build_script" --prune-only --keep 2
[[ ! -d "$repo/build.noindex/release-0.2.20" ]] || { echo "0.2.20 should be pruned" >&2; exit 1; }
[[ -d "$repo/build.noindex/release-0.2.21" && ! -d "$repo/build.noindex/release-0.2.21/src" ]] || { echo "0.2.21 kept without src" >&2; exit 1; }
[[ -d "$repo/build.noindex/release-0.2.22" && ! -d "$repo/build.noindex/release-0.2.22/src" ]] || { echo "0.2.22 kept without src" >&2; exit 1; }
[[ -d "$repo/build.noindex/darwin-arm64" ]] || { echo "darwin-arm64 must stay" >&2; exit 1; }

# 2. Failed build cleans up its partial output dir and leaves existing releases intact.
if PATH="$fake_bin:$PATH" BIJOU_REPO="$repo" MOCK_GO_FAIL=1 \
    "$build_script" >/dev/null 2>&1; then
  echo "expected failed build to exit non-zero" >&2
  exit 1
fi
after_fail=("$repo"/build.noindex/release-*)
count_after_fail=${#after_fail[@]}
[[ $count_after_fail == "2" ]] || { echo "expected 2 releases after failed build, got $count_after_fail" >&2; exit 1; }

# 3. Successful build creates new release, prunes down to default KEEP_RELEASES=1, leaves no src/.
PATH="$fake_bin:$PATH" BIJOU_REPO="$repo" \
  "$build_script" >/dev/null
releases=("$repo"/build.noindex/release-*)
[[ ${#releases[@]} == 1 ]] || { echo "expected 1 release after build, got ${#releases[@]}" >&2; exit 1; }
[[ -f "${releases[0]}/SOURCE_COMMIT" ]] || { echo "missing SOURCE_COMMIT" >&2; exit 1; }
[[ ! -d "${releases[0]}/src" ]] || { echo "release must not contain src/" >&2; exit 1; }
[[ -d "$repo/build.noindex/darwin-arm64" ]] || { echo "darwin-arm64 must stay" >&2; exit 1; }

# 4. --prune-only --keep 0 clears all release-* dirs.
BIJOU_REPO="$repo" "$build_script" --prune-only --keep 0
shopt -s nullglob
remaining=("$repo"/build.noindex/release-*)
[[ ${#remaining[@]} == 0 ]] || { echo "expected 0 releases after --keep 0" >&2; exit 1; }

# 5. --prune-only succeeds cleanly on an empty build.noindex (Bash 3.2 set -u safe).
BIJOU_REPO="$repo" "$build_script" --prune-only

publish_script="$script_dir/publish-release.sh"
pub_rel="$tmp/release-0.2.99"
mkdir -p "$pub_rel"
for i in 1 2 3 4; do
  printf 'archive-%d\n' "$i" >"$pub_rel/bijou-0.2.99-part${i}.tar.gz"
done
printf '{"version":"0.2.99"}\n' >"$pub_rel/update-darwin-arm64.json"
printf 'deadbeef  bijou-0.2.99-part1.tar.gz\n' >"$pub_rel/SHA256SUMS"

export R2_BUCKET=fixture R2_PUBLIC_URL=https://example.invalid
pub_log="$tmp/publish.log"
cat >"$fake_bin/wrangler" <<'EOF'
#!/bin/bash
set -euo pipefail
[[ $1 == "whoami" ]] && exit 0
sleep 0.05
if [[ ${MOCK_WRANGLER_FAIL:-0} == 1 && "$*" == *"part2"* ]]; then
  exit 1
fi
ts=$(python3 -c 'import time; print(f"{time.time():.6f}")')
printf '%s %s\n' "$ts" "$*" >>"$MOCK_PUB_LOG"
EOF
cat >"$fake_bin/gh" <<'EOF'
#!/bin/bash
set -euo pipefail
[[ $2 == "view" ]] && exit 0
printf 'GH %s %s\n' "$1" "$2" >>"$MOCK_PUB_LOG"
EOF
chmod +x "$fake_bin/wrangler" "$fake_bin/gh"

# Stage both TV variants without a desktop manifest, SDK, or signing key.
tv_rel="$tmp/tv-release"
mkdir -p "$tv_rel" "$repo/scripts" "$repo/tv/android" "$tmp/sdk/platforms"
cp "$script_dir/build-android-tv.sh" "$repo/scripts/"
cat >"$repo/tv/android/gradlew" <<'EOF'
#!/bin/bash
set -eu
build=app/build
[[ "$*" != *-Papi22=true* ]] || build=app/build/api22
out="$build/outputs/apk/release"
mkdir -p "$out"
for abi in arm64-v8a armeabi-v7a universal; do
  echo "$build $abi ${REVISION:-1}" >"$out/app-$abi-release.apk"
done
EOF
chmod +x "$repo/tv/android/gradlew"
ln -s /usr/bin/true "$fake_bin/java"
for libs in src/main/jniLibs build/api22-jni; do
  for abi in arm64-v8a armeabi-v7a; do
    mkdir -p "$repo/tv/android/app/$libs/$abi"
    touch "$repo/tv/android/app/$libs/$abi/libbijou_core.so"
  done
done
stage_tv() {
  JAVA_HOME="$tmp" ANDROID_HOME="$tmp/sdk" "$repo/scripts/build-android-tv.sh" \
    --skip-core --release-dir "$tv_rel" release "$@" >/dev/null
}
check_tv() {
  (cd "$tv_rel/android-tv" && shasum -a 256 -c ../SHA256SUMS >/dev/null)
  [[ $(wc -l <"$tv_rel/SHA256SUMS") -eq $1 ]]
}
stage_tv
check_tv 3
stage_tv --api22
check_tv 6
REVISION=2 stage_tv
check_tv 6
for prefix in bijou-tv bijou-tv-api22; do
  for abi in arm64-v8a armeabi-v7a universal; do
    grep -Fq "  $prefix-0.2.99-$abi.apk" "$tv_rel/SHA256SUMS"
  done
done
publish_tv() {
  PATH="$fake_bin:$PATH" BIJOU_REPO="$repo" "$publish_script" --github-only --dry-run "$tv_rel"
}
publish_tv >/dev/null
echo changed >>"$tv_rel/android-tv/bijou-tv-api22-0.2.99-universal.apk"
if publish_tv >/dev/null 2>&1; then
  echo "TV publication must reject an APK with a stale checksum" >&2
  exit 1
fi
stage_tv --api22
mv "$tv_rel/SHA256SUMS" "$tmp/sums"
if publish_tv >/dev/null 2>&1; then
  echo "TV publication must reject a missing SHA256SUMS" >&2
  exit 1
fi

: >"$pub_log"
if PATH="$fake_bin:$PATH" BIJOU_REPO="$repo" MOCK_PUB_LOG="$pub_log" MOCK_WRANGLER_FAIL=1 \
    "$publish_script" --no-site --jobs 4 "$pub_rel" >/dev/null 2>&1; then
  echo "expected failed R2 upload to exit non-zero" >&2
  exit 1
fi
if grep -q "no-cache" "$pub_log"; then
  echo "mutable manifests must not upload when an immutable upload fails" >&2
  exit 1
fi

: >"$pub_log"
PATH="$fake_bin:$PATH" BIJOU_REPO="$repo" MOCK_PUB_LOG="$pub_log" \
  "$publish_script" --no-site --jobs 4 "$pub_rel" >/dev/null
python3 - "$pub_log" <<'PY'
import sys
lines = open(sys.argv[1]).read().splitlines()
imm = [float(l.split()[0]) for l in lines if "immutable" in l]
mut = [float(l.split()[0]) for l in lines if "no-cache" in l]
gh = [l for l in lines if l.startswith("GH ")]
assert len(imm) == 4 and len(mut) == 2 and len(gh) == 1, lines
assert max(imm) <= min(mut), f"immutable {max(imm)} finished after mutable {min(mut)}"
PY

# Stage the real docs with a fixture host. Neither publishing command goes online.
cat >"$fake_bin/wrangler" <<'EOF'
#!/bin/bash
set -euo pipefail
[[ $1 == "pages" && $2 == "deploy" ]]
grep -Fx 'Sitemap: https://pages.example.invalid/sitemap.xml' "$3/robots.txt"
grep -F '<loc>https://pages.example.invalid/</loc>' "$3/sitemap.xml"
cp "$3/index.html" "$MOCK_PAGE"
EOF
cat >"$fake_bin/curl" <<'EOF'
#!/bin/bash
set -euo pipefail
[[ $* == *"https://pages.example.invalid/?v=0.2.99" ]]
cat "$MOCK_PAGE"
EOF
chmod +x "$fake_bin/wrangler" "$fake_bin/curl"
cp -R "$script_dir/../docs" "$repo/docs"
PATH="$fake_bin:$PATH" BIJOU_REPO="$repo" MOCK_PAGE="$tmp/live.html" \
  PAGES_PROJECT=fixture PAGES_URL=https://pages.example.invalid/ \
  "$script_dir/publish-site.sh" 0.2.99 >/dev/null
cmp "$script_dir/../docs/index.html" "$repo/docs/index.html"

echo "PASS: test-build-release.sh"
