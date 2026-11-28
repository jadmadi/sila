package loaders

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileStatCacheSkipsUnchangedJSONLAndDetectsAppends(t *testing.T) {
	tmp := t.TempDir()
	convID := "11111111-2222-3333-4444-555555555555"
	logDir := filepath.Join(tmp, "brain", convID, ".system_generated", "logs")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(logDir, "transcript.jsonl")
	line1 := `{"step_index":0,"source":"USER","type":"USER_INPUT","created_at":"2026-08-13T20:00:00Z","content":"hello"}` + "\n"
	if err := os.WriteFile(p, []byte(line1), 0o644); err != nil {
		t.Fatal(err)
	}

	loader := NewAgyLoader(tmp)
	msgs, wm, err := loader.Load("", nil)
	if err != nil || len(msgs) != 1 || wm != "2026-08-13T20:00:00Z" {
		t.Fatalf("initial load failed: len=%d wm=%q err=%v", len(msgs), wm, err)
	}

	// Second load at wm populates/uses stat cache and returns 0 messages.
	msgs2, wm2, err := loader.Load(wm, nil)
	if err != nil || len(msgs2) != 0 || wm2 != wm {
		t.Fatalf("cached incremental load failed: len=%d wm=%q err=%v", len(msgs2), wm2, err)
	}

	// Append a new line (changing file size) -> cache invalidates and emits the new message!
	line2 := `{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-08-13T20:01:00Z","content":"world"}` + "\n"
	if err := os.WriteFile(p, []byte(line1+line2), 0o644); err != nil {
		t.Fatal(err)
	}
	msgs3, wm3, err := loader.Load(wm, nil)
	if err != nil || len(msgs3) != 1 || wm3 != "2026-08-13T20:01:00Z" {
		t.Fatalf("post-append incremental load failed: len=%d wm=%q err=%v", len(msgs3), wm3, err)
	}

	// Old file mtime (>24h before watermark) on cold cache skips reading file body.
	oldConv := "99999999-8888-7777-6666-555555555555"
	oldDir := filepath.Join(tmp, "brain", oldConv, ".system_generated", "logs")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldPath := filepath.Join(oldDir, "transcript.jsonl")
	if err := os.WriteFile(oldPath, []byte(line1), 0o644); err != nil {
		t.Fatal(err)
	}
	oldMtime := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(oldPath, oldMtime, oldMtime); err != nil {
		t.Fatal(err)
	}
	wmTime, _ := time.Parse(time.RFC3339, "2026-08-13T20:01:00Z")
	if _, _, skip := shouldSkipUnchangedFileTime("agy", oldPath, nil, "2026-08-13T20:01:00Z", wmTime); !skip {
		t.Fatal("expected historical file with mtime >24h before watermark to be skipped on cold start")
	}
}
