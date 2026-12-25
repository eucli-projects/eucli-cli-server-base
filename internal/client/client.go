package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"

	"eucli-cli-server-base/internal/exitcode"
	"eucli-cli-server-base/internal/identity"
	"eucli-cli-server-base/internal/protocol"
)

const maxResponseBytes = 4 * 1024 * 1024

// Client calls the persistent daemon server over HTTP with tiered timeout budgets.
// Thin CLI NEVER spawns or starts the daemon server if unreachable.
type Client struct {
	baseURL    string
	authKey    string
	transport  *http.Transport
	httpClient *http.Client
}

// New creates a thin HTTP client with explicit short dial timeout and separate per-operation budgets.
func New(baseURL, authKey string) *Client {
	dialer := &net.Dialer{Timeout: identity.ClientDialTimeout}
	transport := &http.Transport{
		DialContext:         dialer.DialContext,
		TLSHandshakeTimeout: identity.ClientDialTimeout,
		IdleConnTimeout:     identity.ServerIdleTimeout,
	}
	return &Client{
		baseURL:    strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		authKey:    strings.TrimSpace(authKey),
		transport:  transport,
		httpClient: &http.Client{Transport: transport},
	}
}

// Close releases idle keep-alive connections held by the underlying transport.
func (c *Client) Close() {
	if c != nil && c.transport != nil {
		c.transport.CloseIdleConnections()
	}
}

// Ping verifies daemon reachability and Bearer authentication using the short probe budget.
func (c *Client) Ping(ctx context.Context) (protocol.PingResponse, error) {
	probeCtx, cancel := context.WithTimeout(ctx, identity.ClientProbeTimeout)
	defer cancel()
	var out protocol.PingResponse
	if err := c.doJSON(probeCtx, http.MethodGet, "/api/v1/ping", nil, &out); err != nil {
		return protocol.PingResponse{}, err
	}
	return out, nil
}

// Info retrieves daemon metadata and sample note state.
func (c *Client) Info(ctx context.Context) (protocol.InfoResponse, error) {
	reqCtx, cancel := context.WithTimeout(ctx, identity.ClientRequestTimeout)
	defer cancel()
	var out protocol.InfoResponse
	if err := c.doJSON(reqCtx, http.MethodGet, "/api/v1/info", nil, &out); err != nil {
		return protocol.InfoResponse{}, err
	}
	return out, nil
}

// UpdateNote updates the server-side note with optimistic locking and optional dry-run preview.
func (c *Client) UpdateNote(ctx context.Context, req protocol.UpdateNoteRequest) (protocol.UpdateNoteResponse, error) {
	reqCtx, cancel := context.WithTimeout(ctx, identity.ClientRequestTimeout)
	defer cancel()
	var out protocol.UpdateNoteResponse
	if err := c.doJSON(reqCtx, http.MethodPut, "/api/v1/note", req, &out); err != nil {
		return protocol.UpdateNoteResponse{}, err
	}
	return out, nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, body any, dst any) error {
	var bodyReader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return exitcode.InternalErr("编码请求体失败", err)
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return exitcode.InvalidArg(fmt.Sprintf("构造请求 %s%s 失败：%v", c.baseURL, path, err))
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.authKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.authKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return exitcode.SourceErr("REQUEST_CANCELED", "请求已被用户取消", err)
		}
		return exitcode.UnreachableErr(
			fmt.Sprintf("无法连接服务端 %s（%v）；薄 CLI 不会在后台隐式拉起服务，请先通过外部宿主或显式启动 %s", c.baseURL, err, identity.ServerBinName),
			err,
		)
	}
	defer func() { _ = resp.Body.Close() }()

	respBytes, rerr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if rerr != nil {
		return exitcode.SourceErr("RESPONSE_READ_FAILED", fmt.Sprintf("读取服务端响应失败：%v", rerr), rerr)
	}
	if len(respBytes) > maxResponseBytes {
		return exitcode.SourceErr("RESPONSE_TOO_LARGE", "服务端响应超过大小上限", nil)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return mapHTTPError(resp.StatusCode, respBytes)
	}
	if dst != nil {
		if uerr := json.Unmarshal(respBytes, dst); uerr != nil {
			return exitcode.SourceErr("INVALID_SERVER_RESPONSE", fmt.Sprintf("解析服务端 JSON 响应失败：%v", uerr), uerr)
		}
	}
	return nil
}

func mapHTTPError(status int, body []byte) error {
	var env protocol.ErrorEnvelope
	_ = json.Unmarshal(body, &env)
	msg := strings.TrimSpace(env.Message)
	if msg == "" {
		msg = fmt.Sprintf("服务端返回 HTTP %d", status)
	}
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return exitcode.AuthErr(msg)
	case http.StatusNotFound:
		return exitcode.NotFoundErr(firstNonEmpty(env.Code, "NOT_FOUND"), msg)
	case http.StatusConflict:
		return exitcode.ConflictErr(firstNonEmpty(env.Code, "CONFLICT"), msg)
	case http.StatusBadRequest:
		return exitcode.InvalidArg(msg)
	default:
		return exitcode.SourceErr(firstNonEmpty(env.Code, "SERVER_ERROR"), msg, nil)
	}
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
