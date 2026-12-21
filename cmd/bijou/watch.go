package main

import (
	"encoding/json"
	"flag"
	"fmt"

	"github.com/jxu-dev-c/Bijou/internal/agentapi"
)

// watch writes what happens in the app, a line for each (#28), until Ctrl-C
// or the app ends it.
func watch(fs *flag.FlagSet) func(r *request) error {
	types := fs.String("types", "", "只要这些事件，逗号分隔")
	slot := fs.String("slot", "", "只要 main 或 side 的")
	return func(r *request) error {
		q, err := agentapi.ParseEventsQuery(map[string][]string{"types": {*types}, "slot": {*slot}})
		if err != nil {
			return err
		}
		cl, err := r.dial()
		if err != nil {
			return err
		}
		return cl.Watch(r.ctx, q, func(e agentapi.RawEvent) error {
			if r.format == "json" {
				if r.pretty {
					var v any
					if json.Unmarshal(e.Line, &v) == nil {
						r.writeJSON(v, true)
						return nil
					}
				}
				_, err := fmt.Fprintf(r.stdout, "%s\n", e.Line)
				return err
			}
			if e.Type == agentapi.EventPing {
				return nil
			}
			if e.Type == agentapi.EventSnapshot {
				var n agentapi.NowPlaying
				if json.Unmarshal(e.Payload, &n) == nil {
					writeNow(r.stdout, n, n.ObservedAt)
					return nil
				}
			}
			row(r.stdout, e.At.Local().Format("15:04:05"), e.Slot, e.Type, string(e.Payload))
			return nil
		})
	}
}
