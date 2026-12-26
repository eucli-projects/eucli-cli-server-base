package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAP01HardcodedTimeoutGoNegativeAndPositive(t *testing.T) {
	write := func(t *testing.T, root, rel, content string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("rejects hardcoded http.Client Timeout literal", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, "pkg/pub/client.go", `package pub

import (
	"net/http"
	"time"
)

func NewClient() *http.Client {
	return &http.Client{Timeout: 5 * time.Second}
}
`)
		assertHitsRule(t, root, "AP-01")
	})

	t.Run("rejects hardcoded context.WithTimeout literal in host code", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, "pkg/pub/fetch.go", `package pub

import (
	"context"
	"time"
)

func Fetch(ctx context.Context) context.CancelFunc {
	_, cancel := context.WithTimeout(ctx, 3000*time.Millisecond)
	return cancel
}
`)
		assertHitsRule(t, root, "AP-01")
	})

	t.Run("rejects bare unit literal context.WithTimeout", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, "pkg/pub/bare.go", `package pub

import (
	"context"
	"time"
)

func Fetch(ctx context.Context) context.CancelFunc {
	_, cancel := context.WithTimeout(ctx, time.Second)
	return cancel
}
`)
		assertHitsRule(t, root, "AP-01")
	})

	t.Run("rejects Duration conversion binary unary raw integer expressions and aliased imports", func(t *testing.T) {
		badSnippets := map[string]string{
			"duration-cast-mul": `package pub
import ("net/http"; "time")
func F() *http.Client { return &http.Client{Timeout: time.Duration(5) * time.Second} }
`,
			"unary-plus": `package pub
import ("context"; "time")
func F(ctx context.Context) context.CancelFunc { _, c := context.WithTimeout(ctx, +5*time.Second); return c }
`,
			"unary-minus-unit": `package pub
import ("context"; "time")
func F(ctx context.Context) context.CancelFunc { _, c := context.WithTimeout(ctx, -time.Second); return c }
`,
			"duration-cast-neg": `package pub
import ("net/http"; "time")
func F() *http.Client { return &http.Client{Timeout: time.Duration(-1)} }
`,
			"duration-cast-expr": `package pub
import ("net/http"; "time")
func F() *http.Client { return &http.Client{Timeout: time.Duration(5 * 1000)} }
`,
			"raw-ns-product": `package pub
import "net/http"
func F() *http.Client { return &http.Client{Timeout: 5 * 1000 * 1000 * 1000} }
`,
			"aliased-with-timeout-cause": `package pub
import (
	ctxpkg "context"
	"errors"
	httppkg "net/http"
	t "time"
)
func F(ctx ctxpkg.Context) (*httppkg.Client, ctxpkg.CancelFunc) {
	_, c := ctxpkg.WithTimeoutCause(ctx, 3*t.Second, errors.New("boom"))
	return &httppkg.Client{Timeout: 2 * t.Second}, c
}
`,
		}
		for name, src := range badSnippets {
			t.Run(name, func(t *testing.T) {
				root := seedValidMiniRepo(t)
				write(t, root, "pkg/pub/case.go", src)
				assertHitsRule(t, root, "AP-01")
			})
		}
	})

	t.Run("allows named constant configurable field dynamic Duration cast and all explicit zero forms", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, "pkg/pub/good.go", `package pub

import (
	"context"
	"net/http"
	"time"
)

const defaultRequestBudget = 30 * time.Second

type Config struct {
	Timeout time.Duration
	Sec     int
}

func NewClients(cfg Config) []*http.Client {
	return []*http.Client{
		{Timeout: defaultRequestBudget},
		{Timeout: cfg.Timeout},
		{Timeout: time.Duration(cfg.Sec) * time.Second},
		{Timeout: 0},
		{Timeout: 0 * time.Second},
		{Timeout: time.Second * 0},
		{Timeout: time.Duration(0)},
	}
}

func WithBudget(ctx context.Context, budget time.Duration) context.CancelFunc {
	_, cancel := context.WithTimeout(ctx, budget)
	return cancel
}
`)
		// Also verify test files are exempt from AP-01.
		write(t, root, "pkg/pub/good_test.go", `package pub

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestSomething(t *testing.T) {
	_ = &http.Client{Timeout: 5 * time.Second}
	_, c := context.WithTimeout(context.Background(), 2*time.Second)
	c()
}
`)
		if findings := auditRepo(root); len(findings) > 0 {
			t.Fatalf("expected 0 findings for valid budget/constant/test usage, got: %+v", findings)
		}
	})
}

