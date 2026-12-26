package symbols

import (
	"os"
	"path/filepath"
	"testing"

	silaast "github.com/jadmadi/sila/internal/ast"
)

func TestIsNonGoSourceFile(t *testing.T) {
	accepted := []string{
		"src/greet.ts",
		"web/App.tsx",
		"lib/util.js",
		"lib/Card.jsx",
		"scripts/run.mjs",
		"scripts/legacy.cjs",
		"app/main.py",
		"crates/core/src/lib.rs",
		"app/models/user.rb",
	}
	for _, p := range accepted {
		if !IsNonGoSourceFile(p) {
			t.Errorf("IsNonGoSourceFile(%q) = false, want true", p)
		}
	}

	rejected := []string{
		"",
		"main.go",
		"README.md",
		"notes.txt",
		"src/types.d.ts",
		"src/types.d.mts",
		"src/greet.test.ts",
		"src/App.spec.tsx",
		"app/test_main.py",
		"dist/bundle.js",
		"build/app.js",
		".next/server/app.js",
		"node_modules/pkg/index.js",
		"vendor/lib/a.rb",
		"testdata/sample.ts",
		"__tests__/greet.ts",
		"web/app.min.js",
		".hidden/a.ts",
	}
	for _, p := range rejected {
		if IsNonGoSourceFile(p) {
			t.Errorf("IsNonGoSourceFile(%q) = true, want false", p)
		}
	}
}

func TestScanRepositoryNonGoFilesAndImports(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("src/greet.ts", `// comment line
/* block comment
export function FakeIgnored() {}
*/
export interface Greeter {
  greet(name: string): string;
}

export class ConsoleGreeter implements Greeter {
  greet(name: string) { return name; }
}

export type Greeting = string;

export function greet(name: string) {
  return name;
}

export const formatGreeting = (name: string) => greet(name);
`)
	write("src/utils/index.ts", `export function helper() { return 1; }
`)
	write("src/app.ts", `import { greet, ConsoleGreeter } from "./greet.js";
import { helper } from "./utils";

export function runApp() {
  return greet(String(helper()));
}
`)
	write("py/service.py", `class AuthService:
    def login(self):
        return True

async def verify_token(tok):
    return tok != ""
`)
	write("rs/lib.rs", `pub trait Store {
    fn open(&self);
}

pub struct MemoryStore;

pub async fn connect() {}
`)
	write("rb/user.rb", `module Accounts
  class User
    def display_name
      "ada"
    end
  end
end
`)
	// Skipped artifacts should not appear.
	write("node_modules/dep/index.js", `export function ignoredDep() {}`)
	write("src/greet.test.ts", `export function ignoredTest() {}`)
	write("src/types.d.ts", `export interface IgnoredDts {}`)

	files, err := ScanRepositoryNonGoFiles(root)
	if err != nil {
		t.Fatalf("ScanRepositoryNonGoFiles: %v", err)
	}
	if len(files) != 6 {
		got := make([]string, 0, len(files))
		for _, f := range files {
			got = append(got, f.RelPath)
		}
		t.Fatalf("scanned %d files (%v), want 6", len(files), got)
	}

	syms := map[string]silaast.SymbolInfo{}
	for _, f := range files {
		for _, s := range f.Symbols {
			syms[s.CanonicalID] = s
		}
	}

	wantKinds := map[string]silaast.SymbolKind{
		"src/greet.ts::Greeter":                   silaast.KindInterface,
		"src/greet.ts::ConsoleGreeter":            silaast.KindType,
		"src/greet.ts::Greeting":                  silaast.KindType,
		"src/greet.ts::greet":                     silaast.KindFunc,
		"src/greet.ts::formatGreeting":            silaast.KindFunc,
		"src/utils/index.ts::helper":              silaast.KindFunc,
		"src/app.ts::runApp":                      silaast.KindFunc,
		"py/service.py::AuthService":              silaast.KindType,
		"py/service.py::verify_token":             silaast.KindFunc,
		"rs/lib.rs::Store":                        silaast.KindInterface,
		"rs/lib.rs::MemoryStore":                  silaast.KindType,
		"rs/lib.rs::connect":                      silaast.KindFunc,
		"rb/user.rb::Accounts":                    silaast.KindType,
		"rb/user.rb::Accounts::User":              silaast.KindType,
		"rb/user.rb::Accounts::User.display_name": silaast.KindMethod,
	}
	for id, wantKind := range wantKinds {
		sym, ok := syms[id]
		if !ok {
			t.Errorf("missing symbol %q", id)
			continue
		}
		if sym.SymbolKind != wantKind {
			t.Errorf("symbol %q kind = %q, want %q", id, sym.SymbolKind, wantKind)
		}
		if sym.StartLine <= 0 {
			t.Errorf("symbol %q start line = %d, want > 0", id, sym.StartLine)
		}
	}
	if _, leaked := syms["src/greet.ts::FakeIgnored"]; leaked {
		t.Errorf("block-comment symbol FakeIgnored should not be extracted")
	}

	edges := ResolveNonGoImportEdges(files)
	hasEdge := func(src, dst string) bool {
		for _, e := range edges {
			if e.Source == src && e.Target == dst && e.Relation == "imports" {
				return true
			}
		}
		return false
	}
	if !hasEdge("file:src/app.ts", "file:src/greet.ts") {
		t.Errorf("missing file import edge src/app.ts -> src/greet.ts; edges=%+v", edges)
	}
	if !hasEdge("file:src/app.ts", "src/greet.ts::greet") {
		t.Errorf("missing symbol import edge src/app.ts -> greet; edges=%+v", edges)
	}
	if !hasEdge("file:src/app.ts", "file:src/utils/index.ts") {
		t.Errorf("missing index import edge src/app.ts -> src/utils/index.ts; edges=%+v", edges)
	}
}

