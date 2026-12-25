package inputter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"phpgo/highlight"
	"phpgo/runner"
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

func TestSessionSymbolsLocalAsyncAndFormat(t *testing.T) {
	dir := t.TempDir()
	writeFile := func(rel, content string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("artisan", "#!/usr/bin/env php\n")
	writeFile("bootstrap/app.php", "<?php\n")
	writeFile("app/Models/User.php", "<?php\nnamespace App\\Models;\nclass User extends Model { public function posts() {} }\n")

	s := runner.DefaultSettings()
	s.Project = dir
	norm, err := s.Normalized()
	if err != nil {
		t.Fatal(err)
	}
	sess := &Session{Settings: norm, Mode: "auto", Eval: "code"}
	if err := sess.Validate(); err != nil {
		t.Fatal(err)
	}

	// ローカルは InitSymbols で同期的にスキャンされること
	sess.InitSymbols()
	if !sess.IsLaravelMode() {
		t.Fatal("expected IsLaravelMode() == true for fake Laravel project")
	}
	if len(sess.ProjectSymbols().Classes) == 0 {
		t.Fatal("expected User model to be scanned on local InitSymbols")
	}
	formatted := ansi.Strip(sess.FormatSymbolsText())
	if !strings.Contains(formatted, "Models (1)") || !strings.Contains(formatted, `App\Models\User`) {
		t.Fatalf("unexpected FormatSymbolsText output:\n%s", formatted)
	}

	// docker 接続時はバックグラウンド非同期スキャンで補完シンボルが反映されること
	done := make(chan struct{})
	sess.SetScanSymbolsFunc(func(st runner.Settings) (runner.ProjectSymbols, error) {
		defer close(done)
		return runner.ProjectSymbols{
			IsLaravel: true,
			Classes: []runner.SymbolClass{
				{Name: "Order", FQCN: `App\Models\Order`, Category: "model"},
			},
		}, nil
	})
	if err := sess.Set("target", "docker"); err != nil {
		t.Fatal(err)
	}
	if err := sess.Set("docker-container", "app"); err != nil {
		t.Fatal(err)
	}
	sess.RefreshSymbolsIfNeeded()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for async docker symbol scan")
	}
	// scanSymbolsAsync がロックを取って反映するまで最大 100ms 待機
	deadline := time.Now().Add(200 * time.Millisecond)
	for len(sess.ProjectSymbols().Classes) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if classes := sess.ProjectSymbols().Classes; len(classes) != 1 || classes[0].Name != "Order" {
		t.Fatalf("expected async scanned Order class, got %+v", classes)
	}
}
