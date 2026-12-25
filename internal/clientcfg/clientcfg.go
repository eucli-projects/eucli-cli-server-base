package clientcfg

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"eucli-cli-server-base/internal/datadir"
	"eucli-cli-server-base/internal/exitcode"
	"eucli-cli-server-base/internal/identity"
)

const supportedSchemaVersion = 1

var serverNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// ServerEntry stores one named or single server connection endpoint and Bearer key.
type ServerEntry struct {
	URL string `json:"url"`
	Key string `json:"key"`
}

// MaskedServerEntry is safe for display in human text or JSON output without exposing plaintext secrets.
type MaskedServerEntry struct {
	Name          string `json:"name,omitempty"`
	URL           string `json:"url"`
	KeyMasked     string `json:"keyMasked"`
	KeyConfigured bool   `json:"keyConfigured"`
}

// Config is the portable thin-CLI connection configuration stored in client.json.
type Config struct {
	SchemaVersion int                    `json:"schemaVersion"`
	Version       int64                  `json:"version"`
	Single        *ServerEntry           `json:"single,omitempty"`
	Servers       map[string]ServerEntry `json:"servers,omitempty"`
}

// TargetInput explicitly distinguishes unset flags from explicitly empty flag values.
type TargetInput struct {
	ServerSet  bool
	ServerName string
	URLSet     bool
	URL        string
	KeySet     bool
	Key        string
}

// ResolvedTarget holds the concrete server URL and Bearer key selected for one CLI invocation.
type ResolvedTarget struct {
	Name   string
	URL    string
	Key    string
	Source string
}

// Store manages atomic, locked read/write access to portable thin-CLI config.
type Store struct {
	dir datadir.Resolved
}

func NewStore(dir datadir.Resolved) *Store {
	return &Store{dir: dir}
}

func (s *Store) Path() string {
	return filepath.Join(s.dir.Path, identity.CLIConfigFile)
}

func defaultConfig() Config {
	return Config{
		SchemaVersion: supportedSchemaVersion,
		Version:       0,
		Servers:       map[string]ServerEntry{},
	}
}

// Load reads client.json; returns empty default config if not created yet.
// Strictly validates schemaVersion and non-negative version.
func (s *Store) Load() (Config, error) {
	raw, err := os.ReadFile(s.Path())
	if err != nil {
		if os.IsNotExist(err) {
			return defaultConfig(), nil
		}
		return Config{}, exitcode.ConfigErr("CONFIG_READ_FAILED", fmt.Sprintf("读取客户端配置失败：%v", err), err)
	}
	var cfg Config
	if uerr := json.Unmarshal(raw, &cfg); uerr != nil {
		return Config{}, exitcode.ConfigErr("CONFIG_CORRUPTED", fmt.Sprintf("客户端配置文件 JSON 损坏：%v", uerr), uerr)
	}
	if cfg.SchemaVersion != supportedSchemaVersion {
		return Config{}, exitcode.ConfigErr("CONFIG_CORRUPTED", fmt.Sprintf("不支持的客户端配置版本：%d（期望 %d）", cfg.SchemaVersion, supportedSchemaVersion), nil)
	}
	if cfg.Version < 0 {
		return Config{}, exitcode.ConfigErr("CONFIG_CORRUPTED", "客户端配置版本号非法（不得为负数）", nil)
	}
	if cfg.Servers == nil {
		cfg.Servers = map[string]ServerEntry{}
	}
	return cfg, nil
}

// UpsertServer adds or updates one named server in multi-server config with optimistic locking and dry-run.
func (s *Store) UpsertServer(name, rawURL, rawKey string, expectedVersion *int64, dryRun bool) (Config, error) {
	cleanName, err := validateServerName(name)
	if err != nil {
		return Config{}, err
	}
	entry, err := normalizeEntry(rawURL, rawKey)
	if err != nil {
		return Config{}, err
	}
	return s.mutate(expectedVersion, dryRun, func(cfg *Config) error {
		cfg.Servers[cleanName] = entry
		return nil
	})
}

