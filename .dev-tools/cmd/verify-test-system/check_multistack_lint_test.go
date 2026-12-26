package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeMiniFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPureGoRepoSkipsMultiStackLintChecks(t *testing.T) {
	root := seedValidMiniRepo(t)
	if findings := auditRepo(root); len(findings) != 0 {
		t.Fatalf("pure Go repo without Cargo.toml/tsconfig.json/pyproject.toml must have 0 findings, got: %+v", findings)
	}
}

func TestRustLintConfigChecks(t *testing.T) {
	validCrateCargo := `[package]
name = "sample-app"
version = "0.1.0"
edition = "2021"

[lints.clippy]
cognitive_complexity = "deny"
dbg_macro = "deny"
disallowed_methods = "deny"
todo = "deny"
unimplemented = "deny"
`
	validWorkspaceCargo := `[workspace]
members = ["src-tauri"]
resolver = "2"

[workspace.lints.clippy]
pedantic = { level = "warn", priority = -1 }
dbg_macro = "deny"
todo = "deny"
unimplemented = "deny"
`
	validMemberCargo := `[package]
name = "sample-tauri"
version = "0.1.0"
edition = "2021"

[lints]
workspace = true
`

	t.Run("valid root Cargo.toml with house baseline passes", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		writeMiniFile(t, root, "Cargo.toml", validCrateCargo)
		if findings := auditRepo(root); len(findings) != 0 {
			t.Fatalf("expected 0 findings for valid root Cargo.toml, got: %+v", findings)
		}
	})

	t.Run("valid src-tauri/Cargo.toml passes", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		writeMiniFile(t, root, "src-tauri/Cargo.toml", validCrateCargo)
		if findings := auditRepo(root); len(findings) != 0 {
			t.Fatalf("expected 0 findings for valid src-tauri/Cargo.toml, got: %+v", findings)
		}
	})

	t.Run("valid workspace Cargo.toml inherited by src-tauri passes", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		writeMiniFile(t, root, "Cargo.toml", validWorkspaceCargo)
		writeMiniFile(t, root, "src-tauri/Cargo.toml", validMemberCargo)
		if findings := auditRepo(root); len(findings) != 0 {
			t.Fatalf("expected 0 findings for valid workspace lints, got: %+v", findings)
		}
	})

	t.Run("valid inline table and forbid levels pass", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		writeMiniFile(t, root, "Cargo.toml", `[package]
name = "sample"
version = "0.1.0"

[lints.clippy]
complexity = { level = "deny", priority = -1 }
dbg_macro = "forbid"
todo = { level = "deny" }
unimplemented = "forbid"
`)
		if findings := auditRepo(root); len(findings) != 0 {
			t.Fatalf("expected 0 findings for inline table clippy lints, got: %+v", findings)
		}
	})

	negCases := []struct {
		name  string
		setup func(t *testing.T, root string)
	}{
		{
			name: "missing lints.clippy section in root Cargo.toml",
			setup: func(t *testing.T, root string) {
				writeMiniFile(t, root, "Cargo.toml", "[package]\nname = \"a\"\nversion = \"0.1.0\"\n")
			},
		},
		{
			name: "missing lints.clippy in src-tauri/Cargo.toml",
			setup: func(t *testing.T, root string) {
				writeMiniFile(t, root, "src-tauri/Cargo.toml", "[package]\nname = \"a\"\nversion = \"0.1.0\"\n")
			},
		},
		{
			name: "globally allows warnings in lints.rust",
			setup: func(t *testing.T, root string) {
				writeMiniFile(t, root, "Cargo.toml", validCrateCargo+"\n[lints.rust]\nwarnings = \"allow\"\n")
			},
		},
		{
			name: "globally allows all in lints.clippy",
			setup: func(t *testing.T, root string) {
				writeMiniFile(t, root, "Cargo.toml", validCrateCargo+"all = \"allow\"\n")
			},
		},
		{
			name: "missing dbg_macro rule",
			setup: func(t *testing.T, root string) {
				writeMiniFile(t, root, "Cargo.toml", `[package]
name = "a"
version = "0.1.0"

[lints.clippy]
cognitive_complexity = "deny"
todo = "deny"
unimplemented = "deny"
`)
			},
		},
		{
			name: "todo explicitly allowed instead of denied",
			setup: func(t *testing.T, root string) {
				writeMiniFile(t, root, "Cargo.toml", `[package]
name = "a"
version = "0.1.0"

[lints.clippy]
cognitive_complexity = "deny"
dbg_macro = "deny"
todo = "allow"
unimplemented = "deny"
`)
			},
		},
		{
			name: "unimplemented only warn instead of deny",
			setup: func(t *testing.T, root string) {
				writeMiniFile(t, root, "Cargo.toml", `[package]
name = "a"
version = "0.1.0"

[lints.clippy]
cognitive_complexity = "deny"
dbg_macro = "deny"
todo = "deny"
unimplemented = "warn"
`)
			},
		},
		{
			name: "missing complexity or pedantic lint",
			setup: func(t *testing.T, root string) {
				writeMiniFile(t, root, "Cargo.toml", `[package]
name = "a"
version = "0.1.0"

[lints.clippy]
dbg_macro = "deny"
todo = "deny"
unimplemented = "deny"
`)
			},
		},
		{
			name: "member declares lints.workspace=true but workspace lacks workspace.lints.clippy",
			setup: func(t *testing.T, root string) {
				writeMiniFile(t, root, "Cargo.toml", "[workspace]\nmembers = [\"src-tauri\"]\n")
				writeMiniFile(t, root, "src-tauri/Cargo.toml", validMemberCargo)
			},
		},
	}

	for _, tc := range negCases {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			root := seedValidMiniRepo(t)
			tc.setup(t, root)
			assertHitsRule(t, root, "LINT-09")
		})
	}
}

