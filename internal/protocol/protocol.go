package protocol

// Shared wire-level DTOs between the persistent daemon server and thin CLI.
// Contains zero server runtime logic so the thin CLI stays strictly decoupled from internal/server.

// HealthResponse is returned by the public read-only /health endpoint (never leaks auth keys).
type HealthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
	Ready   bool   `json:"ready"`
}

// PingResponse is returned by the Bearer-authenticated /api/v1/ping endpoint.
type PingResponse struct {
	OK      bool   `json:"ok"`
	Version string `json:"version"`
	Service string `json:"service"`
}

// InfoResponse is returned by the Bearer-authenticated /api/v1/info endpoint.
type InfoResponse struct {
	Service string `json:"service"`
	Version string `json:"version"`
	Note    string `json:"note"`
	Rev     int64  `json:"rev"`
}

// UpdateNoteRequest updates the sample server note with optimistic locking and optional dry-run.
type UpdateNoteRequest struct {
	Note        string `json:"note"`
	ExpectedRev *int64 `json:"expectedRev,omitempty"`
	DryRun      bool   `json:"dryRun,omitempty"`
}

// UpdateNoteResponse returns the resulting note state (or preview when DryRun is true).
type UpdateNoteResponse struct {
	Note   string `json:"note"`
	Rev    int64  `json:"rev"`
	DryRun bool   `json:"dryRun"`
}

// AdminStatusResponse is served exclusively on the isolated admin channel (/admin/v1/status).
// Never exposes plaintext auth keys.
type AdminStatusResponse struct {
	Channel        string `json:"channel"`
	Service        string `json:"service"`
	Version        string `json:"version"`
	ExternalListen string `json:"externalListen"`
	AuthConfigured bool   `json:"authConfigured"`
}

// ErrorEnvelope is the uniform JSON error payload returned by all server HTTP endpoints.
type ErrorEnvelope struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