func TestAP01HardcodedAbortSignalTimeoutTypeScript(t *testing.T) {
	write := func(t *testing.T, root, rel, content string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("rejects raw numeric literal in AbortSignal.timeout", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, "tsconfig.json", `{"compilerOptions":{"strict":true}}`)
		write(t, root, "src/http.ts", "export function load(url: string) {\n  return fetch(url, { signal: AbortSignal.timeout(5000) });\n}\n")
		assertHitsRule(t, root, "AP-01")
	})

	t.Run("allows configurable variable or named constant and ignores strings templates block comments", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, "tsconfig.json", `{"compilerOptions":{"strict":true}}`)
		write(t, root, "src/http.ts", `const DEFAULT_BUDGET_MS = 30000;
// Example not executed: AbortSignal.timeout(5000)
/* Block comment example:
   AbortSignal.timeout(5000)
*/
export const docSingle = 'Avoid hardcoding AbortSignal.timeout(5000) in wrappers';
export const docDouble = "Avoid hardcoding AbortSignal.timeout(3000) in wrappers";
export const docTemplate = `+"`"+`multi-line template
  AbortSignal.timeout(2000)
`+"`"+`;
export function load(url: string, timeoutMs: number = DEFAULT_BUDGET_MS) {
  return fetch(url, { signal: AbortSignal.timeout(timeoutMs) });
}
`)
		write(t, root, "src/http.test.ts", `export function runTest(url: string) {
  return fetch(url, { signal: AbortSignal.timeout(2000) });
}
`)
		if findings := auditRepo(root); len(findings) > 0 {
			t.Fatalf("expected 0 findings for configurable/string/comment AbortSignal.timeout, got: %+v", findings)
		}
	})

	t.Run("regex with apostrophe does not mask real AbortSignal.timeout literal", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, "tsconfig.json", `{"compilerOptions":{"strict":true}}`)
		write(t, root, "src/regex.ts", `export const re = /don't/;
export function load(url: string) {
  return fetch(url, { signal: AbortSignal.timeout(5000) });
}
`)
		assertHitsRule(t, root, "AP-01")
	})

	t.Run("same-line regex with apostrophe does not mask real AbortSignal.timeout literal", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, "tsconfig.json", `{"compilerOptions":{"strict":true}}`)
		write(t, root, "src/regex_inline.ts", `export function load(url: string) { const re = /don't/; return fetch(url, { signal: AbortSignal.timeout(5000) }); }
`)
		assertHitsRule(t, root, "AP-01")
	})

	t.Run("TSX closing tag does not mask same-line AbortSignal.timeout literal", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, "tsconfig.json", `{"compilerOptions":{"strict":true}}`)
		write(t, root, "src/view.tsx", `export function run(u: string) { const a = <span>hi</span>; return fetch(u, { signal: AbortSignal.timeout(5000) }); }
`)
		assertHitsRule(t, root, "AP-01")
	})

	t.Run("TSX inline JSX component with multiple closing tags does not mask AbortSignal.timeout literal", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, "tsconfig.json", `{"compilerOptions":{"strict":true}}`)
		write(t, root, "src/button.tsx", `export const C = (u: string) => <div><span>hi</span><button onClick={() => fetch(u, { signal: AbortSignal.timeout(5000) })}>go</button></div>;
`)
		assertHitsRule(t, root, "AP-01")
	})
}

