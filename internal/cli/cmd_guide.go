package cli

import (
	"fmt"

	"eucli-cli-server-base/internal/exitcode"
	"eucli-cli-server-base/internal/guide"
)

func (e *envCtx) cmdGuide(args []string) int {
	pos, showHelp, err := e.scanFlags(args, true, nil)
	if err != nil {
		return e.fail(err)
	}
	if showHelp {
		printGuideHelp(e.stdout)
		return exitcode.OK
	}
	if len(pos) > 1 {
		return e.fail(exitcode.InvalidArg("guide 最多接受一个主题名参数"))
	}
	if len(pos) == 0 || pos[0] == "list" {
		topics := guide.List()
		if e.opts.asJSON {
			return e.okJSON(map[string]any{"topics": topics})
		}
		_, _ = fmt.Fprintln(e.stdout, "可用离线指南主题：")
		for _, t := range topics {
			_, _ = fmt.Fprintf(e.stdout, "  %-10s  %s — %s\n", t.Name, t.Title, t.Summary)
		}
		return exitcode.OK
	}
	if pos[0] == "all" {
		body, err := guide.ReadAll()
		if err != nil {
			return e.fail(err)
		}
		if e.opts.asJSON {
			return e.okJSON(map[string]any{"topic": "all", "content": body})
		}
		_, _ = fmt.Fprint(e.stdout, body)
		return exitcode.OK
	}
	topic, body, err := guide.Read(pos[0])
	if err != nil {
		return e.fail(err)
	}
	if e.opts.asJSON {
		return e.okJSON(map[string]any{"topic": topic, "content": body})
	}
	_, _ = fmt.Fprint(e.stdout, body)
	return exitcode.OK
}
