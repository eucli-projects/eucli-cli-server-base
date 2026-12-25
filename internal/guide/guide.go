package guide

import (
	"fmt"
	"strings"

	euclicliserverbase "eucli-cli-server-base"
	"eucli-cli-server-base/internal/exitcode"
)

// Topic describes one embedded offline guide chapter (single source of truth in docs/*.md).
type Topic struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	When    string `json:"when"`
	Path    string `json:"-"`
}

var catalog = []Topic{
	{
		Name:    "overview",
		Title:   "体系概览与双二进制协作契约",
		Summary: "常驻服务端与薄 CLI 物理拆离、禁藏 serve、禁后台自拉起、单/多服务端模式与通道隔离",
		When:    "首次接触本模板或理解双端职责边界与隔离机制时",
		Path:    "docs/overview.md",
	},
	{
		Name:    "usage",
		Title:   "服务端托管、连接配置与安全操作",
		Summary: "服务端持久化初始化与就绪信号、CLI 连接管理、ping 探活、鉴权错误码与乐观锁预演",
		When:    "托管启动服务端、配置多服务端连接或编写自动化脚本时",
		Path:    "docs/usage.md",
	},
}

// List returns all registered embedded guide topics.
func List() []Topic {
	out := make([]Topic, len(catalog))
	copy(out, catalog)
	return out
}

// Read returns one embedded topic's metadata and cleaned Markdown body.
func Read(name string) (Topic, string, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	for _, t := range catalog {
		if t.Name == key {
			raw, err := euclicliserverbase.EmbeddedDocs.ReadFile(t.Path)
			if err != nil {
				return Topic{}, "", exitcode.InternalErr(fmt.Sprintf("读取内嵌指南 %q 失败", key), err)
			}
			return t, cleanDocForCLI(string(raw)), nil
		}
	}
	names := make([]string, 0, len(catalog))
	for _, t := range catalog {
		names = append(names, t.Name)
	}
	return Topic{}, "", exitcode.NotFoundErr(
		"GUIDE_NOT_FOUND",
		fmt.Sprintf("指南主题 %q 不存在；可用主题：%s（或 all）", name, strings.Join(names, ", ")),
	)
}

// ReadAll concatenates all embedded guide chapters in catalog order.
func ReadAll() (string, error) {
	var b strings.Builder
	for i, t := range catalog {
		raw, err := euclicliserverbase.EmbeddedDocs.ReadFile(t.Path)
		if err != nil {
			return "", exitcode.InternalErr(fmt.Sprintf("读取内嵌指南 %q 失败", t.Name), err)
		}
		if i > 0 {
			b.WriteString("\n\n---\n\n")
		}
		b.WriteString(strings.TrimSpace(cleanDocForCLI(string(raw))))
	}
	b.WriteByte('\n')
	return b.String(), nil
}

func cleanDocForCLI(raw string) string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	if len(lines) > 0 && strings.HasPrefix(strings.TrimSpace(lines[0]), "> 归属：") {
		lines = lines[1:]
		for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
			lines = lines[1:]
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n")) + "\n"
}
