# 播放与性能验证

同一段视频应分别记录首帧、跳转后第一帧和稳定播放时的位置。不要把平台验证时间或网络等待当成解码速度。比较不同版本时，保持设备、账号状态、网络、画质和素材一致。

## 先用本地素材

在仓库根目录执行。快速测试覆盖两个平台的界面、搜索、历史、手机遥控和 Go/Android 数据约定。媒体测试使用本机回环服务，不需要平台账号。

```sh
go test -short ./...
go test -race -short ./internal/core ./internal/hub ./internal/app ./internal/media ./internal/bili ./internal/yt
```

macOS 上安装 FFmpeg 后，可生成一段 16 秒、30 帧/秒的 H.264/AAC 素材，运行包含原生解码的测试：

```sh
work="$(mktemp -d)"
ffmpeg -nostdin -v error -f lavfi -i 'testsrc2=size=640x360:rate=30:duration=16' \
  -f lavfi -i 'sine=frequency=440:duration=16' \
  -c:v libx264 -preset ultrafast -g 30 -c:a aac -movflags +faststart "$work/sample.mp4"
BIJOU_TEST_MP4="$work/sample.mp4" go test -count=1 ./...
```

- `TestLiveDASHStartsWithoutReadingTracksWhole` 检查到首帧前是否拉取整条音视频轨。`TestLiveDASHPlaysEveryPictureAt3x` 单独测量高速路径。
- `TestSABRProxyFMP4AndSeek`、`TestSABRProxyMPEGTS` 和 `TestDownloadSABR` 覆盖模拟 YouTube 分段的读取、跳转和音视频合成。
- `TestFLVPlaysInAVPlayer` 检查本地 FLV 的出画和播放进度。`TestSubtitleAudioReadsBiliLiveFLVAndHLS` 检查直播转写能否取得音频。
- 需要量化直播延迟时，单独运行 `BIJOU_TEST_LIVE_EDGE=1 go test -run '^TestLiveEdgeLag$' -count=1 -v ./internal/media`。本地服务器生成两组不同的关键帧间隔，各测三个起播时机，耗时约三分钟。

## 沉浸式播放页性能基线（PR #68）

基线为 `861a25dc`，测试机为 Apple M5、macOS 26.5.1、Go 1.27.3。用以下命令复测，比较单核耗时和每次操作的 Go 堆分配中位数。

```sh
go test -run '^$' -bench '^Benchmark(Ambient.*|SurroundImages)$' -benchmem -cpu=1 -count=5 ./internal/app ./internal/media
go test -run '^Test(Ambient|MiniProgress|LayerMasksOnlyWhenCropped)' -count=1 ./internal/app ./internal/media
```

| 操作 | 基线耗时 | 优化后耗时 | 基线 B/op | 优化后 B/op |
|---|---:|---:|---:|---:|
| 生成 1400×850 窗口的三张遮罩 | 836 µs | 138 µs | 596,288 | 14,530 |
| 将三张遮罩交给 Core Graphics | 403 µs | 238 µs | 2,266,552 | 5,664 |
| 首次构建 320×180 图像金字塔 | 305 µs | 171 µs | 1,415,408 | 263,264 |
| 更新一帧软件背景，含金字塔 | 1,583 µs | 1,156 µs | 4,132 | 645 |

遮罩只在布局或文字区域变化时生成。上表按预热后的工作区测量，首次构建金字塔一项单独计入分配。Core Graphics 仍持有 RGBA 图像，B/op 不含原生内存。前两项分别测计算和转换，不含系统合成。新增的金字塔和 Core Graphics 基准也用同一测试代码测了基线版本。

### 不同视频下的画面和开销

用 FFmpeg 按每秒 15 帧、长边 320 像素解出 RGBA。每组取 225 帧，短片循环播放。对四个旋转方向，用相同的非整数尺寸和侧栏开合轨迹，把每次计算的背景像素按顺序拼接后比较 SHA-256。两版的 6 组结果全部一致，共 5,400 帧。另用每组的一张静帧运行 `TestWatchShots`，6 × 19 张 PNG 全部相同。

固定 1280×820 窗口，按同一顺序连续更新软件背景，每组测 3 次，每次 450 帧。下表给出单核每帧耗时的中位数，解码和读盘在计时范围之外。

