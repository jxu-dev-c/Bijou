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

## 再用公开内容

只在允许联网的环境下执行。推荐用新的测试配置，避免改变个人历史和登录状态。

- **哔哩哔哩**：macOS 运行 `BILI_LIVE_TEST=1 go test -count=1 -v -run '^TestLiveBili(Smoke|DASHPlayback|LiveHLS)$' ./internal/bili ./internal/media`。检查游客搜索、点播首帧、跳到第 5 秒后的画面和直播就绪状态。直播间可能已下播。
- **YouTube**：从主窗口打开频道，搜索一条允许公开观看的视频；检查播放、暂停、跳转和回到历史后续播。要测量原生窗口首帧和持续播放，可在独立测试账号下运行 `BIJOU_YT_CHECK=M7lc1UVf-VE BIJOU_YT_PLAY=3 go run .`。程序会打开窗口，记录首帧和播放到第 3 秒的时间，然后退出。如果平台要求验证，请停止自动测试。
- **切换与分屏**：两个频道各打开一个视频，切换主副栏，关闭其中一个后重新打开。检查音轨没有重叠、历史回到正确的视频，近端连接数和内存不会随重复切换持续增长。电视上再用遥控器检查按键和焦点。

## 定位问题

出现卡顿时，记录系统、处理器、播放器、画质、是否直播、是否跳转及从点击到出画的时间。macOS 可用活动监视器对比同一进程稳定播放和反复切换后的内存；Windows 可用「设置 → 通用 → 复制诊断信息」检查进程资源和解码状态。请先去掉账号、令牌、路径及带签名的播放地址，再提供日志。

[已知限制](PROGRESS.md) · [贡献指南](CONTRIBUTING.md)
