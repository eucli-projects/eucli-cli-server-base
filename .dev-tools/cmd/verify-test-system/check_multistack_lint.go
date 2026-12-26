package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"eucli-cli-server-base-devtools/common/toolutil"
)

const maxTSConfigExtendsDepth = 5

var (
	requiredRustAntiSlopLints = []string{"dbg_macro", "todo", "unimplemented"}
	rustComplexityOrPedantic  = []string{"cognitive_complexity", "complexity", "pedantic"}
	eslintConfigCandidates    = []string{
		"eslint.config.mjs",
		"eslint.config.js",
		"eslint.config.cjs",
		"eslint.config.ts",
		"eslint.config.mts",
		"eslint.config.cts",
		".eslintrc.json",
		".eslintrc.js",
		".eslintrc.cjs",
		".eslintrc.yml",
		".eslintrc.yaml",
		".eslintrc",
	}
	eslintNoEmptyRuleRe         = buildESLintRuleRegex("no-empty")
	eslintFloatingPromiseRuleRe = buildESLintRuleRegex("@typescript-eslint/no-floating-promises")
	eslintAllowEmptyCatchTrueRe = regexp.MustCompile(`(?i)\ballowEmptyCatch\b\s*:\s*true\b`)
	eslintFloatingPresetRe      = regexp.MustCompile(`(?:recommendedTypeChecked|strictTypeChecked|recommended-type-checked|strict-type-checked)`)
	eslintEmptyPresetRe         = regexp.MustCompile(`(?:\bjs\.configs\.recommended\b|\beslint\.configs\.recommended\b|['"]eslint:recommended['"])`)
)

func buildESLintRuleRegex(ruleName string) *regexp.Regexp {
	quoted := regexp.QuoteMeta(ruleName)
	return regexp.MustCompile(`(?:['"]` + quoted + `['"]|\b` + quoted + `\b)\s*:\s*(\[[^\]]*\]|['"]?(?:off|warn|error|0|1|2)['"]?)`)
}

// checkMultiStackLintConfigs runs presence-driven lint config checks for Rust,
// TypeScript/JavaScript, and Python. Pure Go repos skip all checks cleanly.
func checkMultiStackLintConfigs(absRoot string) []toolutil.Finding {
	var findings []toolutil.Finding
	findings = append(findings, checkRustLintConfigs(absRoot)...)
	findings = append(findings, checkTypeScriptLintConfigs(absRoot)...)
	findings = append(findings, checkPythonLintConfigs(absRoot)...)
	return findings
}

func checkRustLintConfigs(absRoot string) []toolutil.Finding {
	rootCargo := filepath.Join(absRoot, "Cargo.toml")
	tauriCargo := filepath.Join(absRoot, "src-tauri", "Cargo.toml")
	hasRoot := pathFileExists(rootCargo)
	hasTauri := pathFileExists(tauriCargo)
	if !hasRoot && !hasTauri {
		return nil
	}

	var findings []toolutil.Finding
	var rootDoc *tomlDoc
	checkedWorkspaceLints := false

	if hasRoot {
		raw, err := os.ReadFile(rootCargo)
		if err != nil {
			return []toolutil.Finding{lint09Finding("Cargo.toml", 0, "无法读取 Cargo.toml: "+err.Error(), "检查文件权限并配置 [lints.clippy]")}
		}
		rootDoc = parseTOML(string(raw))
		f, checkedWS := validateRootCargoLints(rootDoc)
		findings = append(findings, f...)
		checkedWorkspaceLints = checkedWS
	}

	if hasTauri {
		raw, err := os.ReadFile(tauriCargo)
		if err != nil {
			findings = append(findings, lint09Finding("src-tauri/Cargo.toml", 0, "无法读取 src-tauri/Cargo.toml: "+err.Error(), "检查文件权限并配置 [lints.clippy]"))
			return findings
		}
		tauriDoc := parseTOML(string(raw))
		findings = append(findings, validateTauriCargoLints(tauriDoc, rootDoc, checkedWorkspaceLints)...)
	}
	return findings
}

