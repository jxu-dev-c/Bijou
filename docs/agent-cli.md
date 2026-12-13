# bijou 命令行（本机 Agent 接口）

`bijou` 把 Bijou 知道的东西交给本机的 Agent（Claude Code、Codex、以后的 MCP server 等）：在放什么、用户数据，以及在用户允许时控制播放。整体设计见 #19，本文是对外的约定，后续每个命令在下面补一节。

## 开关

设置 → 通用 → 本机 Agent 里有两个开关，**默认都关**，存在 `settings.json` 的 `agentRead`、`agentControl` 里，仅保存在本机，不随配置备份或恢复同步：

| 开关 | 允许什么 |
|---|---|
| 允许本机 Agent 读取（`agentRead`） | 除 `status` 以外的所有读取命令 |
| 允许本机 Agent 控制播放（`agentControl`） | 控制命令（打开、跳转、播放、暂停），随控制命令一起生效 |

`status` 不受开关限制，用户要靠它看到开关是关的。其他请求在开关关闭时返回 `agent_disabled`（退出码 6）。app 没有运行时，读本地文件的命令也要先看开关。

任何命令都不会输出 cookie、OAuth token 或 API key 原文。

## 通信

- app 拿到单实例锁、读完设置后，在 `os.UserConfigDir()/Douyin/agent.sock`（和 `settings.json` 同目录）上监听 Unix domain socket。macOS 是 `~/Library/Application Support/Douyin/agent.sock`，Windows 是 `%AppData%\Douyin\agent.sock`（Windows 10 1803 起原生支持 `AF_UNIX`）。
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
| `--format <fmt>` | 输出格式。`status` 支持 `json`、`text`；后续命令（如 transcript）会加 `txt`、`srt`、`vtt`、`md` |
| `--timeout <时长>` | 等 app 回应的时长，默认 `5s` |

stdout 不是终端时默认输出 JSON，是终端时默认输出文本。

### 退出码

| 码 | 含义 | 对应错误码 |
|---|---|---|
| 0 | 成功 | |
| 1 | 其他错误 | `not_found`、`restricted`、`no_transcript`、`internal` |
| 2 | 参数错误 | `bad_request` |
| 3 | app 没有运行 | `app_not_running` |
| 4 | 不支持（模式或平台） | `unsupported` |
| 5 | 需要登录 | `needs_login` |
| 6 | 被设置禁用 | `agent_disabled` |

### 错误

失败的请求返回 `{"error": {code, message, action}}`，和 `internal/core` 的错误结构相同。JSON 输出时 CLI 把它原样写到 stdout，文本输出时写一行到 stderr。

| `code` | HTTP | `action` | 含义 |
|---|---|---|---|
| `app_not_running` | — | `launch` | 连不上 socket（CLI 自己生成） |
| `agent_disabled` | 403 | `settings` | 开关没开 |
| `unsupported` | 501 | `none` | 这个模式或平台不支持 |
| `needs_login` | 401 | `login` | 要先在 app 里登录 |
| `restricted` | 403 | `none` | 会员、充电专属等看不了的内容 |
| `no_transcript` | 404 | `none` | 没有字幕，也没有配置 ASR |
| `not_found` | 404 | `none` | 没有这个路由或对象 |
| `bad_request` | 400 | `none` | 参数不对 |
| `internal` | 500 | `none` | 其他错误 |

### schema

每个响应顶层带 `schema`，例如 `bijou.status/v1`。字段只增不改；会破坏 Agent 的改动要升版本号。所有 wire 结构都固定在 `internal/agentapi/testdata/agent_v1.json`，改动后跑 `go test ./internal/agentapi -run TestWireGolden -update-golden` 并在评审里说明。

### 目标寻址（`--target`）

| 写法 | 指的是 |
|---|---|
| 不写、`focus` | 当前 focus 的播放实例 |
| `main`、`side`、`pip` | 主区域、分屏的侧边、小窗 |
| `bili:BV1xx411c7mD`、`bili:av170001` | B 站视频；`bili:BV1xx411c7mD?p=2` 指第 2 P |
| `youtube:dQw4w9WgXcQ` | YouTube 视频 |
| 链接或分享文本 | 和手机遥控的解析相同（`internal/sharelink`）。B 站链接的 `?p=` 是分 P；短链（`b23.tv` 等）交给 app 解析 |

解析结果是 `Target`：`{"slot": "focus"}`，或 `{"source": "bili", "id": "BV1xx411c7mD", "part": 2}`，短链为 `{"source": "bili", "url": "https://b23.tv/…"}`。

### 时间参数

`754`、`754.5`、`12:34`、`1:02:03` 是视频里的秒数；`now` 是当前位置；`+30s`、`-10s`、`+1m30s`、`+90`、`-1:30` 是相对当前位置。`m:ss`、`h:mm:ss` 中第一段以后的每段都要小于 60。

解析结果是 `Time`：`{"now": true, "sec": -10}`，绝对时间为 `{"sec": 754}`。

### 统一条目

历史、收藏、稍后观看、搜索结果等列表里的视频都用 `Item`，字段和 `hub.Item` 一致（`ep` 是剧集序号，`ref` 是站点自己的剧集 id，没有就不出现），时长和进度是秒（浮点）：

```json
{ "src": "youtube", "id": "dQw4w9WgXcQ", "title": "…", "author": "…", "dur": 1832, "pos": 754.2, "at": "2026-12-13T20:15:00Z" }
```

## 命令

### `bijou status`

app 是否在运行、版本、数据目录、缓存目录、日志路径、socket 路径、两个开关和各模式是否启用（`hiddenModes` 里的模式为 `false`）。

- app 在运行：从 socket 读，`running: true`，带 `version`。读取开关关闭时照常输出，但退出码是 6，stderr 提示去设置里打开。
- app 没有运行：直接读 `settings.json`，`running: false`，退出码 0。没有 `settings.json` 时按首次启动算（TikTok、番茄隐藏）。

路由：`GET /agent/v1/status`。

```json
{
  "schema": "bijou.status/v1",
  "running": true,
  "version": "0.3.0",
  "agentRead": true,
  "agentControl": false,
  "dataDir": "/Users/me/Library/Application Support/Douyin",
  "cacheDir": "/Users/me/Library/Caches/Douyin",
  "logFile": "/Users/me/Library/Application Support/Douyin/logs/app.log",
  "socket": "/Users/me/Library/Application Support/Douyin/agent.sock",
  "modes": [
    { "source": "douyin", "enabled": true },
    { "source": "tiktok", "enabled": false },
    { "source": "bili", "enabled": true }
  ]
}
```

（`modes` 按 app 的顺序列出全部 8 个模式，这里省略了一部分。）

终端里的文本输出：

```
running       true
version       0.3.0
agentRead     on
agentControl  off
modes         douyin, hongguo, bili, youtube, renren, tvbox
hidden        tiktok, fanqie
dataDir       /Users/me/Library/Application Support/Douyin
…
```
