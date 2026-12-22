package agentchat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/acp-go-sdk"
)

// Tool is something the agent does while it answers.
type Tool struct {
	ID    string
	Title string
	Done  bool
	Error bool
}

// Option is something of the session the user picks, as its model.
type Option struct {
	ID, Name string
	Value    string
	Choices  []Choice
}

type Choice struct{ Value, Name string }

// Question is leave the agent asks for before it does something.
type Question struct {
	Title   string // what it would do
	Detail  string // the command, where the title does not say
	Answers []Answer
}

// Answer is one the user may give.
type Answer struct {
	ID    string
	Name  string // what it allows, in the agent's words
	Allow bool
	Keep  bool // for what is like it too
}

// Handler hears an agent's answers, in order, on a goroutine of the
// connection's. Any of it may be nil.
type Handler struct {
	Text    func(string) // more of the answer
	Tool    func(Tool)   // a new one, or one of the same ID again as it changes
	Options func([]Option)
	// Ask returns the ID of the user's answer, "" for none, which it is too
	// once ctx ends. Without Ask the answer is no.
	Ask func(context.Context, Question) string
}

// Session is a conversation with an agent that runs until Close.
type Session struct {
	conn  *acp.ClientSideConnection
	id    acp.SessionId
	cmd   *exec.Cmd
	stdin io.Closer
	done  chan struct{} // closed as the process has ended
	once  sync.Once
}

// ID identifies this conversation in the agent that created it.
func (s *Session) ID() string { return string(s.id) }

// Open starts rt and opens id, or a new conversation if id is empty.
func (h Home) Open(ctx context.Context, rt Runtime, id string, handler Handler, progress func(string)) (*Session, error) {
	l, err := h.prepare(ctx, rt, progress)
	if err != nil {
		return nil, err
	}
	return h.open(ctx, l, id, handler)
}

func (h Home) open(ctx context.Context, l launch, id string, handler Handler) (*Session, error) {
	cmd := exec.Command(l.args[0], l.args[1:]...)
	cmd.Dir, cmd.Env = h.workspace(), l.env
	cmd.WaitDelay = time.Second
	cmd.Stderr = &tail{}
	quiet(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	// Not StdoutPipe, which Wait closes under the connection's last read.
	stdout, w := io.Pipe()
	cmd.Stdout = w
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	s := &Session{id: acp.SessionId(id), cmd: cmd, stdin: stdin, done: make(chan struct{})}
	go func() {
		err := cmd.Wait()
		w.CloseWithError(io.EOF)
		log.Printf("agentchat: %s ended: %v %s", filepath.Base(l.args[len(l.args)-1]), err, cmd.Stderr)
		close(s.done)
	}()
	c := &client{h: handler, tools: map[acp.ToolCallId]*Tool{}}
	c.replaying.Store(id != "")
	s.conn = acp.NewClientSideConnection(c, stdin, stdout)
	s.conn.SetLogger(slog.New(slog.DiscardHandler))

	if err := s.start(ctx, h, l, handler); err != nil {
		s.Close()
		return nil, asError(err)
	}
	c.replaying.Store(false)
	return s, nil
}

func (s *Session) start(ctx context.Context, h Home, l launch, handler Handler) error {
	init, err := s.conn.Initialize(ctx, acp.InitializeRequest{
		ProtocolVersion: acp.ProtocolVersionNumber,
		ClientInfo:      &acp.Implementation{Name: "bijou", Version: "1"},
	})
	if err != nil {
		return err
	}
	meta := acp.Meta{}
	for k, v := range l.meta {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		meta[k] = b
	}
	var config []acp.SessionConfigOption
	caps := init.AgentCapabilities
	switch {
	case s.id == "":
		res, err := s.conn.NewSession(ctx, acp.NewSessionRequest{Cwd: h.workspace(), McpServers: []acp.McpServer{}, Meta: meta})
		if err != nil {
			return err
		}
		s.id, config = res.SessionId, res.ConfigOptions
	case caps.SessionCapabilities.Resume != nil:
		var res acp.ResumeSessionResponse
		res, err = s.conn.ResumeSession(ctx, acp.ResumeSessionRequest{SessionId: s.id, Cwd: h.workspace(), McpServers: []acp.McpServer{}, Meta: meta})
		config = res.ConfigOptions
	case caps.LoadSession:
		var res acp.LoadSessionResponse
		res, err = s.conn.LoadSession(ctx, acp.LoadSessionRequest{SessionId: s.id, Cwd: h.workspace(), McpServers: []acp.McpServer{}, Meta: meta})
		config = res.ConfigOptions
	default:
		return UserError("这个 Agent 不支持恢复对话，请开始新对话")
	}
	if err != nil {
		if errors.Is(asError(err), ErrLogin) {
			return ErrLogin
		}
		log.Printf("agentchat: resume: %v", err)
		return UserError("无法恢复原来的对话，请重试或开始新对话")
	}
	if l.mode != "" {
		// The adapters may start in the mode of the user's own settings.
		if _, err := s.conn.SetSessionMode(ctx, acp.SetSessionModeRequest{SessionId: s.id, ModeId: acp.SessionModeId(l.mode)}); err != nil {
			return fmt.Errorf("mode %s: %w", l.mode, err)
		}
	}
	if handler.Options != nil {
		handler.Options(options(config))
	}
	return nil
}

// Prompt asks text, and returns once the agent has answered or Cancel ended
// it.
func (s *Session) Prompt(ctx context.Context, text string) error {
	res, err := s.conn.Prompt(ctx, acp.PromptRequest{SessionId: s.id, Prompt: []acp.ContentBlock{acp.TextBlock(text)}})
	if err != nil {
		return asError(err)
	}
	if res.StopReason == acp.StopReasonRefusal {
		return UserError("模型拒绝了这个问题")
	}
	return nil
}

// Cancel ends the answer that is coming.
func (s *Session) Cancel() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.conn.Cancel(ctx, acp.CancelNotification{SessionId: s.id})
}