func validateRootCargoLints(doc *tomlDoc) ([]toolutil.Finding, bool) {
	var findings []toolutil.Finding
	isWorkspace := doc.hasSection("workspace") || doc.hasSectionPrefix("workspace")
	isPackage := doc.hasSection("package")

	if isWorkspace {
		if doc.hasSection("workspace.lints.clippy") || !isPackage {
			findings = append(findings, validateClippyTable("Cargo.toml", doc, "workspace.lints")...)
			if !isPackage || usesWorkspaceLints(doc) {
				return findings, true
			}
			findings = append(findings, validateClippyTable("Cargo.toml", doc, "lints")...)
			return findings, true
		}
	}

	findings = append(findings, validateClippyTable("Cargo.toml", doc, "lints")...)
	return findings, false
}

func validateTauriCargoLints(tauriDoc, rootDoc *tomlDoc, checkedWorkspaceLints bool) []toolutil.Finding {
	if usesWorkspaceLints(tauriDoc) {
		if rootDoc == nil {
			return []toolutil.Finding{lint09Finding(
				"src-tauri/Cargo.toml", 0,
				"声明了 lints.workspace = true，但仓库根缺少 Cargo.toml 工作区定义",
				"在根 Cargo.toml 配置 [workspace.lints.clippy] 或在 src-tauri/Cargo.toml 直接声明 [lints.clippy]",
			)}
		}
		if !checkedWorkspaceLints {
			return validateClippyTable("Cargo.toml", rootDoc, "workspace.lints")
		}
		return nil
	}
	return validateClippyTable("src-tauri/Cargo.toml", tauriDoc, "lints")
}

func usesWorkspaceLints(doc *tomlDoc) bool {
	entry, ok := doc.get("lints", "workspace")
	if !ok {
		return false
	}
	val, valid := parseTOMLBool(entry.raw)
	return valid && val
}

func validateClippyTable(fileRel string, doc *tomlDoc, lintPrefix string) []toolutil.Finding {
	clippySec := lintPrefix + ".clippy"
	rustSec := lintPrefix + ".rust"
	var findings []toolutil.Finding

	if lvl, line, ok := tomlLintLevel(doc, rustSec, "warnings"); ok && lvl == "allow" {
		findings = append(findings, lint09Finding(
			fileRel, line,
			"禁止在 ["+rustSec+"] 中全局放行 warnings = \"allow\"",
			"移除 warnings = \"allow\"，保持 Rust 编译器告警门禁生效",
		))
	}
	if lvl, line, ok := tomlLintLevel(doc, clippySec, "warnings"); ok && lvl == "allow" {
		findings = append(findings, lint09Finding(
			fileRel, line,
			"禁止在 ["+clippySec+"] 中全局放行 warnings = \"allow\"",
			"移除 warnings = \"allow\"",
		))
	}
	if lvl, line, ok := tomlLintLevel(doc, clippySec, "all"); ok && lvl == "allow" {
		findings = append(findings, lint09Finding(
			fileRel, line,
			"禁止在 ["+clippySec+"] 中全局放行 all = \"allow\"",
			"移除 all = \"allow\"，保留 Clippy 核心与反敷衍规则门禁",
		))
	}

	if !doc.hasSection(clippySec) {
		findings = append(findings, lint09Finding(
			fileRel, 0,
			"Rust 清单缺少 ["+clippySec+"] Clippy 静态检查基线配置",
			"添加 ["+clippySec+"] 并配置 dbg_macro/todo/unimplemented = \"deny\" 及 cognitive_complexity/complexity/pedantic 基线",
		))
		return findings
	}

	var missingOrWeak []string
	for _, rule := range requiredRustAntiSlopLints {
		lvl, _, ok := tomlLintLevel(doc, clippySec, rule)
		if !ok || (lvl != "deny" && lvl != "forbid") {
			missingOrWeak = append(missingOrWeak, rule)
		}
	}
	if len(missingOrWeak) > 0 {
		findings = append(findings, lint09Finding(
			fileRel, 0,
			"["+clippySec+"] 未将关键反敷衍规则设为 deny/forbid: "+strings.Join(missingOrWeak, ", "),
			"在 ["+clippySec+"] 中为 dbg_macro、todo、unimplemented 设置 \"deny\" 或 \"forbid\"",
		))
	}

	hasComplexityOrPedantic := false
	for _, rule := range rustComplexityOrPedantic {
		if lvl, _, ok := tomlLintLevel(doc, clippySec, rule); ok && (lvl == "deny" || lvl == "forbid" || lvl == "warn") {
			hasComplexityOrPedantic = true
			break
		}
	}
	if !hasComplexityOrPedantic {
		findings = append(findings, lint09Finding(
			fileRel, 0,
			"["+clippySec+"] 缺少复杂度或严格性基线（须启用 cognitive_complexity、complexity 或 pedantic）",
			"在 ["+clippySec+"] 中启用 cognitive_complexity = \"deny\"、complexity 或 pedantic 规则",
		))
	}
	return findings
}

