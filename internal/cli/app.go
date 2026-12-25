package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"eucli-cli-server-base/internal/client"
	"eucli-cli-server-base/internal/clientcfg"
	"eucli-cli-server-base/internal/datadir"
	"eucli-cli-server-base/internal/exitcode"
	"eucli-cli-server-base/internal/identity"
	"eucli-cli-server-base/internal/ioinput"
)

type commonOpts struct {
	dataDirSet bool
	dataDirVal string
	asJSON     bool
}

type envCtx struct {
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	opts   commonOpts
	mode   identity.ServerSelectionMode
}

// Run executes the thin CLI entrypoint and returns a semantic exit code.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return RunWithMode(args, stdin, stdout, stderr, identity.DefaultServerMode)
}

// RunWithMode executes the thin CLI with an explicit single/multi server selection mode.
func RunWithMode(args []string, stdin io.Reader, stdout, stderr io.Writer, mode identity.ServerSelectionMode) int {
	env := &envCtx{stdin: stdin, stdout: stdout, stderr: stderr, mode: mode}
	rest, showHelp, showVersion, err := parseRootFlags(args, &env.opts)
	if err != nil {
		return env.fail(err)
	}
	if showVersion {
		return env.cmdVersion(rest)
	}
	if showHelp || len(rest) == 0 {
		printRootHelp(env.stdout)
		return exitcode.OK
	}

	sub := rest[0]
	subArgs := rest[1:]
	switch sub {
	case "help":
		return env.cmdHelp(subArgs)
	case "version":
		return env.cmdVersion(subArgs)
	case "guide":
		return env.cmdGuide(subArgs)
	case "server":
		return env.cmdServer(subArgs)
	case "config":
		return env.cmdConfig(subArgs)
	case "ping":
		return env.cmdPing(subArgs)
	case "info":
		return env.cmdInfo(subArgs)
	case "note":
		return env.cmdNote(subArgs)
	case "serve":
		return env.fail(exitcode.New(
			exitcode.InvalidArgument,
			"HIDDEN_SERVE_FORBIDDEN",
			fmt.Sprintf("薄 CLI (%s) 严禁内嵌 serve 子命令；常驻服务端已物理拆离为独立二进制 %s，请由外部宿主或显式命令启动", identity.CLIBinName, identity.ServerBinName),
		))
	default:
		return env.fail(exitcode.InvalidArg(fmt.Sprintf("未知子命令 %q；运行 %s --help 查看用法", sub, identity.CLIBinName)))
	}
}

func parseRootFlags(args []string, opts *commonOpts) ([]string, bool, bool, error) {
	i := 0
	for i < len(args) {
		tok := args[i]
		if tok == "--" {
			return args[i+1:], false, false, nil
		}
		if !strings.HasPrefix(tok, "-") || tok == "-" {
			return args[i:], false, false, nil
		}
		if tok == "-h" || tok == "--help" {
			return nil, true, false, nil
		}
		if tok == "-v" || tok == "--version" {
			return args[i+1:], false, true, nil
		}
		consumed, err := consumeCommonFlag(args, i, opts)
		if err != nil {
			return nil, false, false, err
		}
		if consumed == 0 {
			return nil, false, false, exitcode.InvalidArg(fmt.Sprintf("未知全局选项 %q；运行 %s --help 查看用法", tok, identity.CLIBinName))
		}
		i += consumed
	}
	return nil, false, false, nil
}

func consumeCommonFlag(args []string, i int, opts *commonOpts) (int, error) {
	tok := args[i]
	switch {
	case tok == "--json":
		opts.asJSON = true
		return 1, nil
	case strings.HasPrefix(tok, "--json="):
		v, err := strconv.ParseBool(strings.TrimPrefix(tok, "--json="))
		if err != nil {
			return 0, exitcode.InvalidArg("--json 参数必须为布尔值 true 或 false")
		}
		opts.asJSON = v
		return 1, nil
	case tok == "--data-dir", strings.HasPrefix(tok, "--data-dir="):
		if opts.dataDirSet {
			return 0, exitcode.InvalidArg("--data-dir 不得重复指定")
		}
		v, n, err := parseStrictValueFlag(args, i, "--data-dir", false)
		if err != nil {
			return 0, err
		}
		opts.dataDirSet = true
		opts.dataDirVal = v
		return n, nil
	default:
		return 0, nil
	}
}

func parseBoolFlag(tok, name string) (bool, bool, error) {
	if tok == name {
		return true, true, nil
	}
	if strings.HasPrefix(tok, name+"=") {
		v, err := strconv.ParseBool(strings.TrimPrefix(tok, name+"="))
		if err != nil {
			return false, true, exitcode.InvalidArg(fmt.Sprintf("%s 参数必须为布尔值 true 或 false", name))
		}
		return v, true, nil
	}
	return false, false, nil
}

