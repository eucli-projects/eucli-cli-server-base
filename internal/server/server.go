package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"

	"eucli-cli-server-base/internal/exitcode"
	"eucli-cli-server-base/internal/identity"
	"eucli-cli-server-base/internal/protocol"
)

const maxRequestBodyBytes = 1 * 1024 * 1024

// HandlerSet holds the physically isolated External API mux and Admin channel mux.
// Neither mux exposes routes belonging to the other channel.
type HandlerSet struct {
	ExternalHandler http.Handler
	AdminHandler    http.Handler
}

type sampleState struct {
	mu   sync.RWMutex
	note string
	rev  int64
}

// NewHandlerSet builds isolated External and Admin HTTP handlers.
// Fails fast if prerequisite auth key or listener config is invalid.
func NewHandlerSet(cfg Config) (*HandlerSet, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	st := &sampleState{}
	ver := exitcode.AppVersion()

	extMux := http.NewServeMux()
	// Uniform JSON 404 fallback on unknown routes (matches protocol.ErrorEnvelope contract).
	extMux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeJSONError(w, http.StatusNotFound, "NOT_FOUND", "路由不存在")
	})
	// Public read-only liveness probe: never leaks plaintext auth key.
	extMux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			writeJSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "仅支持 GET")
			return
		}
		writeJSON(w, http.StatusOK, protocol.HealthResponse{
			Status:  "ok",
			Version: ver,
			Ready:   true,
		})
	})

	apiMux := http.NewServeMux()
	apiMux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeJSONError(w, http.StatusNotFound, "NOT_FOUND", "API 路由不存在")
	})
	apiMux.HandleFunc("/api/v1/ping", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			writeJSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "仅支持 GET")
			return
		}
		writeJSON(w, http.StatusOK, protocol.PingResponse{
			OK:      true,
			Version: ver,
			Service: identity.ServerBinName,
		})
	})
	apiMux.HandleFunc("/api/v1/info", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			writeJSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "仅支持 GET")
			return
		}
		st.mu.RLock()
		resp := protocol.InfoResponse{
			Service: identity.ServerBinName,
			Version: ver,
			Note:    st.note,
			Rev:     st.rev,
		}
		st.mu.RUnlock()
		writeJSON(w, http.StatusOK, resp)
	})
	apiMux.HandleFunc("/api/v1/note", func(w http.ResponseWriter, r *http.Request) {
		handleUpdateNote(w, r, st)
	})
	extMux.Handle("/api/v1/", requireBearer(cfg.AuthKey, apiMux))

	adminMux := http.NewServeMux()
	adminMux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeJSONError(w, http.StatusNotFound, "NOT_FOUND", "管理通道路由不存在")
	})
	adminMux.HandleFunc("/admin/v1/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			writeJSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "仅支持 GET")
			return
		}
		writeJSON(w, http.StatusOK, protocol.AdminStatusResponse{
			Channel:        "admin",
			Service:        identity.ServerBinName,
			Version:        ver,
			ExternalListen: cfg.Listen,
			AuthConfigured: true,
		})
	})

	return &HandlerSet{
		ExternalHandler: extMux,
		AdminHandler:    adminMux,
	}, nil
}

func handleUpdateNote(w http.ResponseWriter, r *http.Request, st *sampleState) {
	if r.Method != http.MethodPut {
		w.Header().Set("Allow", http.MethodPut)
		writeJSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "仅支持 PUT")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBodyBytes+1))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "INVALID_BODY", "读取请求体失败")
		return
	}
	if len(raw) > maxRequestBodyBytes {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "BODY_TOO_LARGE", "请求体超出上限")
		return
	}
	var req protocol.UpdateNoteRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "INVALID_JSON", "请求体 JSON 格式错误")
		return
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	if req.ExpectedRev != nil && st.rev != *req.ExpectedRev {
		writeJSONError(w, http.StatusConflict, "VERSION_CONFLICT", fmt.Sprintf("版本冲突：期望 %d，当前 %d", *req.ExpectedRev, st.rev))
		return
	}
	nextRev := st.rev + 1
	if !req.DryRun {
		st.note = req.Note
		st.rev = nextRev
	}
	writeJSON(w, http.StatusOK, protocol.UpdateNoteResponse{
		Note:   req.Note,
		Rev:    nextRev,
		DryRun: req.DryRun,
	})
}

func newHTTPServer(baseCtx context.Context, handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: identity.ServerReadHeaderTimeout,
		ReadTimeout:       identity.ServerReadTimeout,
		WriteTimeout:      identity.ServerWriteTimeout,
		IdleTimeout:       identity.ServerIdleTimeout,
		BaseContext:       func(net.Listener) context.Context { return baseCtx },
	}
}

func shutdownAll(servers ...*http.Server) {
	shutCtx, cancel := context.WithTimeout(context.Background(), identity.ServerShutdownTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for _, s := range servers {
		if s == nil {
			continue
		}
		wg.Add(1)
		go func(srv *http.Server) {
			defer wg.Done()
			if err := srv.Shutdown(shutCtx); err != nil {
				_ = srv.Close()
			}
		}(s)
	}
	wg.Wait()
}

// Serve binds the validated external (and optional admin) listeners, emits the readiness signal on stdout,
// and serves until ctx is cancelled with concurrent graceful shutdown and zero goroutine leaks.
func Serve(ctx context.Context, cfg Config, stdout io.Writer) error {
	handlers, err := NewHandlerSet(cfg)
	if err != nil {
		return err
	}

	extLn, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return exitcode.ConfigErr("BIND_FAILED", fmt.Sprintf("监听外部地址 %s 失败：%v", cfg.Listen, err), err)
	}
	defer func() { _ = extLn.Close() }()

	var adminLn net.Listener
	if cfg.AdminListen != "" {
		adminLn, err = net.Listen("tcp", cfg.AdminListen)
		if err != nil {
			return exitcode.ConfigErr("BIND_FAILED", fmt.Sprintf("监听管理通道地址 %s 失败：%v", cfg.AdminListen, err), err)
		}
		defer func() { _ = adminLn.Close() }()
	}

	serveCtx, cancelServe := context.WithCancel(ctx)
	defer cancelServe()

	extSrv := newHTTPServer(serveCtx, handlers.ExternalHandler)
	var adminSrv *http.Server
	if adminLn != nil {
		adminSrv = newHTTPServer(serveCtx, handlers.AdminHandler)
	}

	errCh := make(chan error, 2)
	var serveWG sync.WaitGroup
	startListener := func(srv *http.Server, ln net.Listener) {
		serveWG.Add(1)
		go func() {
			defer serveWG.Done()
			if serr := srv.Serve(ln); serr != nil && !errors.Is(serr, http.ErrServerClosed) {
				errCh <- serr
			}
		}()
	}
	startListener(extSrv, extLn)
	if adminSrv != nil {
		startListener(adminSrv, adminLn)
	}

	// Deterministic readiness signal for external host supervision; never prints auth key.
	readyLine := fmt.Sprintf("%s listen=http://%s", identity.ReadySignalPrefix, extLn.Addr().String())
	if adminLn != nil {
		readyLine += fmt.Sprintf(" admin=http://%s", adminLn.Addr().String())
	}
	_, _ = fmt.Fprintln(stdout, readyLine)

	var runErr error
	select {
	case <-ctx.Done():
	case serr := <-errCh:
		runErr = exitcode.InternalErr("HTTP 服务运行异常退出", serr)
	}
	cancelServe()
	shutdownAll(extSrv, adminSrv)
	serveWG.Wait()
	return runErr
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, protocol.ErrorEnvelope{Code: code, Message: msg})
}