func tomlLintLevel(doc *tomlDoc, section, rule string) (string, int, bool) {
	if entry, ok := doc.get(section, rule); ok {
		if lvl, found := extractTOMLLintLevel(entry.raw); found {
			return lvl, entry.line, true
		}
	}
	subEntry, ok := doc.get(section+"."+rule, "level")
	if !ok {
		return "", 0, false
	}
	if s, isStr := parseTOMLString(subEntry.raw); isStr {
		return strings.ToLower(strings.TrimSpace(s)), subEntry.line, true
	}
	return "", 0, false
}

func extractTOMLLintLevel(raw string) (string, bool) {
	if s, isStr := parseTOMLString(raw); isStr {
		return strings.ToLower(strings.TrimSpace(s)), true
	}
	tbl, isTbl := parseTOMLInlineTable(raw)
	if !isTbl {
		return "", false
	}
	rawLvl, has := tbl["level"]
	if !has {
		return "", false
	}
	s, isStr := parseTOMLString(rawLvl)
	if !isStr {
		return "", false
	}
	return strings.ToLower(strings.TrimSpace(s)), true
}

func lint09Finding(file string, line int, msg, hint string) toolutil.Finding {
	return toolutil.Finding{
		RuleID:  "LINT-09",
		File:    file,
		Line:    line,
		Message: msg,
		FixHint: hint,
	}
}

type tsConfigDoc struct {
	Extends         string `json:"extends"`
	CompilerOptions *struct {
		Strict *bool `json:"strict"`
	} `json:"compilerOptions"`
}

func checkTypeScriptLintConfigs(absRoot string) []toolutil.Finding {
	tsconfigPath := filepath.Join(absRoot, "tsconfig.json")
	if !pathFileExists(tsconfigPath) {
		return nil
	}

	var findings []toolutil.Finding
	findings = append(findings, checkTSConfigStrict(absRoot, tsconfigPath, "tsconfig.json", 0, map[string]bool{})...)

	for _, name := range eslintConfigCandidates {
		cfgPath := filepath.Join(absRoot, name)
		if !pathFileExists(cfgPath) {
			continue
		}
		findings = append(findings, checkESLintConfigFile(cfgPath, name)...)
	}
	return findings
}

