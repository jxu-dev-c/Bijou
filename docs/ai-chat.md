# AI 对话

`⌘J` / `Ctrl+J` 打开和收起。播放页在右侧面板的「AI」标签里，在「选集」「相关推荐」等标签底部也可以直接提问；首页、列表、历史和直播间是窗口底部的悬浮对话框，开始前只有一行，里面的灰字是一条建议，直接按回车就问它，打字就换成你写的。各处是同一段对话。Bijou 不自带 agent，回答的是这台电脑上已经装好的 Codex、Claude Code 或 OpenCode。

点输入框里的齿轮（悬浮对话框在开始对话后才显示）打开「设置 → AI 对话」，在那里选 Agent、模型和思考强度，对所有对话生效，也可以把 AI 对话关掉。

## 需要什么

| Agent | 最低版本 | 登录 | 另外需要 |
|---|---|---|---|
| Codex | 0.166.0 | 沿用你的登录 | Node.js 22 |
| Claude Code | 2.1.327 | 沿用你的登录 | Node.js 22 |
| OpenCode | 2.0.0 | 沿用你的登录 | 无 |

Bijou 通过 [ACP](https://agentclientprotocol.com) 和它们对话。OpenCode 自带 ACP；Codex 和 Claude Code 用官方的连接组件 [codex-acp](https://github.com/agentclientprotocol/codex-acp) 和 [claude-agent-acp](https://github.com/agentclientprotocol/claude-agent-acp)，第一次使用时从 npm 下载固定的版本，不含 agent 本身。

没有登录时对话框里会出现「登录」，登录只给 Bijou 用。你的 Claude Code 如果靠 `~/.claude/settings.json` 里的环境变量登录（例如 Vertex、Bedrock），那些变量不会被读取，也要在这里登录一次。OpenCode 在终端运行 `opencode auth login`。

## 它有什么，没有什么

配置在 Bijou 的设置文件夹下的 `agent/` 里（macOS 是 `~/Library/Application Support` 下 Bijou 的文件夹），每次启动时重写：

```
agent/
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

对话框里的内容只在内存里，新对话或退出 Bijou 后就没有了。Agent 自己可能留下记录：Codex 在 `agent/codex/sessions/`，OpenCode 在它自己的数据库里。