func TestMultilangImportsDefaultReexportAndRubyScopes(t *testing.T) {
	root := t.TempDir()
	write := func(rel string, body []byte) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("src/mod.ts", []byte(`export function namedOnly() { return 1; }
export default function realDefault() { return 2; }
`))
	write("src/barrel.ts", []byte(`export * from "./mod";
export * as modNS from "./mod";
`))
	write("src/consumer.ts", []byte(`import namedOnly, {
  namedOnly as aliased,
} from "./mod";

export function use() { return [namedOnly, aliased]; }
`))
	write("src/binary.js", []byte("export function bad() {}\x00binary"))
	write("rb/classes.rb", []byte(`class Alpha
  def run
    1
  end

  def self.run
    2
  end
end

class Beta
  def run
    3
  end
end
`))

	files, err := ScanRepositoryNonGoFiles(root)
	if err != nil {
		t.Fatalf("ScanRepositoryNonGoFiles: %v", err)
	}
	for _, f := range files {
		if f.RelPath == "src/binary.js" {
			t.Fatalf("NUL-containing binary.js should have been skipped")
		}
	}

	syms := map[string]silaast.SymbolInfo{}
	for _, f := range files {
		for _, s := range f.Symbols {
			syms[s.CanonicalID] = s
		}
	}
	for _, want := range []string{
		"src/barrel.ts::modNS",
		"rb/classes.rb::Alpha",
		"rb/classes.rb::Alpha.run",
		"rb/classes.rb::Alpha.self.run",
		"rb/classes.rb::Beta",
		"rb/classes.rb::Beta.run",
	} {
		if _, ok := syms[want]; !ok {
			t.Errorf("missing symbol %q; got keys=%v", want, syms)
		}
	}

	edges := ResolveNonGoImportEdges(files)
	hasEdge := func(src, dst string, line int) bool {
		for _, e := range edges {
			if e.Source == src && e.Target == dst && e.Relation == "imports" && (line == 0 || e.Line == line) {
				return true
			}
		}
		return false
	}
	if !hasEdge("file:src/barrel.ts", "file:src/mod.ts", 1) {
		t.Errorf("missing wildcard re-export edge from src/barrel.ts -> src/mod.ts; edges=%+v", edges)
	}
	if !hasEdge("file:src/consumer.ts", "file:src/mod.ts", 1) {
		t.Errorf("missing multiline import file edge at start line 1; edges=%+v", edges)
	}
	if !hasEdge("file:src/consumer.ts", "src/mod.ts::realDefault", 1) {
		t.Errorf("default import did not resolve to target default export realDefault; edges=%+v", edges)
	}
	if !hasEdge("file:src/consumer.ts", "src/mod.ts::namedOnly", 1) {
		t.Errorf("aliased named import did not resolve to original export namedOnly; edges=%+v", edges)
	}
}

func TestTSImportRequireAndDefaultNamespaceImport(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/mod.ts", "export default function mainExport() { return 1; }\n")
	write("src/tsreq.ts", `import mod = require("./mod");
export function afterRequire() { return mod; }
`)
	write("src/ns.ts", `import Def, * as ns from "./mod";
export function useNs() { return [Def, ns]; }
`)

	files, err := ScanRepositoryNonGoFiles(root)
	if err != nil {
		t.Fatalf("ScanRepositoryNonGoFiles: %v", err)
	}
	syms := map[string]bool{}
	for _, f := range files {
		for _, s := range f.Symbols {
			syms[s.CanonicalID] = true
		}
	}
	if !syms["src/tsreq.ts::afterRequire"] {
		t.Fatalf("import = require swallowed following export; syms=%v", syms)
	}
	edges := ResolveNonGoImportEdges(files)
	hasEdge := func(src, dst string) bool {
		for _, e := range edges {
			if e.Source == src && e.Target == dst && e.Relation == "imports" {
				return true
			}
		}
		return false
	}
	if !hasEdge("file:src/tsreq.ts", "file:src/mod.ts") {
		t.Errorf("missing import=require file edge; edges=%+v", edges)
	}
	if !hasEdge("file:src/ns.ts", "src/mod.ts::mainExport") {
		t.Errorf("default+namespace import did not resolve default export; edges=%+v", edges)
	}
}
