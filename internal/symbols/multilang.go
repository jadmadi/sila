package symbols

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	silaast "github.com/jadmadi/sila/internal/ast"
)

const maxNonGoFileBytes = 256 * 1024

// NonGoImport captures a relative module import in a non-Go source file.
type NonGoImport struct {
	Specifier string
	Names     []string
	Line      int
}

// NonGoParsedFile holds extracted symbols and imports for one non-Go source file.
type NonGoParsedFile struct {
	RelPath     string
	PackagePath string
	Symbols     []silaast.SymbolInfo
	Imports     []NonGoImport
}

// NonGoImportEdge represents a resolved import dependency between graph nodes.
type NonGoImportEdge struct {
	Source     string
	Target     string
	Relation   string
	Inferred   bool
	SourceFile string
	Line       int
}

var (
	nonGoExtRe      = regexp.MustCompile(`\.(ts|tsx|js|jsx|mjs|cjs|py|rs|rb)$`)
	nonGoSkipDirRe  = regexp.MustCompile(`(^|/)(node_modules|\.git|dist|build|out|vendor|venv|\.venv|__pycache__|coverage|\.next|target|migrations|versions|fixtures|tests?|__tests__|spec|rm|testdata)(/|$)`)
	nonGoSkipFileRe = regexp.MustCompile(`(^|/)(test_[^/]*|[^/]*(_test|\.test|\.spec|\.gen|\.min)\.[a-z]+|[^/]*\.d\.(ts|mts|cts))$`)

	// JS/TS declaration regexes (line-based for accurate line numbers).
	jsFuncDeclRe      = regexp.MustCompile(`^(?:export\s+(?:default\s+)?)?(?:declare\s+)?(?:async\s+)?function\*?\s+([A-Za-z_$][\w$]*)`)
	jsClassDeclRe     = regexp.MustCompile(`^(?:export\s+(?:default\s+)?)?(?:declare\s+)?(?:abstract\s+)?class\s+([A-Za-z_$][\w$]*)`)
	jsInterfaceDeclRe = regexp.MustCompile(`^(?:export\s+(?:default\s+)?)?(?:declare\s+)?interface\s+([A-Za-z_$][\w$]*)`)
	jsTypeDeclRe      = regexp.MustCompile(`^(?:export\s+(?:default\s+)?)?(?:declare\s+)?(?:type|enum)\s+([A-Za-z_$][\w$]*)`)
	jsExportVarDeclRe = regexp.MustCompile(`^export\s+(?:default\s+)?(?:declare\s+)?(?:const|let|var)\s+([A-Za-z_$][\w$]*)`)
	jsArrowVarDeclRe  = regexp.MustCompile(`^(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*(?::[^=]+)?=\s*(?:async\s+)?(?:\([^)]*\)|[A-Za-z_$][\w$]*)\s*=>`)
	jsFuncExprVarRe   = regexp.MustCompile(`^(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*(?::[^=]+)?=\s*(?:async\s+)?function\b`)
	jsLineExportBrace = regexp.MustCompile(`^export\s+(?:type\s+)?\{([^}]*)\}(?:\s*from\s*['"]([^'"]+)['"])?`)

	// JS/TS relative import regexes.
	jsImportFromRe = regexp.MustCompile(`^import\s+(?:type\s+)?(.+?)\s+from\s+['"]([^'"]+)['"]`)
	jsBareImportRe = regexp.MustCompile(`^import\s+['"]([^'"]+)['"]`)
	jsRequireRe    = regexp.MustCompile(`require\(\s*['"]([^'"]+)['"]\s*\)`)

	// Python, Rust, Ruby declaration regexes (line-based).
	pyFuncDeclRe  = regexp.MustCompile(`^(?:async\s+)?def\s+([A-Za-z]\w*)`)
	pyClassDeclRe = regexp.MustCompile(`^class\s+([A-Za-z]\w*)`)

	rsFuncDeclRe  = regexp.MustCompile(`^(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?(?:unsafe\s+)?(?:const\s+)?fn\s+([A-Za-z_]\w*)`)
	rsTypeDeclRe  = regexp.MustCompile(`^(?:pub(?:\([^)]*\))?\s+)?(?:struct|enum|type)\s+([A-Za-z_]\w*)`)
	rsTraitDeclRe = regexp.MustCompile(`^(?:pub(?:\([^)]*\))?\s+)?(?:unsafe\s+)?trait\s+([A-Za-z_]\w*)`)

	rbFuncDeclRe = regexp.MustCompile(`^\s*def\s+(?:self\.)?([A-Za-z_][\w?!]*)`)
	rbTypeDeclRe = regexp.MustCompile(`^\s*(?:class|module)\s+([A-Za-z][\w:]*)`)
)