func TestCI01ConcurrencyGroupEventDistinction(t *testing.T) {
	write := func(t *testing.T, root, rel, content string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("rejects shared push+PR concurrency group without event_name in ci.yml", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, ".github/workflows/ci.yml", `name: CI
on:
  push:
    paths-ignore:
      - '**/*.md'
  pull_request:
    paths-ignore:
      - '**/*.md'
concurrency:
  group: ${{ github.workflow }}-${{ github.head_ref || github.ref_name }}
  cancel-in-progress: true
jobs:
  t:
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
`)
		assertHitsRule(t, root, "CI-01")
	})

	t.Run("rejects shared push+PR concurrency group without event_name in doc-check.yml", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, ".github/workflows/doc-check.yml", `name: Doc Check
on:
  push:
    branches: [main]
  pull_request:
    branches: [main]
concurrency:
  group: ${{ github.workflow }}-${{ github.ref_name }}
  cancel-in-progress: true
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`)
		assertHitsRule(t, root, "CI-01")
	})

	t.Run("passes when group distinguishes github.event_name", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, ".github/workflows/ci.yml", `name: CI
on:
  push:
    branches:
      - main
    paths-ignore:
      - '**/*.md'
  pull_request:
    branches:
      - main
    paths-ignore:
      - '**/*.md'
concurrency:
  group: ${{ github.workflow }}-${{ github.event_name }}-${{ github.head_ref || github.ref_name }}
  cancel-in-progress: true
jobs:
  t:
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
`)
		write(t, root, ".github/workflows/doc-check.yml", `name: Doc Check
on:
  push:
    branches: [main]
  pull_request:
    branches: [main]
concurrency:
  group: ${{ github.workflow }}-${{ github.event_name }}-${{ github.head_ref || github.ref_name }}
  cancel-in-progress: true
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`)
		if findings := auditRepo(root); len(findings) > 0 {
			t.Fatalf("expected 0 findings with github.event_name in concurrency.group, got: %+v", findings)
		}
	})

	t.Run("passes when cancel-in-progress is false", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		write(t, root, ".github/workflows/doc-check.yml", `name: Doc Check
on:
  push:
    branches: [main]
  pull_request:
    branches: [main]
concurrency:
  group: ${{ github.workflow }}-${{ github.ref_name }}
  cancel-in-progress: false
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`)
		if findings := auditRepo(root); len(findings) > 0 {
			t.Fatalf("expected 0 findings when cancel-in-progress is false, got: %+v", findings)
		}
	})

	t.Run("catches CI-01 across all valid YAML on trigger forms and inline comment tricks", func(t *testing.T) {
		badWorkflows := map[string]string{
			"flow-array-on": `name: Doc
on: [push, pull_request]
concurrency:
  group: ${{ github.workflow }}-${{ github.ref_name }}
  cancel-in-progress: true
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`,
			"block-sequence-on": `name: Doc
on:
  - push
  - pull_request
concurrency:
  group: ${{ github.workflow }}-${{ github.ref_name }}
  cancel-in-progress: true
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`,
			"zero-indent-block-sequence-on": `name: Doc
on:
- push
- pull_request
concurrency:
  group: ${{ github.workflow }}-${{ github.ref_name }}
  cancel-in-progress: true
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`,
			"inline-map-events": `name: Doc
on:
  push: {}
  pull_request: { branches: [main] }
concurrency:
  group: ${{ github.workflow }}-${{ github.ref_name }}
  cancel-in-progress: true
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`,
			"quoted-on-key": `name: Doc
'on':
  push:
  pull_request:
concurrency:
  group: "${{ github.workflow }}-${{ github.ref_name }}"
  cancel-in-progress: "true"
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`,
			"inline-comment-event-name-trick": `name: Doc
on:
  push:
  pull_request:
concurrency:
  group: ${{ github.workflow }}-${{ github.ref_name }} # github.event_name
  cancel-in-progress: true
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`,
		}
		for name, wf := range badWorkflows {
			t.Run(name, func(t *testing.T) {
				root := seedValidMiniRepo(t)
				write(t, root, ".github/workflows/doc-check.yml", wf)
				assertHitsRule(t, root, "CI-01")
			})
		}
	})

	t.Run("passes with missing concurrency single-event trigger or quoted group with event_name", func(t *testing.T) {
		goodWorkflows := map[string]string{
			"missing-concurrency": `name: Doc
on:
  push:
    branches: [main]
  pull_request:
    branches: [main]
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`,
			"single-event-push-only": `name: Doc
on:
  push:
    branches: [main]
concurrency:
  group: ${{ github.workflow }}-${{ github.ref_name }}
  cancel-in-progress: true
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`,
			"quoted-group-with-event-name": `name: Doc
"on":
  push:
    branches:
      - main
  pull_request:
    branches:
      - main
concurrency:
  group: "${{ github.workflow }}-${{ github.event_name }}-${{ github.head_ref || github.ref_name }}"
  cancel-in-progress: "true"
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`,
		}
		for name, wf := range goodWorkflows {
			t.Run(name, func(t *testing.T) {
				root := seedValidMiniRepo(t)
				write(t, root, ".github/workflows/doc-check.yml", wf)
				if findings := auditRepo(root); len(findings) > 0 {
					t.Fatalf("expected 0 findings for %s, got: %+v", name, findings)
				}
			})
		}
	})
}