// SetOption picks value for the option id, and is the options after it, as
// a model has reasoning levels of its own.
func (s *Session) SetOption(ctx context.Context, id, value string) ([]Option, error) {
	res, err := s.conn.SetSessionConfigOption(ctx, acp.SetSessionConfigOptionRequest{ValueId: &acp.SetSessionConfigOptionValueId{
		SessionId: s.id, ConfigId: acp.SessionConfigId(id), Value: acp.SessionConfigValueId(value),
	}})
	if err != nil {
		return nil, asError(err)
	}
	return options(res.ConfigOptions), nil
}

// Done is closed once the agent has ended, by Close or by itself.
func (s *Session) Done() <-chan struct{} { return s.done }

// Close ends the agent: with its input closed it stops what it runs and
// leaves, and is killed if it does not.
func (s *Session) Close() {
	s.once.Do(func() {
		s.stdin.Close()
		select {
		case <-s.done:
		case <-time.After(3 * time.Second):
			s.cmd.Process.Kill()
		}
	})
}

// options are the model and how long it thinks, the two worth a choice here;
// the modes are what the chat's configuration decides.
func options(in []acp.SessionConfigOption) []Option {
	var out []Option
	for _, o := range in {
		sel := o.Select
		if sel == nil || sel.Category == nil ||
			*sel.Category != acp.SessionConfigOptionCategoryModel && *sel.Category != acp.SessionConfigOptionCategoryThoughtLevel {
			continue
		}
		opt := Option{ID: string(sel.Id), Name: sel.Name, Value: string(sel.CurrentValue)}
		add := func(list []acp.SessionConfigSelectOption, group string) {
			for _, c := range list {
				opt.Choices = append(opt.Choices, Choice{Value: string(c.Value), Name: group + c.Name})
			}
		}
		if g := sel.Options.Ungrouped; g != nil {
			add(*g, "")
		}
		if g := sel.Options.Grouped; g != nil {
			for _, group := range *g {
				add(group.Options, group.Name+" / ")
			}
		}
		out = append(out, opt)
	}
	return out
}

const codeAuthRequired = -32000 // ACP's

func asError(err error) error {
	if e, ok := errors.AsType[*acp.RequestError](err); ok {
		if e.Code == codeAuthRequired {
			return ErrLogin
		}
		// Internal errors say what happened in their data.
		var data struct {
			Message string `json:"message"`
			Details string `json:"details"`
		}
		if json.Unmarshal(e.Data, &data) == nil && data.Message+data.Details != "" {
			return errors.New(strings.TrimSpace(e.Message + "：" + data.Message + data.Details))
		}
		return errors.New(e.Message)
	}
	return err
}

// client is Bijou as the agent sees it: it shows answers and asks for leave. The
// agent has files and a terminal of its own, so it is lent none.
type client struct {
	replaying atomic.Bool // session/load replays messages already shown by Bijou
	h         Handler
	tools     map[acp.ToolCallId]*Tool // by SessionUpdate alone, which runs one at a time
}

func (c *client) SessionUpdate(_ context.Context, n acp.SessionNotification) error {
	if c.replaying.Load() {
		return nil
	}
	switch u := n.Update; {
	case u.AgentMessageChunk != nil:
		if t := u.AgentMessageChunk.Content.Text; t != nil && c.h.Text != nil {
			c.h.Text(t.Text)
		}
	case u.ToolCall != nil:
		c.tool(u.ToolCall.ToolCallId, u.ToolCall.Title, u.ToolCall.Status)
	case u.ToolCallUpdate != nil:
		title, _ := u.ToolCallUpdate.Title.Value()
		status, _ := u.ToolCallUpdate.Status.Value()
		c.tool(u.ToolCallUpdate.ToolCallId, title, status)
	case u.ConfigOptionUpdate != nil:
		if c.h.Options != nil {
			c.h.Options(options(u.ConfigOptionUpdate.ConfigOptions))
		}
	}
	return nil
}

