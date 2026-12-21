<div align="center">
  <img src="docs/bijou-icon.png" width="88" height="88" alt="Bijou">
  <h1>Bijou</h1>
  <p>在一个窗口里看哔哩哔哩和 YouTube。</p>

  [安装](#安装) · [从源码构建](#从源码构建) · [常见问题](#常见问题faq) · [English](README.en.md)
</div>

打开 Bijou，默认进入两个频道共有的**长视频**页。在「设置 → 频道与账号 → 侧栏来源」选择「分开」，侧栏就会分别列出「哔哩哔哩」和「YouTube」。搜视频、看历史、从上次停下的地方接着看，都不用来回切换应用。

| 哔哩哔哩 | YouTube |
| --- | --- |
| ![哔哩哔哩播放页和弹幕](docs/screenshots/videos-bilibili.webp) | ![YouTube 播放页和字幕](docs/screenshots/videos-youtube.webp) |
| 按热度、时间等条件排序搜索结果，看分 P、番剧和直播，调节或屏蔽弹幕。 | 看订阅、Shorts 和直播，选音轨、切字幕、跳章节。翻译和自动字幕按需开启。 |

## 安装

Homebrew 版适用于 **Apple Silicon Mac、macOS 13 Ventura 及以上**。

```sh
brew install --cask jxu-dev-c/tap/bijou
```

更新时运行 `brew upgrade --cask bijou`，也可以直接下载 [GitHub Releases](https://github.com/jxu-dev-c/Bijou/releases/latest) 里的 `Bijou-*.zip`。发布包与源码进度可能不同。其他平台请以实际发布的文件为准，或从源码构建。

## 看视频

- **搜索**：在搜索框旁选「全局」「长视频」或一个具体频道。全局搜索包含 Shorts 等内容，长视频搜索侧重横屏视频。可以直接粘贴视频链接。
- **继续观看**：侧栏显示未看完的视频和最近看过的内容。播放进度保存在本机。切换平台不需要重新登录另一个账号。
- **频道与账号**：在「设置 → 频道与账号」调整顺序、隐藏频道或重新显示。至少保留一个可见频道。
- **分屏**：把另一个频道拖到窗口边缘，或右键频道选「在副栏打开」。在视频上按 `?` 查看可用快捷键。
- **快捷键**：`⌘1` 切到哔哩哔哩，`⌘2` 切到 YouTube；非 macOS 用 Ctrl 代替 ⌘。按 `⌃⌘S` 折叠或展开 Mac 侧栏。
- **电视**：Android TV 客户端使用同一套 Go 核心。可用遥控器浏览、通过手机打开链接，或在局域网内与已授权的桌面端配对。只与自己信任的设备配对。

![哔哩哔哩播放页的字幕选项](docs/screenshots/videos-subtitles.webp)

## 从源码构建

安装 [Go](https://go.dev/)（版本见 [go.mod](go.mod)）。macOS 开发需安装 Xcode 命令行工具。桌面 UI 使用 [MyGo](https://github.com/egoist/mygo)，macOS 播放走 AVFoundation，Windows 走 Media Foundation。

```sh
git clone https://github.com/jxu-dev-c/Bijou.git
cd Bijou
go test -short ./...
go run .
```

- **macOS 本地打包**：在 Apple Silicon Mac 上执行 `VERSION=0.2.95-bijou.0 scripts/bijou-package`。默认使用临时签名，生成 `build.noindex/bijou/Bijou.app`，不会发布。
- **Android TV**：设置 `ANDROID_HOME`、`JAVA_HOME` 和 Android NDK，运行 `./scripts/build-android-tv.sh --test debug`。Android 5.1 加 `--api22`。两种构建都包含 ARM64 和 ARMv7；32 位构建需要独立安装的 Go 工具链，不能把运行时覆盖文件放在模块缓存中。
- **本机 CLI**：`bijou` 让本机 Agent 查询正在播放的视频、字幕、历史和笔记，并在你允许时控制播放。安装方式和全部命令见 [CLI 文档](docs/agent-cli.md)，从源码运行用 `go run ./cmd/bijou --pretty status`。
- **验证**：`go test ./...` 包含本地媒体集成测试，部分用例需要 FFmpeg 或可选素材。详见 [播放验证](PERFORMANCE.md)、[已知限制](PROGRESS.md) 和 [贡献指南](CONTRIBUTING.md)。

## 常见问题（FAQ）

**数据放在哪里？** 新安装在系统配置目录下的 `Bijou` 文件夹保存设置、历史和各自的登录会话。macOS 默认是 `~/Library/Application Support/Bijou`。升级时继续读取已有配置，不搬移登录文件。旧来源的历史条目不再展示，下一次保存会按支持的频道写入。先备份再切回旧版本。用 CLI 的 `status` 能查看实际目录。

**需要登录吗？** 可以先浏览公开内容。互动、部分画质和受限内容需要平台账号或相应权限。实际可用性取决于平台、账号和所在地区。设置备份不含登录会话、API 密钥和本机 Agent 授权。

**连接或播放失败怎么办？** 先确认同一个链接在浏览器中能打开。YouTube 可使用系统代理或「设置 → 通用」中的代理，哔哩哔哩默认直连。Windows 解码 HEVC 需要系统提供相应解码器。仍有问题时，请在「设置 → 通用」复制诊断信息，去掉私人信息后[提交反馈](https://github.com/jxu-dev-c/Bijou/issues/new/choose)。

## 开源与致谢

Bijou 基于 margbug01 和其他贡献者的工作，按 [Apache License 2.0](LICENSE) 分发。项目与哔哩哔哩、YouTube 和 Google 没有官方关联。[平台标志](docs/brand-icons.md)归各自权利人所有。请遵守平台服务条款及内容授权。