func checkTSConfigStrict(absRoot, absFile, relFile string, depth int, visited map[string]bool) []toolutil.Finding {
	if depth > maxTSConfigExtendsDepth || visited[absFile] {
		return []toolutil.Finding{lint10Finding(
			relFile, 0,
			"tsconfig.json 的 extends 继承链过深或存在循环引用，无法确认 strict: true",
			"在 tsconfig.json 的 compilerOptions 中直接声明 \"strict\": true",
		)}
	}
	visited[absFile] = true

	raw, err := os.ReadFile(absFile)
	if err != nil {
		return []toolutil.Finding{lint10Finding(relFile, 0, "无法读取 "+relFile+": "+err.Error(), "检查文件可读性")}
	}
	cleanJSON := stripJSONC(string(raw))
	var parsed tsConfigDoc
	if err := json.Unmarshal([]byte(cleanJSON), &parsed); err != nil {
		return []toolutil.Finding{lint10Finding(
			relFile, 0,
			relFile+" JSON/JSONC 解析失败: "+err.Error(),
			"修正语法错误并在 compilerOptions 中声明 \"strict\": true",
		)}
	}

	if parsed.CompilerOptions != nil && parsed.CompilerOptions.Strict != nil {
		if *parsed.CompilerOptions.Strict {
			return nil
		}
		return []toolutil.Finding{lint10Finding(
			relFile, 0,
			relFile+" 显式关闭了严格类型检查（compilerOptions.strict = false）",
			"将 compilerOptions.strict 设置为 true",
		)}
	}

	if nextAbs, ok := resolveLocalTSConfigExtends(absRoot, filepath.Dir(absFile), parsed.Extends); ok {
		return checkTSConfigStrict(absRoot, nextAbs, relFile, depth+1, visited)
	}

	return []toolutil.Finding{lint10Finding(
		relFile, 0,
		relFile+" 未启用 TypeScript 严格模式（缺少 compilerOptions.strict: true）",
		"在 tsconfig.json 的 compilerOptions 中添加 \"strict\": true",
	)}
}

func resolveLocalTSConfigExtends(absRoot, baseDir, extends string) (string, bool) {
	trimmed := strings.TrimSpace(extends)
	if !strings.HasPrefix(trimmed, "./") && !strings.HasPrefix(trimmed, "../") {
		return "", false
	}
	candidate := filepath.Clean(filepath.Join(baseDir, filepath.FromSlash(trimmed)))
	if !pathFileExists(candidate) && !strings.HasSuffix(strings.ToLower(candidate), ".json") {
		candidate += ".json"
	}
	if !pathFileExists(candidate) {
		return "", false
	}
	rel, err := filepath.Rel(absRoot, candidate)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", false
	}
	return candidate, true
}

func checkESLintConfigFile(absPath, relFile string) []toolutil.Finding {
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return []toolutil.Finding{lint10Finding(relFile, 0, "无法读取 "+relFile+": "+err.Error(), "检查文件可读性")}
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	var clean string
	lower := strings.ToLower(relFile)
	if strings.HasSuffix(lower, ".yml") || strings.HasSuffix(lower, ".yaml") {
		clean = stripYAMLCommentsPreserveNewlines(text)
	} else {
		clean = stripJSCommentsPreserveNewlines(text)
	}

	var findings []toolutil.Finding
	noEmptyEnabled, noEmptyDisabled, emptyCatchAllowed, noEmptyLine := inspectESLintRule(clean, eslintNoEmptyRuleRe)
	fpEnabled, fpDisabled, _, fpLine := inspectESLintRule(clean, eslintFloatingPromiseRuleRe)

	if noEmptyDisabled {
		findings = append(findings, lint10Finding(
			relFile, noEmptyLine,
			"ESLint 配置禁止关闭 no-empty 规则（不允许 'off' 或 0）",
			"启用 'no-empty': ['error', { allowEmptyCatch: false }] 防止静默吞错空块",
		))
	}
	if emptyCatchAllowed {
		findings = append(findings, lint10Finding(
			relFile, noEmptyLine,
			"ESLint 配置中 no-empty 不得开启 allowEmptyCatch: true",
			"将 allowEmptyCatch 设为 false，禁止静默空 catch 块",
		))
	}
	if !noEmptyDisabled && !noEmptyEnabled && !eslintEmptyPresetRe.MatchString(clean) {
		findings = append(findings, lint10Finding(
			relFile, 0,
			"ESLint 配置缺少空块保护（未启用 no-empty 或 @eslint/js recommended 预设）",
			"启用 js.configs.recommended 并配置 'no-empty': ['error', { allowEmptyCatch: false }]",
		))
	}

	if fpDisabled {
		findings = append(findings, lint10Finding(
			relFile, fpLine,
			"ESLint 配置禁止关闭 @typescript-eslint/no-floating-promises 规则",
			"启用 '@typescript-eslint/no-floating-promises': 'error' 防止未处理异步 Promise",
		))
	}
	if !fpDisabled && !fpEnabled && !eslintFloatingPresetRe.MatchString(clean) {
		findings = append(findings, lint10Finding(
			relFile, 0,
			"ESLint 配置缺少悬空 Promise 保护（未启用 @typescript-eslint/no-floating-promises 或 type-checked 预设）",
			"配置 '@typescript-eslint/no-floating-promises': 'error' 或启用 recommendedTypeChecked / strictTypeChecked",
		))
	}
	return findings
}

