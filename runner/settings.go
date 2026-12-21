package runner

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Settings は実行先と実行条件。項目は PHP Workbench（Rust版）の Settings に対応する。
type Settings struct {
	// Target は接続先: local（Windows/ローカル）・wsl・docker
	Target string
	// Project はプロジェクトフォルダー。local はこのフォルダーで PHP を実行する。
	// wsl・docker では Linux 側の絶対パス。docker で空の場合はコンテナの WorkingDir を使う。
	Project string
	// Runtime は実行環境: auto（自動判定）・php・laravel
	Runtime string
	// Bootstrap は実行前に読み込む初期化ファイル（プロジェクトからの相対パスも可）
	Bootstrap string
	// Autoload が true なら vendor/autoload.php があれば読み込む（通常の PHP のみ）
	Autoload bool
	// Timeout は実行時間の上限（秒）。1〜300 に丸める。
	Timeout int
	// OutputLimitMB は標準出力と標準エラーの合計の上限（MB）。0 は上限なし。
	OutputLimitMB int
	// PhpPath はローカルの PHP 実行ファイル
	PhpPath string

	WslDistribution string
	WslPhpPath      string

	// DockerHost は Docker CLI の場所: local（この OS の docker）・wsl（WSL 内の docker）
	DockerHost      string
	DockerContext   string
	DockerContainer string
	DockerPhpPath   string
	DockerUser      string

	// TrustProject は Laravel の Restricted Mode を解除して実行するかどうか。
	// TrustedKey と現在の接続先が一致する場合だけ有効になる。
	TrustProject bool
	TrustedKey   string
}

// DefaultSettings は Rust版と同じ初期値を返す。
func DefaultSettings() Settings {
	return Settings{
		Target:        "local",
		Runtime:       "auto",
		Autoload:      true,
		Timeout:       30,
		OutputLimitMB: 1,
		PhpPath:       "php",
		WslPhpPath:    "php",
		DockerHost:    "local",
		DockerPhpPath: "php",
	}
}

// ExecutionTimeout は 1〜300 秒に丸めた実行時間の上限。
func (s Settings) ExecutionTimeout() int {
	if s.Timeout < 1 {
		return 1
	}
	if s.Timeout > 300 {
		return 300
	}
	return s.Timeout
}

// OutputLimitBytes は出力上限のバイト数。0 は上限なし。
func (s Settings) OutputLimitBytes() (int, error) {
	if s.OutputLimitMB < 0 {
		return 0, errors.New("出力上限はMB単位の0以上の整数で指定してください。")
	}
	if s.OutputLimitMB > 1024*1024 {
		return 0, errors.New("出力上限の値が大きすぎます。MB単位の整数を指定してください。")
	}
	return s.OutputLimitMB * 1024 * 1024, nil
}

// Key は信頼設定を結び付ける接続先の識別子。
func (s Settings) Key() string {
	var parts []string
	if s.Target == "docker" {
		parts = []string{s.Target, s.DockerHost, strings.ToLower(s.WslDistribution),
			s.DockerContext, s.DockerContainer, s.DockerUser, s.Project}
	} else {
		distribution := ""
		if s.Target == "wsl" {
			distribution = strings.ToLower(s.WslDistribution)
		}
		parts = []string{s.Target, distribution, s.Project}
	}
	b, _ := json.Marshal(parts)
	return string(b)
}

// EffectiveTrust は信頼設定が現在の接続先に対して有効かどうか。
func (s Settings) EffectiveTrust() bool {
	return s.TrustProject && s.TrustedKey != "" && s.TrustedKey == s.Key()
}

func invalidArg(value string) bool {
	return strings.HasPrefix(value, "-") || strings.ContainsAny(value, "\x00\r\n")
}

