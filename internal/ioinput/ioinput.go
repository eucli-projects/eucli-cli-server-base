package ioinput

import (
	"fmt"
	"io"
	"os"
	"strings"

	"eucli-cli-server-base/internal/exitcode"
)

const (
	// MaxInputBytes protects CLI memory from accidentally piping huge binary blobs into text flags.
	MaxInputBytes = 4 * 1024 * 1024
)

// Session tracks single-consumption stdin (`-`) across multiple `--<field>-file` flags in one command.
type Session struct {
	stdin     io.Reader
	stdinUsed bool
}

func NewSession(stdin io.Reader) *Session {
	return &Session{stdin: stdin}
}

// ReadTextOption resolves mutually-exclusive direct text flag (--foo) vs file/stdin flag (--foo-file <path|->).
func (s *Session) ReadTextOption(directSet bool, directVal string, fileSet bool, filePath string, flagName string) (string, bool, error) {
	if directSet && fileSet {
		return "", false, exitcode.InvalidArg(fmt.Sprintf("--%s 与 --%s-file 互斥，不能同时指定", flagName, flagName))
	}
	if directSet {
		return directVal, true, nil
	}
	if !fileSet {
		return "", false, nil
	}
	trimmed := strings.TrimSpace(filePath)
	if trimmed == "" {
		return "", false, exitcode.InvalidArg(fmt.Sprintf("--%s-file 不能为空（传 - 表示从标准输入读取）", flagName))
	}
	if trimmed == "-" {
		if s.stdinUsed {
			return "", false, exitcode.InvalidArg(fmt.Sprintf("标准输入（-）在同一命令中只能被一个 --*-file 参数消费（重复于 --%s-file）", flagName))
		}
		if s.stdin == nil {
			return "", false, exitcode.SourceErr("STDIN_UNAVAILABLE", "标准输入不可用", nil)
		}
		s.stdinUsed = true
		raw, err := readBounded(s.stdin, "stdin")
		if err != nil {
			return "", false, err
		}
		return string(raw), true, nil
	}

	f, err := os.Open(trimmed)
	if err != nil {
		return "", false, exitcode.SourceErr("INPUT_FILE_READ_FAILED", fmt.Sprintf("读取 --%s-file %q 失败: %v", flagName, trimmed, err), err)
	}
	defer func() { _ = f.Close() }()
	raw, err := readBounded(f, trimmed)
	if err != nil {
		return "", false, err
	}
	return string(raw), true, nil
}

func readBounded(r io.Reader, label string) ([]byte, error) {
	limited := io.LimitReader(r, MaxInputBytes+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return nil, exitcode.SourceErr("INPUT_READ_FAILED", fmt.Sprintf("读取 %s 失败: %v", label, err), err)
	}
	if len(raw) > MaxInputBytes {
		return nil, exitcode.InvalidArg(fmt.Sprintf("输入源 %s 超过大小上限 %d 字节", label, MaxInputBytes))
	}
	return raw, nil
}
