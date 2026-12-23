# AI 对话

`⌘J` / `Ctrl+J` 打开和收起。在常规播放页，点击窗口底部的宝石按钮打开「AI」面板。首页、列表、历史和直播间使用窗口底部的悬浮对话框。

首页、列表和历史共用一段对话。每个视频、分 P、剧集和直播间各有一段对话，都能使用相同的工具和 skill。切换视频或重启 Bijou 后，再打开原视频就能看到之前的问答和草稿。

各个 Agent 的记录也分开保存。例如从 Codex 切到 Claude Code，Bijou 会显示 Claude Code 在当前页面的对话。切回 Codex 后，可以接着原来的话题聊。

回答完成后，工具调用和中间说明会自动收起。点击调用次数可以展开查看，再点一次收起。

允许读取后，新对话的输入框会显示第一条推荐问题，例如「总结这个视频」。按回车或点发送箭头就能问，直接打字可以换成自己的问题。点「想知道什么？」旁的「新对话」只会清空当前对话。关闭 AI 对话会停止运行中的 Agent，保留记录。

Bijou 使用这台电脑上已经装好的 Codex、Claude Code 或 OpenCode 回答。在「设置 → AI 对话」里可以选择 Agent、模型和思考强度，也可以关闭 AI 对话。

## 语音输入

先在「设置 → AI 字幕」配置语音识别服务，并安装 FFmpeg。macOS 可用 `brew install ffmpeg`。三个 Agent 共用这项设置，Bijou 不下载或运行语音模型。

macOS 和 Linux 支持录音。Linux 需要 PulseAudio 或兼容服务。Windows 暂不支持录音。停止录音或录满 60 秒后，Bijou 会自动把音频发给配置的识别服务，可能产生费用。Agent 只收到文字。点叉可取消，已经发出的请求无法撤回。

**播放器右上角的钻石**　全屏或窗口内的剧场模式下，只要右上角显示钻石，就可以点它开始录音。看到波形后说话。视频继续播放并临时静音。说完点红色箭头，Bijou 会自动转写并发送。结束或取消录音时立即恢复原来的声音设置。

观看同一视频时，在全屏和剧场之间切换会保留对话，AI 也会继续回答。如果还在录音，切换时会立即停止录音并恢复原来的声音设置，这段录音不会发送。点钻石即可重新录音。

点过发送后，只要右上角的对话框还在，切换模式时转写就会继续。转写期间点叉或切换到侧栏会取消这次提问。

看到「✓ 思考中…」表示问题已发出，鼠标停在文字上可查看转写原文。进度圈表示还在处理，等它变回钻石就可以继续问。想提前结束这轮对话，可以点进度圈旁的「停止回答」。已发出的问题和已显示的回答会保留。

取消转写或停止回答后，右上角会立即恢复钻石，点它就能重新录音。钻石淡出后，移动鼠标即可再次显示。用 ⌘J 或 Ctrl+J 可以打字，语音提问会保留原来的文字草稿。

![全屏右上角依次显示录音、转写、已发送、回答中和可追问的状态](screenshots/chat-voice-turns.png)

**首页和侧栏**　点输入框旁的麦克风开始录音，播放音量保持不变。点停止后，转写结果会追加到草稿，检查后再点发送。

![麦克风录音、实时波形和自动转写](screenshots/chat-voice.gif)

## 需要什么

| Agent | 最低版本 | 登录 | 另外需要 |
|---|---|---|---|
| Codex | 0.166.0 | 沿用你的登录 | Node.js 22 |
| Claude Code | 2.1.327 | 沿用你的登录 | Node.js 22 |
| OpenCode | 2.0.0 | 沿用你的登录 | 无 |

Bijou 通过 [ACP](https://agentclientprotocol.com) 和它们对话。OpenCode 自带 ACP；Codex 和 Claude Code 用官方的连接组件 [codex-acp](https://github.com/agentclientprotocol/codex-acp) 和 [claude-agent-acp](https://github.com/agentclientprotocol/claude-agent-acp)，第一次使用时从 npm 下载固定的版本，不含 agent 本身。

没有登录时对话框里会出现「登录」，登录只给 Bijou 用。你的 Claude Code 如果靠 `~/.claude/settings.json` 里的环境变量登录（例如 Vertex、Bedrock），那些变量不会被读取，也要在这里登录一次。OpenCode 在终端运行 `opencode auth login`。

## 它有什么，没有什么

Bijou 把配置和对话记录放在设置文件夹下的 `agent/` 里。macOS 上的设置文件夹位于 `~/Library/Application Support` 下。每次启动 Agent 时，Bijou 会更新它的配置。

```
agent/
  history/     按 Agent 和播放内容保存的对话记录、草稿和会话 ID
  workspace/   Agent 工作的文件夹，它写的文件在这里
  codex/       CODEX_HOME：config.toml、AGENTS.md、rules/、skills/bijou/
  claude/      settings.json、plugin/skills/bijou/
  opencode/    OPENCODE_CONFIG_DIR：opencode.json、AGENTS.md、skills/bijou/
  adapters/    连接组件
```

- **不读**你自己的设置、`AGENTS.md`、`CLAUDE.md`、skill、MCP、hook 和插件。
- **保留** Agent 自己的工具：终端、读写文件、联网。要不要先问你，按 Agent 默认的规则，在对话框里允许或拒绝；「以后不再问」一类的选项在「允许」旁的菜单里，按 Agent 的原文列出。运行 `bijou` 不用确认。
- **自带** [bijou skill](../internal/skill/SKILL.md)，通过 [`bijou` 命令](agent-cli.md) 了解你在看什么。

它能读到什么、能不能控制播放，由「允许本机 Agent 读取」和「允许本机 Agent 控制播放」决定，两个开关默认都关。

## 本机对话记录

切换播放内容、切换 Agent、关闭 AI 对话或正常退出时，Bijou 把问答、工具调用标题、草稿和会话 ID 写入本机的 `agent/history/`。记录以明文 JSON 保存。追问时由原来的 Agent 恢复上下文。如果会话已失效或 Agent 不支持恢复，仍可查看记录，可以重试或点「新对话」。

在「设置 → AI 对话 → 本机对话记录」点「清空记录」，再点「确认清空」，可清除 Bijou 中所有 Agent 的对话和草稿。「新对话」和「清空记录」都不会删除 Agent 自己保留的会话文件。
