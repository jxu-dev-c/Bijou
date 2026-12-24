<div align="center">
  <img src="docs/bijou-icon.png" width="96" height="96" alt="Bijou">
  <h1>Bijou</h1>
  <p><strong>Bilibili and YouTube in one native window.</strong><br>Search both, pick up where you left off. For desktop and Android TV.</p>

  [Install](#install) · [Features](#features) · [Local agents](#local-agents) · [Build](#build-from-source) · [FAQ](#faq) · [简体中文](README.md)
</div>

Bijou is an open-source video client written in Go that puts Bilibili and YouTube in one library. The two services share search, history, Continue watching and favorites, and each keeps its own sign-in. The interface is drawn directly on the GPU and video is decoded by the system player, so the app ships without Electron or FFmpeg.

| Bilibili | YouTube |
| --- | --- |
| ![Bilibili playback with danmaku and comments](docs/screenshots/videos-bilibili.webp) | ![YouTube playback with captions and comments](docs/screenshots/videos-youtube.webp) |

## Install

On an Apple Silicon Mac running macOS 13 Ventura or later:

```sh
brew install --cask jxu-dev-c/tap/bijou
```

Run `brew upgrade --cask bijou` to update. Without Homebrew, download `Bijou-*.zip` from [GitHub Releases](https://github.com/jxu-dev-c/Bijou/releases/latest). The app is not notarized by Apple, so macOS may block a manual download the first time you open it. You can allow it under System Settings → Privacy & Security.

The interface starts in Chinese. To switch, open Settings (设置, at the bottom of the sidebar), then **外观与窗口 → 界面语言 · Language → English**.

| Platform | How to get it |
| --- | --- |
| macOS 13+, Apple Silicon | Homebrew or GitHub Releases |
| macOS Intel, Windows, Linux | [Build from source](#build-from-source) |
| Android TV 6.0+ (separate build for 5.1) | [Build the APK from source](#android-tv) |

This page describes the `main` branch, and published builds may lag behind it. Unreleased changes are listed in the [changelog](CHANGELOG.md) (in Chinese).

## Features

### One library

- **Search** long-form videos on both services by default, or select Bilibili or YouTube to search just that service. Paste a video link to open it directly.
- **Continue watching and history** resume from where you stopped. Progress is saved on your computer.
- **Favorites** keeps videos from both services in one local list, with no account needed.
- **Sidebar sources** combines both services under Home by default. To list them individually, choose **Separate** under **Settings → Channels & Accounts → Sidebar sources**. You can also reorder the channels or hide one.

### Both services

On Home, open the dropdown next to the Bijou icon at the top left and select **Bilibili** or **YouTube**. From either service, use the same menu to switch to the other service or return to Home. Both services use the same borderless grid as Home. The floating navigation buttons, filters and search stay in place as you scroll. Select a creator's name to visit their profile or channel.

- **Bilibili:** multi-part videos, collections, series and live rooms. Send danmaku (on-screen comments), adjust their style and filter them by keyword. Comment, like and follow. Optional segment skipping uses community data to jump past sponsors, intros and outros; you supply the SponsorBlock-compatible server.
- **YouTube:** subscriptions, Shorts and live streams. Switch audio tracks and captions, jump between chapters, and read or post comments. Regular videos can be downloaded as MP4, resumed if interrupted, and saved with their cover and captions.

Interactions and some quality levels require signing in to the service.

### Playback

The floating buttons at the bottom of the standard player open related videos, comments, episodes or chapters, and AI chat when available. Hover or press Tab to expand a button horizontally and see its name. Select the active button again to close the panel. Expanded descriptions scroll beneath the buttons.

- **Mini player:** keep a Bilibili video or live stream in a floating window, danmaku included.
- **Subtitles:** translate foreign captions into Chinese automatically. For videos without captions, AI live subtitles work with any OpenAI-compatible speech recognition endpoint you configure, whether a cloud service or a local whisper-server.
- **External players:** hand a video to mpv, IINA, VLC or PotPlayer.
- **Speed and volume:** play at up to 3x and even out loudness between videos.

![Subtitle menu in the Bilibili player, with AI live subtitles](docs/screenshots/videos-subtitles.webp)

### TV and other devices

The Android TV app runs on the same Go core as the desktop and is built for a remote. Scan the QR code on the TV with your phone to type text or send links, with no phone app to install.

Turn on **Settings → General → Living room TV companion** and pair the TV to sync settings, sign-ins and watch history from the desktop. Only pair your own devices, on a network you trust.

You can export settings to a file or back them up to WebDAV storage.

### Keyboard shortcuts

| Action | macOS | Windows / Linux |
| --- | --- | --- |
| Switch to Bilibili / YouTube | `⌘1` / `⌘2` | `Ctrl+1` / `Ctrl+2` |
| Collapse or expand the sidebar | `⌃⌘S` | `Ctrl+Alt+S` |
| Slower / faster | `[` / `]` | `[` / `]` |
| Show every playback shortcut | `?` | `?` |

Playback shortcuts can be rebound under **Settings → Shortcuts**.

On Mac, use the media keys or Control Center to pause and resume playback. Previous and Next switch parts, episodes, or videos in a collection. For standalone videos, Previous restarts the video and Next opens the first recommendation if available. Live streams support pause and resume only.

## Local agents

The `bijou` command lets agents on your computer, such as Claude Code and Codex, see what you are watching. They can read the transcript, current frame, comments and history, take timestamped notes and, if you allow it, control playback.

```sh
bijou context                      # the current video: position, chapters, what was just said
bijou transcript --around now      # captions around the current position
bijou notes add "Come back to this" --at now
bijou control seek chapter:3       # jump to chapter 3
```

Run `bijou skill install` to detect the agents on your computer and give them a skill for it, then just ask them. It needs Node.js 22.20 or later.

Press `⌘J` (`Ctrl+J` on Windows) to open AI chat in Bijou. Codex, Claude Code or OpenCode on your computer answers, set up in a folder of Bijou's own, without your `AGENTS.md`, `CLAUDE.md`, skills or MCP servers. See [AI chat](docs/ai-chat.md) (in Chinese).

Reading and control are separate switches under **Settings → General → Local agent**, and **both are off by default**. Cookies, OAuth tokens and API keys never appear in the output. The [CLI reference](docs/agent-cli.md) (in Chinese) covers installation and every command.

## Build from source

You need [Go](https://go.dev/) at the version in [go.mod](go.mod), plus the Xcode Command Line Tools on macOS.

```sh
git clone https://github.com/jxu-dev-c/Bijou.git
cd Bijou
go run .
```

Run the tests:

```sh
go test -short . ./cmd/bijou ./internal/...
```

Without `-short`, local media integration tests run too. Some of them need FFmpeg or optional video fixtures; see [playback validation](PERFORMANCE.md).

### macOS app bundle

On an Apple Silicon Mac, this builds `build.noindex/bijou/Bijou.app`. It is ad hoc signed by default and nothing is published.

```sh
VERSION=0.2.95-bijou.0 scripts/bijou-package
```

### Android TV

Install the Android SDK and NDK, set `ANDROID_HOME` and `JAVA_HOME`, then run:

```sh
./scripts/build-android-tv.sh --test debug
```

Add `--api22` for Android 5.1. Both variants build for ARM64 and ARMv7. The 32-bit build needs a standalone Go toolchain, not the copy in the Go module cache.

### Code layout

| Path | Contents |
| --- | --- |
| `internal/app` | Desktop interface, built with [MyGo](https://github.com/egoist/mygo) |
| `internal/bili`, `internal/yt` | Bilibili and YouTube clients |
| `internal/hub` | Video items, history and favorites shared by both services |
| `internal/media` | Playback: AVFoundation on macOS, Media Foundation on Windows, GStreamer on Linux |
| `internal/core`, `tv/android` | Go core and Android app for the TV version |
| `cmd/bijou`, `internal/agentapi` | Command-line tool and its local API |

Read the [contributing guide](CONTRIBUTING.md) before opening an issue or pull request.

## FAQ

**Do I need to sign in?** Not for public videos. Interactions, some quality levels and restricted content require an account or entitlement, and availability depends on the service, account and region.

**Where is my data?** Settings, history, favorites and sign-in sessions are in a `Bijou` folder in the system configuration directory, which is `~/Library/Application Support/Bijou` on macOS. Upgrades keep using an existing folder, and `bijou status` shows the actual location. Settings backups leave out sign-in sessions, API keys and the local agent switches.

**Can I go back to an older version?** Yes, but back up the data folder first. History from services that older versions supported is dropped the next time the current version saves.

**What if a video won't play?**

1. Open the same link in your browser to confirm it is available.
2. Check your proxy. YouTube uses the system proxy unless you set one under Settings → General; Bilibili connects directly by default.
3. On Windows, HEVC playback requires a system decoder.
4. Compare with the [known limitations](PROGRESS.md). If it still fails, copy the diagnostics from Settings → General, remove anything private and [file a report](https://github.com/jxu-dev-c/Bijou/issues/new/choose).

## Credits and license

Bijou grew out of [MyDouyin](https://github.com/margbug01/MyDouyin) by margbug01. Thanks to its author and every contributor. The code is licensed under [Apache 2.0](LICENSE).

Bijou is an independent project, not affiliated with Bilibili, YouTube or Google. [Service logos](docs/brand-icons.md) belong to their owners. Follow each service's terms, and download only what you have the right to keep.
