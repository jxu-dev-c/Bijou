<div align="center">
  <img src="docs/bijou-icon.png" width="96" height="96" alt="">
  <h1>Bijou</h1>
  <p><strong>哔哩哔哩和 YouTube，一个原生窗口。</strong></p>
  <p>
    <a href="#安装">安装</a> ·
    <a href="#功能">功能</a> ·
    <a href="#从源码构建">从源码构建</a> ·
    <a href="#常见问题">常见问题</a> ·
    <a href="README.en.md">English</a>
  </p>
  <a href="https://www.youtube.com/watch?v=5v3xxw6Gcik"><img src="docs/film/bijou.webp" width="860" alt="Bijou 介绍片片段：主页、全屏播放、AI 对话"></a>
  <p><sub>点画面到 YouTube 看完整介绍片，82 秒，无声</sub></p>
</div>

Bijou 是用 Go 写的开源视频客户端。两个平台的推荐、搜索、历史和收藏放在一起，账号各自登录。界面由 GPU 直接绘制，视频交给系统播放器解码。没有 Electron，也没有 FFmpeg，安装包 12.5 MB。

## 安装

Apple Silicon Mac，macOS 13 或更高版本：

```sh
brew install --cask jxu-dev-c/tap/bijou
```

更新用 `brew upgrade --cask bijou`。也可以从 [Releases](https://github.com/jxu-dev-c/Bijou/releases/latest) 下载 zip。应用没有经过 Apple 公证，手动下载的版本第一次打开时要在「系统设置 → 隐私与安全性」里允许。

Intel Mac、Windows 和 Linux 需要[从源码构建](#从源码构建)。

## 功能

### 一个主页

![主页，哔哩哔哩和 YouTube 的视频排在同一个网格里](docs/screenshots/home.webp)

- 搜一次，两个平台的结果都有。粘贴视频链接能直接打开。
- 历史、观看进度和收藏存在本机。收藏不需要登录。
- 想单独逛，点左上角图标旁的箭头，切到哔哩哔哩或 YouTube。

### 播放

![全屏播放，弹幕和控件浮在画面上](docs/screenshots/fullscreen.webp)

- **哔哩哔哩**：分 P、合集、番剧、直播。弹幕可以发送、改样式、按关键词屏蔽。评论、点赞、关注都在。
- **YouTube**：订阅、Shorts、直播、章节、多音轨和评论。普通视频可以下载为 MP4，中断后能继续。
- **字幕**：外语字幕自动译成中文，可以双语显示。没有字幕的视频，可以接上你自己的语音识别接口实时生成。
- **其他**：置顶小窗、最高 3 倍速、音量均衡，也能交给 mpv、IINA、VLC 或 PotPlayer 播放。

按 `?` 查看全部快捷键。

### AI 对话

![播放页右侧的 AI 对话，正在总结视频](docs/screenshots/ai.webp)

按 `⌘J`（Windows 和 Linux 是 `Ctrl+J`），问问正在看的视频。回答来自你电脑上已有的 Codex、Claude Code 或 OpenCode，用它们各自的登录。Bijou 给它们单独的配置，不读你的 `AGENTS.md`、`CLAUDE.md`、skill 和 MCP。详见 [AI 对话](docs/ai-chat.md)。

### 让 Agent 一起看

命令行工具 `bijou` 让本机的 Agent 知道你在看什么，也能在你允许后控制播放：

```sh
bijou context                 # 正在看的视频：位置、章节、刚才说的话
bijou control seek chapter:3  # 跳到第 3 章
bijou skill install           # 教会本机的 Agent 使用 bijou
```

读取和控制是两个开关，在「设置 → 通用 → 本机 Agent」里，**默认都关**。Cookie、令牌和密钥不会出现在输出里。全部命令见 [CLI 文档](docs/agent-cli.md)。

## 从源码构建

需要 [Go](https://go.dev/)，版本见 [go.mod](go.mod)。macOS 还需要 Xcode 命令行工具。

```sh
git clone https://github.com/jxu-dev-c/Bijou.git
cd Bijou
go run .
```

`go test -short . ./cmd/bijou ./internal/...` 运行测试，`VERSION=0.2.95-bijou.0 scripts/bijou-package` 生成 macOS 应用包。Android TV 版的构建说明在 [`scripts/build-android-tv.sh`](scripts/build-android-tv.sh) 开头。

| 路径 | 内容 |
| --- | --- |
| `internal/app` | 界面，基于 [MyGo](https://github.com/egoist/mygo) |
| `internal/bili`、`internal/yt` | 哔哩哔哩和 YouTube 客户端 |
| `internal/hub` | 两个平台共用的历史和收藏 |
| `internal/media` | 播放：AVFoundation、Media Foundation、GStreamer |
| `cmd/bijou`、`internal/agentapi` | 命令行工具和本机接口 |

提 issue 或 PR 之前，请先读[贡献指南](CONTRIBUTING.md)。`main` 上还没发布的改动见[更新说明](CHANGELOG.md)。

## 常见问题

**需要登录吗？** 公开视频不用。互动、部分画质和受限内容需要对应平台的账号。

**数据存在哪里？** 系统配置目录的 `Bijou` 文件夹，macOS 上是 `~/Library/Application Support/Bijou`。换回旧版本之前先备份它。设置可以导出成文件，或备份到 WebDAV，其中不含登录信息和密钥。

**视频打不开？** 先在浏览器里确认链接能访问，再看「设置 → 通用」里的代理。YouTube 默认用系统代理，哔哩哔哩直连。Windows 播放 HEVC 需要系统解码器。还不行就对照[已知限制](PROGRESS.md)，再[提交反馈](https://github.com/jxu-dev-c/Bijou/issues/new/choose)。

## 致谢与许可

Bijou 源自 margbug01 的 [MyDouyin](https://github.com/margbug01/MyDouyin)，感谢原作者和所有贡献者。代码按 [Apache License 2.0](LICENSE) 分发。

介绍片和截图里的影片来自 Blender 开放电影，[署名和许可](docs/film/credits.md)另列。[平台标志](docs/brand-icons.md)归各自权利人所有。Bijou 是独立项目，与哔哩哔哩、YouTube 和 Google 没有关联。请遵守平台服务条款，只下载你有权保存的内容。
