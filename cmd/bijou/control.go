package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
)

// control has the app do action (#27), for which the user turns on a switch
// of its own.
func control(action string) func(fs *flag.FlagSet) func(r *request) error {
	return func(fs *flag.FlagSet) func(r *request) error {
		q := agentapi.Control{Action: action}
		if action == agentapi.ControlOpen {
			fs.StringVar(&q.At, "at", "", "从哪里开始，如 12:34")
		} else {
			targetFlag(fs, &q.Target)
		}
		return func(r *request) error {
			arg := ""
			if len(r.args) > 0 {
				arg = strings.TrimSpace(r.args[0])
			}
			switch action {
			case agentapi.ControlOpen:
				q.Target = arg
			case agentapi.ControlSeek:
				q.At = arg
			case agentapi.ControlRate:
				rate, err := strconv.ParseFloat(strings.TrimSuffix(arg, "x"), 64)
				if err != nil {
					return usageError{fmt.Errorf("倍速 %q 不是数字", arg)}
				}
				q.Rate = rate
			case agentapi.ControlSubtitle:
				q.Lang = arg
			}
			if arg == "" && action != agentapi.ControlPlay && action != agentapi.ControlPause {
				return usageError{errors.New("control " + action + " 少了参数")}
			}
			if err := q.Check(); err != nil {
				return err
			}
			var c agentapi.Controlled
			if err := r.send(agentapi.RouteControl, q, &c); err != nil {
				return err
			}
			return r.show(c, func(w io.Writer) {
				slot := c.Player.Slot
				writeNow(w, agentapi.NowPlaying{Focused: &slot, Players: []agentapi.PlayerSnapshot{c.Player}}, time.Now())
				if c.Note != "" {
					fmt.Fprintln(w, c.Note)
				}
			})
		}
	}
}
