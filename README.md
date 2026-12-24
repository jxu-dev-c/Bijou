<div align="center">
  <img src="docs/bijou-icon.png" width="96" height="96" alt="Bijou">
  <h1>Bijou</h1>
  <p><strong>哔哩哔哩和 YouTube，一个原生窗口。</strong><br>一起搜，接着看。适用于桌面和 Android TV。</p>

  [安装](#安装) · [功能](#功能) · [本机 Agent](#本机-agent) · [从源码构建](#从源码构建) · [常见问题](#常见问题faq) · [English](README.en.md)
</div>

Bijou 是用 Go 写的开源视频客户端，把哔哩哔哩和 YouTube 放在同一个资料库里。两个平台共用搜索、历史、继续观看和收藏，账号各自登录。界面由 GPU 直接绘制，视频交给系统播放器解码，安装包里没有 Electron，也没有 FFmpeg。

| 哔哩哔哩 | YouTube |
| --- | --- |
| ![哔哩哔哩播放页、弹幕和评论](docs/screenshots/videos-bilibili.webp) | ![YouTube 播放页、字幕和评论](docs/screenshots/videos-youtube.webp) |

## 安装

Apple Silicon Mac，macOS 13 Ventura 或更高版本：

```sh
brew install --cask jxu-dev-c/tap/bijou
```

更新时运行 `brew upgrade --cask bijou`。不用 Homebrew 的话，从 [GitHub Releases](https://github.com/jxu-dev-c/Bijou/releases/latest) 下载 `Bijou-*.zip`。应用没有经过 Apple 公证，手动下载的版本第一次打开时可能被 macOS 拦下，需要在「系统设置 → 隐私与安全性」里允许。

| 平台 | 怎么获取 |
| --- | --- |
| macOS 13+，Apple Silicon | Homebrew 或 GitHub Releases |
| macOS Intel、Windows、Linux | [从源码构建](#从源码构建) |
| Android TV 6.0+（另有 5.1 版本） | [从源码构建 APK](#android-tv) |

本页介绍 `main` 分支的功能，发布包可能稍晚一些。还没发布的改动见[更新说明](CHANGELOG.md)。

## 功能

### 一个资料库

- **搜索**：默认同时搜两个平台的长视频，也可以单独搜哔哩哔哩或 YouTube。粘贴视频链接能直接打开。
- **继续观看和历史**：从上次停下的位置接着放，进度保存在本机。
- **收藏**：点视频下方的「收藏」，两个平台的视频存进同一个本机列表，不需要登录。
- **侧栏来源**：默认把两个平台聚合在「主页」，封面铺满窗口，不显示侧栏。想分开看，在「设置 → 频道与账号 → 侧栏来源」选「分开」。也可以调整频道顺序，或隐藏其中一个。

### 两个平台

点主页左上角 Bijou 图标旁的下拉箭头，选择「哔哩哔哩」或「YouTube」进入对应平台。进入平台后，同一菜单可以切换到另一平台或返回聚合主页。两站的视频封面都像主页一样平铺，左侧悬浮按钮切换栏目，顶部分区和搜索控件在滚动时保持原位。点作者名可以打开个人空间或频道。

- **哔哩哔哩**：分 P、合集、番剧和直播；发送弹幕，调节样式，按关键词屏蔽；评论、点赞和关注。可选的空降助手按社区标注跳过广告和片头片尾，需要自己填写兼容 SponsorBlock 的服务器。
- **YouTube**：订阅、Shorts 和直播；切换音轨和字幕，按章节跳转；查看和发布评论。普通视频可以下载为 MP4，中断后能继续，封面和字幕可以一起保存。

互动功能和部分画质需要登录对应平台的账号。

### 播放

在常规播放页，窗口底部的悬浮按钮可以打开相关推荐、评论、选集或章节，以及 AI 对话。悬停或用 Tab 键聚焦，按钮会横向展开显示名称。再次点击选中的按钮即可收起面板。展开长简介后，文字可以从按钮下方滚过。

- **小窗**：哔哩哔哩的视频和直播可以放进置顶小窗，弹幕照常显示。
- **字幕**：外语字幕可以自动译成中文。没有字幕的视频可以用 AI 实时字幕，接口由你自己填写，兼容 OpenAI 语音识别的云端服务或本机 whisper-server 都行。
- **外部播放器**：交给 mpv、IINA、VLC 或 PotPlayer 播放。
- **倍速和音量**：最高 3 倍速，可开启音量均衡。

![哔哩哔哩播放器的字幕菜单，可开启 AI 实时字幕](docs/screenshots/videos-subtitles.webp)

### 电视和多设备

Android TV 版和桌面端使用同一套 Go 核心，用遥控器浏览和播放。手机扫描电视上的二维码，就能输入文字、发送链接，不用装 App。

在「设置 → 通用 → 客厅电视伴侣」开启服务并配对后，电视会从桌面端同步设置、登录和观看记录。请只在可信的局域网里与自己的设备配对。

设置可以导出成文件，或备份到 WebDAV 网盘。

### 常用快捷键

| 操作 | macOS | Windows / Linux |
| --- | --- | --- |
| 切到哔哩哔哩 / YouTube | `⌘1` / `⌘2` | `Ctrl+1` / `Ctrl+2` |
| 折叠或展开侧栏 | `⌃⌘S` | `Ctrl+Alt+S` |
| 减速 / 加速 | `[` / `]` | `[` / `]` |
| 查看播放页的全部快捷键 | `?` | `?` |

播放快捷键可以在「设置 → 快捷键」里重新录制。

在 Mac 上，可以用键盘媒体键或控制中心暂停、继续播放。上一首和下一首可切换分 P、剧集或合集视频。单个视频的上一首从头播放，下一首打开第一个推荐视频（如有）。直播仅支持暂停和继续播放。

## 本机 Agent

命令行工具 `bijou` 让 Claude Code、Codex 等本机 Agent 知道你正在看什么：读取字幕、画面、评论和历史，记带时间点的笔记，并在你允许时控制播放。

```sh
bijou context                      # 正在看的视频：位置、章节、刚才说的话
bijou transcript --around now      # 当前位置前后的字幕
bijou notes add "回头再看" --at now
bijou control seek chapter:3       # 跳到第 3 章
```

运行 `bijou skill install`，检测本机的 Agent 并给它们装上 skill，之后直接问它们就行。需要 Node.js 22.20 以上。

在 Bijou 里按 `⌘J`（Windows 是 `Ctrl+J`）也能打开 AI 对话。它用这台电脑上的 Codex、Claude Code 或 OpenCode 回答，配置放在 Bijou 自己的文件夹里，不读你自己的 `AGENTS.md`、`CLAUDE.md`、skill 和 MCP。详见 [AI 对话](docs/ai-chat.md)。

读取和控制是「设置 → 通用 → 本机 Agent」里的两个开关，**默认都关闭**。Cookie、OAuth 令牌和 API 密钥不会出现在输出里。安装方式和全部命令见 [CLI 文档](docs/agent-cli.md)。

## 从源码构建

需要 [Go](https://go.dev/)，版本见 [go.mod](go.mod)。macOS 上还需要 Xcode 命令行工具。

```sh
git clone https://github.com/jxu-dev-c/Bijou.git
cd Bijou
go run .
```

运行测试：

```sh
go test -short . ./cmd/bijou ./internal/...
```

去掉 `-short` 会加上本地媒体集成测试，部分用例需要 FFmpeg 或可选素材，见[播放验证](PERFORMANCE.md)。

### macOS 应用包

在 Apple Silicon Mac 上运行下面的命令，生成 `build.noindex/bijou/Bijou.app`。默认使用临时签名，不会发布。

```sh
VERSION=0.2.95-bijou.0 scripts/bijou-package
```

### Android TV

安装 Android SDK 和 NDK，设置 `ANDROID_HOME` 和 `JAVA_HOME`，然后运行：

```sh
./scripts/build-android-tv.sh --test debug
```

Android 5.1 加 `--api22`。两种构建都包含 ARM64 和 ARMv7。32 位构建需要独立安装的 Go 工具链，不能用 Go 模块缓存里的那份。

### 代码结构

| 路径 | 内容 |
| --- | --- |
| `internal/app` | 桌面界面，基于 [MyGo](https://github.com/egoist/mygo) |
| `internal/bili`、`internal/yt` | 哔哩哔哩和 YouTube 客户端 |
| `internal/hub` | 两个平台共用的视频条目、历史和收藏 |
| `internal/media` | 播放：macOS 用 AVFoundation，Windows 用 Media Foundation，Linux 用 GStreamer |
| `internal/core`、`tv/android` | 电视版的 Go 核心和 Android 应用 |
| `cmd/bijou`、`internal/agentapi` | 命令行工具和它的本机接口 |

提 issue 或 PR 之前，请先读[贡献指南](CONTRIBUTING.md)。

## 常见问题（FAQ）

**需要登录吗？** 公开内容可以直接看。互动、部分画质和受限内容需要平台账号或相应权限，能看到什么取决于平台、账号和所在地区。

**数据存在哪里？** 设置、历史、收藏和登录会话都在系统配置目录的 `Bijou` 文件夹里，macOS 上是 `~/Library/Application Support/Bijou`。从旧版本升级会沿用原有目录，`bijou status` 能查看实际位置。设置备份不包含登录会话、API 密钥和本机 Agent 开关。

**可以换回旧版本吗？** 可以，但请先备份数据目录。旧版本支持过的其他平台，历史条目会在新版本下次保存时去掉。

**视频打不开怎么办？**

1. 在浏览器里打开同一个链接，确认能访问。
2. 检查代理。YouTube 默认使用系统代理，也可以在「设置 → 通用」单独填写；哔哩哔哩默认直连。
3. Windows 上播放 HEVC 需要系统装有对应的解码器。
4. 对照[已知限制](PROGRESS.md)。仍有问题时，在「设置 → 通用」复制诊断信息，去掉私人内容后[提交反馈](https://github.com/jxu-dev-c/Bijou/issues/new/choose)。

## 开源与致谢

Bijou 源自 margbug01 的 [MyDouyin](https://github.com/margbug01/MyDouyin)，感谢原作者和所有贡献者。代码按 [Apache License 2.0](LICENSE) 分发。

Bijou 是独立项目，与哔哩哔哩、YouTube 和 Google 没有官方关联。[平台标志](docs/brand-icons.md)归各自权利人所有。使用时请遵守平台服务条款，只下载你有权保存的内容。
