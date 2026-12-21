package main

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jadmadi/sila/internal/store"
)

func TestBoundPrimeMarkdownEnforcesTokenCeiling(t *testing.T) {
	var b strings.Builder
	b.WriteString("### 🧠 Project Memory (sila · project: demo)\n\n")
	for i := 0; i < 120; i++ {
		b.WriteString("• Line of project memory with unicode — résumé — and context details.\n")
	}
	raw := b.String()
	if got := store.EstimateTokens(len(raw)); got <= 600 {
		t.Fatalf("expected fixture > 600 tokens, got %d", got)
	}

	bounded := boundPrimeMarkdown(raw, 600)
	if !utf8.ValidString(bounded) {
		t.Fatalf("bounded markdown is not valid UTF-8")
	}
	if got := store.EstimateTokens(len(bounded)); got > 600 {
		t.Fatalf("bounded markdown exceeded 600 tokens: got %d tokens (%d bytes)", got, len(bounded))
	}
	if !strings.HasSuffix(bounded, "\n…\n") {
		t.Fatalf("expected ellipsis suffix on truncated output, got tail %q", bounded[max(0, len(bounded)-20):])
	}

	short := "### 🧠 Project Memory\n"
	if unchanged := boundPrimeMarkdown(short, 600); unchanged != short {
		t.Fatalf("short output should not be modified, got %q", unchanged)
	}
}
