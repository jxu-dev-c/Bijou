package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
	"github.com/jxu-dev-c/Bijou/internal/agentapi/localdata"
)

// command is one of bijou's, named by one word or two, as notes add.
type command struct {
	name    string
	args    string // as usage shows them
	help    string
	formats []string      // what --format takes, the first a terminal's default; nil for text and json
	timeout time.Duration // where --timeout is not given; 0 for defaultTimeout
	maxArgs int
	fixed   bool // the first of formats is the default off a terminal too
	setup   func(fs *flag.FlagSet) func(r *request) error
}

// defaultTimeout is for what the app answers from memory, slowTimeout for
// what it asks a site for.
const (
	defaultTimeout = 5 * time.Second
	slowTimeout    = 60 * time.Second
)

var plainFormats = []string{"text", "json"}

// opts are the flags every command takes, before or after its name.
type opts struct {
	json, pretty bool
	format       string
	timeout      time.Duration
}

func (o *opts) register(fs *flag.FlagSet) {
	fs.BoolVar(&o.json, "json", o.json, "输出 JSON")
	fs.BoolVar(&o.pretty, "pretty", o.pretty, "输出缩进的 JSON")
	fs.StringVar(&o.format, "format", o.format, "输出格式")
	fs.DurationVar(&o.timeout, "timeout", o.timeout, "等 Bijou 回应的时长")
}

// output is the format o asks for out of formats: the first of them by
// default on a terminal, else JSON.
func (o opts) output(tty bool, formats []string) (string, error) {
	switch {
	case o.json || o.pretty:
		return "json", nil
	case o.format == "":
		if tty {
			return formats[0], nil
		}
		return "json", nil
	case slices.Contains(formats, o.format):
		return o.format, nil
	}
	return "", fmt.Errorf("不认识的格式 %q：可以用 %s", o.format, strings.Join(formats, "、"))
}

// parseArgs parses args, whose flags may come before, after or between the
// other arguments, and returns those. -10s and the like are arguments, and
// what follows -- all is.
func parseArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	var rest []string
	for len(args) > 0 {
		arg := args[0]
		if arg == "--" {
			return append(rest, args[1:]...), nil
		}
		if len(arg) < 2 || arg[0] != '-' || arg[1] >= '0' && arg[1] <= '9' {
			rest, args = append(rest, arg), args[1:]
			continue
		}
		name, _, joined := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		n := 1
		if f := fs.Lookup(name); f != nil && !joined {
			if b, ok := f.Value.(interface{ IsBoolFlag() bool }); !ok || !b.IsBoolFlag() {
				n = min(2, len(args))
			}
		}
		if err := fs.Parse(args[:n]); err != nil {
			return nil, err
		}
		args = args[n:]
	}
	return rest, nil
}

// request is one run of a command.
type request struct {
	cli
	ctx     context.Context
	args    []string
	format  string
	pretty  bool
	timeout time.Duration
}

// dial connects to the running app.
func (r *request) dial() (*agentapi.Client, error) {
	return agentapi.Dial(r.paths.Socket, r.timeout)
}

// get asks the running app for route.
func (r *request) get(route string, q url.Values, out any) error {
	cl, err := r.dial()
	if err != nil {
		return err
	}
	return cl.Get(r.ctx, route, q, out)
}

// send has the running app act on body.
func (r *request) send(route string, body, out any) error {
	cl, err := r.dial()
	if err != nil {
		return err
	}
	return cl.Post(r.ctx, route, body, out)
}

// files reads the app's files when err says it does not run, and the user
// lets the agent read.
func (r *request) files(err error, read func(d localdata.Dir) error) error {
	if agentapi.Code(err) != agentapi.CodeAppNotRunning {
		return err
	}
	d := localdata.Dir{Paths: r.paths}
	if err := d.Allowed(); err != nil {
		return err
	}
	return read(d)
}

// local answers a command from the running app's route, or from its files
// when it does not run.
func local[T any](r *request, route string, q url.Values, read func(d localdata.Dir) (T, error)) (T, error) {
	var out T
	err := r.files(r.get(route, q, &out), func(d localdata.Dir) (err error) {
		out, err = read(d)
		return err
	})
	return out, err
}

// show writes v as JSON, or as text does.
func (r *request) show(v any, text func(w io.Writer)) error {
	if r.format == "json" {
		r.writeJSON(v, r.pretty)
	} else {
		text(r.stdout)
	}
	return nil
}

// usageError is a command line bijou cannot read.
type usageError struct{ error }

// exitError ends a run that has written what it had to with code.
type exitErr int

func (e exitErr) Error() string { return fmt.Sprintf("exit %d", int(e)) }