// parseStrictValueFlag parses --flag value or --flag=value.
// When allowDashValue is false, a space-separated value starting with "-" is rejected so missing values
// cannot silently steal a following flag (e.g. `--data-dir --json`). Passing `--flag=-val` remains explicit.
func parseStrictValueFlag(args []string, i int, name string, allowDashValue bool) (string, int, error) {
	tok := args[i]
	if tok == name {
		if i+1 >= len(args) {
			return "", 0, exitcode.InvalidArg(name + " 缺少参数值")
		}
		next := args[i+1]
		if !allowDashValue && strings.HasPrefix(next, "-") {
			return "", 0, exitcode.InvalidArg(fmt.Sprintf("%s 缺少参数值（遇到疑似选项 %q；若值本身以短横线开头请使用 %s=%s）", name, next, name, next))
		}
		return next, 2, nil
	}
	if strings.HasPrefix(tok, name+"=") {
		return strings.TrimPrefix(tok, name+"="), 1, nil
	}
	return "", 0, nil
}

func parseFileFlag(args []string, i int, name string) (string, int, error) {
	tok := args[i]
	if tok == name {
		if i+1 >= len(args) {
			return "", 0, exitcode.InvalidArg(name + " 缺少参数值（传 - 表示 stdin）")
		}
		next := args[i+1]
		if next != "-" && strings.HasPrefix(next, "-") {
			return "", 0, exitcode.InvalidArg(fmt.Sprintf("%s 缺少文件路径（遇到疑似选项 %q）", name, next))
		}
		return next, 2, nil
	}
	if strings.HasPrefix(tok, name+"=") {
		return strings.TrimPrefix(tok, name+"="), 1, nil
	}
	return "", 0, nil
}

func parseNonNegativeInt64Flag(args []string, i int, name string) (*int64, int, error) {
	v, n, err := parseStrictValueFlag(args, i, name, false)
	if n == 0 || err != nil {
		return nil, n, err
	}
	parsed, perr := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if perr != nil || parsed < 0 {
		return nil, 0, exitcode.InvalidArg(name + " 必须为非负整数")
	}
	return &parsed, n, nil
}

type writeFlags struct {
	expectedSet bool
	expected    *int64
	dryRun      bool
}

func (wf *writeFlags) consume(args []string, i int, versionFlag string) (int, error) {
	tok := args[i]
	if tok == versionFlag || strings.HasPrefix(tok, versionFlag+"=") {
		if wf.expectedSet {
			return 0, exitcode.InvalidArg(versionFlag + " 不得重复指定")
		}
		v, n, err := parseNonNegativeInt64Flag(args, i, versionFlag)
		if err != nil {
			return 0, err
		}
		wf.expectedSet = true
		wf.expected = v
		return n, nil
	}
	if b, matched, err := parseBoolFlag(tok, "--dry-run"); matched {
		wf.dryRun = b
		return 1, err
	}
	return 0, nil
}

type endpointFlags struct {
	urlSet     bool
	urlVal     string
	keyDirect  bool
	keyVal     string
	keyFileSet bool
	keyFileVal string
}

func (ef *endpointFlags) consume(args []string, i int) (int, error) {
	tok := args[i]
	if tok == "--url" || strings.HasPrefix(tok, "--url=") {
		if ef.urlSet {
			return 0, exitcode.InvalidArg("--url 不得重复指定")
		}
		v, n, err := parseStrictValueFlag(args, i, "--url", false)
		if err != nil {
			return 0, err
		}
		ef.urlSet = true
		ef.urlVal = v
		return n, nil
	}
	if tok == "--key" || strings.HasPrefix(tok, "--key=") {
		if ef.keyDirect {
			return 0, exitcode.InvalidArg("--key 不得重复指定")
		}
		v, n, err := parseStrictValueFlag(args, i, "--key", false)
		if err != nil {
			return 0, err
		}
		ef.keyDirect = true
		ef.keyVal = v
		return n, nil
	}
	if tok == "--key-file" || strings.HasPrefix(tok, "--key-file=") {
		if ef.keyFileSet {
			return 0, exitcode.InvalidArg("--key-file 不得重复指定")
		}
		v, n, err := parseFileFlag(args, i, "--key-file")
		if err != nil {
			return 0, err
		}
		ef.keyFileSet = true
		ef.keyFileVal = v
		return n, nil
	}
	return 0, nil
}

func (ef *endpointFlags) resolveKey(sess *ioinput.Session) (string, bool, error) {
	return sess.ReadTextOption(ef.keyDirect, ef.keyVal, ef.keyFileSet, ef.keyFileVal, "key")
}

type targetFlags struct {
	serverSet  bool
	serverName string
	endpoint   endpointFlags
}