// IsNonGoSourceFile reports whether a repository-relative slash path is a
// supported non-Go source file eligible for graph indexing.
func IsNonGoSourceFile(relSlash string) bool {
	norm := filepath.ToSlash(strings.TrimPrefix(relSlash, "./"))
	if norm == "" || !nonGoExtRe.MatchString(norm) {
		return false
	}
	if nonGoSkipDirRe.MatchString(norm) || nonGoSkipFileRe.MatchString(norm) {
		return false
	}
	for _, seg := range strings.Split(norm, "/") {
		if strings.HasPrefix(seg, ".") {
			return false
		}
	}
	return true
}

// ScanRepositoryNonGoFiles walks repoRoot and extracts symbols and relative
// imports from supported non-Go source files (.ts, .tsx, .js, .jsx, .mjs,
// .cjs, .py, .rs, .rb).
func ScanRepositoryNonGoFiles(repoRoot string) ([]*NonGoParsedFile, error) {
	if strings.TrimSpace(repoRoot) == "" {
		return nil, fmt.Errorf("repository root is required")
	}
	absRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil, err
	}

	var relPaths []string
	walkErr := filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, relErr := filepath.Rel(absRoot, path)
		if relErr != nil || rel == "." {
			return nil
		}
		norm := filepath.ToSlash(rel)
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") || nonGoSkipDirRe.MatchString(norm+"/") {
				return filepath.SkipDir
			}
			return nil
		}
		if IsNonGoSourceFile(norm) {
			relPaths = append(relPaths, norm)
		}
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}
	sort.Strings(relPaths)

	out := make([]*NonGoParsedFile, 0, len(relPaths))
	for _, rel := range relPaths {
		absPath := filepath.Join(absRoot, filepath.FromSlash(rel))
		content, readErr := os.ReadFile(absPath)
		if readErr != nil {
			continue
		}
		if len(content) > maxNonGoFileBytes {
			content = content[:maxNonGoFileBytes]
		}
		// Skip files containing NUL bytes (binary assets misnamed with source ext).
		if bytes.IndexByte(content, 0) >= 0 {
			continue
		}
		dir := filepath.ToSlash(filepath.Dir(rel))
		if dir == "" {
			dir = "."
		}
		pkgName := filepath.Base(dir)
		if dir == "." {
			pkgName = filepath.Base(absRoot)
		}
		syms, imports := extractNonGoFileData(rel, dir, pkgName, content)
		out = append(out, &NonGoParsedFile{
			RelPath:     rel,
			PackagePath: dir,
			Symbols:     syms,
			Imports:     imports,
		})
	}
	return out, nil
}

func extractNonGoFileData(relPath, pkgPath, pkgName string, content []byte) ([]silaast.SymbolInfo, []NonGoImport) {
	ext := strings.ToLower(filepath.Ext(relPath))
	switch ext {
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs":
		return extractJSTSSymbolsAndImports(relPath, pkgPath, pkgName, content)
	case ".py":
		return extractPythonFileSymbols(relPath, pkgPath, pkgName, content), nil
	case ".rs":
		return extractRustFileSymbols(relPath, pkgPath, pkgName, content), nil
	case ".rb":
		return extractRubyFileSymbols(relPath, pkgPath, pkgName, content), nil
	default:
		return nil, nil
	}
}