| 素材 | 基线 | 优化后 |
|---|---:|---:|
| [Sintel 预告片](https://media.w3.org/2010/05/sintel/trailer.mp4) | 1.54 ms | 1.14 ms |
| [Big Buck Bunny 预告片](https://media.w3.org/2010/05/bunny/trailer.mp4) | 1.57 ms | 1.43 ms |
| [MDN 花朵实拍](https://developer.mozilla.org/shared-assets/videos/flower.mp4) | 1.66 ms | 1.21 ms |
| 花朵视频裁成 608×1080 竖屏 | 3.19 ms | 2.39 ms |
| 768×768、60 fps 的分形图，每半秒反色 | 3.04 ms | 2.31 ms |
| 1280×720、30 fps 的 FFmpeg testsrc2 | 1.62 ms | 1.24 ms |

`TestAmbientGlassTexture` 对比了底部玻璃按钮下方的完整纹理和裁剪纹理。横屏、竖屏、方形分别从 244×165、240×227、285×235 缩到 161×22、91×14、161×22，像素相同。按钮横跨分区时会恢复所需范围。这只衡量这张纹理的像素量，不能用来推算 GPU 执行时间。

### macOS 窗口实播

临时测试入口用本地无声 MP4 驱动原生播放器，打开 1280×820 播放页和右侧面板，屏蔽鼠标事件。启动 5 秒后采样 10 秒。记录每秒 RSS 的中位数、`ps` 累计 CPU 时间差占单核的百分比，以及 `ioreg -r -c AGXDeviceUserClient` 中应用 PID 的 `accumulatedGPUTime` 增量。每个版本各测两次，第二轮交换顺序。表中列出两次读数的范围。

| 素材 | 版本 | RSS (MiB) | 单核 CPU (%) | 应用 GPU (ms/s) |
|---|---|---:|---:|---:|
| Sintel | 基线 | 139.2–139.9 | 4.0–6.2 | 17.2–20.7 |
| Sintel | 优化后 | 138.0–138.5 | 8.7–9.6 | 28.8–29.8 |
| 竖屏花朵 | 基线 | 150.8–150.9 | 4.8–8.8 | 16.7–21.4 |
| 竖屏花朵 | 优化后 | 146.6–147.8 | 8.4–10.7 | 19.3–20.3 |
| 分形反色 | 基线 | 154.0–155.1 | 10.4–11.7 | 25.6–27.3 |
| 分形反色 | 优化后 | 147.9–150.8 | 3.3–10.3 | 0.9–24.9 |

应用 GPU 时间不含 WindowServer 的合成与可变模糊，后者还受其他窗口影响。窗口可见性和系统负载会影响采样，部分样本的 CPU、GPU 读数升高。上述实播数据未显示整个播放器的内存、CPU 或 GPU 占用稳定降至四分之一。

## 再用公开内容

只在允许联网的环境下执行。推荐用新的测试配置，避免改变个人历史和登录状态。

- **哔哩哔哩**：macOS 运行 `BILI_LIVE_TEST=1 go test -count=1 -v -run '^TestLiveBili(Smoke|DASHPlayback|LiveHLS)$' ./internal/bili ./internal/media`。检查游客搜索、点播首帧、跳到第 5 秒后的画面和直播就绪状态。直播间可能已下播。
- **YouTube**：从主窗口打开频道，搜索一条允许公开观看的视频；检查播放、暂停、跳转和回到历史后续播。要测量原生窗口首帧和持续播放，可在独立测试账号下运行 `BIJOU_YT_CHECK=M7lc1UVf-VE BIJOU_YT_PLAY=3 go run .`。程序会打开窗口，记录首帧和播放到第 3 秒的时间，然后退出。如果平台要求验证，请停止自动测试。
- **切换频道**：两个频道各打开一个视频，来回切换，关闭其中一个后重新打开。检查音轨没有重叠、历史回到正确的视频，近端连接数和内存不会随重复切换持续增长。电视上再用遥控器检查按键和焦点。

## 定位问题

出现卡顿时，记录系统、处理器、播放器、画质、是否直播、是否跳转及从点击到出画的时间。macOS 可用活动监视器对比同一进程稳定播放和反复切换后的内存；Windows 可用「设置 → 通用 → 复制诊断信息」检查进程资源和解码状态。请先去掉账号、令牌、路径及带签名的播放地址，再提供日志。

[已知限制](PROGRESS.md) · [贡献指南](CONTRIBUTING.md)