func TestTypeScriptLintConfigChecks(t *testing.T) {
	validTSConfig := `{
  // JSONC comment with URL https://example.com
  "compilerOptions": {
    "target": "ES2020",
    "strict": true, /* inline block comment */
  },
  "include": ["src/**/*"],
}
`
	validHouseESLint := `import js from '@eslint/js'
import tseslint from 'typescript-eslint'

export default tseslint.config(
  js.configs.recommended,
  ...tseslint.configs.recommended,
  {
    rules: {
      '@typescript-eslint/no-floating-promises': 'error',
      'no-empty': ['error', { allowEmptyCatch: false }],
    },
  },
)
`
	validPresetESLint := `import js from '@eslint/js'
import tseslint from 'typescript-eslint'

// Comment mentioning 'no-empty': 'off' must not false-positive
export default tseslint.config(
  js.configs.recommended,
  ...tseslint.configs.recommendedTypeChecked,
)
`

	t.Run("valid JSONC tsconfig without eslint passes", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		writeMiniFile(t, root, "tsconfig.json", validTSConfig)
		if findings := auditRepo(root); len(findings) != 0 {
			t.Fatalf("expected 0 findings for valid JSONC tsconfig.json, got: %+v", findings)
		}
	})

	t.Run("valid tsconfig with house eslint.config.mjs passes", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		writeMiniFile(t, root, "tsconfig.json", validTSConfig)
		writeMiniFile(t, root, "eslint.config.mjs", validHouseESLint)
		if findings := auditRepo(root); len(findings) != 0 {
			t.Fatalf("expected 0 findings for house eslint.config.mjs, got: %+v", findings)
		}
	})

	t.Run("valid tsconfig with type-checked preset eslint passes", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		writeMiniFile(t, root, "tsconfig.json", validTSConfig)
		writeMiniFile(t, root, "eslint.config.mjs", validPresetESLint)
		if findings := auditRepo(root); len(findings) != 0 {
			t.Fatalf("expected 0 findings for preset eslint.config.mjs, got: %+v", findings)
		}
	})

	t.Run("valid tsconfig inheriting strict via local extends passes", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		writeMiniFile(t, root, "tsconfig.base.json", `{"compilerOptions":{"strict":true}}`)
		writeMiniFile(t, root, "tsconfig.json", `{"extends":"./tsconfig.base.json","include":["src"]}`)
		if findings := auditRepo(root); len(findings) != 0 {
			t.Fatalf("expected 0 findings for tsconfig extending strict base, got: %+v", findings)
		}
	})

	negCases := []struct {
		name  string
		setup func(t *testing.T, root string)
	}{
		{
			name: "tsconfig missing strict",
			setup: func(t *testing.T, root string) {
				writeMiniFile(t, root, "tsconfig.json", `{"compilerOptions":{"target":"ES2020"}}`)
			},
		},
		{
			name: "tsconfig strict false",
			setup: func(t *testing.T, root string) {
				writeMiniFile(t, root, "tsconfig.json", `{"compilerOptions":{"strict":false}}`)
			},
		},
		{
			name: "tsconfig invalid JSON",
			setup: func(t *testing.T, root string) {
				writeMiniFile(t, root, "tsconfig.json", `{"compilerOptions": { bad`)
			},
		},
		{
			name: "tsconfig explicitly overrides strict false over strict base",
			setup: func(t *testing.T, root string) {
				writeMiniFile(t, root, "tsconfig.base.json", `{"compilerOptions":{"strict":true}}`)
				writeMiniFile(t, root, "tsconfig.json", `{"extends":"./tsconfig.base.json","compilerOptions":{"strict":false}}`)
			},
		},
		{
			name: "eslint disables no-empty with off",
			setup: func(t *testing.T, root string) {
				writeMiniFile(t, root, "tsconfig.json", validTSConfig)
				writeMiniFile(t, root, "eslint.config.mjs", validPresetESLint+"\n// override\nexport const extra = { rules: { 'no-empty': 'off' } }\n")
			},
		},
		{
			name: "eslint disables no-floating-promises with off",
			setup: func(t *testing.T, root string) {
				writeMiniFile(t, root, "tsconfig.json", validTSConfig)
				writeMiniFile(t, root, "eslint.config.mjs", `export default [{ rules: { 'no-empty': 'error', '@typescript-eslint/no-floating-promises': 'off' } }]`)
			},
		},
		{
			name: "eslint disables no-floating-promises with numeric 0",
			setup: func(t *testing.T, root string) {
				writeMiniFile(t, root, "tsconfig.json", validTSConfig)
				writeMiniFile(t, root, ".eslintrc.json", `{"extends":["eslint:recommended","plugin:@typescript-eslint/recommended-type-checked"],"rules":{"@typescript-eslint/no-floating-promises":0}}`)
			},
		},
		{
			name: "eslint allows empty catch blocks",
			setup: func(t *testing.T, root string) {
				writeMiniFile(t, root, "tsconfig.json", validTSConfig)
				writeMiniFile(t, root, "eslint.config.mjs", `export default [{ rules: { 'no-empty': ['error', { allowEmptyCatch: true }], '@typescript-eslint/no-floating-promises': 'error' } }]`)
			},
		},
		{
			name: "eslint missing floating-promises protection",
			setup: func(t *testing.T, root string) {
				writeMiniFile(t, root, "tsconfig.json", validTSConfig)
				writeMiniFile(t, root, "eslint.config.mjs", `import js from '@eslint/js'
import tseslint from 'typescript-eslint'
export default tseslint.config(js.configs.recommended, ...tseslint.configs.recommended)
`)
			},
		},
		{
			name: "eslint missing empty-block protection",
			setup: func(t *testing.T, root string) {
				writeMiniFile(t, root, "tsconfig.json", validTSConfig)
				writeMiniFile(t, root, "eslint.config.mjs", `export default [{ rules: { '@typescript-eslint/no-floating-promises': 'error' } }]`)
			},
		},
		{
			name: "eslint rules only exist inside comments",
			setup: func(t *testing.T, root string) {
				writeMiniFile(t, root, "tsconfig.json", validTSConfig)
				writeMiniFile(t, root, "eslint.config.mjs", `export default [{
  rules: {
    // 'no-empty': 'error',
    /* '@typescript-eslint/no-floating-promises': 'error', */
  }
}]`)
			},
		},
	}

	for _, tc := range negCases {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			root := seedValidMiniRepo(t)
			tc.setup(t, root)
			assertHitsRule(t, root, "LINT-10")
		})
	}
}