func inspectESLintRule(clean string, ruleRe *regexp.Regexp) (enabled, disabled, allowEmptyCatch bool, hitLine int) {
	matches := ruleRe.FindAllStringSubmatchIndex(clean, -1)
	for _, loc := range matches {
		val := strings.TrimSpace(clean[loc[2]:loc[3]])
		line := 1 + strings.Count(clean[:loc[0]], "\n")
		sev := extractESLintSeverity(val)
		switch sev {
		case "off", "0":
			disabled = true
			if hitLine == 0 {
				hitLine = line
			}
		case "error", "warn", "2", "1":
			enabled = true
			if eslintAllowEmptyCatchTrueRe.MatchString(val) {
				allowEmptyCatch = true
				if hitLine == 0 {
					hitLine = line
				}
			}
		}
	}
	return enabled, disabled, allowEmptyCatch, hitLine
}

func extractESLintSeverity(val string) string {
	trimmed := strings.TrimSpace(val)
	if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		inner := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
		first, _, _ := strings.Cut(inner, ",")
		trimmed = strings.TrimSpace(first)
	}
	return strings.ToLower(strings.Trim(trimmed, `"'`))
}

func lint10Finding(file string, line int, msg, hint string) toolutil.Finding {
	return toolutil.Finding{
		RuleID:  "LINT-10",
		File:    file,
		Line:    line,
		Message: msg,
		FixHint: hint,
	}
}

func checkPythonLintConfigs(absRoot string) []toolutil.Finding {
	pyprojectPath := filepath.Join(absRoot, "pyproject.toml")
	if !pathFileExists(pyprojectPath) {
		return nil
	}
	raw, err := os.ReadFile(pyprojectPath)
	if err != nil {
		return []toolutil.Finding{lint11Finding("pyproject.toml", 0, "无法读取 pyproject.toml: "+err.Error(), "检查文件权限并配置 [tool.ruff]")}
	}
	doc := parseTOML(string(raw))
	if !doc.hasSectionPrefix("tool.ruff") {
		return []toolutil.Finding{lint11Finding(
			"pyproject.toml", 0,
			"Python 项目 pyproject.toml 缺少 [tool.ruff] 或 [tool.ruff.lint] 静态检查配置",
			"在 pyproject.toml 中声明 [tool.ruff] 或 [tool.ruff.lint] 并启用核心规则集",
		)}
	}

	var findings []toolutil.Finding
	for _, sec := range []string{"tool.ruff", "tool.ruff.lint"} {
		for _, ignoreKey := range []string{"ignore", "extend-ignore"} {
			if entry, ok := doc.get(sec, ignoreKey); ok {
				if items, isArr := parseTOMLStringArray(entry.raw); isArr && containsAllToken(items) {
					findings = append(findings, lint11Finding(
						"pyproject.toml", entry.line,
						"禁止在 ["+sec+"] 中通过 "+ignoreKey+" = [\"ALL\"] 全局屏蔽 Ruff 检查",
						"移除 \"ALL\"，仅精确豁免必要规则并写明原因",
					))
				}
			}
		}
		if entry, ok := doc.get(sec, "select"); ok {
			if items, isArr := parseTOMLStringArray(entry.raw); isArr && len(items) == 0 {
				findings = append(findings, lint11Finding(
					"pyproject.toml", entry.line,
					"禁止在 ["+sec+"] 中设置 select = [] 清空全部 Ruff 检查规则",
					"配置有效规则集合（如 select = [\"E\", \"F\", \"B\", \"I\"]）或移除空 select",
				))
			}
		}
	}
	return findings
}

