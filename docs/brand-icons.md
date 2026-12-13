# Third-party brand icons

The source badges in `internal/app/*_logo.png` and
`tv/android/app/src/main/res/drawable-nodpi/mode_*.png` for 抖音, 红果短剧,
TikTok, 哔哩哔哩, YouTube and 番茄小说 are those platforms' own app icons, as
published in the Apple App Store and Google Play. They are rendered by
`scripts/brand-icons.py`, which fetches each icon by store ID, scales it to
128 pixels and rounds its corners. Nothing in the artwork is changed.

These icons are trademarks and copyrighted artwork of their owners:

| Badge | Owner |
| --- | --- |
| 抖音 | Beijing Douyin Information Service Co., Ltd. (ByteDance) |
| 红果短剧 | Beijing Bimo Liuxiang Technology Co., Ltd. (ByteDance) |
| TikTok | TikTok Pte. Ltd. (ByteDance) |
| 哔哩哔哩 | Shanghai Bilibili Technology Co., Ltd. |
| YouTube | Google LLC |
| 番茄小说 | Beijing Zhending Technology Co., Ltd. (ByteDance) |

They are **not** covered by this project's license. Bijou uses them only to
show which service a page, video or account comes from, and is not affiliated
with, endorsed by or sponsored by any of these companies. Do not use them as
the icon of Bijou itself or of any build of it.

The 人人视频 and MyTV (TVBox) badges, and the Bijou app icon, are this
project's own drawings (`resources/*.svg`).
