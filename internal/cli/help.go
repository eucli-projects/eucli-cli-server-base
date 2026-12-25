package cli

import (
	"fmt"
	"io"

	"eucli-cli-server-base/internal/exitcode"
	"eucli-cli-server-base/internal/identity"
)

func printRootHelp(w io.Writer) {
	_, _ = fmt.Fprintf(w, `%s %s - %s

用法:
  %s [全局选项] <命令> [子命令] [选项]

命令:
  server     管理多服务端连接目标（add / list / show / remove；严禁隐式默认服务端）
  config     查看或配置便携客户端数据目录（show / set）
  ping       探活并验证指定服务端连通性与鉴权（不可达时绝不后台自拉起服务）
  info       查询服务端基础状态与示例记录
  note       更新服务端示例记录（set，支持 --note-file / stdin、--expected-rev 与 --dry-run）
  guide      阅读内嵌离线多主题体系指南（list / <主题名> / all）
  version    输出当前版本号
  help       查看本操作手册

全局选项:
  --data-dir <DIR>  覆写便携数据目录（默认 <exe目录>/%s，环境变量 %s）
  --json            以统一结构化 JSON 信封输出结果与错误
  -v, --version     输出版本号
  -h, --help        查看帮助

服务端二进制说明:
  常驻服务端为独立可执行程序 %s，由外部宿主或显式命令托管；本 CLI 绝不包含 serve 子命令。
`, identity.CLIBinName, exitcode.AppVersion(), identity.CLISummary,
		identity.CLIBinName, identity.CLIDataDirSubdir, identity.CLIDataDirEnvVar,
		identity.ServerBinName)
}

func printGuideHelp(w io.Writer) {
	_, _ = fmt.Fprintf(w, `用法: %s guide [list | all | <主题名>] [--json]

阅读内嵌在二进制中的离线设计指南与操作说明（无网络依赖）。
`, identity.CLIBinName)
}

func printServerHelp(w io.Writer) {
	_, _ = fmt.Fprintf(w, `用法:
  %s server add <名称> --url <地址> (--key <密钥> | --key-file <路径|->) [--expected-version <N>] [--dry-run]
  %s server list [--json]
  %s server show <名称> [--json]
  %s server remove <名称> [--expected-version <N>] [--dry-run]

说明: 多服务端模式下严禁“默认服务端”概念，每次远程调用必须显式通过 --server <名称>（或成对 --url/--key）指明目标。
`, identity.CLIBinName, identity.CLIBinName, identity.CLIBinName, identity.CLIBinName)
}

func printConfigHelp(w io.Writer) {
	_, _ = fmt.Fprintf(w, `用法:
  %s config show [--data-dir <DIR>] [--json]
  %s config set --url <地址> (--key <密钥> | --key-file <路径|->) [--expected-version <N>] [--dry-run]

说明: config set 仅用于单服务端模式（ModeSingleServer）；多服务端模式请使用 server add/list/show/remove。
`, identity.CLIBinName, identity.CLIBinName)
}

func printRemoteOpHelp(w io.Writer, cmdName string) {
	_, _ = fmt.Fprintf(w, `用法:
  %s %s --server <名称> [--data-dir <DIR>] [--json]
  %s %s --url <地址> (--key <密钥> | --key-file <路径|->) [--json]

说明: 服务端未启动或不可达时直接报错退出（退出码 7），绝不在后台隐式拉起 %s。
`, identity.CLIBinName, cmdName, identity.CLIBinName, cmdName, identity.ServerBinName)
}

func printNoteHelp(w io.Writer) {
	_, _ = fmt.Fprintf(w, `用法:
  %s note set --server <名称> (--note <文本> | --note-file <路径|->) [--expected-rev <N>] [--dry-run] [--json]
`, identity.CLIBinName)
}