func makeNonGoSymbol(relPath, pkgPath, pkgName, name string, kind silaast.SymbolKind, line int) silaast.SymbolInfo {
	return silaast.SymbolInfo{
		CanonicalID: silaast.BuildCanonicalID(relPath, "", name),
		PackagePath: pkgPath,
		PackageName: pkgName,
		SymbolName:  name,
		SymbolKind:  kind,
		FilePath:    relPath,
		StartLine:   line,
		EndLine:     line,
	}
}

func extractJSTSSymbolsAndImports(relPath, pkgPath, pkgName string, content []byte) ([]silaast.SymbolInfo, []NonGoImport) {
	lines := strings.Split(string(content), "\n")
	seen := map[string]bool{}
	var syms []silaast.SymbolInfo
	var imports []NonGoImport

	addSym := func(name string, kind silaast.SymbolKind, line int) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		syms = append(syms, makeNonGoSymbol(relPath, pkgPath, pkgName, name, kind, line))
	}

	inBlockComment := false
	for idx, raw := range lines {
		lineNum := idx + 1
		trimmed := strings.TrimSpace(raw)
		if inBlockComment {
			if end := strings.Index(trimmed, "*/"); end >= 0 {
				inBlockComment = false
				trimmed = strings.TrimSpace(trimmed[end+2:])
			} else {
				continue
			}
		}
		if strings.HasPrefix(trimmed, "/*") {
			if end := strings.Index(trimmed[2:], "*/"); end >= 0 {
				trimmed = strings.TrimSpace(trimmed[2+end+2:])
			} else {
				inBlockComment = true
				continue
			}
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "//") {
			continue
		}

		// Relative imports.
		if m := jsImportFromRe.FindStringSubmatch(trimmed); len(m) == 3 {
			spec := strings.TrimSpace(m[2])
			if strings.HasPrefix(spec, ".") {
				imports = append(imports, NonGoImport{
					Specifier: spec,
					Names:     parseJSImportClause(m[1]),
					Line:      lineNum,
				})
			}
			continue
		}
		if m := jsBareImportRe.FindStringSubmatch(trimmed); len(m) == 2 {
			spec := strings.TrimSpace(m[1])
			if strings.HasPrefix(spec, ".") {
				imports = append(imports, NonGoImport{Specifier: spec, Line: lineNum})
			}
			continue
		}
		if m := jsRequireRe.FindStringSubmatch(trimmed); len(m) == 2 {
			spec := strings.TrimSpace(m[1])
			if strings.HasPrefix(spec, ".") {
				imports = append(imports, NonGoImport{Specifier: spec, Line: lineNum})
			}
		}

		// Only match top-level (unindented) declarations to avoid local variables/methods noise.
		if len(raw) > 0 && (raw[0] == ' ' || raw[0] == '\t') {
			continue
		}

		switch {
		case jsFuncDeclRe.MatchString(trimmed):
			if m := jsFuncDeclRe.FindStringSubmatch(trimmed); len(m) > 1 {
				addSym(m[1], silaast.KindFunc, lineNum)
			}
		case jsClassDeclRe.MatchString(trimmed):
			if m := jsClassDeclRe.FindStringSubmatch(trimmed); len(m) > 1 {
				addSym(m[1], silaast.KindType, lineNum)
			}
		case jsInterfaceDeclRe.MatchString(trimmed):
			if m := jsInterfaceDeclRe.FindStringSubmatch(trimmed); len(m) > 1 {
				addSym(m[1], silaast.KindInterface, lineNum)
			}
		case jsTypeDeclRe.MatchString(trimmed):
			if m := jsTypeDeclRe.FindStringSubmatch(trimmed); len(m) > 1 {
				addSym(m[1], silaast.KindType, lineNum)
			}
		case jsExportVarDeclRe.MatchString(trimmed):
			if m := jsExportVarDeclRe.FindStringSubmatch(trimmed); len(m) > 1 {
				kind := silaast.KindType
				if strings.Contains(trimmed, "=>") || strings.Contains(trimmed, "function") {
					kind = silaast.KindFunc
				}
				addSym(m[1], kind, lineNum)
			}
		case jsArrowVarDeclRe.MatchString(trimmed):
			if m := jsArrowVarDeclRe.FindStringSubmatch(trimmed); len(m) > 1 {
				addSym(m[1], silaast.KindFunc, lineNum)
			}
		case jsFuncExprVarRe.MatchString(trimmed):
			if m := jsFuncExprVarRe.FindStringSubmatch(trimmed); len(m) > 1 {
				addSym(m[1], silaast.KindFunc, lineNum)
			}
		case jsLineExportBrace.MatchString(trimmed):
			if m := jsLineExportBrace.FindStringSubmatch(trimmed); len(m) > 1 {
				names := parseJSBraceNames(m[1], false)
				for _, name := range names {
					addSym(name, silaast.KindFunc, lineNum)
				}
				if len(m) > 2 && strings.HasPrefix(strings.TrimSpace(m[2]), ".") {
					imports = append(imports, NonGoImport{
						Specifier: strings.TrimSpace(m[2]),
						Names:     parseJSBraceNames(m[1], true),
						Line:      lineNum,
					})
				}
			}
		}
	}
	return syms, imports
}

