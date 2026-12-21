#!/usr/bin/env bash
set -euo pipefail
export LC_ALL=C

[[ $# == 2 ]] || { echo "Usage: $0 VERSION SHA256" >&2; exit 1; }
version=$1
sha256=$2
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] ||
  { echo "Invalid cask version" >&2; exit 1; }
[[ "$sha256" =~ ^[0-9a-f]{64}$ ]] || { echo "Invalid SHA256" >&2; exit 1; }

mode=${SIGNING_MODE-}
if [[ -z ${SIGNING_MODE+x} ]]; then
  mode=adhoc
  if [[ -n "${SIGN_IDENTITY:-}" ]]; then
    mode=self-signed
  fi
fi
case "$mode" in
  self-signed) comment="signed with a self-signed identity, not notarized" ;;
  adhoc) comment="signed ad hoc, not notarized" ;;
  *) echo "SIGNING_MODE must be self-signed or adhoc" >&2; exit 1 ;;
esac

cat <<EOF
cask "bijou" do
  version "$version"
  sha256 "$sha256"

  url "https://github.com/jxu-dev-c/Bijou/releases/download/v#{version}/Bijou-#{version}.zip"
  name "Bijou"
  desc "Native video client for Bilibili and YouTube"
  homepage "https://github.com/jxu-dev-c/Bijou"

  depends_on arch: :arm64
  depends_on macos: :ventura

  app "Bijou.app"
  binary "#{appdir}/Bijou.app/Contents/Helpers/bijou"

  # $comment
  postflight_steps do
    run "/usr/bin/xattr", args: ["-dr", "com.apple.quarantine", "{{appdir}}/Bijou.app"],
                          writable_paths: ["Bijou.app"], writable_base: :appdir
  end

  uninstall quit: "com.jasonxu.bijou"

  zap trash: [
    "~/Library/Application Support/Bijou",
    "~/Library/Logs/Bijou",
    "~/Library/Preferences/com.jasonxu.bijou.plist",
  ]
end
EOF