func TestWorkflowDuplicateBranchTriggerRule(t *testing.T) {
	write := func(t *testing.T, root, rel, content string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	badWorkflows := map[string]string{
		"feature-globs-block-list": `name: Doc Check
on:
  push:
    branches:
      - main
      - 'feat/**'
      - 'fix/**'
  pull_request:
    branches:
      - main
concurrency:
  group: ${{ github.workflow }}-${{ github.event_name }}-${{ github.head_ref || github.ref_name }}
  cancel-in-progress: true
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`,
		"feature-globs-flow-array": `name: Doc Check
on:
  push:
    branches: [main, "chore/**"]
  pull_request:
    branches: [main]
concurrency:
  group: ${{ github.workflow }}-${{ github.event_name }}-${{ github.head_ref || github.ref_name }}
  cancel-in-progress: true
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`,
		"unfiltered-push-with-pr": `name: Doc Check
on:
  push:
  pull_request:
    branches: [main]
concurrency:
  group: ${{ github.workflow }}-${{ github.event_name }}-${{ github.head_ref || github.ref_name }}
  cancel-in-progress: true
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`,
		"flow-on-array-push-and-pr": `name: Doc Check
on: [push, pull_request]
concurrency:
  group: ${{ github.workflow }}-${{ github.event_name }}-${{ github.head_ref || github.ref_name }}
  cancel-in-progress: true
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`,
		"push-inline-empty-map-with-pr": `name: Doc Check
on:
  push: {}
  pull_request:
    branches: [main]
concurrency:
  group: ${{ github.workflow }}-${{ github.event_name }}-${{ github.head_ref || github.ref_name }}
  cancel-in-progress: true
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`,
		"push-only-paths-ignore-no-branches": `name: CI
on:
  push:
    paths-ignore:
      - '**/*.md'
  pull_request:
    branches:
      - main
    paths-ignore:
      - '**/*.md'
concurrency:
  group: ${{ github.workflow }}-${{ github.event_name }}-${{ github.head_ref || github.ref_name }}
  cancel-in-progress: true
jobs:
  t:
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
`,
	}

	for name, wf := range badWorkflows {
		t.Run("rejects/"+name, func(t *testing.T) {
			root := seedValidMiniRepo(t)
			target := ".github/workflows/doc-check.yml"
			if name == "push-only-paths-ignore-no-branches" {
				target = ".github/workflows/ci.yml"
			}
			write(t, root, target, wf)
			assertHitsRule(t, root, "CI-02")
		})
	}

	goodWorkflows := map[string]string{
		"main-only-block-list": `name: Doc Check
on:
  workflow_dispatch:
  push:
    branches:
      - main
  pull_request:
    branches:
      - main
concurrency:
  group: ${{ github.workflow }}-${{ github.event_name }}-${{ github.head_ref || github.ref_name }}
  cancel-in-progress: true
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`,
		"master-and-main-flow-array": `name: Doc Check
on:
  push:
    branches: [master, main]
  pull_request:
    branches: [master, main]
concurrency:
  group: ${{ github.workflow }}-${{ github.event_name }}-${{ github.head_ref || github.ref_name }}
  cancel-in-progress: true
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`,
		"push-tags-only-with-pr": `name: Doc Check
on:
  push:
    tags:
      - 'v*'
  pull_request:
    branches:
      - main
concurrency:
  group: ${{ github.workflow }}-${{ github.event_name }}-${{ github.head_ref || github.ref_name }}
  cancel-in-progress: true
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`,
		"pr-only-no-push": `name: Doc Check
on:
  pull_request:
    branches:
      - main
concurrency:
  group: ${{ github.workflow }}-${{ github.event_name }}-${{ github.head_ref || github.ref_name }}
  cancel-in-progress: true
jobs:
  doc:
    uses: org/repo/.github/workflows/reusable-doc-check.yml@main
`,
	}

	for name, wf := range goodWorkflows {
		t.Run("passes/"+name, func(t *testing.T) {
			root := seedValidMiniRepo(t)
			write(t, root, ".github/workflows/doc-check.yml", wf)
			if findings := auditRepo(root); len(findings) > 0 {
				t.Fatalf("expected 0 findings for %s, got: %+v", name, findings)
			}
		})
	}
}
