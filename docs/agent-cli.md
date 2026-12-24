# Bijou 本机 CLI

`bijou` 是给本机 Agent（Claude Code、Codex 等）用的命令行工具：查 Bijou 正在放什么、视频里说了什么、你的历史和收藏，记笔记，以及在你允许时控制播放。它不登录平台，也不保存任何东西；要问平台的事由正在运行的 Bijou 去问。

```sh
bijou context                          # 正在看的视频：放到哪里、简介、章节、刚才说的话
bijou transcript --around now          # 前后 90 秒的字幕
bijou notes add "这里没听懂" --at now --quote 30s
bijou control seek chapter:3
```

## 安装

- **Homebrew**：`brew install --cask` 装的 Bijou 会一起装好 `bijou`。
- **macOS 其他方式**：设置 → 通用 → 本机 Agent → 「安装命令行工具」，在 `/usr/local/bin/bijou` 建一个指向 app 里 `Contents/Helpers/bijou` 的链接。那里已有别的程序时不会替换。
- **Windows**：同一个设置项把安装目录下的 `cli` 文件夹加进当前用户的 `PATH`，重新打开终端后生效。
- **从源码运行**：`go run ./cmd/bijou --pretty status`，或 `go build -o ./build.noindex/bijou-cli ./cmd/bijou`。

### 让 Agent 知道它

```sh
bijou skill install                       # 检测本机的 Agent，给它们都装上
bijou skill install --agent claude-code   # 只装给指定的
bijou skill show                          # 只看内容
```