func (c *client) tool(id acp.ToolCallId, title string, status acp.ToolCallStatus) {
	t := c.tools[id]
	if t == nil {
		t = &Tool{ID: string(id)}
		c.tools[id] = t
	}
	if title != "" {
		t.Title = title
	}
	switch status {
	case acp.ToolCallStatusCompleted:
		t.Done = true
	case acp.ToolCallStatusFailed:
		t.Done, t.Error = true, true
	}
	if c.h.Tool != nil {
		c.h.Tool(*t)
	}
}

// RequestPermission asks the user.
func (c *client) RequestPermission(ctx context.Context, r acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	q := Question{}
	q.Title, _ = r.ToolCall.Title.Value()
	if raw, ok := r.ToolCall.RawInput.Value(); ok {
		q.Detail = commandIn(raw)
	}
	id := ""
	for _, o := range r.Options {
		a := Answer{ID: string(o.OptionId), Name: o.Name}
		switch o.Kind {
		case acp.PermissionOptionKindAllowOnce:
			a.Allow = true
		case acp.PermissionOptionKindAllowAlways:
			a.Allow, a.Keep = true, true
		case acp.PermissionOptionKindRejectAlways:
			a.Keep = true
		case acp.PermissionOptionKindRejectOnce:
			id = a.ID
		default:
			continue
		}
		q.Answers = append(q.Answers, a)
	}
	if c.h.Ask != nil {
		id = c.h.Ask(ctx, q)
	}
	if id == "" {
		return acp.RequestPermissionResponse{Outcome: acp.RequestPermissionOutcome{Cancelled: &acp.RequestPermissionOutcomeCancelled{}}}, nil
	}
	return acp.RequestPermissionResponse{Outcome: acp.RequestPermissionOutcome{Selected: &acp.RequestPermissionOutcomeSelected{OptionId: acp.PermissionOptionId(id)}}}, nil
}

// commandIn is the command or the file a tool's input names, else the input.
func commandIn(raw json.RawMessage) string {
	var in map[string]any
	if json.Unmarshal(raw, &in) != nil || len(in) == 0 {
		return ""
	}
	for _, key := range []string{"command", "file_path", "filePath", "path", "url"} {
		switch v := in[key].(type) {
		case string:
			return v
		case []any:
			var words []string
			for _, w := range v {
				words = append(words, fmt.Sprint(w))
			}
			return strings.Join(words, " ")
		}
	}
	b, _ := json.MarshalIndent(in, "", "  ")
	return string(b)
}

func (c *client) CreateElicitation(context.Context, acp.CreateElicitationRequest) (acp.CreateElicitationResponse, error) {
	return acp.CreateElicitationResponse{}, acp.NewMethodNotFound("elicitation/create")
}

func (c *client) CompleteElicitation(context.Context, acp.CompleteElicitationNotification) error {
	return nil
}

func (c *client) ReadTextFile(context.Context, acp.ReadTextFileRequest) (acp.ReadTextFileResponse, error) {
	return acp.ReadTextFileResponse{}, acp.NewMethodNotFound("fs/read_text_file")
}

func (c *client) WriteTextFile(context.Context, acp.WriteTextFileRequest) (acp.WriteTextFileResponse, error) {
	return acp.WriteTextFileResponse{}, acp.NewMethodNotFound("fs/write_text_file")
}

func (c *client) CreateTerminal(context.Context, acp.CreateTerminalRequest) (acp.CreateTerminalResponse, error) {
	return acp.CreateTerminalResponse{}, acp.NewMethodNotFound("terminal/create")
}

func (c *client) KillTerminal(context.Context, acp.KillTerminalRequest) (acp.KillTerminalResponse, error) {
	return acp.KillTerminalResponse{}, acp.NewMethodNotFound("terminal/kill")
}

func (c *client) TerminalOutput(context.Context, acp.TerminalOutputRequest) (acp.TerminalOutputResponse, error) {
	return acp.TerminalOutputResponse{}, acp.NewMethodNotFound("terminal/output")
}

func (c *client) ReleaseTerminal(context.Context, acp.ReleaseTerminalRequest) (acp.ReleaseTerminalResponse, error) {
	return acp.ReleaseTerminalResponse{}, acp.NewMethodNotFound("terminal/release")
}

func (c *client) WaitForTerminalExit(context.Context, acp.WaitForTerminalExitRequest) (acp.WaitForTerminalExitResponse, error) {
	return acp.WaitForTerminalExitResponse{}, acp.NewMethodNotFound("terminal/wait_for_exit")
}

// tail keeps the end of what an agent writes to stderr, for the log.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

const tailMax = 2 << 10

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - tailMax; over > 0 {
		t.buf = append(t.buf[:0], t.buf[over:]...)
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// withCLI puts the bijou command where the agent finds it.
func (h Home) withCLI(env environ) (environ, error) {
	cli := h.CLI
	if cli == "" {
		if cli = env.look("bijou"); cli == "" {
			return nil, userError("没有找到命令行工具 bijou")
		}
	}
	path := filepath.Dir(cli) + string(filepath.ListSeparator) + env.get("PATH")
	return env.with("PATH="+path, "PWD="+h.workspace()), os.MkdirAll(h.workspace(), 0o700)
}
