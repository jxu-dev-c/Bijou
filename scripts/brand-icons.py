#!/usr/bin/env python3
"""Render the source badges from each platform's official app icon.

This script fetches those icons and writes the 128-pixel badges:

    internal/app/<mode>_logo.png
    tv/android/app/src/main/res/drawable-nodpi/mode_<mode>.png


The icons are the trademarks of their owners and are not covered by this
project's license; see docs/brand-icons.md.

Usage: python3 scripts/brand-icons.py   (needs Pillow and network access)
"""

import io
import json
import pathlib
import re
import sys
import urllib.parse
import urllib.request

from PIL import Image, ImageDraw

ROOT = pathlib.Path(__file__).resolve().parent.parent
SIZE = 128
# The corner radius every badge shares: rx 206 on the 896 squircle of
# resources/icon.svg.
RADIUS = 206 / 896
UA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) AppleWebKit/605.1.15"

# mode: (id, country). App Store IDs are the publisher's own listing.
SOURCES = {
    "bili": ("736536022", "cn"),  # 哔哩哔哩 · Shanghai Bilibili Animation
    "youtube": ("544007664", "us"),  # YouTube · Google LLC
}


def fetch(url: str) -> bytes:
    req = urllib.request.Request(url, headers={"User-Agent": UA})
    with urllib.request.urlopen(req, timeout=30) as r:
        return r.read()


def appstore_icon(track_id: str, country: str) -> Image.Image:
    q = urllib.parse.urlencode({"id": track_id, "country": country})
    res = json.loads(fetch("https://itunes.apple.com/lookup?" + q))["results"]
    if not res:
        sys.exit(f"App Store has no app {track_id} in {country}")
    art = res[0]["artworkUrl512"]
    art = re.sub(r"/\d+x\d+bb\.\w+$", "/1024x1024bb.png", art)
    print(f"  {res[0]['trackName']} · {res[0]['sellerName']}")
    return Image.open(io.BytesIO(fetch(art)))


def badge(icon: Image.Image) -> Image.Image:
    icon = icon.convert("RGBA")
    # Trim the store's 1-pixel edge, which on some icons is a grey seam.
    w, h = icon.size
    icon = icon.crop((2, 2, w - 2, h - 2)).resize((SIZE, SIZE), Image.LANCZOS)
    big = SIZE * 8
    mask = Image.new("L", (big, big), 0)
    ImageDraw.Draw(mask).rounded_rectangle((0, 0, big - 1, big - 1), radius=big * RADIUS, fill=255)
    mask = mask.resize((SIZE, SIZE), Image.LANCZOS)
    out = Image.new("RGBA", (SIZE, SIZE), (0, 0, 0, 0))
    out.paste(icon, (0, 0), mask)
    # A hairline inside the edge, so the white YouTube tile keeps
    # its shape on the light theme; on dark tiles it does not show.
    rim = Image.new("L", (big, big), 0)
    ImageDraw.Draw(rim).rounded_rectangle((0, 0, big - 1, big - 1), radius=big * RADIUS, outline=255, width=8)
    rim = rim.resize((SIZE, SIZE), Image.LANCZOS).point(lambda v: v * 0.10)
    edge = Image.new("RGBA", (SIZE, SIZE), (0, 0, 0, 255))
    edge.putalpha(rim)
    return Image.alpha_composite(out, edge)


def main() -> None:
    for mode, (ident, country) in SOURCES.items():
        print(mode)
        icon = appstore_icon(ident, country)
        img = badge(icon)
        targets = [ROOT / "internal/app" / f"{mode}_logo.png"]
        tv = ROOT / "tv/android/app/src/main/res/drawable-nodpi" / f"mode_{mode}.png"
        if tv.exists():
            targets.append(tv)
        for path in targets:
            img.save(path, optimize=True)
            print(f"  -> {path.relative_to(ROOT)}")


if __name__ == "__main__":
    main()
