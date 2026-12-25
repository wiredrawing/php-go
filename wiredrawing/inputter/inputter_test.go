package inputter

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"phpgo/highlight"
)

func TestFormatAccumulatedLogsSyntaxHighlighting(t *testing.T) {
	logs := []map[string]interface{}{
		{"id": 0, "text": "<?php"},
		{"id": 1, "text": "/* multi-line"},
		{"id": 2, "text": "   $notVar in comment */"},
		{"id": 3, "text": ""},
		{"id": 4, "text": `echo "hi " . strtoupper($name);`},
	}

	out := formatAccumulatedLogs(logs)
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 non-empty lines, got %d:\n%s", len(lines), out)
	}

	wantPlain := []string{
		"0000: <?php",
		"0001: /* multi-line",
		"0002:    $notVar in comment */",
		`0004: echo "hi " . strtoupper($name);`,
	}
	for i, line := range lines {
		if got := ansi.Strip(line); got != wantPlain[i] {
			t.Fatalf("line %d plain = %q, want %q", i, got, wantPlain[i])
		}
	}

	if !strings.Contains(lines[0], highlight.TokenANSI(highlight.TokTag)+"<?php") {
		t.Fatalf("line 0 missing PHP tag highlight: %q", lines[0])
	}
	if !strings.Contains(lines[2], highlight.TokenANSI(highlight.TokComment)) ||
		strings.Contains(lines[2], highlight.TokenANSI(highlight.TokVariable)) {
		t.Fatalf("line 2 should preserve multi-line comment highlight: %q", lines[2])
	}
	if !strings.Contains(lines[3], highlight.TokenANSI(highlight.TokKeyword)+"echo") ||
		!strings.Contains(lines[3], highlight.TokenANSI(highlight.TokString)+`"hi "`) ||
		!strings.Contains(lines[3], highlight.TokenANSI(highlight.TokFunction)+"strtoupper") ||
		!strings.Contains(lines[3], highlight.TokenANSI(highlight.TokVariable)+"$name") {
		t.Fatalf("line 3 missing expected PHP syntax colors: %q", lines[3])
	}
}