// RemoveServer removes one named server entry with optimistic locking and dry-run.
func (s *Store) RemoveServer(name string, expectedVersion *int64, dryRun bool) (Config, error) {
	cleanName, err := validateServerName(name)
	if err != nil {
		return Config{}, err
	}
	return s.mutate(expectedVersion, dryRun, func(cfg *Config) error {
		if _, ok := cfg.Servers[cleanName]; !ok {
			return exitcode.NotFoundErr("SERVER_NOT_FOUND", fmt.Sprintf("未找到名为 %q 的服务端配置", cleanName))
		}
		delete(cfg.Servers, cleanName)
		return nil
	})
}

// SetSingle configures the sole target server for single-server CLI mode.
func (s *Store) SetSingle(rawURL, rawKey string, expectedVersion *int64, dryRun bool) (Config, error) {
	entry, err := normalizeEntry(rawURL, rawKey)
	if err != nil {
		return Config{}, err
	}
	return s.mutate(expectedVersion, dryRun, func(cfg *Config) error {
		cfg.Single = &entry
		return nil
	})
}

func (s *Store) mutate(expectedVersion *int64, dryRun bool, fn func(*Config) error) (Config, error) {
	// Dry-run is strictly read-only: never creates data directory or lock file on disk.
	if dryRun {
		cfg, err := s.Load()
		if err != nil {
			return Config{}, err
		}
		if expectedVersion != nil && cfg.Version != *expectedVersion {
			return Config{}, exitcode.ConflictErr(
				"VERSION_CONFLICT",
				fmt.Sprintf("客户端配置版本冲突：期望 %d，当前实际 %d", *expectedVersion, cfg.Version),
			)
		}
		if err := fn(&cfg); err != nil {
			return Config{}, err
		}
		cfg.Version++
		return cfg, nil
	}

	var result Config
	err := s.dir.WithWriteLock(func() error {
		cfg, err := s.Load()
		if err != nil {
			return err
		}
		if expectedVersion != nil && cfg.Version != *expectedVersion {
			return exitcode.ConflictErr(
				"VERSION_CONFLICT",
				fmt.Sprintf("客户端配置版本冲突：期望 %d，当前实际 %d", *expectedVersion, cfg.Version),
			)
		}
		if err := fn(&cfg); err != nil {
			return err
		}
		cfg.Version++
		result = cfg
		encoded, merr := json.MarshalIndent(cfg, "", "  ")
		if merr != nil {
			return exitcode.InternalErr("序列化客户端配置失败", merr)
		}
		encoded = append(encoded, '\n')
		return s.dir.AtomicWrite(identity.CLIConfigFile, encoded, 0o600)
	})
	return result, err
}

// ResolveTarget selects the connection target strictly honoring Single vs Multi-Server rules.
// Fails fast on explicitly empty flags or conflicting --server + --url/--key combinations.
func (c Config) ResolveTarget(mode identity.ServerSelectionMode, in TargetInput) (ResolvedTarget, error) {
	if in.ServerSet && strings.TrimSpace(in.ServerName) == "" {
		return ResolvedTarget{}, exitcode.InvalidArg("显式指定的 --server 不能为空")
	}
	if in.URLSet && strings.TrimSpace(in.URL) == "" {
		return ResolvedTarget{}, exitcode.InvalidArg("显式指定的 --url 不能为空")
	}
	if in.KeySet && strings.TrimSpace(in.Key) == "" {
		return ResolvedTarget{}, exitcode.InvalidArg("显式指定的 --key/--key-file 不能为空")
	}

	if in.ServerSet && (in.URLSet || in.KeySet) {
		return ResolvedTarget{}, exitcode.InvalidArg("--server 与 --url/--key 互斥（防止将已存目标密钥发往其他地址）；临时直连请仅成对提供 --url 与 --key/--key-file")
	}
	if !in.ServerSet && (in.URLSet || in.KeySet) {
		if in.URLSet && in.KeySet {
			entry, err := normalizeEntry(in.URL, in.Key)
			if err != nil {
				return ResolvedTarget{}, err
			}
			return ResolvedTarget{URL: entry.URL, Key: entry.Key, Source: "flag-override"}, nil
		}
		if mode == identity.ModeMultiServer {
			return ResolvedTarget{}, exitcode.InvalidArg("多服务端模式下临时直连必须同时提供 --url 与 --key（或 --key-file）")
		}
	}

	if mode == identity.ModeSingleServer {
		return c.resolveSingleTarget(in)
	}
	return c.resolveMultiTarget(in)
}

