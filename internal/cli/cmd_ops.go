package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"eucli-cli-server-base/internal/exitcode"
	"eucli-cli-server-base/internal/ioinput"
	"eucli-cli-server-base/internal/protocol"
)

func (e *envCtx) cmdPing(args []string) int {
	tf, showHelp, err := e.parseTargetOnlyArgs(args, "ping")
	if err != nil {
		return e.fail(err)
	}
	if showHelp {
		printRemoteOpHelp(e.stdout, "ping")
		return exitcode.OK
	}
	targetIn, err := tf.toTargetInput(ioinput.NewSession(e.stdin))
	if err != nil {
		return e.fail(err)
	}
	c, target, err := e.resolveClient(targetIn)
	if err != nil {
		return e.fail(err)
	}
	defer c.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	resp, err := c.Ping(ctx)
	if err != nil {
		return e.fail(err)
	}
	if e.opts.asJSON {
		return e.okJSON(map[string]any{
			"target":  target.URL,
			"service": resp.Service,
			"version": resp.Version,
			"ok":      resp.OK,
		})
	}
	_, _ = fmt.Fprintf(e.stdout, "PONG %s (%s %s)\n", target.URL, resp.Service, resp.Version)
	return exitcode.OK
}

func (e *envCtx) cmdInfo(args []string) int {
	tf, showHelp, err := e.parseTargetOnlyArgs(args, "info")
	if err != nil {
		return e.fail(err)
	}
	if showHelp {
		printRemoteOpHelp(e.stdout, "info")
		return exitcode.OK
	}
	targetIn, err := tf.toTargetInput(ioinput.NewSession(e.stdin))
	if err != nil {
		return e.fail(err)
	}
	c, _, err := e.resolveClient(targetIn)
	if err != nil {
		return e.fail(err)
	}
	defer c.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	resp, err := c.Info(ctx)
	if err != nil {
		return e.fail(err)
	}
	if e.opts.asJSON {
		return e.okJSON(resp)
	}
	_, _ = fmt.Fprintf(e.stdout, "service: %s (%s)\nrev:     %d\nnote:    %s\n", resp.Service, resp.Version, resp.Rev, resp.Note)
	return exitcode.OK
}

func (e *envCtx) parseTargetOnlyArgs(args []string, cmdName string) (targetFlags, bool, error) {
	var tf targetFlags
	for i := 0; i < len(args); {
		if args[i] == "-h" || args[i] == "--help" {
			return tf, true, nil
		}
		if n, err := consumeCommonFlag(args, i, &e.opts); n > 0 || err != nil {
			if err != nil {
				return tf, false, err
			}
			i += n
			continue
		}
		if n, err := tf.consume(args, i); n > 0 || err != nil {
			if err != nil {
				return tf, false, err
			}
			i += n
			continue
		}
		return tf, false, exitcode.InvalidArg(cmdName + " 不接受参数：" + args[i])
	}
	return tf, false, nil
}

func (e *envCtx) cmdNote(args []string) int {
	rest, showHelp, err := e.consumeLeadingCommon(args)
	if err != nil {
		return e.fail(err)
	}
	if showHelp || len(rest) == 0 {
		printNoteHelp(e.stdout)
		return exitcode.OK
	}
	if rest[0] != "set" {
		return e.fail(exitcode.InvalidArg(fmt.Sprintf("未知 note 子命令 %q（可用：set）", rest[0])))
	}
	return e.cmdNoteSet(rest[1:])
}

type noteSetOpts struct {
	tf          targetFlags
	wf          writeFlags
	noteDirect  bool
	noteVal     string
	noteFileSet bool
	noteFileVal string
}

func (e *envCtx) parseNoteSetArgs(args []string) (noteSetOpts, bool, error) {
	var o noteSetOpts
	for i := 0; i < len(args); {
		if args[i] == "-h" || args[i] == "--help" {
			return o, true, nil
		}
		n, err := e.consumeNoteSetFlag(args, i, &o)
		if err != nil {
			return o, false, err
		}
		if n == 0 {
			return o, false, exitcode.InvalidArg("未知选项：" + args[i])
		}
		i += n
	}
	return o, false, nil
}

func (e *envCtx) consumeNoteSetFlag(args []string, i int, o *noteSetOpts) (int, error) {
	if n, err := consumeCommonFlag(args, i, &e.opts); n > 0 || err != nil {
		return n, err
	}
	if n, err := o.tf.consume(args, i); n > 0 || err != nil {
		return n, err
	}
	if n, err := o.wf.consume(args, i, "--expected-rev"); n > 0 || err != nil {
		return n, err
	}
	tok := args[i]
	if tok == "--note" || strings.HasPrefix(tok, "--note=") {
		if o.noteDirect {
			return 0, exitcode.InvalidArg("--note 不得重复指定")
		}
		v, n, err := parseStrictValueFlag(args, i, "--note", true)
		if err != nil {
			return 0, err
		}
		o.noteDirect = true
		o.noteVal = v
		return n, nil
	}
	if tok == "--note-file" || strings.HasPrefix(tok, "--note-file=") {
		if o.noteFileSet {
			return 0, exitcode.InvalidArg("--note-file 不得重复指定")
		}
		v, n, err := parseFileFlag(args, i, "--note-file")
		if err != nil {
			return 0, err
		}
		o.noteFileSet = true
		o.noteFileVal = v
		return n, nil
	}
	return 0, nil
}

func (e *envCtx) cmdNoteSet(args []string) int {
	o, showHelp, err := e.parseNoteSetArgs(args)
	if err != nil {
		return e.fail(err)
	}
	if showHelp {
		printNoteHelp(e.stdout)
		return exitcode.OK
	}
	sess := ioinput.NewSession(e.stdin)
	targetIn, err := o.tf.toTargetInput(sess)
	if err != nil {
		return e.fail(err)
	}
	noteText, noteSet, err := sess.ReadTextOption(o.noteDirect, o.noteVal, o.noteFileSet, o.noteFileVal, "note")
	if err != nil {
		return e.fail(err)
	}
	if !noteSet {
		return e.fail(exitcode.InvalidArg("note set 需要 --note <文本> 或 --note-file <路径|->"))
	}
	c, _, err := e.resolveClient(targetIn)
	if err != nil {
		return e.fail(err)
	}
	defer c.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	resp, err := c.UpdateNote(ctx, protocol.UpdateNoteRequest{
		Note:        noteText,
		ExpectedRev: o.wf.expected,
		DryRun:      o.wf.dryRun,
	})
	if err != nil {
		return e.fail(err)
	}
	if e.opts.asJSON {
		return e.okJSON(resp)
	}
	prefix := "note 已更新"
	if resp.DryRun {
		prefix = "[预演] note 将更新"
	}
	_, _ = fmt.Fprintf(e.stdout, "%s（rev=%d）\n", prefix, resp.Rev)
	return exitcode.OK
}
