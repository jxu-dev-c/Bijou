<div align="center">
  <img src="docs/bijou-icon.png" width="88" height="88" alt="Bijou">
  <h1>Bijou</h1>
  <p>Watch Bilibili and YouTube in one window.</p>

  [Install](#install) · [Build](#build) · [FAQ](#faq) · [简体中文](README.md)
</div>

Bijou opens to a shared video library by default. To list Bilibili and YouTube individually in the sidebar, choose **Separate** under **Settings → Channels & Accounts → Sidebar sources**. You can search both services and resume videos from your watch history in either layout.

| Bilibili | YouTube |
| --- | --- |
| ![Bilibili playback with danmaku](docs/screenshots/videos-bilibili.webp) | ![YouTube playback with captions](docs/screenshots/videos-youtube.webp) |
| Sort video searches, browse series and live rooms, switch parts, and adjust or filter danmaku. | Browse subscriptions, Shorts and live streams. Change audio tracks, choose captions and jump to chapters. Translation is optional. |

## Install

The Homebrew cask supports **Apple Silicon Macs running macOS 13 Ventura or later**.

```sh
brew install --cask jxu-dev-c/tap/bijou
```

Run `brew upgrade --cask bijou` to update, or download the `Bijou-*.zip` from [GitHub Releases](https://github.com/jxu-dev-c/Bijou/releases/latest). Published builds may lag behind the source. For other platforms, check the available release assets or build from source.

## Watching videos

- **Search** across both services, limit results to long-form videos or choose a single channel. You can also paste a video URL.
- **Continue watching** from the sidebar. Progress is saved locally; each channel has its own session.
- **Channels and accounts** lets you change the order or hide a channel. One channel always remains visible.
- **Split view**: drag a channel to the edge of the window or use its context menu to open it beside the current one. Press `?` over a video for shortcuts.
- **Switch channels** with `⌘1` for Bilibili and `⌘2` for YouTube (Ctrl instead of ⌘ outside macOS). Toggle the Mac sidebar with `⌃⌘S`.
- **Android TV** uses the same Go core. Browse with a remote, send links from your phone or pair with an authorized desktop on your local network. Only pair with devices you trust.

![Caption options during Bilibili playback](docs/screenshots/videos-subtitles.webp)

## Build

Install [Go](https://go.dev/) as specified by [go.mod](go.mod), and the Xcode Command Line Tools on macOS. The desktop uses [MyGo](https://github.com/egoist/mygo) with AVFoundation on macOS and Media Foundation on Windows.

```sh
git clone https://github.com/jxu-dev-c/Bijou.git
cd Bijou
go test -short ./...
go run .
```

- **macOS package:** on Apple Silicon, `VERSION=0.2.95-bijou.0 scripts/bijou-package` builds an ad hoc signed `build.noindex/bijou/Bijou.app` without publishing it.
- **Android TV:** set `ANDROID_HOME` and `JAVA_HOME`, install the Android NDK, then run `./scripts/build-android-tv.sh --test debug`. Add `--api22` for Android 5.1. Both variants build for ARM64 and ARMv7. Use a standalone Go toolchain for the 32-bit runtime overlay, outside the Go module cache.
- **Local CLI:** `bijou` lets a local agent ask what is playing, read transcripts, history and notes, and control playback where you allow it. See the [CLI reference](docs/agent-cli.md) for installing it and every command, or run `go run ./cmd/bijou --pretty status` from source.
- **Tests:** `go test ./...` includes local media integration tests. Some require FFmpeg or optional video fixtures. See [playback validation](PERFORMANCE.md), [known limitations](PROGRESS.md) and [contributing](CONTRIBUTING.md).

## FAQ

**Where are my files?** New installations store settings, watch history and separate account sessions in the system configuration directory under `Bijou`, by default `~/Library/Application Support/Bijou` on macOS. Upgrades reuse an existing profile without moving credentials. Unsupported history entries are ignored and omitted on subsequent writes. Back up your profile before switching back to an older build. The CLI reports the actual paths.

**Do I need to sign in?** Start with public videos. Interactions, some quality levels and restricted content require a suitable account or entitlement. Availability depends on the service, account and region. Settings backups do not include sessions, API keys or local agent permissions.

**What if playback fails?** Check that the same link works in your browser. YouTube uses your system proxy unless you configure one under General. Bilibili connects directly by default. HEVC playback on Windows requires a compatible decoder. Before [filing a report](https://github.com/jxu-dev-c/Bijou/issues/new/choose), remove any private details from the diagnostics in Settings → General.

## Credits and license

Bijou builds on work by margbug01 and other contributors. The source is licensed under [Apache 2.0](LICENSE). This independent project is not affiliated with Bilibili, YouTube or Google. [Service logos](docs/brand-icons.md) belong to their respective owners. Respect each platform's terms and content rights.
