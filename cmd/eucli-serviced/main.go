package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"eucli-cli-server-base/internal/datadir"
	"eucli-cli-server-base/internal/exitcode"
	"eucli-cli-server-base/internal/identity"
	"eucli-cli-server-base/internal/server"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "-v", "--version", "version":
			_, _ = fmt.Fprintf(stdout, "%s %s\n", identity.ServerBinName, exitcode.AppVersion())
			return exitcode.OK
		case "-h", "--help", "help":
			printUsage(stdout)
			return exitcode.OK
		case "init":
			return runInit(args[1:], stdout, stderr)
		}
	}
	return runServe(args, stdout, stderr)
}

func resolveAddrOption(fs *flag.FlagSet, flagName, flagVal, envVar string) (string, error) {
	if flagWasSet(fs, flagName) {
		if strings.TrimSpace(flagVal) == "" {
			return "", exitcode.ConfigErr("SERVER_CONFIG_INVALID", fmt.Sprintf("显式指定的 --%s 不能为空", flagName), nil)
		}
		return strings.TrimSpace(flagVal), nil
	}
	if envVal, ok := os.LookupEnv(envVar); ok {
		if strings.TrimSpace(envVal) == "" {
			return "", exitcode.ConfigErr("SERVER_CONFIG_INVALID", fmt.Sprintf("显式设置的环境变量 %s 不能为空", envVar), nil)
		}
		return strings.TrimSpace(envVal), nil
	}
	return "", nil
}

func runInit(args []string, stdout, stderr io.Writer) int {
	asJSONHint := hasJSONFlag(args)
	fs := flag.NewFlagSet(identity.ServerBinName+" init", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var dataDir, listen, adminListen string
	var asJSON bool
	fs.StringVar(&dataDir, "data-dir", "", "覆写便携数据目录")
	fs.StringVar(&listen, "listen", "", "固定外部监听地址（默认 "+identity.DefaultListenAddr+"）")
	fs.StringVar(&adminListen, "admin-listen", "", "可选独立管理通道监听地址（仅允许回环地址）")
	fs.BoolVar(&asJSON, "json", false, "以 JSON 输出结果（不暴露明文密钥）")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printInitUsage(stdout)
			return exitcode.OK
		}
		return emitErr(stderr, stdout, asJSONHint, exitcode.InvalidArg(err.Error()))
	}
	if fs.NArg() > 0 {
		return emitErr(stderr, stdout, asJSON, exitcode.InvalidArg("init 不接受多余位置参数"))
	}

	listenVal, err := resolveAddrOption(fs, "listen", listen, identity.ServerListenEnvVar)
	if err != nil {
		return emitErr(stderr, stdout, asJSON, err)
	}
	adminVal, err := resolveAddrOption(fs, "admin-listen", adminListen, identity.ServerAdminEnvVar)
	if err != nil {
		return emitErr(stderr, stdout, asJSON, err)
	}

	resolved, err := datadir.Resolve(datadir.ServerSpec(), flagWasSet(fs, "data-dir"), dataDir)
	if err != nil {
		return emitErr(stderr, stdout, asJSON, err)
	}
	unlock, err := resolved.AcquireInstanceLock()
	if err != nil {
		return emitErr(stderr, stdout, asJSON, err)
	}
	defer func() { _ = unlock() }()

	cfg, err := server.InitConfig(resolved, listenVal, adminVal)
	if err != nil {
		return emitErr(stderr, stdout, asJSON, err)
	}
	payload := map[string]any{
		"ok":             true,
		"dataDir":        resolved.Path,
		"listen":         cfg.Listen,
		"adminListen":    cfg.AdminListen,
		"authConfigured": true,
	}
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(payload)
	} else {
		_, _ = fmt.Fprintf(stdout, "已初始化 %s（dataDir=%s, listen=%s）\n", identity.ServerBinName, resolved.Path, cfg.Listen)
	}
	return exitcode.OK
}