func containsAllToken(items []string) bool {
	for _, item := range items {
		if strings.EqualFold(strings.TrimSpace(item), "ALL") {
			return true
		}
	}
	return false
}

func lint11Finding(file string, line int, msg, hint string) toolutil.Finding {
	return toolutil.Finding{
		RuleID:  "LINT-11",
		File:    file,
		Line:    line,
		Message: msg,
		FixHint: hint,
	}
}

// stripJSONC removes // and /* */ comments and trailing commas outside string literals.
func stripJSONC(src string) string {
	noComments := stripJSCommentsPreserveNewlines(src)
	return stripJSONTrailingCommas(noComments)
}

func stripJSONTrailingCommas(src string) string {
	var out strings.Builder
	out.Grow(len(src))
	inString := false
	escaped := false

	for i := 0; i < len(src); i++ {
		ch := src[i]
		if inString {
			out.WriteByte(ch)
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inString = false
			}
			continue
		}
		if ch == '"' {
			inString = true
			out.WriteByte(ch)
			continue
		}
		if ch == ',' && nextNonSpaceIsClosingBracket(src, i+1) {
			continue
		}
		out.WriteByte(ch)
	}
	return out.String()
}

func nextNonSpaceIsClosingBracket(s string, start int) bool {
	for i := start; i < len(s); i++ {
		switch s[i] {
		case ' ', '\t', '\r', '\n':
			continue
		case '}', ']':
			return true
		default:
			return false
		}
	}
	return false
}

// stripJSCommentsPreserveNewlines replaces // and /* */ comments with spaces
// while keeping string literals and line numbers completely intact.
func stripJSCommentsPreserveNewlines(src string) string {
	b := []byte(strings.ReplaceAll(src, "\r\n", "\n"))
	for i := 0; i < len(b); i++ {
		switch b[i] {
		case '"', '\'', '`':
			i = advancePastQuoted(b, i, b[i], false)
		case '/':
			if i+1 < len(b) && b[i+1] == '/' {
				i = blankUntilNewline(b, i)
			} else if i+1 < len(b) && b[i+1] == '*' {
				i = blankJSBlockComment(b, i)
			}
		}
	}
	return string(b)
}

func advancePastQuoted(b []byte, start int, quote byte, stopAtNewline bool) int {
	for i := start + 1; i < len(b); i++ {
		if b[i] == '\\' && i+1 < len(b) {
			i++
			continue
		}
		if b[i] == quote || (stopAtNewline && b[i] == '\n') {
			return i
		}
	}
	return len(b) - 1
}

func blankUntilNewline(b []byte, start int) int {
	i := start
	for i < len(b) && b[i] != '\n' {
		b[i] = ' '
		i++
	}
	return i
}

func blankJSBlockComment(b []byte, start int) int {
	b[start] = ' '
	b[start+1] = ' '
	for i := start + 2; i < len(b); i++ {
		if b[i] == '*' && i+1 < len(b) && b[i+1] == '/' {
			b[i] = ' '
			b[i+1] = ' '
			return i + 1
		}
		if b[i] != '\n' {
			b[i] = ' '
		}
	}
	return len(b) - 1
}

func stripYAMLCommentsPreserveNewlines(src string) string {
	lines := strings.Split(src, "\n")
	for i, line := range lines {
		lines[i] = stripYAMLComment(line)
	}
	return strings.Join(lines, "\n")
}