func parseJSImportClause(clause string) []string {
	var names []string
	if start := strings.IndexByte(clause, '{'); start >= 0 {
		if end := strings.IndexByte(clause[start+1:], '}'); end >= 0 {
			names = append(names, parseJSBraceNames(clause[start+1:start+1+end], true)...)
		}
	}
	// Default import before '{' or whole clause without braces or '* as'.
	head := clause
	if idx := strings.IndexByte(head, '{'); idx >= 0 {
		head = head[:idx]
	}
	head = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(head), ","))
	if head != "" && !strings.HasPrefix(head, "*") && !strings.ContainsAny(head, " \t") {
		names = append(names, head)
	}
	return names
}

func parseJSBraceNames(inner string, originalName bool) []string {
	var names []string
	for _, part := range strings.Split(inner, ",") {
		item := strings.TrimSpace(part)
		item = strings.TrimPrefix(item, "type ")
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if idx := strings.Index(item, " as "); idx >= 0 {
			if originalName {
				item = strings.TrimSpace(item[:idx])
			} else {
				item = strings.TrimSpace(item[idx+4:])
			}
		}
		if item != "" && item != "default" && !strings.ContainsAny(item, " \t\r\n") {
			names = append(names, item)
		}
	}
	return names
}

func extractPythonFileSymbols(relPath, pkgPath, pkgName string, content []byte) []silaast.SymbolInfo {
	lines := strings.Split(string(content), "\n")
	seen := map[string]bool{}
	var syms []silaast.SymbolInfo
	for idx, raw := range lines {
		lineNum := idx + 1
		if len(raw) == 0 || raw[0] == ' ' || raw[0] == '\t' || raw[0] == '#' {
			continue
		}
		if m := pyFuncDeclRe.FindStringSubmatch(raw); len(m) > 1 && !seen[m[1]] {
			seen[m[1]] = true
			syms = append(syms, makeNonGoSymbol(relPath, pkgPath, pkgName, m[1], silaast.KindFunc, lineNum))
			continue
		}
		if m := pyClassDeclRe.FindStringSubmatch(raw); len(m) > 1 && !seen[m[1]] {
			seen[m[1]] = true
			syms = append(syms, makeNonGoSymbol(relPath, pkgPath, pkgName, m[1], silaast.KindType, lineNum))
		}
	}
	return syms
}

func extractRustFileSymbols(relPath, pkgPath, pkgName string, content []byte) []silaast.SymbolInfo {
	lines := strings.Split(string(content), "\n")
	seen := map[string]bool{}
	var syms []silaast.SymbolInfo
	for idx, raw := range lines {
		lineNum := idx + 1
		if len(raw) == 0 || raw[0] == ' ' || raw[0] == '\t' || strings.HasPrefix(raw, "//") {
			continue
		}
		if m := rsFuncDeclRe.FindStringSubmatch(raw); len(m) > 1 && !seen[m[1]] {
			seen[m[1]] = true
			syms = append(syms, makeNonGoSymbol(relPath, pkgPath, pkgName, m[1], silaast.KindFunc, lineNum))
			continue
		}
		if m := rsTraitDeclRe.FindStringSubmatch(raw); len(m) > 1 && !seen[m[1]] {
			seen[m[1]] = true
			syms = append(syms, makeNonGoSymbol(relPath, pkgPath, pkgName, m[1], silaast.KindInterface, lineNum))
			continue
		}
		if m := rsTypeDeclRe.FindStringSubmatch(raw); len(m) > 1 && !seen[m[1]] {
			seen[m[1]] = true
			syms = append(syms, makeNonGoSymbol(relPath, pkgPath, pkgName, m[1], silaast.KindType, lineNum))
		}
	}
	return syms
}

