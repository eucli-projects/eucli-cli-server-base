package exitcode

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	euclicliserverbase "eucli-cli-server-base"
)

const (
	OK                = 0
	Internal          = 1
	InvalidArgument   = 2
	ConfigInvalid     = 3
	SourceFailed      = 4
	NotFound          = 5
	Conflict          = 6
	ServerUnreachable = 7
	AuthFailed        = 8
)

// AppError represents a structured error carrying a semantic exit code and machine-readable code.
type AppError struct {
	Code     string         `json:"code"`
	ExitCode int            `json:"-"`
	Message  string         `json:"message"`
	Details  map[string]any `json:"details,omitempty"`
	Cause    error          `json:"-"`
}

func (e *AppError) Error() string {
	if e == nil {
		return ""
	}
	if e.Code == "" {
		return e.Message
	}
	return fmt.Sprintf("[%s] %s", e.Code, e.Message)
}

func (e *AppError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func New(code int, machineCode, message string) *AppError {
	return &AppError{Code: machineCode, ExitCode: code, Message: message}
}

func Wrap(code int, machineCode, message string, cause error) *AppError {
	return &AppError{Code: machineCode, ExitCode: code, Message: message, Cause: cause}
}

func (e *AppError) WithDetail(key string, val any) *AppError {
	if e.Details == nil {
		e.Details = make(map[string]any)
	}
	e.Details[key] = val
	return e
}

func InvalidArg(msg string) *AppError {
	return New(InvalidArgument, "INVALID_ARGUMENT", msg)
}

func ConfigErr(machineCode, msg string, cause error) *AppError {
	return Wrap(ConfigInvalid, machineCode, msg, cause)
}

func SourceErr(machineCode, msg string, cause error) *AppError {
	return Wrap(SourceFailed, machineCode, msg, cause)
}

func NotFoundErr(machineCode, msg string) *AppError {
	return New(NotFound, machineCode, msg)
}

func ConflictErr(machineCode, msg string) *AppError {
	return New(Conflict, machineCode, msg)
}

func UnreachableErr(msg string, cause error) *AppError {
	return Wrap(ServerUnreachable, "SERVER_UNREACHABLE", msg, cause)
}

func AuthErr(msg string) *AppError {
	return New(AuthFailed, "UNAUTHORIZED", msg)
}

func InternalErr(msg string, cause error) *AppError {
	return Wrap(Internal, "INTERNAL_ERROR", msg, cause)
}

func FromError(err error) *AppError {
	if err == nil {
		return nil
	}
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	return InternalErr(err.Error(), err)
}

// AppVersion reads the single source of truth version from embedded version.json.
func AppVersion() string {
	var v struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(euclicliserverbase.EmbeddedVersion, &v); err == nil && strings.TrimSpace(v.Version) != "" {
		return strings.TrimSpace(v.Version)
	}
	return "0.0.0"
}
