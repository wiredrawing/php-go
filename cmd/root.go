/*
Copyright © 2024 NAME HERE <EMAIL ADDRESS>
*/
package cmd

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

const appVersion = "0.0.1"

// CommandLineOption は CLI 引数の解析結果。
type CommandLineOption struct {
	Phppath      string
	Surveillance string
	Message      string
	Prompt       string
	Version      bool
	Help         bool
	Toggle       bool
	SaveFileName string
	EditorPath   string

	// 実行先・実行条件（PHP Workbench と同等）
	Target          string
	Project         string
	Runtime         string
	Bootstrap       string
	NoAutoload      bool
	Timeout         int
	OutputLimitMB   int
	Mode            string
	Eval            string
	WslDistribution string
	WslPhpPath      string
	DockerHost      string
	DockerContext   string
	DockerContainer string
	DockerPhpPath   string
	DockerUser      string
	TrustProject    bool

	// TUI / CLI 切替・パネル配置オプション
	TUI    bool
	CLI    bool
	Layout string
	Ratio  int
}

type flagHelp struct {
	short    string
	long     string
	typeName string
	defVal   string
	usage    string
}

var helpEntries = []flagHelp{
	{"", "bootstrap", "string", "", "実行前に読み込む初期化ファイル"},
	{"", "cli", "", "", "従来の CLI REPL モードで起動する"},
	{"", "docker-container", "string", "", "PHP が入ったコンテナ名または ID"},
	{"", "docker-context", "string", "", "Docker context（省略時は現在の context）"},
	{"", "docker-host", "string", `"local"`, "Docker CLI の場所: local・wsl（WSL 内の docker）"},
	{"", "docker-php", "string", `"php"`, "コンテナ内の PHP"},
	{"", "docker-user", "string", "", "コンテナ内の実行ユーザー（例: sail, www-data, UID）"},
	{"d", "editor-path", "string", "", "Input the editor path"},
	{"", "eval", "string", `"code"`, "once での実行モード: code・expression（式の値を表示）"},
	{"h", "help", "", "", "help for phpgo"},
	{"", "layout", "string", `"left-right"`, "TUI パネル配置: left-right(lr)・right-left(rl)・top-bottom(tb)・bottom-top(bt)"},
	{"m", "message", "string", `"Help message for toggle"`, "Input the message"},
	{"", "mode", "string", `"auto"`, "実行方式: auto・repl（入力を蓄積して毎回全体を実行）・once（入力ごとに1回だけ実行）"},
	{"", "no-autoload", "", "", "vendor/autoload.php を自動で読み込まない"},
	{"", "output-limit", "int", "1", "標準出力と標準エラーの合計の上限（MB、0 は上限なし）"},
	{"e", "phppath", "string", `"php"`, "PHP Path"},
	{"", "project", "string", "", "プロジェクトフォルダー（local の省略時はカレントディレクトリ、wsl・docker は Linux の絶対パス）"},
	{"p", "prompt", "string", `">>>"`, "Input the prompt"},
	{"", "ratio", "int", "50", "TUI 入力パネルの比率（%、20〜80）"},
	{"", "runtime", "string", `"auto"`, "実行環境: auto（自動判定）・php・laravel（Artisan Tinker）"},
	{"", "save-file-name", "string", `"save.php"`, "Input file name to save on the working directory."},
	{"s", "surveillance", "string", "", "指定したPHPファイルを監視する(※空文字の場合は,監視しない)"},
	{"", "target", "string", `"local"`, "接続先: local（Windows/ローカル）・wsl・docker"},
	{"", "timeout", "int", "30", "実行時間の上限（秒、1〜300）"},
	{"t", "toggle", "", "", "boolean型で受け取る"},
	{"", "trust-project", "", "", "Laravel の Restricted Mode を解除して実行する（この接続先に限る）"},
	{"", "tui", "", "true", "Bubble Tea ベースの分割 TUI で起動する（既定: on、--cli で従来 CLI を起動）"},
	{"v", "version", "", "", "version for phpgo"},
	{"", "wsl-distro", "string", "", "WSL ディストリビューション名"},
	{"", "wsl-php", "string", `"php"`, "WSL 内の PHP"},
}

// Execute は os.Args からコマンドライン引数を解析する。
func Execute() CommandLineOption {
	opt, err := Parse(os.Args[1:], os.Stdout, os.Stderr)
	if err != nil {
		os.Exit(1)
	}
	return opt
}

