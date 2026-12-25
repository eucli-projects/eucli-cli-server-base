package tests

import (
	"fmt"
	"math/rand"
	"testing"
	"unicode/utf8"

	"eucli-cli-server-base/internal/clientcfg"
	"eucli-cli-server-base/internal/datadir"
	"eucli-cli-server-base/internal/identity"
	"eucli-cli-server-base/internal/server"
)

func TestPropertyServerTargetsRoundTripAndNoDefaultLeak(t *testing.T) {
	rng := rand.New(rand.NewSource(20261225))
	res, err := datadir.Resolve(datadir.CLISpec(), true, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st := clientcfg.NewStore(res)

	for i := 0; i < 40; i++ {
		name := fmt.Sprintf("srv-%d-%d", i, rng.Intn(1000))
		port := 10000 + rng.Intn(50000)
		url := fmt.Sprintf("http://127.0.0.1:%d", port)
		key := fmt.Sprintf("k-%08x-%08x", rng.Uint32(), rng.Uint32())

		saved, err := st.UpsertServer(name, url, key, nil, false)
		if err != nil {
			t.Fatalf("iter %d UpsertServer failed: %v", i, err)
		}
		// Multi-server mode invariant: omitting --server ALWAYS fails even as server count grows.
		if _, err := saved.ResolveTarget(identity.ModeMultiServer, clientcfg.TargetInput{}); err == nil {
			t.Fatalf("iter %d: multi-server mode must never pick a default server", i)
		}
		got, err := saved.ResolveTarget(identity.ModeMultiServer, clientcfg.TargetInput{ServerSet: true, ServerName: name})
		if err != nil || got.URL != url || got.Key != key {
			t.Fatalf("iter %d round-trip mismatch: got=%+v want=(%s,%s) err=%v", i, got, url, key, err)
		}
	}
}

func FuzzBearerAuthComparison(f *testing.F) {
	f.Add("secret-token-1234", "Bearer secret-token-1234")
	f.Add("secret-token-1234", "Bearer wrong")
	f.Add("secret-token-1234", "")
	f.Add("secret-token-1234", "Basic abc")
	f.Fuzz(func(t *testing.T, expectedKey, header string) {
		if !utf8.ValidString(expectedKey) || !utf8.ValidString(header) {
			return
		}
		got := server.VerifyBearerHeader(expectedKey, header)
		want := expectedKey != "" && header == "Bearer "+expectedKey
		if got != want {
			t.Fatalf("VerifyBearerHeader(%q, %q) = %v, want %v", expectedKey, header, got, want)
		}
	})
}
