package cli

import (
	"fmt"

	"eucli-cli-server-base/internal/clientcfg"
	"eucli-cli-server-base/internal/exitcode"
	"eucli-cli-server-base/internal/identity"
	"eucli-cli-server-base/internal/ioinput"
)

func (e *envCtx) consumeLeadingCommon(args []string) ([]string, bool, error) {
	i := 0
	for i < len(args) {
		tok := args[i]
		if tok == "-h" || tok == "--help" {
			return nil, true, nil
		}
		n, err := consumeCommonFlag(args, i, &e.opts)
		if err != nil {
			return nil, false, err
		}
		if n == 0 {
			return args[i:], false, nil
		}
		i += n
	}
	return nil, false, nil
}

func (e *envCtx) cmdServer(args []string) int {
	rest, showHelp, err := e.consumeLeadingCommon(args)
	if err != nil {
		return e.fail(err)
	}
	if showHelp || len(rest) == 0 {
		printServerHelp(e.stdout)
		return exitcode.OK
	}
	if e.mode == identity.ModeSingleServer {
		return e.fail(exitcode.InvalidArg(fmt.Sprintf("当前为单服务端模式，不支持 server 多目标管理命令；请使用 %s config set / show", identity.CLIBinName)))
	}
	switch rest[0] {
	case "add":
		return e.cmdServerAdd(rest[1:])
	case "list":
		return e.cmdServerList(rest[1:])
	case "show":
		return e.cmdServerShow(rest[1:])
	case "remove":
		return e.cmdServerRemove(rest[1:])
	default:
		return e.fail(exitcode.InvalidArg(fmt.Sprintf("未知 server 子命令 %q（可用：add / list / show / remove）", rest[0])))
	}
}

func (e *envCtx) cmdServerAdd(args []string) int {
	var ef endpointFlags
	var wf writeFlags
	pos, showHelp, err := e.scanFlags(args, true, func(a []string, i int) (int, error) {
		if n, err := ef.consume(a, i); n > 0 || err != nil {
			return n, err
		}
		return wf.consume(a, i, "--expected-version")
	})
	if err != nil {
		return e.fail(err)
	}
	if showHelp {
		printServerHelp(e.stdout)
		return exitcode.OK
	}
	if len(pos) != 1 {
		return e.fail(exitcode.InvalidArg("server add 需要唯一服务端名称参数：server add <名称> --url <地址> (--key <密钥> | --key-file <路径|->)"))
	}
	key, _, err := ef.resolveKey(ioinput.NewSession(e.stdin))
	if err != nil {
		return e.fail(err)
	}
	_, st, err := e.resolveStore()
	if err != nil {
		return e.fail(err)
	}
	saved, err := st.UpsertServer(pos[0], ef.urlVal, key, wf.expected, wf.dryRun)
	if err != nil {
		return e.fail(err)
	}
	entry := saved.Servers[pos[0]]
	if e.opts.asJSON {
		return e.okJSON(map[string]any{
			"name":      pos[0],
			"url":       entry.URL,
			"keyMasked": clientcfg.MaskKey(entry.Key),
			"version":   saved.Version,
			"dryRun":    wf.dryRun,
		})
	}
	prefix := "已保存"
	if wf.dryRun {
		prefix = "[预演] 将保存"
	}
	_, _ = fmt.Fprintf(e.stdout, "%s服务端 %s -> %s（key=%s, version=%d）\n",
		prefix, pos[0], entry.URL, clientcfg.MaskKey(entry.Key), saved.Version)
	return exitcode.OK
}

func (e *envCtx) cmdServerList(args []string) int {
	_, showHelp, err := e.scanFlags(args, false, nil)
	if err != nil {
		return e.fail(err)
	}
	if showHelp {
		printServerHelp(e.stdout)
		return exitcode.OK
	}
	_, st, err := e.resolveStore()
	if err != nil {
		return e.fail(err)
	}
	cfg, err := st.Load()
	if err != nil {
		return e.fail(err)
	}
	masked := cfg.MaskedServers()
	if e.opts.asJSON {
		return e.okJSON(map[string]any{
			"mode":    e.mode,
			"version": cfg.Version,
			"servers": masked,
		})
	}
	if len(masked) == 0 {
		_, _ = fmt.Fprintln(e.stdout, "（尚未配置任何命名服务端）")
		return exitcode.OK
	}
	for _, s := range masked {
		_, _ = fmt.Fprintf(e.stdout, "  %-16s  %s  (key=%s)\n", s.Name, s.URL, s.KeyMasked)
	}
	return exitcode.OK
}

func (e *envCtx) cmdServerShow(args []string) int {
	pos, showHelp, err := e.scanFlags(args, true, nil)
	if err != nil {
		return e.fail(err)
	}
	if showHelp {
		printServerHelp(e.stdout)
		return exitcode.OK
	}
	if len(pos) != 1 {
		return e.fail(exitcode.InvalidArg("server show 需要唯一服务端名称参数"))
	}
	_, st, err := e.resolveStore()
	if err != nil {
		return e.fail(err)
	}
	cfg, err := st.Load()
	if err != nil {
		return e.fail(err)
	}
	entry, ok := cfg.Servers[pos[0]]
	if !ok {
		return e.fail(exitcode.NotFoundErr("SERVER_NOT_FOUND", fmt.Sprintf("未找到名为 %q 的服务端配置", pos[0])))
	}
	view := clientcfg.MaskedServerEntry{
		Name:          pos[0],
		URL:           entry.URL,
		KeyMasked:     clientcfg.MaskKey(entry.Key),
		KeyConfigured: entry.Key != "",
	}
	if e.opts.asJSON {
		return e.okJSON(view)
	}
	_, _ = fmt.Fprintf(e.stdout, "name: %s\nurl:  %s\nkey:  %s\n", view.Name, view.URL, view.KeyMasked)
	return exitcode.OK
}

