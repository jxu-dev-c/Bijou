// Command bijou gives a local agent what Bijou knows: what it plays, the
// user's data and, where the user allows it, control of the player
// (#19). It talks to the running app over a Unix domain socket and reads
// the app's files when it does not run. It must not import internal/app,
// mygo or anything with cgo (repo_invariants_test.go).
//
// See docs/agent-cli.md.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
)

// Exit codes (docs/agent-cli.md).
const (
	exitOK          = 0
	exitError       = 1
	exitUsage       = 2
	exitNotRunning  = 3
	exitUnsupported = 4
	exitNeedsLogin  = 5
	exitDisabled    = 6
)

func exitCode(code string) int {
	switch code {
	case agentapi.CodeBadRequest:
		return exitUsage
	case agentapi.CodeAppNotRunning:
		return exitNotRunning
	case agentapi.CodeUnsupported:
		return exitUnsupported
	case agentapi.CodeNeedsLogin:
		return exitNeedsLogin
	case agentapi.CodeAgentDisabled:
		return exitDisabled
	}
	return exitError
}

func main() {
	paths, err := agentapi.DefaultPaths()
	if err != nil {
		fmt.Fprintln(os.Stderr, "bijou:", err)
		os.Exit(exitError)
	}
	fi, _ := os.Stdout.Stat()
	tty := fi != nil && fi.Mode()&os.ModeCharDevice != 0
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(os.Args[1:], cli{paths: paths, tty: tty, stdout: os.Stdout, stderr: os.Stderr, ctx: ctx})
	stop()
	os.Exit(code)
}

// cli is where a run reads and writes.
type cli struct {
	paths          agentapi.Paths
	tty            bool // stdout is a terminal: text, not JSON, by default
	stdout, stderr io.Writer
	ctx            context.Context // ends with Ctrl-C; nil for one that does not
}

