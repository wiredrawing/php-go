package inputter

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"phpgo/config"
	"phpgo/runner"
	"phpgo/wiredrawing"
)

const gray = "90"

// Session は実行先・実行条件と実行方式を保持する。
type Session struct {
	Settings runner.Settings
	// Mode は実行方式: auto・repl（入力を蓄積して毎回全体を実行）・once（入力ごとに1回だけ実行）
	Mode string
	// Eval は once での実行モード: code・expression（式の値を表示）
	Eval string
	// localProject は接続先を local に戻したときのプロジェクト（空ならカレントディレクトリ）
	localProject string

	symMu        sync.RWMutex
	symbols      runner.ProjectSymbols
	symbolsKey   string
	activeSymKey string
	scanSymFn    func(runner.Settings) (runner.ProjectSymbols, error)
}

// Validate は実行方式と実行モードの値を確認する。
func (s *Session) Validate() error {
	if s.Mode == "" {
		s.Mode = "auto"
	}
	if s.Eval == "" {
		s.Eval = "code"
	}
	if !inList(s.Mode, "auto", "repl", "once") {
		return errors.New("実行方式は auto・repl・once のいずれかを指定してください。")
	}
	if !inList(s.Eval, "code", "expression") {
		return errors.New("実行モードは code・expression のいずれかを指定してください。")
	}
	return nil
}

// EffectiveMode は実際に使う実行方式。auto の場合、ローカルの通常の PHP は repl、
// Laravel・WSL・Docker は once にする（毎回全体を実行し直すと Tinker の起動や
// DB への書き込みなどが入力のたびに繰り返されるため）。
func (s *Session) EffectiveMode() string {
	if s.Mode == "repl" || s.Mode == "once" {
		return s.Mode
	}
	if s.Settings.Target == "local" && runner.ResolveRuntime(s.Settings) == "php" {
		return "repl"
	}
	return "once"
}

func modeDescription(mode string) string {
	if mode == "repl" {
		return "repl（入力を蓄積して毎回全体を実行）"
	}
	return "once（入力ごとに1回だけ実行）"
}

// Notice は設定変更時の補足メッセージ。
type Notice struct {
	Text    string
	Warning bool
}

// TargetLabel は表示用の接続先ラベルを返す。
func (s *Session) TargetLabel() string {
	st := s.Settings
	switch st.Target {
	case "wsl":
		return "wsl:" + st.WslDistribution
	case "docker":
		label := "docker:" + st.DockerContainer
		if st.DockerHost == "wsl" {
			label += "（WSL内のdocker）"
		}
		return label
	}
	return "local"
}

// RuntimeLabel は表示用の実行環境ラベルを返す。
func (s *Session) RuntimeLabel() string {
	r := runner.ResolveRuntime(s.Settings)
	if r == "auto" {
		return "auto（実行時に判定）"
	}
	if s.Settings.Runtime == "auto" {
		return "auto → " + r
	}
	return r
}

// ProjectLabel は表示用のプロジェクトラベルを返す。
func (s *Session) ProjectLabel() string {
	if s.Settings.Project == "" {
		switch s.Settings.Target {
		case "docker":
			return "（コンテナの作業ディレクトリ）"
		case "wsl":
			return "（project 未指定: :set project /home/user/app などで指定）"
		}
	}
	return s.Settings.Project
}

// PrintSummary は実行先と実行方式を表示する。
func (s *Session) PrintSummary() {
	mode := modeDescription(s.EffectiveMode())
	if s.Mode == "auto" {
		mode = "auto → " + mode
	}
	fmt.Println(config.ColorWrapping(config.Cyan, fmt.Sprintf("[実行先] %s  %s  実行環境: %s",
		s.TargetLabel(), s.ProjectLabel(), s.RuntimeLabel())))
	fmt.Println(config.ColorWrapping(config.Cyan, fmt.Sprintf("[実行方式] %s  時間制限: %d秒  出力上限: %s",
		mode, s.Settings.ExecutionTimeout(), LimitLabel(s.Settings.OutputLimitMB))))
}