// Normalized は設定を検証し、正規化した設定を返す。
// TrustProject が true なら、正規化後の接続先に信頼設定を結び付ける。
func (s Settings) Normalized() (Settings, error) {
	if !oneOf(s.Target, "local", "wsl", "docker") {
		return s, errors.New("接続先の指定が不正です。local・wsl・docker のいずれかを指定してください。")
	}
	if !oneOf(s.Runtime, "auto", "php", "laravel") {
		return s, errors.New("実行環境の指定が不正です。auto・php・laravel のいずれかを指定してください。")
	}
	s.Timeout = s.ExecutionTimeout()
	if _, err := s.OutputLimitBytes(); err != nil {
		return s, err
	}
	if strings.TrimSpace(s.PhpPath) == "" {
		s.PhpPath = "php"
	}
	if strings.TrimSpace(s.WslPhpPath) == "" {
		s.WslPhpPath = "php"
	}
	if strings.TrimSpace(s.DockerPhpPath) == "" {
		s.DockerPhpPath = "php"
	}
	s.Bootstrap = strings.TrimSpace(s.Bootstrap)
	switch s.Target {
	case "local":
		project := strings.TrimSpace(s.Project)
		if project == "" {
			wd, err := os.Getwd()
			if err != nil {
				return s, err
			}
			project = wd
		}
		abs, err := filepath.Abs(project)
		if err != nil {
			return s, err
		}
		s.Project = abs
	case "wsl":
		if strings.TrimSpace(s.Project) == "" {
			// プロジェクトは実行時に確認する（接続先を切り替えてから指定できるように）
			if _, distribution, err := NormalizeWSL("/", s.WslDistribution); err != nil {
				return s, err
			} else {
				s.Project, s.WslDistribution = "", distribution
			}
		} else {
			project, distribution, err := NormalizeWSL(s.Project, s.WslDistribution)
			if err != nil {
				return s, err
			}
			s.Project, s.WslDistribution = project, distribution
		}
		if s.TrustProject && s.WslDistribution == "" {
			return s, errors.New("信頼設定を使う場合は、WSLディストリビューション名を指定してください。")
		}
	case "docker":
		if !oneOf(s.DockerHost, "local", "wsl") {
			return s, errors.New("Dockerの接続方法が不正です。local・wsl のいずれかを指定してください。")
		}
		for _, value := range []string{s.DockerContext, s.DockerContainer, s.DockerPhpPath, s.DockerUser, s.WslDistribution} {
			if invalidArg(value) {
				return s, errors.New("Docker接続設定に不正な文字が含まれています。")
			}
		}
		s.Project = strings.TrimSpace(s.Project)
		if s.Project != "" && (!strings.HasPrefix(s.Project, "/") || strings.ContainsAny(s.Project, "\x00\r\n\\")) {
			return s, errors.New("コンテナ内の絶対パス（例：/var/www/html）を指定してください。")
		}
		// 信頼設定は接続先を確定してから結び付ける（Rust版と同じ条件）
		if s.TrustProject && (s.DockerContext == "" || (s.DockerHost == "wsl" && s.WslDistribution == "")) {
			return s, errors.New("Dockerで信頼設定を使う場合は、docker-context（WSLのDockerでは wsl-distro も）を指定してください。")
		}
	}
	if s.TrustProject {
		s.TrustedKey = s.Key()
	} else {
		s.TrustedKey = ""
	}
	return s, nil
}

// NormalizeWSL は \\wsl.localhost\Distro\path や \\wsl$\Distro\path を
// Linux の絶対パスとディストリビューション名に変換する。
func NormalizeWSL(project, distribution string) (string, string, error) {
	project = strings.TrimSpace(project)
	distro := strings.TrimSpace(distribution)
	lower := strings.ToLower(project)
	start := 0
	if strings.HasPrefix(lower, `\\wsl.localhost\`) {
		start = len(`\\wsl.localhost\`)
	} else if strings.HasPrefix(lower, `\\wsl$\`) {
		start = len(`\\wsl$\`)
	}
	if start > 0 {
		rest := project[start:]
		found, suffix, _ := strings.Cut(rest, `\`)
		if found == "" {
			return "", "", errors.New("WSLディストリビューション名を指定してください。")
		}
		if distro != "" && !strings.EqualFold(distro, found) {
			return "", "", errors.New("WSLパスとディストリビューション名が一致しません。")
		}
		distro = found
		project = "/" + strings.ReplaceAll(suffix, `\`, "/")
	}
	if !strings.HasPrefix(project, "/") || strings.HasPrefix(project, "//") || strings.ContainsAny(project, "\x00\r\n\\") {
		return "", "", errors.New("WSLのプロジェクトは /home/user/project などのLinux絶対パスで指定してください。")
	}
	if strings.ContainsAny(distro, "\x00\r\n\\/") || distro == "." || distro == ".." {
		return "", "", errors.New("WSLディストリビューション名が不正です。")
	}
	return project, distro, nil
}

// ResolveRuntime は実際に使う実行環境を返す。local では auto を
// artisan と bootstrap/app.php の有無で判定する。wsl・docker の auto は
// 実行時にリモート側で判定するため "auto" のまま返す。
func ResolveRuntime(s Settings) string {
	if s.Runtime != "auto" || s.Target != "local" {
		return s.Runtime
	}
	if isLaravelProject(s.Project) {
		return "laravel"
	}
	return "php"
}

func isLaravelProject(dir string) bool {
	return isFile(filepath.Join(dir, "artisan")) && isFile(filepath.Join(dir, "bootstrap", "app.php"))
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func oneOf(value string, candidates ...string) bool {
	for _, c := range candidates {
		if value == c {
			return true
		}
	}
	return false
}
