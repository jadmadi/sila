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
		"src/greet.ts::Greeter":        silaast.KindInterface,
		"src/greet.ts::ConsoleGreeter": silaast.KindType,
		"src/greet.ts::Greeting":       silaast.KindType,
		"src/greet.ts::greet":          silaast.KindFunc,
		"src/greet.ts::formatGreeting": silaast.KindFunc,
		"src/utils/index.ts::helper":   silaast.KindFunc,
		"src/app.ts::runApp":           silaast.KindFunc,
		"py/service.py::AuthService":   silaast.KindType,
		"py/service.py::verify_token":  silaast.KindFunc,
		"rs/lib.rs::Store":             silaast.KindInterface,
		"rs/lib.rs::MemoryStore":       silaast.KindType,
		"rs/lib.rs::connect":           silaast.KindFunc,
		"rb/user.rb::Accounts":         silaast.KindType,
		"rb/user.rb::User":             silaast.KindType,
		"rb/user.rb::display_name":     silaast.KindFunc,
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