// LimitLabel は出力上限の表示用文字列を返す。
func LimitLabel(mb int) string {
	if mb == 0 {
		return "なし"
	}
	return strconv.Itoa(mb) + "MB"
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func orDash(v string) string {
	if v == "" {
		return "-"
	}
	return v
}

// ConfigRows はすべての設定項目を :set で使う名前と値の組で返す。
func (s *Session) ConfigRows() [][2]string {
	st := s.Settings
	return [][2]string{
		{"mode", s.Mode + "（実効: " + s.EffectiveMode() + "）"},
		{"eval", s.Eval},
		{"target", st.Target},
		{"project", s.ProjectLabel()},
		{"runtime", s.RuntimeLabel()},
		{"bootstrap", orDash(st.Bootstrap)},
		{"autoload", onOff(st.Autoload)},
		{"timeout", strconv.Itoa(st.ExecutionTimeout()) + "秒"},
		{"output-limit", LimitLabel(st.OutputLimitMB)},
		{"php", st.PhpPath},
		{"wsl-distro", orDash(st.WslDistribution)},
		{"wsl-php", st.WslPhpPath},
		{"docker-host", st.DockerHost},
		{"docker-context", orDash(st.DockerContext)},
		{"docker-container", orDash(st.DockerContainer)},
		{"docker-php", st.DockerPhpPath},
		{"docker-user", orDash(st.DockerUser)},
		{"trust", onOff(st.EffectiveTrust())},
	}
}

// PrintConfig はすべての設定項目を :set で使う名前とともに表示する。
func (s *Session) PrintConfig() {
	for _, row := range s.ConfigRows() {
		fmt.Printf("  %-17s %s\n", row[0], row[1])
	}
}

func printCommandHelp() {
	lines := []string{
		"[コマンド]（「:」で始まる行は Enter だけで確定します）",
		":config                 現在の設定を表示します.",
		":set <項目> <値>        設定を変更します（例: :set target docker / :set project /var/www/html）.",
		"                        項目: target, project, runtime, bootstrap, autoload, timeout, output-limit, php,",
		"                              wsl-distro, wsl-php, docker-host, docker-context, docker-container,",
		"                              docker-php, docker-user, trust, eval, mode",
		"                        値を省略すると空にします（例: :set bootstrap）.",
		":mode [auto|repl|once]  実行方式を表示・変更します.",
		"                        repl: 入力を蓄積して毎回全体を実行し、新しい出力だけを表示します.",
		"                        once: 入力ごとに新しいPHPプロセスで1回だけ実行します（変数は保持しません）.",
		"                        auto: ローカルの通常のPHPは repl、Laravel・WSL・Docker は once.",
		":symbols [reload]       検出済みの補完シンボル（Model / Controller / Request 等）を表示・再読込します.",
		":containers             起動中の Docker コンテナを一覧表示します.",
		"Ctrl + C                実行中の処理（PHPと子プロセス）を停止します.",
	}
	fmt.Println(config.ColorWrapping(config.Yellow, strings.Join(lines, "\n")))
}

// HandleCommand は「:」で始まるコマンドを処理する。
func (s *Session) HandleCommand(line string) {
	fields := strings.Fields(line)
	switch fields[0] {
	case ":help", ":h", ":?":
		printCommandHelp()
	case ":config", ":settings":
		s.PrintConfig()
	case ":mode":
		if len(fields) == 1 {
			s.PrintSummary()
			return
		}
		s.apply("mode", fields[1])
	case ":set":
		rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), ":set"))
		if rest == "" {
			s.PrintConfig()
			return
		}
		key, value, _ := strings.Cut(rest, " ")
		s.apply(key, unquote(strings.TrimSpace(value)))
	case ":symbols":
		forceReload := len(fields) >= 2 && (strings.EqualFold(fields[1], "reload") || strings.EqualFold(fields[1], "refresh"))
		s.PrintSymbols(forceReload)
	case ":containers":
		s.printContainers()
	default:
		fmt.Println(config.ColorWrapping(config.Red, "不明なコマンドです: "+fields[0]+"（:help で一覧を表示します）"))
	}
}

func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
		return v[1 : len(v)-1]
	}
	return v
}

func (s *Session) apply(key, value string) {
	before := s.EffectiveMode()
	if err := s.Set(key, value); err != nil {
		fmt.Println(config.ColorWrapping(config.Red, err.Error()))
		return
	}
	fmt.Println(config.ColorWrapping(config.Green, "設定しました。"))
	s.PrintSummary()
	if before == "repl" && s.EffectiveMode() == "once" {
		fmt.Println(config.ColorWrapping(gray, "once では蓄積した入力は使いません（repl に戻すと再び使います）。"))
	}
	s.RefreshSymbolsIfNeeded()
}

