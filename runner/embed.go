// Package runner は PHP Workbench（Rust版）と同じ方式で PHP コードを実行する。
//
// 接続先は Windows/ローカル・WSL・Docker コンテナ、実行環境は通常の PHP と
// Laravel（Artisan Tinker）に対応する。実行ごとに新しい PHP プロセスを起動し、
// 停止・時間制限・出力上限を適用する。
package runner

import (
	_ "embed"
	"strings"
)

// php/*.php は PHP Workbench（Rust版）の php/ ディレクトリと同じ内容。
// 実行時の引数の並びやプロトコルはテンプレート側と対になっているため、
// 変更する場合は両方をそろえること。

//go:embed php/runner.php
var phpRunnerSource string

//go:embed php/laravel-runner.php
var laravelRunnerSource string

//go:embed php/wsl-runner.php
var wslRunnerSource string

//go:embed php/docker-runner.php
var dockerRunnerSource string

//go:embed php/docker-stop.php
var dockerStopSource string

//go:embed php/scan-symbols.php
var scanSymbolsSource string

// wslSupervisor は WSL 内で PHP を新しいプロセスグループとして起動し、
// coreutils の timeout で実行時間を制限する。
const wslSupervisor = `PHP_WORKBENCH_GROUP=$$; export PHP_WORKBENCH_GROUP; exec timeout --signal=KILL "$1" "$2" -d display_errors=stderr -d log_errors=0 -d html_errors=0 -r "$3"`

// barePHPSource は php -r に渡すため先頭の <?php を取り除く。
func barePHPSource(source string) string {
	return strings.TrimLeft(strings.TrimPrefix(source, "<?php"), " \t\r\n")
}

// phpArgs は PHP テンプレートを実行する php コマンドの引数を返す。
func phpArgs(source string) []string {
	return []string{
		"-d", "display_errors=stderr",
		"-d", "log_errors=0",
		"-d", "html_errors=0",
		"-r", barePHPSource(source),
	}
}

func distributionArgs(distribution string) []string {
	if distribution == "" {
		return nil
	}
	return []string{"--distribution", distribution}
}