func extractRubyFileSymbols(relPath, pkgPath, pkgName string, content []byte) []silaast.SymbolInfo {
	lines := strings.Split(string(content), "\n")
	seen := map[string]bool{}
	var syms []silaast.SymbolInfo
	for idx, raw := range lines {
		lineNum := idx + 1
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if m := rbTypeDeclRe.FindStringSubmatch(raw); len(m) > 1 && !seen[m[1]] {
			seen[m[1]] = true
			syms = append(syms, makeNonGoSymbol(relPath, pkgPath, pkgName, m[1], silaast.KindType, lineNum))
			continue
		}
		if m := rbFuncDeclRe.FindStringSubmatch(raw); len(m) > 1 && !seen[m[1]] {
			seen[m[1]] = true
			syms = append(syms, makeNonGoSymbol(relPath, pkgPath, pkgName, m[1], silaast.KindFunc, lineNum))
		}
	}
	return syms
}

// ResolveNonGoImportEdges resolves relative module imports between parsed
// non-Go files and returns file-level and symbol-level import edges.
func ResolveNonGoImportEdges(files []*NonGoParsedFile) []NonGoImportEdge {
	if len(files) == 0 {
		return nil
	}
	byPath := make(map[string]*NonGoParsedFile, len(files))
	symByFile := make(map[string]map[string]string, len(files))
	for _, f := range files {
		byPath[f.RelPath] = f
		sm := make(map[string]string, len(f.Symbols))
		for _, s := range f.Symbols {
			sm[s.SymbolName] = s.CanonicalID
		}
		symByFile[f.RelPath] = sm
	}

	var edges []NonGoImportEdge
	for _, f := range files {
		fromDir := filepath.ToSlash(filepath.Dir(f.RelPath))
		if fromDir == "." {
			fromDir = ""
		}
		for _, imp := range f.Imports {
			target := resolveJSRelativeImport(fromDir, imp.Specifier, byPath)
			if target == "" || target == f.RelPath {
				continue
			}
			edges = append(edges, NonGoImportEdge{
				Source:     "file:" + f.RelPath,
				Target:     "file:" + target,
				Relation:   "imports",
				Inferred:   false,
				SourceFile: f.RelPath,
				Line:       imp.Line,
			})
			targetSyms := symByFile[target]
			for _, name := range imp.Names {
				if symID, ok := targetSyms[name]; ok {
					edges = append(edges, NonGoImportEdge{
						Source:     "file:" + f.RelPath,
						Target:     symID,
						Relation:   "imports",
						Inferred:   true,
						SourceFile: f.RelPath,
						Line:       imp.Line,
					})
				}
			}
		}
	}
	return edges
}

func resolveJSRelativeImport(fromDir, spec string, byPath map[string]*NonGoParsedFile) string {
	joined := filepath.ToSlash(filepath.Clean(filepath.Join(fromDir, spec)))
	if _, ok := byPath[joined]; ok {
		return joined
	}
	// TypeScript ESM often imports "./greet.js" when source is "./greet.ts".
	base := joined
	for _, ext := range []string{".js", ".mjs", ".cjs", ".jsx"} {
		if strings.HasSuffix(joined, ext) {
			base = strings.TrimSuffix(joined, ext)
			break
		}
	}
	candidates := []string{
		base + ".ts", base + ".tsx", base + ".js", base + ".jsx", base + ".mjs", base + ".cjs",
		base + "/index.ts", base + "/index.tsx", base + "/index.js", base + "/index.jsx", base + "/index.mjs", base + "/index.cjs",
	}
	for _, cand := range candidates {
		if _, ok := byPath[cand]; ok {
			return cand
		}
	}
	return ""
}