func parseBool(v string) (bool, error) {
	switch strings.ToLower(v) {
	case "on", "true", "1", "yes":
		return true, nil
	case "off", "false", "0", "no":
		return false, nil
	}
	return false, errors.New("on・off のいずれかを指定してください。")
}

// Set は設定項目を1つ変更し、補足メッセージを標準出力に表示する。検証に失敗した場合は変更しない。
func (s *Session) Set(key, value string) error {
	notices, err := s.SetWithNotices(key, value)
	if err != nil {
		return err
	}
	for _, n := range notices {
		color := gray
		if n.Warning {
			color = config.Yellow
		}
		fmt.Println(config.ColorWrapping(color, n.Text))
	}
	return nil
}

// SetWithNotices は設定項目を1つ変更し、標準出力には書かずに補足メッセージを返す。
// 検証に失敗した場合は変更しない。
func (s *Session) SetWithNotices(key, value string) ([]Notice, error) {
	next := s.Settings
	var err error
	switch key {
	case "mode":
		if !inList(value, "auto", "repl", "once") {
			return nil, errors.New("実行方式は auto・repl・once のいずれかを指定してください。")
		}
		s.Mode = value
		return nil, nil
	case "eval":
		if !inList(value, "code", "expression") {
			return nil, errors.New("実行モードは code・expression のいずれかを指定してください。")
		}
		s.Eval = value
		return nil, nil
	case "target":
		next.Target = value
		// プロジェクトのパスは接続先ごとに意味が違うため、切り替えたら初期値に戻す
		// （docker はコンテナの作業ディレクトリ、wsl は未指定、local は元のフォルダー）
		if value != s.Settings.Target {
			next.Project = ""
			if value == "local" {
				next.Project = s.localProject
			}
		}
	case "project":
		next.Project = value
	case "runtime":
		next.Runtime = value
	case "bootstrap":
		next.Bootstrap = value
	case "autoload":
		next.Autoload, err = parseBool(value)
	case "timeout":
		next.Timeout, err = strconv.Atoi(value)
		if err == nil && (next.Timeout < 1 || next.Timeout > 300) {
			err = errors.New("実行時間の上限は1〜300秒で指定してください。")
		}
	case "output-limit":
		next.OutputLimitMB, err = strconv.Atoi(value)
	case "php":
		next.PhpPath = value
	case "wsl-distro":
		next.WslDistribution = value
	case "wsl-php":
		next.WslPhpPath = value
	case "docker-host":
		next.DockerHost = value
	case "docker-context":
		next.DockerContext = value
	case "docker-container":
		next.DockerContainer = value
	case "docker-php":
		next.DockerPhpPath = value
	case "docker-user":
		next.DockerUser = value
	case "trust":
		next.TrustProject, err = parseBool(value)
	default:
		return nil, errors.New("不明な設定項目です: " + key + "（:set で一覧を表示します）")
	}
	if err != nil {
		var numErr *strconv.NumError
		if errors.As(err, &numErr) {
			return nil, errors.New(key + " には整数を指定してください。")
		}
		return nil, err
	}
	normalized, err := next.Normalized()
	if err != nil {
		return nil, err
	}
	var notices []Notice
	// 信頼設定は接続先に結び付ける。接続先が変わったら解除する（Rust版と同じ）。
	if key != "trust" && s.Settings.TrustProject && normalized.Key() != s.Settings.Key() {
		normalized.TrustProject = false
		normalized.TrustedKey = ""
		notices = append(notices, Notice{
			Text:    "接続先が変わったため信頼設定を解除しました（必要なら :set trust on）。",
			Warning: true,
		})
	}
	if key == "target" && normalized.Target != s.Settings.Target {
		if s.Settings.Target == "local" {
			s.localProject = s.Settings.Project
		}
		if normalized.Project != s.Settings.Project {
			notices = append(notices, Notice{
				Text: "project を接続先の初期値に戻しました（:set project で変更できます）。",
			})
		}
	}
	s.Settings = normalized
	return notices, nil
}

