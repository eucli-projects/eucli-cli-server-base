package identity

import "time"

// ServerSelectionMode controls whether the thin CLI targets a single server or multiple named servers.
// Per CLI-Server paradigm:
// - ModeMultiServer strictly forbids any "default server" concept; callers must specify --server <name> (or --url/--key).
// - ModeSingleServer connects directly to the sole configured server without requiring --server.
type ServerSelectionMode string

const (
	ModeMultiServer  ServerSelectionMode = "multi"
	ModeSingleServer ServerSelectionMode = "single"
)

// Single source of truth for dual-binary naming, storage, readiness signal, and timeout budgets.
// When cloning eucli-cli-server-base for a new CLI-Server tool, update these constants first.
const (
	// Thin CLI binary identity (strictly never embeds server implementation or serve subcommand).
	CLIBinName       = "eucli-service"
	CLISummary       = "常驻服务端配套薄 CLI 参考模板（严禁内嵌服务端与后台自拉起）"
	CLIDataDirSubdir = "eucli-service-data"
	CLIDataDirEnvVar = "EUCLI_SERVICE_CLI_DATA_DIR"
	CLILockFileName  = ".eucli-service.lock"
	CLIConfigFile    = "client.json"

	// Persistent daemon server binary identity (managed by external host or explicit operator launch).
	ServerBinName       = "eucli-serviced"
	ServerSummary       = "常驻服务端参考模板（外部宿主托管、持久端口密钥、双通道鉴权隔离）"
	ServerDataDirSubdir = "eucli-serviced-data"
	ServerDataDirEnvVar = "EUCLI_SERVICED_DATA_DIR"
	ServerLockFileName  = ".eucli-serviced.lock"
	ServerConfigFile    = "server.json"
	ServerListenEnvVar  = "EUCLI_SERVICED_LISTEN"
	ServerAdminEnvVar   = "EUCLI_SERVICED_ADMIN_LISTEN"
	DefaultListenAddr   = "127.0.0.1:18470"
	ReadySignalPrefix   = "EUCLI_SERVICE_READY"

	// DefaultServerMode selects single vs multi server CLI behavior.
	// Template defaults to ModeMultiServer (strictest: zero "default server" concept).
	DefaultServerMode = ModeMultiServer

	// Tiered timeout budgets (named constants, separated by wait nature).
	ClientDialTimeout       = 2 * time.Second
	ClientProbeTimeout      = 3 * time.Second
	ClientRequestTimeout    = 15 * time.Second
	ServerReadHeaderTimeout = 5 * time.Second
	ServerReadTimeout       = 15 * time.Second
	ServerWriteTimeout      = 30 * time.Second
	ServerIdleTimeout       = 60 * time.Second
	ServerShutdownTimeout   = 5 * time.Second
)