func runServe(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet(identity.ServerBinName, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var dataDir, listen, adminListen string
	var requireExisting bool
	fs.StringVar(&dataDir, "data-dir", "", "覆写便携数据目录")
	fs.StringVar(&listen, "listen", "", "覆写外部监听地址")
	fs.StringVar(&adminListen, "admin-listen", "", "覆写独立管理通道监听地址（仅允许回环地址）")
	fs.BoolVar(&requireExisting, "require-existing-config", false, "要求 server.json 与鉴权密钥已预先就绪，否则拒绝绑定端口")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage(stdout)
			return exitcode.OK
		}
		return emitErr(stderr, stdout, false, exitcode.InvalidArg(err.Error()))
	}
	if fs.NArg() > 0 {
		return emitErr(stderr, stdout, false, exitcode.InvalidArg("未知子命令或位置参数："+fs.Arg(0)))
	}

	listenVal, err := resolveAddrOption(fs, "listen", listen, identity.ServerListenEnvVar)
	if err != nil {
		return emitErr(stderr, stdout, false, err)
	}
	adminVal, err := resolveAddrOption(fs, "admin-listen", adminListen, identity.ServerAdminEnvVar)
	if err != nil {
		return emitErr(stderr, stdout, false, err)
	}

	resolved, err := datadir.Resolve(datadir.ServerSpec(), flagWasSet(fs, "data-dir"), dataDir)
	if err != nil {
		return emitErr(stderr, stdout, false, err)
	}
	unlock, err := resolved.AcquireInstanceLock()
	if err != nil {
		return emitErr(stderr, stdout, false, err)
	}
	defer func() { _ = unlock() }()

	cfg, _, err := server.LoadOrInitConfig(resolved, listenVal, adminVal, requireExisting)
	if err != nil {
		return emitErr(stderr, stdout, false, err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := server.Serve(ctx, cfg, stdout); err != nil {
		return emitErr(stderr, stdout, false, err)
	}
	return exitcode.OK
}

func hasJSONFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "--json" || a == "--json=true" {
			return true
		}
	}
	return false
}

func flagWasSet(fs *flag.FlagSet, name string) bool {
	found := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}

func emitErr(stderr, stdout io.Writer, asJSON bool, err error) int {
	appErr := exitcode.FromError(err)
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{
			"ok":    false,
			"error": appErr,
		})
	} else {
		_, _ = fmt.Fprintf(stderr, "%s\n", appErr.Error())
	}
	return appErr.ExitCode
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprintf(w, `%s %s - %s

用法:
  %s [选项]                  启动常驻服务端（输出 %s 就绪信号）
  %s init [选项]             显式初始化便携数据目录与持久密钥（已存在时报错冲突）
  %s version | --version     输出版本号

选项:
  --data-dir <DIR>           覆写便携数据目录（环境变量：%s）
  --listen <HOST:PORT>       覆写固定外部监听地址（默认：%s，环境变量：%s）
  --admin-listen <HOST:PORT> 可选独立管理通道地址（仅限回环地址，环境变量：%s）
  --require-existing-config  要求前置配置与密钥已存在，未就绪时拒绝开启外部端口
`, identity.ServerBinName, exitcode.AppVersion(), identity.ServerSummary,
		identity.ServerBinName, identity.ReadySignalPrefix,
		identity.ServerBinName, identity.ServerBinName,
		identity.ServerDataDirEnvVar, identity.DefaultListenAddr, identity.ServerListenEnvVar,
		identity.ServerAdminEnvVar)
}

func printInitUsage(w io.Writer) {
	_, _ = fmt.Fprintf(w, `用法: %s init [--data-dir <DIR>] [--listen <HOST:PORT>] [--admin-listen <HOST:PORT>] [--json]

显式初始化便携数据目录与持久 Bearer 密钥；目录已初始化时返回冲突错误（退出码 6）。
`, identity.ServerBinName)
}
