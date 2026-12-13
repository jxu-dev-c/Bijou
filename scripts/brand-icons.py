#!/usr/bin/env python3
"""Render the source badges from each platform's official app icon.

The sidebar, source switcher and Android TV mode cards show every source
(抖音, 红果短剧, TikTok, 哔哩哔哩, YouTube, 番茄小说) with the icon its owner
ships in the app stores, so the badge looks exactly like the app people know.
This script fetches those icons and writes the 128-pixel badges:

    internal/app/<mode>_logo.png
    tv/android/app/src/main/res/drawable-nodpi/mode_<mode>.png

Each icon is looked up by its store ID, never by name, so a rename or a
look-alike app in the store cannot slip in. 人人视频 has left the App Store and
MyTV (TVBox) has no single owner, so those two keep their drawn badges.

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
# resources/icon.svg and the drawn badges, so official and drawn badges line
# up when they sit in one list.
RADIUS = 206 / 896
UA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) AppleWebKit/605.1.15"

# mode: (store, id, country). App Store IDs are the publisher's own listing.
SOURCES = {
    "douyin": ("appstore", "1142110895", "cn"),  # 抖音 · Beijing Douyin Technology
    "hongguo": ("appstore", "6451407032", "cn"),  # 红果短剧 · Beijing Bimo Liuxiang Technology
    "bili": ("appstore", "736536022", "cn"),  # 哔哩哔哩 · Shanghai Bilibili Animation
    "fanqie": ("appstore", "1468454200", "cn"),  # 番茄小说 · Beijing Zhending Technology
    "youtube": ("appstore", "544007664", "us"),  # YouTube · Google LLC
    # TikTok's App Store artwork has the iOS 26 rim drawn into it; its Play
    # Store icon is the same mark full bleed.
    "tiktok": ("play", "com.zhiliaoapp.musically", ""),  # TikTok · TikTok Pte. Ltd.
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


def play_icon(package: str) -> Image.Image:
    page = fetch(f"https://play.google.com/store/apps/details?id={package}&hl=en").decode()
    m = re.search(r'<meta property="og:image" content="([^"]+)"', page)
    if not m:
        sys.exit(f"Play Store has no icon for {package}")
    url = re.sub(r"=[^=/]*$", "", m.group(1)) + "=s1024"
    print(f"  {package}")
    return Image.open(io.BytesIO(fetch(url)))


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
    # A hairline inside the edge, so the white YouTube and 番茄 tiles keep
    # their shape on the light theme; on dark tiles it does not show.
    rim = Image.new("L", (big, big), 0)
    ImageDraw.Draw(rim).rounded_rectangle((0, 0, big - 1, big - 1), radius=big * RADIUS, outline=255, width=8)
    rim = rim.resize((SIZE, SIZE), Image.LANCZOS).point(lambda v: v * 0.10)
    edge = Image.new("RGBA", (SIZE, SIZE), (0, 0, 0, 255))
    edge.putalpha(rim)
    return Image.alpha_composite(out, edge)


def main() -> None:
    for mode, (store, ident, country) in SOURCES.items():
        print(mode)
        icon = appstore_icon(ident, country) if store == "appstore" else play_icon(ident)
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
