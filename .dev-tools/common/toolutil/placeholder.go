package toolutil

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
)

const placeholderStatusUnimplemented = "unimplemented"

// PlaceholderSpec defines the metadata for a runnable repo-specific verification placeholder.
type PlaceholderSpec struct {
	Name        string
	Title       string
	WhenNeeded  string
	WhatToBuild string
	HowToDrop   string
}

// PlaceholderReport is the structured JSON payload emitted when running a placeholder with --json.
type PlaceholderReport struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Status      string `json:"status"`
	WhenNeeded  string `json:"whenNeeded"`
	WhatToBuild string `json:"whatToBuild"`
	HowToDrop   string `json:"howToDrop"`
}

// RunPlaceholder executes a minimal runnable placeholder verification entrypoint.
// It prints actionable implementation/removal guidance and exits 0, or exits 2 on invalid spec/flags.
func RunPlaceholder(spec PlaceholderSpec, args []string, stdout, stderr io.Writer) int {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}

	norm, err := normalizePlaceholderSpec(spec)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[placeholder] %v\n", err)
		return 2
	}

	fs := flag.NewFlagSet(norm.Name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "以结构化 JSON 输出占位说明")
	fs.Usage = func() {}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			if _, werr := fmt.Fprintf(stdout, "用法: %s [--json] [--help]\n\n未实现占位验证入口：%s\n", norm.Name, norm.Title); werr != nil {
				_, _ = fmt.Fprintf(stderr, "[%s] 写入帮助信息失败: %v\n", norm.Name, werr)
				return 1
			}
			fs.SetOutput(stdout)
			fs.PrintDefaults()
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "[%s] 不支持额外位置参数: %s\n", norm.Name, strings.Join(fs.Args(), " "))
		return 2
	}

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		if err := enc.Encode(PlaceholderReport{
			Name:        norm.Name,
			Title:       norm.Title,
			Status:      placeholderStatusUnimplemented,
			WhenNeeded:  norm.WhenNeeded,
			WhatToBuild: norm.WhatToBuild,
			HowToDrop:   norm.HowToDrop,
		}); err != nil {
			_, _ = fmt.Fprintf(stderr, "[%s] 编码 JSON 失败: %v\n", norm.Name, err)
			return 1
		}
		return 0
	}

	if _, err := fmt.Fprintf(
		stdout,
		"[%s] 未实现（占位）：%s\n  适用与补全：%s；%s\n  不适用丢弃：%s\n",
		norm.Name,
		norm.Title,
		norm.WhenNeeded,
		norm.WhatToBuild,
		norm.HowToDrop,
	); err != nil {
		_, _ = fmt.Fprintf(stderr, "[%s] 写入输出失败: %v\n", norm.Name, err)
		return 1
	}
	return 0
}

func normalizePlaceholderSpec(spec PlaceholderSpec) (PlaceholderSpec, error) {
	norm := PlaceholderSpec{
		Name:        strings.TrimSpace(spec.Name),
		Title:       strings.TrimSpace(spec.Title),
		WhenNeeded:  strings.TrimSpace(spec.WhenNeeded),
		WhatToBuild: strings.TrimSpace(spec.WhatToBuild),
		HowToDrop:   strings.TrimSpace(spec.HowToDrop),
	}
	switch {
	case norm.Name == "":
		return PlaceholderSpec{}, errors.New("PlaceholderSpec.Name 不能为空")
	case norm.Title == "":
		return PlaceholderSpec{}, fmt.Errorf("PlaceholderSpec.Title 不能为空 (name=%s)", norm.Name)
	case norm.WhenNeeded == "":
		return PlaceholderSpec{}, fmt.Errorf("PlaceholderSpec.WhenNeeded 不能为空 (name=%s)", norm.Name)
	case norm.WhatToBuild == "":
		return PlaceholderSpec{}, fmt.Errorf("PlaceholderSpec.WhatToBuild 不能为空 (name=%s)", norm.Name)
	}
	if norm.HowToDrop == "" {
		norm.HowToDrop = "本仓不涉及此场景时，直接删除 .dev-tools/cmd/" + norm.Name + " 并从 eucli-run.json 与 README 索引移除对应条目。"
	}
	return norm, nil
}
