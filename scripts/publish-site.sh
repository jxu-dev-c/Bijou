#!/bin/bash
# Publish the two-channel page with this release’s version and deployment URL.
set -euo pipefail

repo=${BIJOU_REPO:-$(cd "$(dirname "$0")/.." && pwd)}
project=${PAGES_PROJECT:?Set PAGES_PROJECT}
site_url=${PAGES_URL:?Set PAGES_URL}

die() { printf 'publish-site: %s\n' "$*" >&2; exit 1; }

version=${1:-$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["version"])' "$repo/mygo.json")}
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "bad version: $version"
command -v wrangler >/dev/null 2>&1 || die "wrangler not found (install via brew install cloudflare-wrangler)"

stage=$(mktemp -d "${TMPDIR:-/tmp}/bijou-site.XXXXXX")
trap 'rm -rf "$stage"' EXIT
cp -R "$repo/docs/." "$stage/"

# The public host belongs to the deployment, not the source checkout.
python3 - "$stage" "$site_url" "$version" <<'PYTHON'
import pathlib, re, sys, urllib.parse
from xml.sax.saxutils import escape

stage = pathlib.Path(sys.argv[1])
base = sys.argv[2].rstrip("/") + "/"
url = urllib.parse.urlsplit(base)
if url.scheme != "https" or not url.hostname or url.username or url.query or url.fragment or any(c.isspace() for c in base):
    raise SystemExit("PAGES_URL must be a public HTTPS base URL")
index = stage / "index.html"
html, count = re.subn(r'"softwareVersion": "[0-9.]+"', f'"softwareVersion": "{sys.argv[3]}"', index.read_text())
if count != 1:
    raise SystemExit("expected a single softwareVersion in docs/index.html")
index.write_text(html)
with (stage / "robots.txt").open("a") as robots:
    print(f"\nSitemap: {base}sitemap.xml", file=robots)
(stage / "sitemap.xml").write_text(
    '<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">'
    f'<url><loc>{escape(base)}</loc></url></urlset>\n'
)
PYTHON

printf 'Deploying site %s (v%s) to Pages project %s\n' "$site_url" "$version" "$project"
wrangler pages deploy "$stage" --project-name "$project" --branch main --commit-dirty=true

live=$(curl -fsS -H 'Cache-Control: no-cache' "${site_url%/}/?v=$version" | sed -n 's/.*"softwareVersion": "\([0-9.]*\)".*/\1/p' | head -n 1 || true)
[[ $live == "$version" ]] || die "site still reports v${live:-?} after deploy"
printf 'Site live at %s (v%s)\n' "$site_url" "$live"