func (e *envCtx) cmdServerRemove(args []string) int {
	var wf writeFlags
	pos, showHelp, err := e.scanFlags(args, true, func(a []string, i int) (int, error) {
		return wf.consume(a, i, "--expected-version")
	})
	if err != nil {
		return e.fail(err)
	}
	if showHelp {
		printServerHelp(e.stdout)
		return exitcode.OK
	}
	if len(pos) != 1 {
		return e.fail(exitcode.InvalidArg("server remove 需要唯一服务端名称参数"))
	}
	_, st, err := e.resolveStore()
	if err != nil {
		return e.fail(err)
	}
	saved, err := st.RemoveServer(pos[0], wf.expected, wf.dryRun)
	if err != nil {
		return e.fail(err)
	}
	if e.opts.asJSON {
		return e.okJSON(map[string]any{"removed": pos[0], "version": saved.Version, "dryRun": wf.dryRun})
	}
	prefix := "已移除"
	if wf.dryRun {
		prefix = "[预演] 将移除"
	}
	_, _ = fmt.Fprintf(e.stdout, "%s服务端 %s（version=%d）\n", prefix, pos[0], saved.Version)
	return exitcode.OK
}

func (e *envCtx) cmdConfig(args []string) int {
	rest, showHelp, err := e.consumeLeadingCommon(args)
	if err != nil {
		return e.fail(err)
	}
	if showHelp {
		printConfigHelp(e.stdout)
		return exitcode.OK
	}
	if len(rest) == 0 || rest[0] == "show" {
		subArgs := rest
		if len(rest) > 0 && rest[0] == "show" {
			subArgs = rest[1:]
		}
		return e.cmdConfigShow(subArgs)
	}
	if rest[0] == "set" {
		return e.cmdConfigSetSingle(rest[1:])
	}
	return e.fail(exitcode.InvalidArg(fmt.Sprintf("未知 config 子命令 %q（可用：show / set）", rest[0])))
}

func (e *envCtx) cmdConfigShow(args []string) int {
	_, showHelp, err := e.scanFlags(args, false, nil)
	if err != nil {
		return e.fail(err)
	}
	if showHelp {
		printConfigHelp(e.stdout)
		return exitcode.OK
	}
	dir, st, err := e.resolveStore()
	if err != nil {
		return e.fail(err)
	}
	cfg, err := st.Load()
	if err != nil {
		return e.fail(err)
	}
	var singleView *clientcfg.MaskedServerEntry
	if cfg.Single != nil {
		singleView = &clientcfg.MaskedServerEntry{
			URL:           cfg.Single.URL,
			KeyMasked:     clientcfg.MaskKey(cfg.Single.Key),
			KeyConfigured: cfg.Single.Key != "",
		}
	}
	payload := map[string]any{
		"mode":       e.mode,
		"dataDir":    dir,
		"configPath": st.Path(),
		"version":    cfg.Version,
		"single":     singleView,
		"servers":    cfg.MaskedServers(),
	}
	if e.opts.asJSON {
		return e.okJSON(payload)
	}
	_, _ = fmt.Fprintf(e.stdout, "mode:       %s\ndataDir:    %s (%s)\nconfigPath: %s\nversion:    %d\nservers:    %d\n",
		e.mode, dir.Path, dir.Source, st.Path(), cfg.Version, len(cfg.Servers))
	if singleView != nil {
		_, _ = fmt.Fprintf(e.stdout, "single:     %s (key=%s)\n", singleView.URL, singleView.KeyMasked)
	}
	return exitcode.OK
}

func (e *envCtx) cmdConfigSetSingle(args []string) int {
	var ef endpointFlags
	var wf writeFlags
	_, showHelp, err := e.scanFlags(args, false, func(a []string, i int) (int, error) {
		if n, err := ef.consume(a, i); n > 0 || err != nil {
			return n, err
		}
		return wf.consume(a, i, "--expected-version")
	})
	if err != nil {
		return e.fail(err)
	}
	if showHelp {
		printConfigHelp(e.stdout)
		return exitcode.OK
	}
	if e.mode == identity.ModeMultiServer {
		return e.fail(exitcode.InvalidArg(fmt.Sprintf("当前为多服务端模式，严禁配置全局默认服务端；请使用 %s server add <名称> --url <地址> --key <密钥>", identity.CLIBinName)))
	}
	key, _, err := ef.resolveKey(ioinput.NewSession(e.stdin))
	if err != nil {
		return e.fail(err)
	}
	_, st, err := e.resolveStore()
	if err != nil {
		return e.fail(err)
	}
	saved, err := st.SetSingle(ef.urlVal, key, wf.expected, wf.dryRun)
	if err != nil {
		return e.fail(err)
	}
	if e.opts.asJSON {
		return e.okJSON(map[string]any{
			"url":       saved.Single.URL,
			"keyMasked": clientcfg.MaskKey(saved.Single.Key),
			"version":   saved.Version,
			"dryRun":    wf.dryRun,
		})
	}
	prefix := "已更新"
	if wf.dryRun {
		prefix = "[预演] 将更新"
	}
	_, _ = fmt.Fprintf(e.stdout, "%s单服务端配置 -> %s（version=%d）\n", prefix, saved.Single.URL, saved.Version)
	return exitcode.OK
}
