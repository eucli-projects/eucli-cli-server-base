package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"eucli-cli-server-base/internal/datadir"
	"eucli-cli-server-base/internal/exitcode"
	"eucli-cli-server-base/internal/identity"
)

const (
	supportedServerSchemaV1 = 1
	authKeyRandomBytes      = 32
	minPort                 = 1
	maxPort                 = 65535
)

// Config persists the fixed listen address, optional isolated admin listener, and Bearer auth key.
// Never uses ephemeral per-restart random ports (port 0 is strictly forbidden) or one-shot tokens.
type Config struct {
	SchemaVersion int    `json:"schemaVersion"`
	Listen        string `json:"listen"`
	AdminListen   string `json:"adminListen,omitempty"`
	AuthKey       string `json:"authKey"`
}

// Validate checks that prerequisite bind addresses, loopback admin isolation, and auth key
// are valid BEFORE opening any TCP port.
func (c Config) Validate() error {
	if c.SchemaVersion != supportedServerSchemaV1 {
		return exitcode.ConfigErr("SERVER_CONFIG_INVALID", fmt.Sprintf("不支持的服务端配置版本：%d", c.SchemaVersion), nil)
	}
	extHost, extPort, err := parseStrictHostPort(c.Listen, "外部监听地址")
	if err != nil {
		return err
	}
	if strings.TrimSpace(c.AdminListen) != "" {
		adminHost, adminPort, aerr := parseStrictHostPort(c.AdminListen, "管理通道监听地址")
		if aerr != nil {
			return aerr
		}
		if !isLoopbackHost(adminHost) {
			return exitcode.ConfigErr("SERVER_CONFIG_INVALID", fmt.Sprintf("无外部 Bearer 鉴权的管理通道严禁绑定非回环地址：%s（仅允许 localhost / 127.x / ::1）", c.AdminListen), nil)
		}
		if listenersConflict(extHost, extPort, adminHost, adminPort) {
			return exitcode.ConfigErr("SERVER_CONFIG_INVALID", "管理通道与外部通道严禁冲突占用同一监听端口/地址", nil)
		}
	}
	if err := validateAuthKey(c.AuthKey); err != nil {
		return err
	}
	return nil
}

func validateAuthKey(key string) error {
	if strings.TrimSpace(key) == "" {
		return exitcode.ConfigErr("AUTH_NOT_READY", "前置鉴权密钥未就绪（authKey 为空），拒绝开启外部服务端口", nil)
	}
	if key != strings.TrimSpace(key) || strings.ContainsAny(key, "\r\n") {
		return exitcode.ConfigErr("AUTH_NOT_READY", "鉴权密钥不得包含首尾空白或换行符", nil)
	}
	return nil
}

func parseStrictHostPort(raw, label string) (string, int, error) {
	trimmed := strings.TrimSpace(raw)
	host, portStr, err := net.SplitHostPort(trimmed)
	if err != nil {
		return "", 0, exitcode.ConfigErr("SERVER_CONFIG_INVALID", fmt.Sprintf("%s %q 非法（须为 host:port）", label, raw), err)
	}
	port, perr := strconv.Atoi(portStr)
	if perr != nil || port < minPort || port > maxPort {
		return "", 0, exitcode.ConfigErr("SERVER_CONFIG_INVALID", fmt.Sprintf("%s端口 %q 非法（须为 1..65535 的固定端口，严禁使用 0 随机端口）", label, portStr), perr)
	}
	return strings.TrimSpace(host), port, nil
}

func isLoopbackHost(host string) bool {
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.IsLoopback()
}

func canonicalHostKey(host string) string {
	lower := strings.ToLower(strings.TrimSpace(host))
	if lower == "" || lower == "0.0.0.0" || lower == "::" {
		return "*"
	}
	if lower == "localhost" {
		return "loopback"
	}
	if addr, err := netip.ParseAddr(lower); err == nil {
		if addr.IsUnspecified() {
			return "*"
		}
		if addr.IsLoopback() {
			return "loopback"
		}
		return addr.Unmap().String()
	}
	return lower
}

func listenersConflict(hostA string, portA int, hostB string, portB int) bool {
	if portA != portB {
		return false
	}
	ka := canonicalHostKey(hostA)
	kb := canonicalHostKey(hostB)
	return ka == "*" || kb == "*" || ka == kb
}

// InitConfig initializes a brand-new server data directory with persistent config and 0600 auth key.
// Fails fast with ALREADY_INITIALIZED (exit 6) if server.json already exists.
func InitConfig(dir datadir.Resolved, listenOverride, adminOverride string) (Config, error) {
	cfgPath := filepath.Join(dir.Path, identity.ServerConfigFile)
	if _, err := os.Stat(cfgPath); err == nil {
		return Config{}, exitcode.ConflictErr("ALREADY_INITIALIZED", fmt.Sprintf("服务端数据目录 %s 已初始化，拒绝重复覆盖现有配置与密钥", dir.Path))
	} else if !os.IsNotExist(err) {
		return Config{}, exitcode.ConfigErr("SERVER_CONFIG_INVALID", fmt.Sprintf("检查服务端配置失败：%v", err), err)
	}

	listen := strings.TrimSpace(listenOverride)
	if listen == "" {
		listen = identity.DefaultListenAddr
	}
	key, err := generateAuthKey()
	if err != nil {
		return Config{}, exitcode.InternalErr("生成随机鉴权密钥失败", err)
	}
	cfg := Config{
		SchemaVersion: supportedServerSchemaV1,
		Listen:        listen,
		AdminListen:   strings.TrimSpace(adminOverride),
		AuthKey:       key,
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	if err := saveConfig(dir, cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// LoadOrInitConfig loads persisted server.json (reusing exact port and auth key across restarts).
// If server.json does not exist yet:
//   - when requireExisting is true, fails fast with AUTH_NOT_READY (exit 3) without binding any port;
//   - otherwise cold-initializes and persists server.json atomically.
func LoadOrInitConfig(dir datadir.Resolved, listenOverride, adminOverride string, requireExisting bool) (Config, bool, error) {
	cfgPath := filepath.Join(dir.Path, identity.ServerConfigFile)
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			if requireExisting {
				return Config{}, false, exitcode.ConfigErr("AUTH_NOT_READY", fmt.Sprintf("未找到服务端配置 %s，前置密钥未就绪，拒绝开启外部端口", cfgPath), nil)
			}
			cfg, initErr := InitConfig(dir, listenOverride, adminOverride)
			return cfg, true, initErr
		}
		return Config{}, false, exitcode.ConfigErr("SERVER_CONFIG_INVALID", fmt.Sprintf("读取服务端配置失败：%v", err), err)
	}

	var cfg Config
	if uerr := json.Unmarshal(raw, &cfg); uerr != nil {
		return Config{}, false, exitcode.ConfigErr("SERVER_CONFIG_INVALID", fmt.Sprintf("服务端配置 JSON 损坏：%v", uerr), uerr)
	}
	if strings.TrimSpace(listenOverride) != "" {
		cfg.Listen = strings.TrimSpace(listenOverride)
	}
	if strings.TrimSpace(adminOverride) != "" {
		cfg.AdminListen = strings.TrimSpace(adminOverride)
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, false, err
	}
	return cfg, false, nil
}

func saveConfig(dir datadir.Resolved, cfg Config) error {
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return exitcode.InternalErr("序列化服务端配置失败", err)
	}
	raw = append(raw, '\n')
	return dir.AtomicWrite(identity.ServerConfigFile, raw, 0o600)
}

func generateAuthKey() (string, error) {
	buf := make([]byte, authKeyRandomBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
