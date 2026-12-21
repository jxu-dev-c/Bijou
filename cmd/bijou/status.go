package main

import (
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
)

// status answers from the running app, or from its files when it does not
// run. It is the one command the read switch leaves on, so the user can see
// the switch is off: then it still answers, and exits 6 while the app runs.
func status(*flag.FlagSet) func(r *request) error {
	return func(r *request) error {
		var st agentapi.Status
		err := r.get(agentapi.RouteStatus, nil, &st)
		switch {
		case agentapi.Code(err) == agentapi.CodeAppNotRunning:
			st = agentapi.OfflineStatus(r.paths)
		case err != nil:
			return err
		}
		if err := r.show(st, func(w io.Writer) { writeStatus(w, st) }); err != nil {
			return err
		}
		if !st.AgentRead {
			fmt.Fprintln(r.stderr, "提示：Bijou 没有允许本机 Agent 读取。在 Bijou 的 设置 → 通用 → 本机 Agent 里打开。")
			if st.Running {
				return exitErr(exitDisabled)
			}
		}
		return nil
	}
}

func writeStatus(w io.Writer, st agentapi.Status) {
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
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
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