func (tf *targetFlags) consume(args []string, i int) (int, error) {
	tok := args[i]
	if tok == "--server" || strings.HasPrefix(tok, "--server=") {
		if tf.serverSet {
			return 0, exitcode.InvalidArg("--server 不得重复指定")
		}
		v, n, err := parseStrictValueFlag(args, i, "--server", false)
		if err != nil {
			return 0, err
		}
		tf.serverSet = true
		tf.serverName = v
		return n, nil
	}
	return tf.endpoint.consume(args, i)
}

func (tf *targetFlags) toTargetInput(sess *ioinput.Session) (clientcfg.TargetInput, error) {
	key, keySet, err := tf.endpoint.resolveKey(sess)
	if err != nil {
		return clientcfg.TargetInput{}, err
	}
	return clientcfg.TargetInput{
		ServerSet:  tf.serverSet,
		ServerName: tf.serverName,
		URLSet:     tf.endpoint.urlSet,
		URL:        tf.endpoint.urlVal,
		KeySet:     keySet,
		Key:        key,
	}, nil
}

// scanFlags parses flags and optional positional args uniformly, supporting `--`, `-h/--help`,
// common flags (`--json`, `--data-dir`), and a subcommand-specific consumer callback.
func (e *envCtx) scanFlags(args []string, allowPositional bool, consume func(args []string, i int) (int, error)) ([]string, bool, error) {
	var pos []string
	endOfFlags := false
	for i := 0; i < len(args); {
		tok := args[i]
		if endOfFlags {
			if !allowPositional {
				return nil, false, exitcode.InvalidArg("不接受位置参数：" + tok)
			}
			pos = append(pos, tok)
			i++
			continue
		}
		if tok == "--" {
			endOfFlags = true
			i++
			continue
		}
		if tok == "-h" || tok == "--help" {
			return nil, true, nil
		}
		if n, err := consumeCommonFlag(args, i, &e.opts); n > 0 || err != nil {
			if err != nil {
				return nil, false, err
			}
			i += n
			continue
		}
		if consume != nil {
			if n, err := consume(args, i); n > 0 || err != nil {
				if err != nil {
					return nil, false, err
				}
				i += n
				continue
			}
		}
		if strings.HasPrefix(tok, "-") {
			return nil, false, exitcode.InvalidArg("未知选项：" + tok)
		}
		if !allowPositional {
			return nil, false, exitcode.InvalidArg("不接受位置参数：" + tok)
		}
		pos = append(pos, tok)
		i++
	}
	return pos, false, nil
}

func (e *envCtx) resolveStore() (datadir.Resolved, *clientcfg.Store, error) {
	resolved, err := datadir.Resolve(datadir.CLISpec(), e.opts.dataDirSet, e.opts.dataDirVal)
	if err != nil {
		return datadir.Resolved{}, nil, err
	}
	return resolved, clientcfg.NewStore(resolved), nil
}

func (e *envCtx) resolveClient(in clientcfg.TargetInput) (*client.Client, clientcfg.ResolvedTarget, error) {
	_, st, err := e.resolveStore()
	if err != nil {
		return nil, clientcfg.ResolvedTarget{}, err
	}
	cfg, err := st.Load()
	if err != nil {
		return nil, clientcfg.ResolvedTarget{}, err
	}
	target, err := cfg.ResolveTarget(e.mode, in)
	if err != nil {
		return nil, clientcfg.ResolvedTarget{}, err
	}
	return client.New(target.URL, target.Key), target, nil
}

func (e *envCtx) cmdHelp(args []string) int {
	if len(args) > 0 {
		return e.fail(exitcode.InvalidArg("help 不接受多余参数：" + args[0]))
	}
	printRootHelp(e.stdout)
	return exitcode.OK
}

func (e *envCtx) cmdVersion(args []string) int {
	for i := 0; i < len(args); {
		if args[i] == "-h" || args[i] == "--help" {
			printRootHelp(e.stdout)
			return exitcode.OK
		}
		n, err := consumeCommonFlag(args, i, &e.opts)
		if err != nil {
			return e.fail(err)
		}
		if n == 0 {
			return e.fail(exitcode.InvalidArg("version 不接受参数：" + args[i]))
		}
		i += n
	}
	ver := exitcode.AppVersion()
	if e.opts.asJSON {
		return e.okJSON(map[string]any{
			"name":    identity.CLIBinName,
			"version": ver,
			"mode":    e.mode,
		})
	}
	_, _ = fmt.Fprintf(e.stdout, "%s %s\n", identity.CLIBinName, ver)
	return exitcode.OK
}

func (e *envCtx) okJSON(data any) int {
	enc := json.NewEncoder(e.stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(map[string]any{
		"ok":   true,
		"data": data,
	})
	return exitcode.OK
}

func (e *envCtx) fail(err error) int {
	appErr := exitcode.FromError(err)
	if e.opts.asJSON {
		enc := json.NewEncoder(e.stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{
			"ok":    false,
			"error": appErr,
		})
	} else {
		_, _ = fmt.Fprintf(e.stderr, "%s\n", appErr.Error())
	}
	return appErr.ExitCode
}