// Parse は指定した引数スライスを標準 flag で解析する（テスト可能）。
func Parse(args []string, stdout, stderr io.Writer) (CommandLineOption, error) {
	var opt CommandLineOption

	fs := flag.NewFlagSet("phpgo", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	fs.BoolVar(&opt.Toggle, "toggle", false, "")
	fs.BoolVar(&opt.Toggle, "t", false, "")
	fs.StringVar(&opt.SaveFileName, "save-file-name", "save.php", "")
	fs.StringVar(&opt.Phppath, "phppath", "php", "")
	fs.StringVar(&opt.Phppath, "e", "php", "")
	fs.StringVar(&opt.Surveillance, "surveillance", "", "")
	fs.StringVar(&opt.Surveillance, "s", "", "")
	fs.StringVar(&opt.Message, "message", "Help message for toggle", "")
	fs.StringVar(&opt.Message, "m", "Help message for toggle", "")
	fs.StringVar(&opt.Prompt, "prompt", ">>>", "")
	fs.StringVar(&opt.Prompt, "p", ">>>", "")
	fs.StringVar(&opt.EditorPath, "editor-path", "", "")
	fs.StringVar(&opt.EditorPath, "d", "", "")

	// 実行先・実行条件（PHP Workbench と同等）
	fs.StringVar(&opt.Target, "target", "local", "")
	fs.StringVar(&opt.Project, "project", "", "")
	fs.StringVar(&opt.Runtime, "runtime", "auto", "")
	fs.StringVar(&opt.Bootstrap, "bootstrap", "", "")
	fs.BoolVar(&opt.NoAutoload, "no-autoload", false, "")
	fs.IntVar(&opt.Timeout, "timeout", 30, "")
	fs.IntVar(&opt.OutputLimitMB, "output-limit", 1, "")
	fs.StringVar(&opt.Mode, "mode", "auto", "")
	fs.StringVar(&opt.Eval, "eval", "code", "")
	fs.StringVar(&opt.WslDistribution, "wsl-distro", "", "")
	fs.StringVar(&opt.WslPhpPath, "wsl-php", "php", "")
	fs.StringVar(&opt.DockerHost, "docker-host", "local", "")
	fs.StringVar(&opt.DockerContext, "docker-context", "", "")
	fs.StringVar(&opt.DockerContainer, "docker-container", "", "")
	fs.StringVar(&opt.DockerPhpPath, "docker-php", "php", "")
	fs.StringVar(&opt.DockerUser, "docker-user", "", "")
	fs.BoolVar(&opt.TrustProject, "trust-project", false, "")

	// Bubble Tea TUI（既定）と従来 CLI の切替・パネル配置
	fs.BoolVar(&opt.TUI, "tui", true, "")
	fs.BoolVar(&opt.CLI, "cli", false, "")
	fs.StringVar(&opt.Layout, "layout", "left-right", "")
	fs.IntVar(&opt.Ratio, "ratio", 50, "")

	fs.BoolVar(&opt.Version, "version", false, "")
	fs.BoolVar(&opt.Version, "v", false, "")
	fs.BoolVar(&opt.Help, "help", false, "")
	fs.BoolVar(&opt.Help, "h", false, "")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			opt.Help = true
			writeUsage(stdout)
			return opt, nil
		}
		_, _ = fmt.Fprintf(stderr, "Error: %v\n", err)
		writeUsage(stderr)
		return opt, err
	}

	if opt.Help {
		writeUsage(stdout)
		return opt, nil
	}
	if opt.Version {
		_, _ = fmt.Fprintf(stdout, "phpgo version %s\n", appVersion)
		return opt, nil
	}
	return opt, nil
}

func writeUsage(w io.Writer) {
	var b strings.Builder
	b.WriteString("PHP interactive shell & Bubble Tea split-pane TUI\n\n")
	b.WriteString("Usage:\n")
	b.WriteString("  phpgo [flags]\n\n")
	b.WriteString("Flags:\n")

	leftCols := make([]string, len(helpEntries))
	maxLeft := 0
	for i, e := range helpEntries {
		var left string
		if e.short != "" {
			left = fmt.Sprintf("  -%s, --%s", e.short, e.long)
		} else {
			left = fmt.Sprintf("      --%s", e.long)
		}
		if e.typeName != "" {
			left += " " + e.typeName
		}
		leftCols[i] = left
		if len(left) > maxLeft {
			maxLeft = len(left)
		}
	}

	for i, e := range helpEntries {
		pad := maxLeft - len(leftCols[i]) + 3
		b.WriteString(leftCols[i])
		b.WriteString(strings.Repeat(" ", pad))
		b.WriteString(e.usage)
		if e.defVal != "" {
			b.WriteString(" (default ")
			b.WriteString(e.defVal)
			b.WriteString(")")
		}
		b.WriteByte('\n')
	}
	_, _ = io.WriteString(w, b.String())
}
