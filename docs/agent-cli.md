# Bijou 本机 CLI

从仓库根目录运行 `go run ./cmd/bijou --pretty status`，或用 `go build -o ./build.noindex/bijou-cli ./cmd/bijou` 编译命令行工具。它可以查询本机状态和收藏，不登录平台，也不会启动播放器。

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

## `bijou favorites`

运行 `go run ./cmd/bijou favorites --json`，通过 `GET /agent/v1/favorites` 一次读取这台电脑上所有来源的收藏。需先启动 Bijou 并在设置里打开「允许本机 Agent 读取」。未启动时退出码为 3，读取关闭时为 6。

```json
{
  "schema": "bijou.favorites/v1",
  "items": [
    { "src": "youtube", "id": "dQw4w9WgXcQ", "title": "标题", "author": "频道", "dur": 1832, "savedAt": "2026-12-13T20:15:00Z" }
  ]
}
```

条目按收藏时间 `savedAt` 从新到旧排列，使用 `src` 和 `id` 共同标识视频，`dur` 的单位为秒。没有收藏时返回空数组。文本格式每行输出 `来源:ID`、标题和作者，以制表符分隔。

侧栏「收藏」与这个接口共用配置目录中的 `favorites.json`。清空观看历史或退出平台账号不会删除收藏。每台设备单独保存，Bijou 不会读取或修改平台的稍后观看列表。

## 开关

设置 → 通用 → 本机 Agent 里有两个开关，**默认都关**，存在 `settings.json` 的 `agentRead`、`agentControl` 里，仅保存在本机，不随配置备份或恢复同步：

| 开关 | 允许什么 |
|---|---|
| 允许本机 Agent 读取（`agentRead`） | 控制本机读取授权，`status` 始终可查 |
| 允许本机 Agent 控制播放（`agentControl`） | 为播放控制预留，当前 CLI 不提供控制命令 |

`status` 不受开关限制，用户要靠它看到开关是关的。应用正在运行且读取关闭时，CLI 输出状态并以退出码 6 结束。

任何命令都不会输出 cookie、OAuth token 或 API key 原文。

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
| `--format <fmt>` | 输出格式。`status` 和 `favorites` 支持 `json`、`text` |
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

## 开发者参考

下列寻址、时间和条目结构用于 `internal/agentapi` 的协议测试，不是当前 CLI 可用的参数或子命令。

### 目标寻址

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

历史、收藏、搜索结果等列表里的视频都用 `Item`，字段和 `hub.Item` 一致（`ep` 是剧集序号，`ref` 是站点自己的剧集 id，没有就不出现），时长和进度是秒（浮点）：

```json
{ "src": "youtube", "id": "dQw4w9WgXcQ", "title": "…", "author": "…", "dur": 1832, "pos": 754.2, "at": "2026-12-13T20:15:00Z" }
```