skill 内置在 `bijou` 里，只告诉 Agent 有这个命令、先用 `context`，其余由 Agent 自己查 `bijou help` 和 `-h`。检测和安装由 [vercel-labs/skills](https://github.com/vercel-labs/skills) 完成，支持的 Agent 和 `--agent` 的写法见[它的列表](https://github.com/vercel-labs/skills/blob/main/docs/agents.md)。它需要 Node.js 22.20 以上，安装时从 npm 下载到临时目录，用完删除，不发送遥测。装在用户目录里，对所有项目有效；重复运行就是更新，卸载用 `npx skills remove bijou -g`。

没有 Node.js 时，把 `bijou skill show` 的输出存成 Agent 的 `skills/bijou/SKILL.md`（Claude Code 是 `~/.claude/skills/`，Codex、Cursor 等是 `~/.agents/skills/`）。

## 开关

设置 → 通用 → 本机 Agent 里有两个开关，**默认都关**，存在 `settings.json` 的 `agentRead`、`agentControl` 里，仅保存在本机，不随配置备份或恢复同步：

| 开关 | 允许什么 |
|---|---|
| 允许本机 Agent 读取（`agentRead`） | 除 `status` 和 `skill` 外的所有命令，包括记笔记和整片转写 |
| 允许本机 Agent 控制播放（`agentControl`） | `bijou control`，它同时需要读取开关 |

`status` 不受开关限制，用户要靠它看到开关是关的；`skill` 不读任何数据，也不受限制。app 没有运行时，直接读文件的命令同样先看 `settings.json` 里的读取开关。关掉读取开关会结束 `watch`，并停掉正在进行的整片转写。

任何命令都不会输出 cookie、OAuth token 或 API key 原文，CLI 也不读登录文件的内容。

## 命令一览

| 命令 | 做什么 | app 没有运行时 |
|---|---|---|
| [`status`](#bijou-status) | 是否在运行、数据目录、开关 | 读文件 |
| [`now`](#bijou-now) | 正在播放什么、放到哪里 | 退出码 3 |
| [`context`](#bijou-context) | 回答视频问题要用的材料，一次打包 | 退出码 3 |
| [`resolve`](#bijou-resolve)、[`search`](#bijou-search) | 认出或找到一个视频 | `resolve` 只解析文本 |
| [`video info`](#bijou-video-info) | 视频的元数据 | 退出码 3 |
| [`transcript`](#bijou-transcript) | 视频说了什么 | 退出码 3 |
| [`frame`](#bijou-frame) | 现在的画面 | 退出码 3 |
| [`comments`、`danmaku`、`segments`](#评论弹幕和空降片段) | 评论、弹幕、空降片段 | 退出码 3 |
| [`notes …`](#bijou-notes) | 笔记 | `list`、`show`、`export` 读文件 |
| [`watch`](#bijou-watch) | 播放有变化就输出一行 | 退出码 3 |
| [`control …`](#bijou-control) | 控制播放 | 退出码 3 |
| [`config get`、`history`、`searches`、`downloads`、`favorites`](#本机数据) | 本机数据 | 读文件 |
| [`accounts`、`library …`、`history --cloud`](#账号和平台上的库) | 账号和平台上的库 | 退出码 3 |
| [`skill install`、`skill show`](#让-agent-知道它) | 给本机的 Agent 装上 skill | 照常 |

`bijou <命令> -h` 列出一个命令的参数。

## 目标（`--target`）

| 写法 | 指的是 |
|---|---|
| 不写、`focus` | 用户正在看的那一个（规则见 [`now`](#bijou-now)） |
| `main`、`pip` | 主区域、小窗 |
| `bili:BV1xx411c7mD`、`bili:av170001` | B站视频；`bili:BV1xx411c7mD?p=2` 指第 2 P，不写就是第 1 P |
| `bili:ep777`、`bili:ss33` | 番剧、电影等的一集，或一季。一季指正在放的那一集，没有在放就是第 1 集，并在 `note` 里说明 |
| `bili:live:21` | B站直播间 |
| `youtube:dQw4w9WgXcQ` | YouTube 视频 |
| `bijou://open?src=bili&id=BV1xx411c7mD&p=2&t=754` | Bijou 深链，可直接用作目标。命令行里请用引号包住整条链接 |
| 平台链接或分享文本 | 和手机遥控的解析相同（`internal/sharelink`）。B站链接的 `?p=` 是分 P；短链（`b23.tv` 等）由 app 解析 |

工具返回的视频 `url` 默认是 `bijou://open` 深链。搜索、历史、收藏和资料库列表也会给出深链，未看完的视频带上播放进度。引用视频时直接使用 `url`，例如 `[第二段](bijou://open?src=bili&id=BV1xx411c7mD&p=2&t=754)`。

响应里的目标是 `{"source": "bili", "id": "BV1xx411c7mD", "part": 2, "cid": 123456}`。`cid` 是 B站那一 P 或那一集的编号，多 P 视频按它区分字幕、弹幕和空降片段。

正在播放的视频不论用什么写法指定，都会对上那个播放器，所以 `--target bili:BV… --at now` 也能用。

## 时间参数

`754`、`754.5`、`12:34`、`1:02:03` 是视频里的秒数；`now` 是当前位置；`+30s`、`-10s`、`+1m30s`、`+90`、`-1:30` 是相对当前位置。`m:ss`、`h:mm:ss` 中第一段以后的每段都要小于 60。视频没有在播放时不能用 `now` 和相对时间。响应里的时间都是秒（浮点）。

## `bijou status`

输出应用是否正在运行、版本、配置目录、缓存目录、日志和套接字路径、授权开关及两个频道的可见性。`bili` 代表哔哩哔哩（设置键 `bilibili`），`youtube` 代表 YouTube。两者默认可见；隐藏频道不会改变频道 ID。

- 应用运行时，请求 `GET /agent/v1/status`，`running` 为 `true`，返回版本号。读取授权关闭时仍返回状态，退出码为 6。
- 应用未运行时，读取本机 `settings.json`，`running` 为 `false`，退出码为 0。升级安装沿用已有的配置目录，请以 `dataDir` 为准。

示例（路径和版本仅作演示）：

```json
{
  "schema": "bijou.status/v1",
  "running": true,
  "version": "0.3.0",
  "agentRead": true,
  "agentControl": false,
  "dataDir": "/home/me/.config/Bijou",
  "cacheDir": "/home/me/.cache/Bijou",
  "logFile": "/home/me/.config/Bijou/logs/app.log",
  "socket": "/home/me/.config/Bijou/agent.sock",
  "modes": [
    {
      "source": "bili",
      "enabled": true
    },
    {
      "source": "youtube",
      "enabled": true
    }
  ]
}
```

## `bijou now`

正在播放的内容，播放器在 `main` 槽位。结构见 golden 里的 `now`、`nowNothing`。

- **推算位置**：`positionSec` 是 `observedAt` 时的位置。`paused`、`buffering`、`seeking` 都为假且不是直播时，现在的位置是 `positionSec + (现在 - observedAt) × rate`，不超过 `durationSec`。文本输出已经推算过。`seeking` 时 `positionSec` 是要跳去的地方。
- **focus**：正在播放的那个播放器，`focusReason` 是 `only_player`。
- `focused` 为 `null` 时没有播放器，`lastFocused` 是上一个看的视频和离开时的位置。
- `windowMode`：`normal`、`fullscreen`、`theater`、`pip`。小窗打开时仍是 `main` 槽位，`windowMode` 为 `pip`。
- 直播的 `positionSec` 是 `null`。
- `appForeground` 说明 Bijou 是不是在最前面。窗口最小化或被挡住时照常更新。

## `bijou context`

```sh
bijou context [--target focus] [--window 120s] [--with comments,danmaku] [--max-chars N]
```

回答「刚才说的是什么意思」这类问题时先用它，schema 是 `bijou.context/v1`：

| 字段 | 内容 |
|---|---|
| `player` | `now` 里的那个播放器；视频没有在播放时为 `null` |
| `video` | `video info` 的内容，不含分 P 和剧集列表，简介默认最多 500 字 |
| `transcript` | 当前位置前后一共 `--window` 长的字幕：`lang`、`kind`、`complete`、`window` 和 `text`（每行 `[12:34] 一句话`） |
| `transcriptError` | 字幕没取到时 `transcript` 为 `null`，这里是错误，其余照常返回 |
| `comments`、`danmaku` | `--with` 要的：前 10 条热门评论，当前位置前后的弹幕（没有在播放时是弹幕最密的几段）。取不到时是 `commentsError`、`danmakuError` |
| `trimmed` | 为了 `--max-chars` 截短了哪些部分 |
| `note` | 说明，例如视频没有在播放所以没有字幕 |

`--max-chars` 管的是整个 JSON（不含缩进）的字数，依次压：简介、离当前位置最远的章节、弹幕、评论，最后才从两端截短字幕。

没有正在看的视频时返回 `not_found`，错误里带 `lastFocused`。

## `bijou resolve`

```sh
bijou resolve <链接 | BV 号 | av 号 | 分享文本>
```

返回目标、标题、作者和链接；链接里写了 `t=`、`start=` 时，`at` 是那个秒数。app 没有运行时只解析文本（`live` 为 `false`，没有标题），短链和 av 号这时返回 `app_not_running`。只支持 B站和 YouTube，其他链接是 `bad_request`。

## `bijou search`

```sh
bijou search <内容> [--source bili,youtube] [--limit 10]
```

`groups` 里每个平台一组 `items`，某个平台失败时那一组带 `error`，不影响另一个；全部失败才返回错误。搜索**不会**出现在用户的最近搜索里。

## `bijou video info`

标题、作者、简介、标签、数据、章节、分 P（`parts`）、合集或季（`season`）。B站的数据是数字；YouTube 的播放量、点赞和发布时间是它显示的文字，放在 `viewsText`、`likesText`、`published`。账号看不了全片时 `restricted` 说明原因。

## `bijou transcript`

```sh
bijou transcript [--target] [--lang en] [--kind auto]
                 [--around now --window 90s | --from 10:00 --to 12:30 | --chapter 3]
                 [--max-chars N] [--refresh] [--format txt|json|srt|vtt|md]
bijou transcript tracks [--target]
```

`kind` 说明字幕是怎么来的，越靠前越可靠：

| `kind` | 来源 |
|---|---|
| `manual` | 平台上人工做的字幕 |
| `auto` | 平台自动生成的 |
| `translated` | YouTube 字幕经翻译得到，要用 `--lang` 指定语言；B站不支持 |
| `aisub` | app 的 AI 字幕在播放时听到的，只覆盖放过的部分（`complete` 为 `false`，见 `coverage`） |
| `asr` | 用 `--allow-asr` 转写的整片 |

- 不写 `--kind` 时取平台字幕，优先视频原来的语言和人工字幕；平台没有时用已有的 `asr`，再用 `aisub`。
- `--window` 是**总长度**，以 `--around` 为中心，默认 90 秒。
- `--max-chars` 从两端往中间删，`truncated` 为 `true`。
- 平台字幕在缓存目录的 `transcripts/` 里保存 7 天，`--refresh` 重新取。整片转写的结果不会过期。
- 直播没有字幕，返回 `unsupported`。

### 整片转写

没有任何字幕的视频，可以用你在设置里的「AI 实时字幕接口」填的语音识别接口转写整片。**它会用掉你自己的额度**，所以必须写明 `--allow-asr`，不写时返回 `no_transcript` 并提示。

```sh
bijou transcript --allow-asr --max-minutes 30           # 没有字幕才转写，等到完成
bijou transcript --kind asr --allow-asr --async         # 立即返回任务
bijou transcript job j_1a2b3c4d
bijou transcript cancel j_1a2b3c4d
```

- 开始时在 stderr 说明时长和大约的请求次数，之后每几秒报一次进度。等待不受 `--timeout` 限制。
- 任务在 app 里进行：Ctrl-C 只是不等了，要停掉用 `transcript cancel`。同时只有一个任务，另一个视频会得到 `busy`；同一个视频再问一次得到同一个任务。
- 视频不需要在播放，也不影响正在播放的视频。只下载声音。
- 每转写完一段就存下来，app 退出、任务取消或失败后，再来一次会从那里接着转写；换了识别模型或语言就从头开始。`--refresh` 也从头开始。
- `--lang` 是视频里说的语言，不写就用设置里的。只转写，不翻译。
- 视频超过 `--max-minutes` 返回 `bad_request`；没有配置接口返回 `unsupported`；直播不支持。
- 任务（`bijou.job/v1`）的 `state` 是 `running`、`done`、`failed` 或 `canceled`；`watch` 里是 `transcript.progress` 事件。app 重新启动后不能再查以前的任务。

## `bijou frame`

```sh
bijou frame [--target] [--out 画面.png] [--max-width 1280] [--ui]
```

默认只截视频画面，不含界面；暂停时也能截。`--ui` 截整个窗口。写了 `--out` 就由 CLI 写文件（`-` 是 stdout），JSON 里是 `path`；没写时 PNG 以 base64 放在 `png` 里。响应带画面所在的位置 `positionSec`。视频还没有画面时返回 `not_found`。

只截视频画面目前只支持 macOS，其他系统返回 `unsupported`，可以用 `--ui`。

## 评论、弹幕和空降片段

```sh
bijou comments [--target] [--top 20] [--sort hot|new] [--replies]
bijou danmaku [--target] [--from 10:00 --to 12:30] [--peaks] [--limit 500]
bijou segments [--target]
```

- **评论**：正文里提到的时间（「3:21 这里笑死」）换成秒放在 `timestamps`。`--top` 最多 200，`--replies` 带每条的第一页回复。YouTube 只支持默认排序，点赞数和时间是它显示的文字。没有登录 B站时只能看到一部分，`note` 会说明。
- **弹幕**：只支持 B站。`count` 是这一段的总数，超过 `--limit` 时均匀取一部分。`--peaks` 按 10 秒一格统计，返回最密的几段和那里说得最多的弹幕。
- **空降片段**：只支持 B站，来自用户自己填写的空降助手服务器。没有打开时返回 `unsupported`；Bijou 不内置任何服务器。

## `bijou notes`

```sh
bijou notes add "这里讲的是……" [--target] [--at now] [--to 13:10] [--quote 30s] [--tag 概念] [--by agent]
bijou notes list [--target] [--source] [--tag 概念] [--since 7d] [--limit N]
bijou notes show <id>
bijou notes edit <id> ["新内容"] [--at 12:34|none] [--to|none] [--quote-text 原话] [--tag x]
bijou notes rm <id>
bijou notes export [--target] [--source] [--tag x] [--links web|bijou] [--out 笔记.md]
```

- 笔记存在配置目录的 `notes.json`，只在本机。Agent 替用户记的请加 `--by agent`。
- `--quote 30s` 引用时间点前后一共 30 秒的字幕。取不到字幕时**不会**写下笔记，去掉 `--quote` 再试。
- `edit` 只改写了的部分，`--tag` 会替换全部标签，`--tag ""` 清空。
- `export` 默认输出 Markdown，按视频分组，点击时间在 Bijou 里从那里播放。如需平台网页链接，指定 `--links web`。
- 增、改、删要 app 在运行。

## `bijou watch`

```sh
bijou watch [--types playback.seeked,chapter.changed] [--slot main]
```

一直运行，每行一个 JSON（`bijou.event/v1`）：`type`、`at`、`slot`、`payload`。

| `type` | 何时 | `payload` |
|---|---|---|
| `snapshot` | 第一行，以及 `events.dropped` 之后 | 完整的 `now` |
| `focus.changed` | 用户转去看另一个 | `focused`、`reason`、`target`、`title`、`lastFocused` |
| `video.opened` | 打开视频，或换到另一 P、另一集 | 播放器 |
| `video.closed` | 关掉 | `target`、`title`、`positionSec` |
| `playback.state` | 状态变化 | `state`（`playing`、`paused`、`buffering`、`ended`）、`positionSec`、`rate` |
| `playback.seeked` | 跳转 | `fromSec`、`toSec` |
| `chapter.changed` | 进入一章 | 章节 |
| `note.added` | 记下一条笔记 | 笔记 |
| `transcript.progress` | 整片转写有进展或结束 | 任务 |
| `events.dropped` | 读得太慢，丢了事件 | `count` |
| `ping` | 每 15 秒 | |
| `end` | 最后一行：app 退出或读取被关掉 | 错误 |

`--types` 和 `--slot` 只筛选中间几种，`snapshot`、`events.dropped`、`ping`、`end` 总会有。没有单纯的「位置前进」事件，用 `now` 的推算规则。Ctrl-C 结束时退出码是 0，app 退出时是 3。

## `bijou control`

```sh
bijou control open <链接 | bili:BV… | youtube:… | 分享文本> [--at 12:34]
bijou control seek <12:34 | +30s | -10s | chapter:3> [--target]
bijou control play | pause [--target]
bijou control rate <0.25..4> [--target]
bijou control subtitle <语言 | off> [--target]
```

两个开关都打开才能用。响应的 `player` 是执行之后的状态；刚打开的视频可能还在加载。

- `open` 从头播放，除非写了 `--at` 或链接里有 `t=`，不会接着上次的位置。
- `seek`、`play`、`pause` 做两次和做一次一样，但 `+30s` 这样的相对跳转不是。
- `rate` 和在界面上调一样，这个平台之后的视频也用它。
- 直播不能跳转或调倍速。

### `bijou://` 链接

`bijou://open?src=bili&id=BV1xx411c7mD&p=2&t=754` 在 Bijou 里打开视频。它只能打开视频，不带其他操作，点击它不需要打开开关。

## 本机数据

| 命令 | 内容 |
|---|---|
| `config get [key.path]` | 你的设置，或一项，例如 `aiSub.model`。密钥只回答 `<redacted:set>` 或 `<redacted:unset>` |
| `history --local` | 本机的观看历史 |
| `history` | 本机的历史合并各平台的第一页；`scope` 说明范围，`errors` 是没取到的平台 |
| `searches` | 最近搜索 |
| `downloads` | 下载过的 YouTube 视频 |
| `favorites` | 本机收藏，按 `savedAt` 从新到旧 |

列表共用 `--source bili,youtube`、`--since 7d|24h|2026-12-01`、`--limit N`，历史还有 `--unfinished`。app 没有运行时这些命令直接读它的文件（只读），响应里 `live` 为 `false`，这时 `history` 只有本机的。

收藏和侧栏「收藏」共用 `favorites.json`，和平台上的收藏夹、稍后观看无关。

### 统一条目

历史、收藏、搜索结果等列表里的视频都用 `Item`，时长和进度是秒（浮点）：

```json
{ "src": "youtube", "id": "dQw4w9WgXcQ", "title": "…", "author": "…", "dur": 1832, "pos": 754.2, "at": "2026-12-13T20:15:00Z" }
```

`<src>:<id>` 可以直接当 `--target` 用。B站：

- 番剧的 `id` 是 `ss<季>`，`ep` 是第几集，`ref` 是那一集的 epId，指定那一集用 `bili:ep<ref>`。
- 多 P 视频在历史里只有一条，记着最近看的那一 P；收藏的 `ref` 是 cid。

## 账号和平台上的库

```sh
bijou accounts [--refresh]
bijou library folders [<收藏夹 ID>]     # B站
bijou library liked                     # YouTube
bijou library subscriptions [--since 7d]
bijou library following                 # B站
bijou history --cloud
```

- 每个平台一组：`items`、`folders` 或 `people`，加上 `nextCursor`、`cachedAt`、`note`、`error`。一个平台失败不影响另一个；没有登录是 `needs_login`。
- 翻页把上一页的 `nextCursor` 交给 `--cursor`。cursor 只属于一个平台的一个列表，内容不要解析。
- 平台回答的内容缓存一分钟，`--refresh` 重新取。请求排队发出，每个平台同时最多两个、间隔至少 300 毫秒，所以不要并发很多命令来提速。
- YouTube 的历史没有观看时间，条目不带 `at`，合并时排在有时间的后面。

## 通信

- 新安装的应用拿到单实例锁、读完设置后，在 `os.UserConfigDir()/Bijou/agent.sock`（和 `settings.json` 同目录）上监听 Unix domain socket。macOS 是 `~/Library/Application Support/Bijou/agent.sock`，Windows 是 `%AppData%\Bijou\agent.sock`（Windows 10 1803 起原生支持 `AF_UNIX`）。
- macOS 和 Linux 上 socket 的权限是 `0600`。Windows 靠所在目录的 ACL 限定为当前用户。
- 启动时如果有残留的 socket 文件，先试连：连得上说明另一个 app 在用，不动它；连不上就删掉重建。退出时删除。
- socket 上跑 HTTP/1.1，JSON body，路由前缀 `/agent/v1/`。**不开任何 TCP 端口。**
- 每个请求在 app 日志里写一行：方法、路由、`target`、耗时和结果码，不记内容。例如 `agent: GET /agent/v1/status target="" 51µs ok`。

## 通用约定

### 参数

全局参数写在命令前后都可以：

| 参数 | 作用 |
|---|---|
| `--json` | 输出 JSON |
| `--pretty` | 输出缩进的 JSON |
| `--format <fmt>` | 输出格式：一般是 `json`、`text`，`transcript` 和 `notes export` 见各自的说明 |
| `--timeout <时长>` | 等 app 回应的时长。默认 `5s`，要问平台的命令是 `60s`，`frame` 是 `20s` |

stdout 不是终端时默认输出 JSON，是终端时默认输出文本。`notes export` 总是默认 Markdown。`--` 之后的都是普通参数。

### 退出码

| 码 | 含义 | 对应错误码 |
|---|---|---|
| 0 | 成功 | |
| 1 | 其他错误 | `not_found`、`restricted`、`no_transcript`、`busy`、`internal` |
| 2 | 参数错误 | `bad_request` |
| 3 | app 没有运行 | `app_not_running` |
| 4 | 不支持（模式或平台） | `unsupported` |
| 5 | 需要登录 | `needs_login` |
| 6 | 被设置禁用 | `agent_disabled` |

### 错误

失败的请求返回 `{"error": {code, message, action}}`，和 `internal/core` 的错误结构相同。JSON 输出时 CLI 把它原样写到 stdout，文本输出时写一行到 stderr。`not_found` 在没有播放器时多带一个 `lastFocused`。

| `code` | HTTP | `action` | 含义 |
|---|---|---|---|
| `app_not_running` | — | `launch` | 连不上 socket（CLI 自己生成） |
| `agent_disabled` | 403 | `settings` | 开关没开 |
| `unsupported` | 501 | `none` | 这个模式、平台或系统不支持，或功能没有在设置里打开 |
| `needs_login` | 401 | `login` | 要先在 app 里登录 |
| `restricted` | 403 | `none` | 会员、充电专属等看不了的内容 |
| `no_transcript` | 404 | `none` | 没有字幕；也许可以 `--allow-asr` |
| `not_found` | 404 | `none` | 没有这个播放器、视频、笔记或任务 |
| `bad_request` | 400 | `none` | 参数不对 |
| `busy` | 409 | `none` | 正在转写另一个视频 |
| `internal` | 500 | `none` | 其他错误 |

### schema

每个响应顶层带 `schema`，例如 `bijou.status/v1`。字段只增不改；会破坏 Agent 的改动要升版本号。所有 wire 结构都固定在 `internal/agentapi/testdata/agent_v1.json`，那里也有每种响应的完整例子。改动后跑 `go test ./internal/agentapi -run TestWireGolden -update-golden` 并在评审里说明。