// commands are bijou's, as usage lists them.
func commands() []command {
	return []command{
		{name: "status", help: "Bijou 是否在运行、数据目录、Agent 开关和各频道是否启用", setup: status},
		{name: "now", help: "现在在看什么、看到第几秒", setup: now},
		{name: "context", args: "[--target] [--window 120s] [--with comments,danmaku] [--max-chars N]", help: "回答关于视频的问题要用的都在这里：播放状态、简介、章节和刚才说的话", timeout: slowTimeout, setup: contextCommand},
		{name: "resolve", args: "<链接 | bili:BV… | bili:av… | 分享文本>", help: "一段文字指的是哪个视频", maxArgs: 1, timeout: slowTimeout, setup: resolve},
		{name: "search", args: "<内容> [--source bili,youtube] [--limit N]", help: "在各平台搜视频，不记进最近搜索", maxArgs: 1, timeout: slowTimeout, setup: search},
		{name: "config get", args: "[key.path]", help: "你的设置，或其中一项（如 aiSub.model）；密钥只说有没有填", maxArgs: 1, setup: configGet},
		{name: "history", args: "[--local | --cloud] [--source bili,youtube] [--since 7d] [--limit N] [--unfinished] [--cursor]", help: "观看历史：本机的合并各平台第一页，或只要其中一种", timeout: slowTimeout, setup: history},
		{name: "searches", args: "[--source bili] [--limit N]", help: "最近搜索", setup: searches},
		{name: "downloads", help: "下载过的 YouTube 视频", setup: downloads},
		{name: "favorites", help: "本机收藏的视频", setup: favorites},
		{name: "accounts", args: "[--refresh]", help: "各平台登录的账号", timeout: slowTimeout, setup: accounts},
		{name: "library folders", args: "[<收藏夹 ID>] [--limit N] [--cursor]", help: "B站的收藏夹，或其中一个的内容", maxArgs: 1, timeout: slowTimeout, setup: libraryList(agentapi.LibraryFolders)},
		{name: "library liked", args: "[--limit N] [--cursor]", help: "YouTube 赞过的视频", timeout: slowTimeout, setup: libraryList(agentapi.LibraryLiked)},
		{name: "library subscriptions", args: "[--source] [--since 7d] [--limit N] [--cursor]", help: "关注的 UP 主和订阅的频道最近发的视频", timeout: slowTimeout, setup: libraryList(agentapi.LibrarySubscriptions)},
		{name: "library following", args: "[--limit N]", help: "B站动态栏里的 UP 主", timeout: slowTimeout, setup: libraryList(agentapi.LibraryFollowing)},
		{name: "watch", args: "[--types playback.seeked,chapter.changed] [--slot main]", help: "一直等着，播放有变化时输出一行（NDJSON）；Ctrl-C 结束", setup: watch},
		{name: "control open", args: "<链接 | bili:BV… | youtube:… | 分享文本> [--at 12:34]", help: "在 Bijou 里打开一个视频", maxArgs: 1, timeout: slowTimeout, setup: control(agentapi.ControlOpen)},
		{name: "control seek", args: "<12:34 | +30s | -10s | chapter:3> [--target]", help: "跳到视频的哪里", maxArgs: 1, setup: control(agentapi.ControlSeek)},
		{name: "control play", args: "[--target]", help: "播放", setup: control(agentapi.ControlPlay)},
		{name: "control pause", args: "[--target]", help: "暂停", setup: control(agentapi.ControlPause)},
		{name: "control rate", args: "<0.25..4> [--target]", help: "调倍速，这个平台之后的视频也用它", maxArgs: 1, setup: control(agentapi.ControlRate)},
		{name: "control subtitle", args: "<语言 | off> [--target]", help: "换字幕或关掉字幕", maxArgs: 1, setup: control(agentapi.ControlSubtitle)},
		{name: "video info", args: "[--target]", help: "标题、简介、标签、数据、章节、分 P 和剧集", timeout: slowTimeout, setup: videoInfo},
		{name: "transcript", args: "[--target] [--around now --window 90s | --from 10:00 --to 12:30 | --chapter N] [--lang] [--kind] [--max-chars N] [--allow-asr [--max-minutes N] [--async]] [--format txt|json|srt|vtt|md]", help: "视频说了什么：平台字幕，或 AI 字幕已经转写的部分；加 --allow-asr 时没有字幕就转写整片", formats: agentapi.TranscriptFormats, timeout: slowTimeout, setup: transcript},
		{name: "transcript job", args: "<id>", help: "整片转写到哪里了", maxArgs: 1, setup: transcriptJob},
		{name: "transcript cancel", args: "<id>", help: "停掉整片转写；已经转写的部分留着，下次接着来", maxArgs: 1, setup: transcriptCancel},
		{name: "transcript tracks", args: "[--target]", help: "视频有哪些字幕", timeout: slowTimeout, setup: transcriptTracks},
		{name: "frame", args: "[--target] [--out 文件.png] [--max-width 1280] [--ui]", help: "视频现在的画面", timeout: 20 * time.Second, setup: frame},
		{name: "comments", args: "[--target] [--top N] [--sort hot|new] [--replies]", help: "评论，正文里提到的时间换成秒", timeout: slowTimeout, setup: comments},
		{name: "danmaku", args: "[--target] [--from 10:00 --to 12:30] [--peaks] [--limit N]", help: "B站视频的弹幕，或弹幕最密的几段", timeout: slowTimeout, setup: danmaku},
		{name: "segments", args: "[--target]", help: "空降助手标记的片段（广告、片头等），要先在设置里打开", timeout: slowTimeout, setup: segments},
		{name: "notes add", args: "\"<内容>\" [--target] [--at now|12:34] [--to 13:10] [--quote 30s] [--tag x] [--by agent]", help: "记一条笔记，可以带时间点和那里的字幕", maxArgs: 1, timeout: slowTimeout, setup: notesAdd},
		{name: "notes list", args: "[--target] [--source] [--tag x] [--since 7d] [--limit N]", help: "笔记，新的在前", setup: notesList},
		{name: "notes show", args: "<id>", help: "一条笔记", maxArgs: 1, setup: notesShow},
		{name: "notes edit", args: "<id> [\"<内容>\"] [--at] [--to] [--quote-text] [--tag x]", help: "改一条笔记，没给的保持原样", maxArgs: 2, setup: notesEdit},
		{name: "notes rm", args: "<id>", help: "删除一条笔记", maxArgs: 1, setup: notesRemove},
		{name: "notes export", args: "[--target] [--source] [--tag x] [--format md|json] [--links web|bijou] [--out 文件]", help: "把笔记导出成 Markdown，按视频分组，时间是链接", formats: []string{"md", "json"}, fixed: true, setup: notesExport},
		{name: "skill install", args: "[--agent claude-code,codex]", help: "检测本机装了哪些 Agent，给它们装上教它们用 bijou 的 skill；需要 Node.js", timeout: skillTimeout, setup: skillInstall},
		{name: "skill show", help: "这个 skill 的内容", formats: []string{"md", "json"}, fixed: true, setup: skillShow},
	}
}
