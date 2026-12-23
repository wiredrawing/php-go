package wiredrawing

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"phpgo/runner"
)

func TestPHPExecuterNoSQLiteAccumulateRollbackClearAndSave(t *testing.T) {
	tmpDir := t.TempDir()
	hiddenPath := filepath.Join(tmpDir, ".hidden.php")
	savePath := filepath.Join(tmpDir, "out.php")

	var p PHPExecuter
	p.InitWithPath(hiddenPath)

	p.WriteToFile("$a = 10;\n")
	p.WriteToFile("echo $a * 2;\n")

	code := p.AccumulatedCode()
	if !strings.Contains(code, "<?php") || !strings.Contains(code, "$a = 10;") || !strings.Contains(code, "echo $a * 2;") {
		t.Fatalf("unexpected accumulated code: %q", code)
	}

	if err := p.Save(savePath); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	saved, err := os.ReadFile(savePath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if string(saved) != code {
		t.Fatalf("saved = %q, want %q", string(saved), code)
	}

	// Rollback で末尾の1入力を取り消し
	p.Rollback()
	afterRollback := p.AccumulatedCode()
	if strings.Contains(afterRollback, "echo $a * 2;") || !strings.Contains(afterRollback, "$a = 10;") {
		t.Fatalf("unexpected code after rollback: %q", afterRollback)
	}

	// Clear で初期 <?php のみに戻す
	p.Clear()
	afterClear := strings.TrimSpace(p.AccumulatedCode())
	if afterClear != "<?php" {
		t.Fatalf("after clear = %q, want %q", afterClear, "<?php")
	}

	// PHP が使える環境なら RunAccumulated も検証
	phpBin, err := exec.LookPath("php")
	if err != nil {
		return
	}
	s := runner.DefaultSettings()
	s.PhpPath = phpBin
	s.Project = tmpDir
	s, err = s.Normalized()
	if err != nil {
		t.Fatal(err)
	}

	p.WriteToFile("$x = 42;\n")
	if !p.RunAccumulated(s) {
		t.Fatal("RunAccumulated($x = 42;) should succeed")
	}
	p.WriteToFile("echo $x;\n")
	if !p.RunAccumulated(s) {
		t.Fatal("RunAccumulated(echo $x;) should succeed")
	}
	// 構文エラーは自動で Rollback される
	p.WriteToFile("this is syntax error ;;;;\n")
	if p.RunAccumulated(s) {
		t.Fatal("syntax error should return false")
	}
	if strings.Contains(p.AccumulatedCode(), "syntax error") {
		t.Fatalf("failed input should have been rolled back: %q", p.AccumulatedCode())
	}
}

func BenchmarkAccumulatedCode(b *testing.B) {
	tmpDir := b.TempDir()
	hiddenPath := filepath.Join(tmpDir, ".hidden.php")
	var p PHPExecuter
	p.InitWithPath(hiddenPath)
	for i := 0; i < 500; i++ {
		p.WriteToFile("$x = array_sum([1, 2, 3, 4, 5]);\n")
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = p.AccumulatedCode()
	}
}
