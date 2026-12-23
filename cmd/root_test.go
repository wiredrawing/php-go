package cmd

import (
	"bytes"
	"strings"
	"testing"
)

func TestParseDefaults(t *testing.T) {
	var out, errBuf bytes.Buffer
	opt, err := Parse(nil, &out, &errBuf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if opt.Phppath != "php" || opt.Target != "local" || opt.Runtime != "auto" ||
		opt.Timeout != 30 || opt.OutputLimitMB != 1 || opt.Mode != "auto" ||
		opt.Eval != "code" || !opt.TUI || opt.CLI || opt.Layout != "left-right" ||
		opt.Ratio != 50 || opt.SaveFileName != "save.php" || opt.Prompt != ">>>" {
		t.Fatalf("unexpected defaults: %+v", opt)
	}
	if out.Len() != 0 || errBuf.Len() != 0 {
		t.Fatalf("unexpected output: stdout=%q stderr=%q", out.String(), errBuf.String())
	}
}

func TestParseLongAndShortFlags(t *testing.T) {
	var out, errBuf bytes.Buffer
	args := []string{
		"-e", `C:\php\php.exe`,
		"-p", "php>",
		"-t",
		"--cli",
		"--tui=false",
		"--layout", "top-bottom",
		"--ratio=65",
		"--target", "docker",
		"--docker-host", "wsl",
		"--wsl-distro", "Ubuntu",
		"--docker-container", "laravel.test",
		"--docker-user", "sail",
		"--project", "/var/www/html",
		"--runtime", "laravel",
		"--eval", "expression",
		"--timeout", "45",
		"--output-limit", "0",
		"--no-autoload",
		"--trust-project",
	}
	opt, err := Parse(args, &out, &errBuf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if opt.Phppath != `C:\php\php.exe` || opt.Prompt != "php>" || !opt.Toggle ||
		!opt.CLI || opt.TUI || opt.Layout != "top-bottom" || opt.Ratio != 65 ||
		opt.Target != "docker" || opt.DockerHost != "wsl" || opt.WslDistribution != "Ubuntu" ||
		opt.DockerContainer != "laravel.test" || opt.DockerUser != "sail" ||
		opt.Project != "/var/www/html" || opt.Runtime != "laravel" || opt.Eval != "expression" ||
		opt.Timeout != 45 || opt.OutputLimitMB != 0 || !opt.NoAutoload || !opt.TrustProject {
		t.Fatalf("unexpected parsed options: %+v", opt)
	}
}

func TestParseHelpAndVersion(t *testing.T) {
	for _, flagArg := range []string{"-h", "--help"} {
		var out, errBuf bytes.Buffer
		opt, err := Parse([]string{flagArg}, &out, &errBuf)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", flagArg, err)
		}
		if !opt.Help {
			t.Fatalf("%s: expected opt.Help == true", flagArg)
		}
		if !strings.Contains(out.String(), "--layout") || !strings.Contains(out.String(), "-e, --phppath") {
			t.Fatalf("%s: unexpected help output: %q", flagArg, out.String())
		}
	}

	for _, flagArg := range []string{"-v", "--version"} {
		var out, errBuf bytes.Buffer
		opt, err := Parse([]string{flagArg}, &out, &errBuf)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", flagArg, err)
		}
		if !opt.Version {
			t.Fatalf("%s: expected opt.Version == true", flagArg)
		}
		if strings.TrimSpace(out.String()) != "phpgo version 0.0.1" {
			t.Fatalf("%s: unexpected version output: %q", flagArg, out.String())
		}
	}
}

func TestParseUnknownFlagReturnsError(t *testing.T) {
	var out, errBuf bytes.Buffer
	_, err := Parse([]string{"--no-such-flag"}, &out, &errBuf)
	if err == nil {
		t.Fatal("expected error for unknown flag")
	}
	if !strings.Contains(errBuf.String(), "Error:") || !strings.Contains(errBuf.String(), "Usage:") {
		t.Fatalf("expected error + usage on stderr, got %q", errBuf.String())
	}
}
