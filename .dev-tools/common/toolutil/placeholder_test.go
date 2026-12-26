package toolutil

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type failingWriter struct {
	err error
}

func (w failingWriter) Write([]byte) (int, error) {
	return 0, w.err
}

func samplePlaceholderSpec() PlaceholderSpec {
	return PlaceholderSpec{
		Name:        "verify-sample",
		Title:       "示例占位验证",
		WhenNeeded:  "仅包含示例模块的仓库需要",
		WhatToBuild: "按本仓语言在此就地补齐核心断言与回归验证",
	}
}

func TestRunPlaceholderHumanOutputAndDefaultHowToDrop(t *testing.T) {
	spec := samplePlaceholderSpec()
	var stdout, stderr bytes.Buffer

	code := RunPlaceholder(spec, nil, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%q)", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("expected empty stderr, got %q", stderr.String())
	}

	lines := strings.Split(strings.TrimSuffix(stdout.String(), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected exactly 3 lines, got %d:\n%s", len(lines), stdout.String())
	}
	wantLine1 := "[verify-sample] 未实现（占位）：示例占位验证"
	wantLine2 := "  适用与补全：仅包含示例模块的仓库需要；按本仓语言在此就地补齐核心断言与回归验证"
	if lines[0] != wantLine1 {
		t.Fatalf("line 1 mismatch:\n got: %q\nwant: %q", lines[0], wantLine1)
	}
	if lines[1] != wantLine2 {
		t.Fatalf("line 2 mismatch:\n got: %q\nwant: %q", lines[1], wantLine2)
	}
	if !strings.HasPrefix(lines[2], "  不适用丢弃：") {
		t.Fatalf("line 3 missing prefix: %q", lines[2])
	}
	if !strings.Contains(lines[2], ".dev-tools/cmd/verify-sample") || !strings.Contains(lines[2], "eucli-run.json") {
		t.Fatalf("default HowToDrop should reference command dir and eucli-run.json, got %q", lines[2])
	}
}

func TestRunPlaceholderCustomHowToDrop(t *testing.T) {
	spec := samplePlaceholderSpec()
	spec.HowToDrop = "自定义丢弃说明"
	var stdout, stderr bytes.Buffer

	code := RunPlaceholder(spec, nil, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%q)", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "  不适用丢弃：自定义丢弃说明\n") {
		t.Fatalf("expected custom HowToDrop in stdout, got:\n%s", stdout.String())
	}
}

func TestRunPlaceholderJSONMode(t *testing.T) {
	spec := samplePlaceholderSpec()
	var stdout, stderr bytes.Buffer

	code := RunPlaceholder(spec, []string{"--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0 for --json, got %d (stderr=%q)", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("expected empty stderr for --json, got %q", stderr.String())
	}

	var got struct {
		Name        string `json:"name"`
		Title       string `json:"title"`
		Status      string `json:"status"`
		WhenNeeded  string `json:"whenNeeded"`
		WhatToBuild string `json:"whatToBuild"`
		HowToDrop   string `json:"howToDrop"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON output: %v\nraw:\n%s", err, stdout.String())
	}
	if got.Name != spec.Name || got.Title != spec.Title || got.Status != "unimplemented" {
		t.Fatalf("unexpected JSON header fields: %+v", got)
	}
	if got.WhenNeeded != spec.WhenNeeded || got.WhatToBuild != spec.WhatToBuild {
		t.Fatalf("unexpected JSON guidance fields: %+v", got)
	}
	if !strings.Contains(got.HowToDrop, ".dev-tools/cmd/verify-sample") || !strings.Contains(got.HowToDrop, "eucli-run.json") {
		t.Fatalf("unexpected JSON default howToDrop: %q", got.HowToDrop)
	}
}

func TestRunPlaceholderHelpAndBadArgs(t *testing.T) {
	spec := samplePlaceholderSpec()

	for _, helpArg := range []string{"--help", "-h"} {
		var stdout, stderr bytes.Buffer
		code := RunPlaceholder(spec, []string{helpArg}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("expected exit 0 for %s, got %d (stderr=%q)", helpArg, code, stderr.String())
		}
		if stderr.Len() != 0 {
			t.Fatalf("expected empty stderr for %s, got %q", helpArg, stderr.String())
		}
		if !strings.Contains(stdout.String(), spec.Name) || !strings.Contains(stdout.String(), "-json") {
			t.Fatalf("expected usage in stdout for %s, got:\n%s", helpArg, stdout.String())
		}
	}

	badArgCases := [][]string{
		{"--unknown-flag"},
		{"unexpected-positional"},
	}
	for _, args := range badArgCases {
		var stdout, stderr bytes.Buffer
		code := RunPlaceholder(spec, args, &stdout, &stderr)
		if code != 2 {
			t.Fatalf("expected exit 2 for args %v, got %d (stdout=%q stderr=%q)", args, code, stdout.String(), stderr.String())
		}
		if stdout.Len() != 0 {
			t.Fatalf("expected empty stdout for invalid args %v, got %q", args, stdout.String())
		}
		if stderr.Len() == 0 {
			t.Fatalf("expected error message in stderr for invalid args %v", args)
		}
	}
}

func TestRunPlaceholderValidationFailFast(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*PlaceholderSpec)
	}{
		{name: "empty Name", mutate: func(s *PlaceholderSpec) { s.Name = "   " }},
		{name: "empty Title", mutate: func(s *PlaceholderSpec) { s.Title = "" }},
		{name: "empty WhenNeeded", mutate: func(s *PlaceholderSpec) { s.WhenNeeded = "\t" }},
		{name: "empty WhatToBuild", mutate: func(s *PlaceholderSpec) { s.WhatToBuild = "" }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := samplePlaceholderSpec()
			tc.mutate(&spec)
			var stdout, stderr bytes.Buffer
			code := RunPlaceholder(spec, nil, &stdout, &stderr)
			if code != 2 {
				t.Fatalf("expected exit 2 for %s, got %d (stdout=%q stderr=%q)", tc.name, code, stdout.String(), stderr.String())
			}
			if stdout.Len() != 0 {
				t.Fatalf("expected empty stdout on invalid spec, got %q", stdout.String())
			}
			if stderr.Len() == 0 {
				t.Fatalf("expected clear diagnostic on stderr for %s", tc.name)
			}
		})
	}
}

func TestRunPlaceholderWriteErrorsReported(t *testing.T) {
	spec := samplePlaceholderSpec()
	boom := errors.New("disk full")

	for _, args := range [][]string{nil, {"--json"}} {
		var stderr bytes.Buffer
		code := RunPlaceholder(spec, args, failingWriter{err: boom}, &stderr)
		if code != 1 {
			t.Fatalf("expected exit 1 on stdout write failure (args=%v), got %d (stderr=%q)", args, code, stderr.String())
		}
		if !strings.Contains(stderr.String(), boom.Error()) {
			t.Fatalf("expected stderr to contain write error %q, got %q", boom.Error(), stderr.String())
		}
	}
}