func TestPythonLintConfigChecks(t *testing.T) {
	t.Run("valid pyproject with tool.ruff.lint passes", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		writeMiniFile(t, root, "pyproject.toml", `[project]
name = "sample-py"
version = "0.1.0"

[tool.ruff]
line-length = 100

[tool.ruff.lint]
select = ["E", "F", "B", "I"]
ignore = ["E501"]
`)
		if findings := auditRepo(root); len(findings) != 0 {
			t.Fatalf("expected 0 findings for valid pyproject.toml, got: %+v", findings)
		}
	})

	t.Run("valid pyproject with minimal tool.ruff passes", func(t *testing.T) {
		root := seedValidMiniRepo(t)
		writeMiniFile(t, root, "pyproject.toml", `[project]
name = "sample-py"
version = "0.1.0"

[tool.ruff]
target-version = "py312"
`)
		if findings := auditRepo(root); len(findings) != 0 {
			t.Fatalf("expected 0 findings for minimal [tool.ruff], got: %+v", findings)
		}
	})

	negCases := []struct {
		name    string
		content string
	}{
		{
			name:    "missing tool.ruff section",
			content: "[project]\nname = \"sample\"\nversion = \"0.1.0\"\n",
		},
		{
			name: "tool.ruff.lint ignore ALL",
			content: `[tool.ruff.lint]
ignore = ["ALL"]
`,
		},
		{
			name: "tool.ruff.lint multiline ignore ALL with other codes",
			content: `[tool.ruff.lint]
ignore = [
  "E501",
  "ALL",
]
`,
		},
		{
			name: "tool.ruff legacy ignore ALL",
			content: `[tool.ruff]
ignore = ["ALL"]
`,
		},
		{
			name: "tool.ruff.lint extend-ignore ALL",
			content: `[tool.ruff.lint]
extend-ignore = ["ALL"]
`,
		},
		{
			name: "tool.ruff.lint select empty",
			content: `[tool.ruff.lint]
select = []
`,
		},
		{
			name: "tool.ruff dotted lint.select empty",
			content: `[tool.ruff]
lint.select = []
`,
		},
	}

	for _, tc := range negCases {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			root := seedValidMiniRepo(t)
			writeMiniFile(t, root, "pyproject.toml", tc.content)
			assertHitsRule(t, root, "LINT-11")
		})
	}
}
