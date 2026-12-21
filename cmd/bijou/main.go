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
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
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
	os.Exit(run(os.Args[1:], cli{paths: paths, tty: tty, stdout: os.Stdout, stderr: os.Stderr}))
}

// cli is where a run reads and writes.
type cli struct {
	paths          agentapi.Paths
	tty            bool // stdout is a terminal: text, not JSON, by default
	stdout, stderr io.Writer
}

// opts are the flags every command takes, before or after its name.
type opts struct {
	json, pretty bool
	format       string
	timeout      time.Duration
}

func (o *opts) register(fs *flag.FlagSet) {
	fs.BoolVar(&o.json, "json", o.json, "输出 JSON")
	fs.BoolVar(&o.pretty, "pretty", o.pretty, "输出缩进的 JSON")
	fs.StringVar(&o.format, "format", o.format, "输出格式：json 或 text")
	fs.DurationVar(&o.timeout, "timeout", o.timeout, "等 Bijou 回应的时长")
}

// output is the format o asks for: json or text, text by default on a
// terminal.
func (o opts) output(tty bool) (string, error) {
	switch {
	case o.json || o.pretty:
		return "json", nil
	case o.format == "":
		if tty {
			return "text", nil
		}
		return "json", nil
	case o.format == "json" || o.format == "text":
		return o.format, nil
	}
	return "", fmt.Errorf("不认识的格式 %q：可以用 json 或 text", o.format)
}

const usage = `用法：bijou [--json | --pretty | --format json|text] [--timeout 5s] <命令>

命令：
  favorites  列出本机收藏的视频
  status     Bijou 是否在运行、数据目录、Agent 开关和各频道是否启用

stdout 不是终端时默认输出 JSON。文档：docs/agent-cli.md
`

func run(args []string, c cli) int {
	o := opts{timeout: 5 * time.Second}
	global := flag.NewFlagSet("bijou", flag.ContinueOnError)
	global.SetOutput(io.Discard)
	o.register(global)
	if err := global.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(c.stdout, usage)
			return exitOK
		}
		return c.usage(err)
	}
	if global.NArg() == 0 {
		fmt.Fprint(c.stderr, usage)
		return exitUsage
	}
	name, rest := global.Arg(0), global.Args()[1:]
	cmd := flag.NewFlagSet("bijou "+name, flag.ContinueOnError)
	cmd.SetOutput(io.Discard)
	o.register(cmd) // its flags may come after the command's name too
	switch name {
	case "status", "favorites":
	case "help":
		fmt.Fprint(c.stdout, usage)
		return exitOK
	default:
		return c.usage(fmt.Errorf("没有 %q 这个命令", name))
	}
	if err := cmd.Parse(rest); err != nil {
		return c.usage(err)
	}
	if cmd.NArg() > 0 {
		return c.usage(fmt.Errorf("%s 不接受参数 %q", name, cmd.Arg(0)))
	}
	format, err := o.output(c.tty)
	if err != nil {
		return c.usage(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), o.timeout)
	defer cancel()
	if name == "favorites" {
		return c.favorites(ctx, o, format)
	}
	return c.status(ctx, o, format)
}

func (c cli) usage(err error) int {
	fmt.Fprintf(c.stderr, "bijou: %v\n\n%s", err, usage)
	return exitUsage
}

func (c cli) favorites(ctx context.Context, o opts, format string) int {
	var list agentapi.Favorites
	cl, err := agentapi.Dial(c.paths.Socket, o.timeout)
	if err == nil {
		err = cl.Get(ctx, agentapi.RouteFavorites, nil, &list)
	}
	if err != nil {
		return c.fail(err, format, o.pretty)
	}
	if format == "json" {
		c.writeJSON(list, o.pretty)
	} else {
		for _, it := range list.Items {
			fmt.Fprintf(c.stdout, "%s:%s\t%s\t%s\n", it.Source, it.ID, it.Title, it.Author)
		}
	}
	return exitOK
}

// status answers from the running app, or from its files when it does not
// run. It is the one command the read switch leaves on, so the user can see
// the switch is off: then it still answers, and exits 6 while the app runs.
func (c cli) status(ctx context.Context, o opts, format string) int {
	var st agentapi.Status
	cl, err := agentapi.Dial(c.paths.Socket, o.timeout)
	if err == nil {
		err = cl.Get(ctx, agentapi.RouteStatus, nil, &st)
	}
	switch {
	case agentapi.Code(err) == agentapi.CodeAppNotRunning:
		st = agentapi.OfflineStatus(c.paths)
	case err != nil:
		return c.fail(err, format, o.pretty)
	}
	if format == "json" {
		c.writeJSON(st, o.pretty)
	} else {
		c.writeStatus(st)
	}
	if !st.AgentRead {
		fmt.Fprintln(c.stderr, "提示：Bijou 没有允许本机 Agent 读取。在 Bijou 的 设置 → 通用 → 本机 Agent 里打开。")
		if st.Running {
			return exitDisabled
		}
	}
	return exitOK
}

// fail reports err: as {"error": {...}} on stdout for JSON, a line on
// stderr for text.
func (c cli) fail(err error, format string, pretty bool) int {
	e, ok := errors.AsType[*agentapi.Error](err)
	if !ok {
		e = agentapi.NewError(agentapi.CodeInternal, err.Error())
	}
	if format == "json" {
		c.writeJSON(map[string]*agentapi.Error{"error": e}, pretty)
	} else {
		fmt.Fprintf(c.stderr, "bijou: %s（%s）\n", e.Message, e.Code)
	}
	return exitCode(e.Code)
}

func (c cli) writeJSON(v any, pretty bool) {
	enc := json.NewEncoder(c.stdout)
	if pretty {
		enc.SetIndent("", "  ")
	}
	_ = enc.Encode(v)
}

func (c cli) writeStatus(st agentapi.Status) {
	onOff := func(b bool) string {
		if b {
			return "on"
		}
		return "off"
	}
	var on, off []string
	for _, m := range st.Modes {
		if m.Enabled {
			on = append(on, string(m.Source))
		} else {
			off = append(off, string(m.Source))
		}
	}
	tw := tabwriter.NewWriter(c.stdout, 0, 0, 2, ' ', 0)
	row := func(k, v string) { fmt.Fprintf(tw, "%s\t%s\n", k, v) }
	row("running", fmt.Sprint(st.Running))
	if st.Version != "" {
		row("version", st.Version)
	}
	row("agentRead", onOff(st.AgentRead))
	row("agentControl", onOff(st.AgentControl))
	row("modes", strings.Join(on, ", "))
	if len(off) > 0 {
		row("hidden", strings.Join(off, ", "))
	}
	row("dataDir", st.DataDir)
	row("cacheDir", st.CacheDir)
	row("logFile", st.LogFile)
	row("socket", st.Socket)
	tw.Flush()
}
