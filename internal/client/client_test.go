package client

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"eucli-cli-server-base/internal/exitcode"
	"eucli-cli-server-base/internal/identity"
	"eucli-cli-server-base/internal/protocol"
)

func TestClientPingAndAuthErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer valid-key" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(protocol.ErrorEnvelope{Code: "UNAUTHORIZED", Message: "bad token"})
			return
		}
		_ = json.NewEncoder(w).Encode(protocol.PingResponse{OK: true, Version: "0.1.0", Service: identity.ServerBinName})
	}))
	defer srv.Close()

	okClient := New(srv.URL, "valid-key")
	resp, err := okClient.Ping(context.Background())
	if err != nil || !resp.OK {
		t.Fatalf("expected Ping OK, got %+v err=%v", resp, err)
	}

	badClient := New(srv.URL, "wrong-key")
	if _, err := badClient.Ping(context.Background()); exitcode.FromError(err).ExitCode != exitcode.AuthFailed {
		t.Fatalf("expected AuthFailed exit 8, got %v", err)
	}
}

func TestClientUnreachableReturnsGuidanceWithoutSpawning(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadAddr := ln.Addr().String()
	_ = ln.Close()

	c := New("http://"+deadAddr, "any-key")
	_, err = c.Ping(context.Background())
	appErr := exitcode.FromError(err)
	if appErr.ExitCode != exitcode.ServerUnreachable || appErr.Code != "SERVER_UNREACHABLE" {
		t.Fatalf("expected SERVER_UNREACHABLE exit 7, got %+v", appErr)
	}
	if !strings.Contains(appErr.Message, identity.ServerBinName) {
		t.Fatalf("unreachable error must include explicit startup guidance for %s, got: %s", identity.ServerBinName, appErr.Message)
	}
}
