# Third-party brand icons

The source badges in `internal/app/*_logo.png` and
`tv/android/app/src/main/res/drawable-nodpi/mode_*.png` for Bilibili and YouTube are their
own icons, published in the Apple App Store. They are rendered by
`scripts/brand-icons.py`, which fetches each icon by store ID, scales it to
128 pixels and rounds its corners. Nothing in the artwork is changed.

These icons are trademarks and copyrighted artwork of their owners:

| Badge | Owner |
| --- | --- |
| 哔哩哔哩 | Shanghai Bilibili Technology Co., Ltd. |
| YouTube | Google LLC |

They are **not** covered by this project's license. Bijou uses them only to
show which service a page, video or account comes from, and is not affiliated
with, endorsed by or sponsored by any of these companies. Do not use them as
the icon of Bijou itself or of any build of it.