// find is the command args name, and what follows its name.
func find(args []string) (command, []string, bool) {
	for n := min(2, len(args)); n > 0; n-- {
		name := strings.Join(args[:n], " ")
		if i := slices.IndexFunc(commands(), func(c command) bool { return c.name == name }); i >= 0 {
			return commands()[i], args[n:], true
		}
	}
	return command{}, nil, false
}

func run(args []string, c cli) int {
	var o opts
	global := flag.NewFlagSet("bijou", flag.ContinueOnError)
	global.SetOutput(io.Discard)
	o.register(global)
	if err := global.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(c.stdout, usage())
			return exitOK
		}
		return c.usage(err)
	}
	if global.NArg() == 0 {
		fmt.Fprint(c.stderr, usage())
		return exitUsage
	}
	if global.Arg(0) == "help" {
		fmt.Fprint(c.stdout, usage())
		return exitOK
	}
	cmd, rest, ok := find(global.Args())
	if !ok {
		return c.usage(fmt.Errorf("没有 %q 这个命令", global.Arg(0)))
	}
	fs := flag.NewFlagSet("bijou "+cmd.name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	o.register(fs) // its flags may come after the command's name too
	exec := cmd.setup(fs)
	rest, err := parseArgs(fs, rest)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintf(c.stdout, "用法：bijou %s %s\n%s\n\n", cmd.name, cmd.args, cmd.help)
		fs.SetOutput(c.stdout)
		fs.PrintDefaults()
		return exitOK
	}
	if err != nil {
		return c.usage(err)
	}
	if len(rest) > cmd.maxArgs {
		return c.usage(fmt.Errorf("%s 不接受参数 %q", cmd.name, rest[cmd.maxArgs]))
	}
	formats := cmd.formats
	if formats == nil {
		formats = plainFormats
	}
	format, err := o.output(c.tty || cmd.fixed, formats)
	if err != nil {
		return c.usage(err)
	}
	timeout := o.timeout
	if timeout <= 0 {
		timeout = max(defaultTimeout, cmd.timeout)
	}
	ctx := c.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	r := &request{cli: c, ctx: ctx, args: rest, format: format, pretty: o.pretty, timeout: timeout}
	return c.finish(exec(r), r)
}

// finish is a run's exit code, once its error is reported.
func (c cli) finish(err error, r *request) int {
	if err == nil {
		return exitOK
	}
	if code, ok := errors.AsType[exitErr](err); ok {
		return int(code)
	}
	if u, ok := errors.AsType[usageError](err); ok {
		return c.usage(u.error)
	}
	return c.fail(err, r.format, r.pretty)
}

func (c cli) usage(err error) int {
	fmt.Fprintf(c.stderr, "bijou: %v\n\n%s", err, usage())
	return exitUsage
}

// fail reports err: as {"error": {...}} on stdout for JSON, a line on
// stderr for any other format.
func (c cli) fail(err error, format string, pretty bool) int {
	e := agentapi.AsError(err)
	if format == "json" {
		c.writeJSON(map[string]*agentapi.Error{"error": e}, pretty)
	} else {
		fmt.Fprintf(c.stderr, "bijou: %s（%s）\n", e.Message, e.Code)
	}
	return exitCode(e.Code)
}

func (c cli) writeJSON(v any, pretty bool) {
	enc := json.NewEncoder(c.stdout)
	enc.SetEscapeHTML(false)
	if pretty {
		enc.SetIndent("", "  ")
	}
	_ = enc.Encode(v)
}

// writeFile writes what --out names, "-" being stdout.
func (r *request) writeFile(path string, data []byte) error {
	if path == "-" {
		_, err := r.stdout.Write(data)
		return err
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return agentapi.NewError(agentapi.CodeInternal, "没写成文件："+err.Error())
	}
	return nil
}

func usage() string {
	var b strings.Builder
	b.WriteString("用法：bijou [--json | --pretty | --format <格式>] [--timeout 5s] <命令>\n\n命令：\n")
	for _, c := range commands() {
		fmt.Fprintf(&b, "  %s\n      %s\n", strings.TrimSpace(c.name+" "+c.args), c.help)
	}
	b.WriteString("\n目标（--target）：focus（默认）、main、side、pip、bili:BV…?p=2、bili:ep<epId>、bili:ss<seasonId>、\nbili:live:<房间号>、youtube:<视频 ID>，或者一条链接、分享文本。\n")
	b.WriteString("bijou <命令> -h 列出它的参数。stdout 不是终端时默认输出 JSON。文档：docs/agent-cli.md\n")
	return b.String()
}
