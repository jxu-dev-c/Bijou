<div align="center">
  <img src="docs/bijou-icon.png" width="96" height="96" alt="">
  <h1>Bijou</h1>
  <p><strong>Bilibili and YouTube. One native window.</strong></p>
  <p>
    <a href="#install">Install</a> ·
    <a href="#features">Features</a> ·
    <a href="#build-from-source">Build from source</a> ·
    <a href="#faq">FAQ</a> ·
    <a href="README.md">简体中文</a>
  </p>
  <a href="https://www.youtube.com/watch?v=5v3xxw6Gcik"><img src="docs/film/bijou.webp" width="860" alt="Clips from the Bijou film: Home, full-screen playback and AI chat"></a>
  <p><sub>Select the picture to watch the full film on YouTube: 82 seconds, no sound</sub></p>
</div>

Bijou is an open-source video client written in Go. Recommendations, search, history and favorites from both services sit together, and each service keeps its own sign-in. The interface is drawn on the GPU and the system player decodes the video. There is no Electron and no FFmpeg, and the download is 12.5 MB.

## Install

On an Apple Silicon Mac with macOS 13 or later:

```sh
brew install --cask jxu-dev-c/tap/bijou
```

Update with `brew upgrade --cask bijou`. You can also download the zip from [Releases](https://github.com/jxu-dev-c/Bijou/releases/latest). The app is not notarized by Apple, so the first time you open a manual download, allow it under System Settings → Privacy & Security.

On an Intel Mac, Windows or Linux, [build from source](#build-from-source).

The interface starts in Chinese. To switch, open 设置 (Settings), then **外观与窗口 → 界面语言 · Language → English**.

## Features

### One home

![Home, with Bilibili and YouTube videos in one grid](docs/screenshots/home.webp)

- One search returns results from both services. Paste a video link to open it directly.
- History, watch progress and favorites are saved on your computer. Favorites need no account.
- To browse one service at a time, use the arrow next to the icon at the top left.

### Playback

![Full-screen playback with danmaku and controls over the picture](docs/screenshots/fullscreen.webp)

- **Bilibili:** multi-part videos, collections, series and live streams. Send danmaku (on-screen comments), restyle them, or block them by keyword. Comments, likes and follows work too.
- **YouTube:** subscriptions, Shorts, live streams, chapters, audio tracks and comments. Regular videos download as MP4 and resume if interrupted.
- **Subtitles:** foreign subtitles are translated into Chinese, with both languages on screen if you like. For videos without any, connect your own speech recognition endpoint to generate them live.
- **More:** an always-on-top mini player, speeds up to 3x, loudness leveling, and handoff to mpv, IINA, VLC or PotPlayer.

Press `?` to see every shortcut.

### AI chat

![AI chat beside the player, summarizing the video](docs/screenshots/ai.webp)

Press `⌘J` (`Ctrl+J` on Windows and Linux) to ask about the video you're watching. The answers come from Codex, Claude Code or OpenCode on your computer, using the sign-in each already has. Bijou gives them a separate configuration and does not read your `AGENTS.md`, `CLAUDE.md`, skills or MCP servers. See [AI chat](docs/ai-chat.md) (in Chinese).

### Agents that watch along

The `bijou` command tells agents on your computer what you're watching and, if you allow it, lets them control playback:

```sh
bijou context                 # the current video: position, chapters, what was just said
bijou control seek chapter:3  # jump to chapter 3
bijou skill install           # teach the agents on this computer to use bijou
```

Reading and control are separate switches under **Settings → General → Local agent**, and **both start off**. Cookies, tokens and keys never appear in the output. Every command is in the [CLI reference](docs/agent-cli.md) (in Chinese).

## Build from source

You need [Go](https://go.dev/) at the version in [go.mod](go.mod), plus the Xcode Command Line Tools on macOS.

```sh
git clone https://github.com/jxu-dev-c/Bijou.git
cd Bijou
go run .
```

Run the tests with `go test -short . ./cmd/bijou ./internal/...`, and build the macOS app bundle with `VERSION=0.2.95-bijou.0 scripts/bijou-package`. Instructions for the Android TV version are at the top of [`scripts/build-android-tv.sh`](scripts/build-android-tv.sh).

| Path | Contents |
| --- | --- |
| `internal/app` | Interface, built with [MyGo](https://github.com/egoist/mygo) |
| `internal/bili`, `internal/yt` | Bilibili and YouTube clients |
| `internal/hub` | History and favorites shared by both services |
| `internal/media` | Playback: AVFoundation, Media Foundation, GStreamer |
| `cmd/bijou`, `internal/agentapi` | Command-line tool and its local API |

Read the [contributing guide](CONTRIBUTING.md) before opening an issue or pull request. Changes on `main` that are not released yet are in the [changelog](CHANGELOG.md) (in Chinese).

## FAQ

**Do I need to sign in?** Not for public videos. Interactions, some quality levels and restricted content need an account on that service.

**Where is my data?** In a `Bijou` folder in the system configuration directory, which is `~/Library/Application Support/Bijou` on macOS. Back it up before going back to an older version. Settings can be exported to a file or backed up to WebDAV, without sign-ins or keys.

**What if a video won't open?** Check that the link works in your browser, then check the proxy under Settings → General. YouTube uses the system proxy by default and Bilibili connects directly. HEVC on Windows needs a system decoder. If it still fails, compare with the [known limitations](PROGRESS.md) (in Chinese) and [file a report](https://github.com/jxu-dev-c/Bijou/issues/new/choose).

## Credits and license

Bijou grew out of [MyDouyin](https://github.com/margbug01/MyDouyin) by margbug01. Thanks to its author and every contributor. The code is licensed under [Apache 2.0](LICENSE).

The footage in the film and screenshots is from Blender open movies, [credited separately](docs/film/credits.md). [Service logos](docs/brand-icons.md) belong to their owners. Bijou is an independent project, not affiliated with Bilibili, YouTube or Google. Follow each service's terms, and download only what you have the right to keep.
