package tests

import (
	"strings"
	"testing"

	"eucli-cli-server-base/internal/server"
)

func BenchmarkVerifyBearerHeader(b *testing.B) {
	// Synthesize benchmark token at runtime (never hardcode high-entropy key literals in source).
	key := strings.Repeat("0123456789abcdef", 4)
	hdr := "Bearer " + key
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !server.VerifyBearerHeader(key, hdr) {
			b.Fatal("expected match")
		}
	}
}