func (s *Session) printContainers() {
	containers, ctx, err := runner.ListContainers(s.Settings)
	if err != nil {
		fmt.Println(config.ColorWrapping(config.Red, err.Error()))
		return
	}
	fmt.Println(config.ColorWrapping(config.Cyan, "Docker context: "+ctx))
	if len(containers) == 0 {
		fmt.Println("  起動中のコンテナはありません。")
		return
	}
	for _, c := range containers {
		fmt.Printf("  %-32s %-14s %s\n", c.Name, c.ID, c.Image)
	}
	fmt.Println(config.ColorWrapping(gray, ":set docker-container <名前> で実行先にします（nginx や DB のコンテナでは実行できません）。"))
}

// stderrColor は致命的なエラーを赤、それ以外（警告など）を黄色にする。
func stderrColor(b []byte) string {
	for _, word := range []string{"Fatal error", "Parse error", "Uncaught"} {
		if bytes.Contains(b, []byte(word)) {
			return config.Red
		}
	}
	return config.Yellow
}

// RunOnce は入力を新しい PHP プロセスで1回だけ実行する（once モード）。
// 正常終了した場合に true を返す。
func (s *Session) RunOnce(code string) bool {
	printer := &wiredrawing.ConsolePrinter{}
	out := runner.Output{
		Stdout: func(b []byte) { printer.Write(0, config.Blue, b) },
		Stderr: func(b []byte) { printer.Write(1, stderrColor(b), b) },
	}
	res, err := runner.Execute(s.Settings, code, s.Eval, out, nil)
	printer.Finish()
	if err != nil {
		fmt.Println(config.ColorWrapping(config.Red, err.Error()))
		return false
	}
	info := fmt.Sprintf("(%s · %s · %.2fs)", res.Runtime, s.TargetLabel(), res.Duration.Seconds())
	if message := runner.Describe(res, s.Settings); message != "" {
		color := config.Red
		if res.Reason == runner.ReasonStopped {
			color = config.Yellow
		}
		fmt.Println(config.ColorWrapping(color, message) + " " + config.ColorWrapping(gray, info))
		return false
	}
	fmt.Println(config.ColorWrapping(gray, info))
	return true
}

func inList(v string, candidates ...string) bool {
	for _, c := range candidates {
		if v == c {
			return true
		}
	}
	return false
}

// SetScanSymbolsFunc はテスト用にプロジェクトシンボル収集関数を差し替える。
func (s *Session) SetScanSymbolsFunc(fn func(runner.Settings) (runner.ProjectSymbols, error)) {
	s.symMu.Lock()
	s.scanSymFn = fn
	s.symMu.Unlock()
}

func (s *Session) scanSymbols(settings runner.Settings) (runner.ProjectSymbols, error) {
	s.symMu.RLock()
	fn := s.scanSymFn
	s.symMu.RUnlock()
	if fn != nil {
		return fn(settings)
	}
	return runner.ScanProjectSymbols(settings)
}

func (s *Session) currentSymbolsKey() string {
	return s.Settings.Key() + "|" + s.Settings.Runtime
}

// ProjectSymbols は現在読み込まれているプロジェクト補完シンボルをスレッドセーフに返す。
func (s *Session) ProjectSymbols() runner.ProjectSymbols {
	s.symMu.RLock()
	defer s.symMu.RUnlock()
	return s.symbols
}

// IsLaravelMode は現在の設定または検出済みシンボルから Laravel モードか判定する。
func (s *Session) IsLaravelMode() bool {
	if runner.ResolveRuntime(s.Settings) == "laravel" {
		return true
	}
	if s.Settings.Runtime != "php" && s.ProjectSymbols().IsLaravel {
		return true
	}
	return false
}

// InitSymbols は現在の接続先に応じて補完用プロジェクトシンボルを読み込む。
// local は起動直後から補完できるよう軽量スキャンを同期実行し、wsl / docker は非同期実行する。
func (s *Session) InitSymbols() {
	key := s.currentSymbolsKey()
	s.symMu.Lock()
	s.activeSymKey = key
	loaded := s.symbolsKey == key
	s.symMu.Unlock()
	if loaded {
		return
	}
	settings := s.Settings
	if settings.Target == "local" {
		if sym, err := s.scanSymbols(settings); err == nil {
			s.symMu.Lock()
			if s.activeSymKey == key {
				s.symbols = sym
				s.symbolsKey = key
			}
			s.symMu.Unlock()
		}
		return
	}
	go s.scanSymbolsAsync(key, settings)
}

