package runner

import (
	"errors"
	"path/filepath"
	"strings"
)

// plan は1回の実行で起動するコマンドと、標準入力で渡すペイロード。
type plan struct {
	executable      string
	args            []string
	cwd             string
	payload         map[string]any
	runtime         string
	marker          string // WSL・Docker の制御行マーカー（local は空）
	docker          *dockerConn
	dockerFromCache bool
}

func newMarker() string {
	return "__PHP_WORKBENCH_" + newRandomID() + "__"
}

// buildPlan は Rust版の runtime::plan と同じ手順でコマンドを組み立てる。
// ユーザーのコードはコマンドライン引数に含めず、ペイロードとして標準入力で渡す。
func buildPlan(s Settings, code, mode string, useDockerCache bool) (*plan, error) {
	if strings.TrimSpace(code) == "" {
		return nil, errors.New("PHPコードを入力してください。")
	}
	if !oneOf(s.Runtime, "auto", "php", "laravel") || !oneOf(s.Target, "local", "wsl", "docker") {
		return nil, errors.New("実行環境の指定が不正です。")
	}
	if !oneOf(mode, "code", "expression") {
		return nil, errors.New("実行モードの指定が不正です。")
	}
	payload := map[string]any{
		"code":         code,
		"mode":         mode,
		"bootstrap":    s.Bootstrap,
		"autoload":     s.Autoload,
		"trustProject": s.EffectiveTrust(),
	}
	switch s.Target {
	case "docker":
		return buildDockerPlan(s, payload, useDockerCache)
	case "wsl":
		project, distro, err := NormalizeWSL(s.Project, s.WslDistribution)
		if err != nil {
			return nil, err
		}
		php := strings.TrimSpace(s.WslPhpPath)
		if strings.HasPrefix(php, "-") || strings.ContainsAny(php, "\x00\r\n") {
			return nil, errors.New("WSL内のPHP実行ファイルを指定してください。")
		}
		if php == "" {
			php = "php"
		}
		marker := newMarker()
		payload["project"] = project
		payload["runtime"] = s.Runtime
		payload["protocolMarker"] = marker
		payload["sources"] = map[string]string{"php": phpRunnerSource, "laravel": laravelRunnerSource}
		args := distributionArgs(distro)
		args = append(args,
			"--cd", project,
			"--exec", "setsid", "--wait", "sh", "-c", wslSupervisor, "php-workbench",
			itoa(s.ExecutionTimeout()), php, barePHPSource(wslRunnerSource))
		return &plan{executable: "wsl.exe", args: args, payload: payload, runtime: s.Runtime, marker: marker}, nil
	default:
		dir := s.Project
		if !isDir(dir) {
			return nil, errors.New("プロジェクトフォルダーが見つかりません: " + dir)
		}
		if s.Bootstrap != "" {
			bootstrap := s.Bootstrap
			if !filepath.IsAbs(bootstrap) {
				bootstrap = filepath.Join(dir, bootstrap)
			}
			if !isFile(bootstrap) {
				return nil, errors.New("初期化ファイルが見つかりません: " + s.Bootstrap)
			}
		}
		laravel := isLaravelProject(dir)
		if s.Runtime == "laravel" && !laravel {
			return nil, errors.New("Laravelプロジェクトのルート（artisan と bootstrap/app.php があるフォルダー）を指定してください。")
		}
		runtime := s.Runtime
		if runtime == "auto" {
			runtime = "php"
			if laravel {
				runtime = "laravel"
			}
		}
		if runtime == "laravel" && !isFile(filepath.Join(dir, "vendor", "autoload.php")) {
			return nil, errors.New("依存パッケージが見つかりません。対象プロジェクトで composer install を実行してください。")
		}
		source := phpRunnerSource
		if runtime == "laravel" {
			source = laravelRunnerSource
		}
		php := s.PhpPath
		if strings.TrimSpace(php) == "" {
			php = "php"
		}
		return &plan{executable: php, args: phpArgs(source), cwd: dir, payload: payload, runtime: runtime}, nil
	}
}

func buildDockerPlan(s Settings, payload map[string]any, useCache bool) (*plan, error) {
	d, fromCache, err := connectDocker(s, true, useCache)
	if err != nil {
		return nil, err
	}
	project := s.Project
	if project == "" {
		project = d.workingDir
	}
	marker := newMarker()
	payload["project"] = project
	payload["runtime"] = s.Runtime
	payload["protocolMarker"] = marker
	payload["runId"] = d.runID
	payload["timeout"] = s.ExecutionTimeout()
	payload["stopSource"] = dockerStopSource
	payload["sources"] = map[string]string{"php": phpRunnerSource, "laravel": laravelRunnerSource}
	cmd := d.command(d.execArgs(dockerRunnerSource, project, true)...)
	return &plan{
		executable:      cmd.Path,
		args:            cmd.Args[1:],
		payload:         payload,
		runtime:         s.Runtime,
		marker:          marker,
		docker:          d,
		dockerFromCache: fromCache,
	}, nil
}