func (c Config) resolveSingleTarget(in TargetInput) (ResolvedTarget, error) {
	if in.ServerSet {
		return ResolvedTarget{}, exitcode.InvalidArg("单服务端模式不支持 --server 命名目标；请直接调用或使用 --url/--key 临时覆盖")
	}
	var base ServerEntry
	if c.Single != nil {
		base = *c.Single
	}
	finalURL := base.URL
	if in.URLSet {
		finalURL = in.URL
	}
	finalKey := base.Key
	if in.KeySet {
		finalKey = in.Key
	}
	if finalURL == "" || finalKey == "" {
		return ResolvedTarget{}, exitcode.ConfigErr(
			"SERVER_NOT_CONFIGURED",
			fmt.Sprintf("尚未配置服务端连接信息；请先运行 %s config set --url <地址> --key <密钥>", identity.CLIBinName),
			nil,
		)
	}
	entry, err := normalizeEntry(finalURL, finalKey)
	if err != nil {
		return ResolvedTarget{}, err
	}
	return ResolvedTarget{URL: entry.URL, Key: entry.Key, Source: "single"}, nil
}

func (c Config) resolveMultiTarget(in TargetInput) (ResolvedTarget, error) {
	if !in.ServerSet {
		return ResolvedTarget{}, exitcode.New(
			exitcode.InvalidArgument,
			"TARGET_REQUIRED",
			fmt.Sprintf("多服务端模式严禁隐式默认目标：请显式指定 --server <名称>（或同时提供 --url 与 --key）；查看已配置目标：%s server list", identity.CLIBinName),
		)
	}
	name, err := validateServerName(in.ServerName)
	if err != nil {
		return ResolvedTarget{}, err
	}
	entry, ok := c.Servers[name]
	if !ok {
		return ResolvedTarget{}, exitcode.NotFoundErr("SERVER_NOT_FOUND", fmt.Sprintf("未找到服务端目标 %q；可用目标见 %s server list", name, identity.CLIBinName))
	}
	norm, err := normalizeEntry(entry.URL, entry.Key)
	if err != nil {
		return ResolvedTarget{}, err
	}
	return ResolvedTarget{Name: name, URL: norm.URL, Key: norm.Key, Source: "named"}, nil
}

// MaskedServers returns a sorted list of named servers with all keys masked for safe display.
func (c Config) MaskedServers() []MaskedServerEntry {
	names := make([]string, 0, len(c.Servers))
	for name := range c.Servers {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]MaskedServerEntry, 0, len(names))
	for _, name := range names {
		e := c.Servers[name]
		out = append(out, MaskedServerEntry{
			Name:          name,
			URL:           e.URL,
			KeyMasked:     MaskKey(e.Key),
			KeyConfigured: strings.TrimSpace(e.Key) != "",
		})
	}
	return out
}

// MaskKey hides secret material while preserving a tiny suffix hint for operator verification.
func MaskKey(key string) string {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return ""
	}
	if len(trimmed) <= 4 {
		return "****"
	}
	return "****" + trimmed[len(trimmed)-4:]
}

func validateServerName(raw string) (string, error) {
	if raw != strings.TrimSpace(raw) || !serverNameRe.MatchString(raw) {
		return "", exitcode.InvalidArg(fmt.Sprintf("服务端名称 %q 非法：不得含首尾空白，仅允许小写字母、数字、点、短横线与下划线（如 local、prod-1）", raw))
	}
	return raw, nil
}

func normalizeEntry(rawURL, rawKey string) (ServerEntry, error) {
	uStr := strings.TrimRight(strings.TrimSpace(rawURL), "/")
	parsed, err := url.Parse(uStr)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return ServerEntry{}, exitcode.InvalidArg(fmt.Sprintf("服务端地址 %q 非法：须为完整 http:// 或 https:// 地址", rawURL))
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
		return ServerEntry{}, exitcode.InvalidArg(fmt.Sprintf("服务端地址 %q 不得包含 query、fragment 或内嵌凭据", rawURL))
	}
	if strings.ContainsAny(rawKey, "\r\n") {
		return ServerEntry{}, exitcode.InvalidArg("鉴权密钥不得包含换行符")
	}
	key := strings.TrimSpace(rawKey)
	if key == "" {
		return ServerEntry{}, exitcode.InvalidArg("鉴权密钥不能为空")
	}
	return ServerEntry{URL: uStr, Key: key}, nil
}