func (s *Session) scanSymbolsAsync(key string, settings runner.Settings) {
	sym, err := s.scanSymbols(settings)
	if err != nil {
		return
	}
	s.symMu.Lock()
	if s.activeSymKey == key {
		s.symbols = sym
		s.symbolsKey = key
	}
	s.symMu.Unlock()
}

// RefreshSymbolsIfNeeded は接続先やプロジェクト設定が変わった場合に補完シンボルを再読込する。
func (s *Session) RefreshSymbolsIfNeeded() {
	key := s.currentSymbolsKey()
	s.symMu.Lock()
	s.activeSymKey = key
	if s.symbolsKey == key {
		s.symMu.Unlock()
		return
	}
	s.symbols = runner.ProjectSymbols{}
	s.symbolsKey = ""
	s.symMu.Unlock()

	s.InitSymbols()
}

// ReloadSymbolsSync は補完シンボルを同期的に再スキャンして結果をキャッシュへ反映する。
func (s *Session) ReloadSymbolsSync() (runner.ProjectSymbols, error) {
	key := s.currentSymbolsKey()
	s.symMu.Lock()
	s.activeSymKey = key
	s.symMu.Unlock()

	sym, err := s.scanSymbols(s.Settings)
	if err != nil {
		return runner.ProjectSymbols{}, err
	}
	s.symMu.Lock()
	if s.activeSymKey == key {
		s.symbols = sym
		s.symbolsKey = key
	}
	s.symMu.Unlock()
	return sym, nil
}

// FormatSymbolsText は検出済み補完シンボル一覧をカテゴリ別の整形テキストとして返す。
func (s *Session) FormatSymbolsText() string {
	sym := s.ProjectSymbols()
	var b strings.Builder
	title := "[補完シンボル一覧]"
	if s.IsLaravelMode() {
		title = "[Laravel 補完シンボル一覧]"
	}
	b.WriteString(config.ColorWrapping(config.Cyan, title) + "\n")
	if len(sym.Classes) == 0 {
		b.WriteString(config.ColorWrapping(gray, "  プロジェクト固有のクラスは見つかりませんでした（PHP 標準・Laravel 組み込み候補は利用できます）。") + "\n")
		b.WriteString(config.ColorWrapping(gray, "  :symbols reload で再スキャンできます。"))
		return b.String()
	}

	categoryOrder := []struct {
		key   string
		label string
	}{
		{"model", "Models"},
		{"controller", "Controllers"},
		{"request", "Requests"},
		{"resource", "Resources"},
		{"service", "Services"},
		{"job", "Jobs"},
		{"event", "Events"},
		{"listener", "Listeners"},
		{"policy", "Policies"},
		{"mail", "Mail"},
		{"notification", "Notifications"},
		{"command", "Commands"},
		{"middleware", "Middleware"},
		{"rule", "Rules"},
		{"provider", "Providers"},
		{"facade", "Facades"},
		{"enum", "Enums"},
		{"interface", "Interfaces"},
		{"trait", "Traits"},
		{"class", "Classes"},
	}

	grouped := make(map[string][]runner.SymbolClass)
	for _, cls := range sym.Classes {
		grouped[cls.Category] = append(grouped[cls.Category], cls)
	}
	for _, cat := range categoryOrder {
		list := grouped[cat.key]
		if len(list) == 0 {
			continue
		}
		b.WriteString("\n" + config.ColorWrapping(config.Cyan, fmt.Sprintf("%s (%d)", cat.label, len(list))) + "\n")
		for _, cls := range list {
			b.WriteString(fmt.Sprintf("  %-26s %s\n", cls.Name, config.ColorWrapping(gray, cls.FQCN)))
		}
	}
	b.WriteString("\n" + config.ColorWrapping(gray, ":symbols reload で再スキャン / Tab・Ctrl+Space で補完候補を表示できます。"))
	return b.String()
}

// PrintSymbols は :symbols [reload] コマンドの結果を標準出力へ表示する。
func (s *Session) PrintSymbols(forceReload bool) {
	s.symMu.RLock()
	needLoad := forceReload || s.symbolsKey != s.currentSymbolsKey()
	s.symMu.RUnlock()

	if needLoad {
		if _, err := s.ReloadSymbolsSync(); err != nil {
			fmt.Println(config.ColorWrapping(config.Red, fmt.Sprintf("シンボル取得に失敗しました: %v", err)))
			return
		}
	}
	fmt.Println(s.FormatSymbolsText())
}
