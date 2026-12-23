package runner

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

const (
	maxSymbolScanFiles = 2000
	maxSymbolFileBytes = 256 * 1024
)

// SymbolClass はプロジェクト内（Laravel の Model / Controller / Request 等を含む）から検出したクラス定義。
type SymbolClass struct {
	Name          string   `json:"name"`
	FQCN          string   `json:"fqcn"`
	Category      string   `json:"category"`
	Extends       string   `json:"extends,omitempty"`
	Methods       []string `json:"methods,omitempty"`
	StaticMethods []string `json:"staticMethods,omitempty"`
	Constants     []string `json:"constants,omitempty"`
	Properties    []string `json:"properties,omitempty"`
}

// ProjectSymbols はプロジェクトから検出した補完用シンボル情報。
type ProjectSymbols struct {
	IsLaravel bool          `json:"isLaravel"`
	Classes   []SymbolClass `json:"classes"`
}

// ScanProjectSymbols は現在の接続先（local / wsl / docker）のプロジェクトから
// 補完候補となる PHP / Laravel クラス（Model, Controller, Request, Service 等）を収集する。
// ユーザーコードは一切実行せず、ソースファイルの静的読み取りのみを行う。
func ScanProjectSymbols(s Settings) (ProjectSymbols, error) {
	switch s.Target {
	case "wsl":
		return scanSymbolsWSL(s)
	case "docker":
		return scanSymbolsDocker(s)
	default:
		return scanSymbolsLocal(s.Project)
	}
}

func scanSymbolsWSL(s Settings) (ProjectSymbols, error) {
	if strings.TrimSpace(s.Project) == "" {
		return ProjectSymbols{}, nil
	}
	project, distro, err := NormalizeWSL(s.Project, s.WslDistribution)
	if err != nil {
		return ProjectSymbols{}, err
	}
	php := strings.TrimSpace(s.WslPhpPath)
	if php == "" {
		php = "php"
	}
	if invalidArg(php) {
		return ProjectSymbols{}, nil
	}
	args := distributionArgs(distro)
	args = append(args, "--cd", project, "--exec", php)
	args = append(args, phpArgs(scanSymbolsSource)...)
	out, err := capture(exec.Command("wsl.exe", args...))
	if err != nil {
		return ProjectSymbols{}, err
	}
	return parseSymbolsJSON(out)
}

func scanSymbolsDocker(s Settings) (ProjectSymbols, error) {
	if strings.TrimSpace(s.DockerContainer) == "" {
		return ProjectSymbols{}, nil
	}
	conn, _, err := connectDocker(s, true, true)
	if err != nil {
		return ProjectSymbols{}, err
	}
	project := s.Project
	if project == "" {
		project = conn.workingDir
	}
	args := conn.execArgs(scanSymbolsSource, project, false)
	out, err := capture(conn.command(args...))
	if err != nil {
		return ProjectSymbols{}, err
	}
	return parseSymbolsJSON(out)
}

func parseSymbolsJSON(raw string) (ProjectSymbols, error) {
	var sym ProjectSymbols
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return sym, nil
	}
	if start := strings.IndexByte(trimmed, '{'); start > 0 {
		trimmed = trimmed[start:]
	}
	if err := json.Unmarshal([]byte(trimmed), &sym); err != nil {
		return ProjectSymbols{}, err
	}
	return sym, nil
}

var (
	reNamespace  = regexp.MustCompile(`(?m)^\s*namespace\s+([A-Za-z0-9_\\]+)\s*[;{]`)
	reClassDecl  = regexp.MustCompile(`(?m)^\s*(?:(?:final|abstract|readonly)\s+)*(class|interface|trait|enum)\s+([A-Za-z_][A-Za-z0-9_]*)(?:\s*:\s*[A-Za-z_]+)?(?:\s+extends\s+([A-Za-z0-9_\\]+))?(?:\s+implements\s+([A-Za-z0-9_\\,\s]+))?`)
	reFuncDecl   = regexp.MustCompile(`(?m)^\s*((?:(?:public|protected|private|static|final|abstract)\s+)*)function\s+&?\s*([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	reConstDecl  = regexp.MustCompile(`(?m)^\s*(?:(public|protected|private)\s+)?const\s+(?:[A-Za-z0-9_\\|?]+\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=`)
	reEnumCase   = regexp.MustCompile(`(?m)^\s*case\s+([A-Za-z_][A-Za-z0-9_]*)\b`)
	rePublicProp = regexp.MustCompile(`(?m)^\s*public\s+(?:readonly\s+)?(?:[?A-Za-z0-9_\\|]+\s+)?\$([A-Za-z_][A-Za-z0-9_]*)\b`)
	reFillable   = regexp.MustCompile(`(?s)\$fillable\s*=\s*\[([^\]]*)\]`)
	reStringItem = regexp.MustCompile(`['"]([A-Za-z_][A-Za-z0-9_]*)['"]`)
)

func scanSymbolsLocal(root string) (ProjectSymbols, error) {
	if strings.TrimSpace(root) == "" || !isDir(root) {
		return ProjectSymbols{}, nil
	}

	isLaravel := isLaravelProject(root)
	scanDirs := collectComposerPSR4Dirs(root, isLaravel)

	seenFQCN := make(map[string]struct{}, 64)
	var classes []SymbolClass
	scannedFiles := 0

	for _, rel := range scanDirs {
		absDir := filepath.Join(root, filepath.FromSlash(rel))
		if !isDir(absDir) {
			continue
		}
		_ = filepath.WalkDir(absDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				name := d.Name()
				switch name {
				case "vendor", "node_modules", "storage", ".git", "cache", "tests":
					return filepath.SkipDir
				}
				return nil
			}
			if scannedFiles >= maxSymbolScanFiles {
				return fs.SkipAll
			}
			if !strings.HasSuffix(strings.ToLower(d.Name()), ".php") {
				return nil
			}
			scannedFiles++
			info, statErr := d.Info()
			if statErr != nil || info.Size() <= 0 || info.Size() > maxSymbolFileBytes {
				return nil
			}
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return nil
			}
			cls, ok := parsePHPClassFile(string(data))
			if !ok {
				return nil
			}
			if _, dup := seenFQCN[cls.FQCN]; dup {
				return nil
			}
			seenFQCN[cls.FQCN] = struct{}{}
			classes = append(classes, cls)
			return nil
		})
		if scannedFiles >= maxSymbolScanFiles {
			break
		}
	}

	sort.Slice(classes, func(i, j int) bool {
		return classes[i].FQCN < classes[j].FQCN
	})

	return ProjectSymbols{
		IsLaravel: isLaravel,
		Classes:   classes,
	}, nil
}

func collectComposerPSR4Dirs(root string, isLaravel bool) []string {
	seen := make(map[string]struct{})
	var dirs []string
	addDir := func(p string) {
		p = strings.Trim(strings.ReplaceAll(strings.TrimSpace(p), `\`, "/"), "/")
		if p == "" || p == "." {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		dirs = append(dirs, p)
	}

	composerPath := filepath.Join(root, "composer.json")
	if data, err := os.ReadFile(composerPath); err == nil {
		var parsed struct {
			Autoload struct {
				PSR4 map[string]any `json:"psr-4"`
			} `json:"autoload"`
			AutoloadDev struct {
				PSR4 map[string]any `json:"psr-4"`
			} `json:"autoload-dev"`
		}
		if json.Unmarshal(data, &parsed) == nil {
			extract := func(m map[string]any) {
				for _, val := range m {
					switch v := val.(type) {
					case string:
						addDir(v)
					case []any:
						for _, item := range v {
							if s, ok := item.(string); ok {
								addDir(s)
							}
						}
					}
				}
			}
			extract(parsed.Autoload.PSR4)
			extract(parsed.AutoloadDev.PSR4)
		}
	}

	if isLaravel && isDir(filepath.Join(root, "app")) {
		addDir("app")
	}
	if len(dirs) == 0 {
		for _, fallback := range []string{"app", "src"} {
			if isDir(filepath.Join(root, fallback)) {
				addDir(fallback)
			}
		}
	}
	sort.Strings(dirs)
	return dirs
}

func parsePHPClassFile(src string) (SymbolClass, bool) {
	cm := reClassDecl.FindStringSubmatch(src)
	if cm == nil {
		return SymbolClass{}, false
	}

	kind := strings.ToLower(cm[1])
	name := cm[2]
	extends := strings.Trim(cm[3], `\`)
	implements := strings.TrimSpace(cm[4])

	namespace := ""
	if nm := reNamespace.FindStringSubmatch(src); nm != nil {
		namespace = strings.Trim(nm[1], `\`)
	}
	fqcn := name
	if namespace != "" {
		fqcn = namespace + `\` + name
	}

	methodSet := make(map[string]struct{})
	staticSet := make(map[string]struct{})
	for _, fm := range reFuncDecl.FindAllStringSubmatch(src, -1) {
		mods := strings.ToLower(fm[1])
		mName := fm[2]
		if strings.HasPrefix(mName, "__") {
			continue
		}
		if strings.Contains(mods, "private") || strings.Contains(mods, "protected") {
			continue
		}
		if strings.Contains(mods, "static") {
			staticSet[mName] = struct{}{}
		} else {
			methodSet[mName] = struct{}{}
		}
	}

	constSet := make(map[string]struct{})
	for _, cm := range reConstDecl.FindAllStringSubmatch(src, -1) {
		vis := strings.ToLower(cm[1])
		if vis == "private" || vis == "protected" {
			continue
		}
		constSet[cm[2]] = struct{}{}
	}
	if kind == "enum" {
		for _, em := range reEnumCase.FindAllStringSubmatch(src, -1) {
			constSet[em[1]] = struct{}{}
		}
	}

	propSet := make(map[string]struct{})
	for _, pm := range rePublicProp.FindAllStringSubmatch(src, -1) {
		propSet[pm[1]] = struct{}{}
	}
	if fm := reFillable.FindStringSubmatch(src); fm != nil {
		for _, item := range reStringItem.FindAllStringSubmatch(fm[1], -1) {
			propSet[item[1]] = struct{}{}
		}
	}

	category := classifyPHPSymbol(fqcn, name, extends, kind, implements)

	// Laravel Eloquent のローカルスコープ（scopeActive -> active）を補完候補へ追加
	if category == "model" {
		for mName := range methodSet {
			if len(mName) > 5 && strings.HasPrefix(mName, "scope") {
				r := rune(mName[5])
				if unicode.IsUpper(r) {
					scopeName := string(unicode.ToLower(r)) + mName[6:]
					staticSet[scopeName] = struct{}{}
					methodSet[scopeName] = struct{}{}
				}
			}
		}
	}

	return SymbolClass{
		Name:          name,
		FQCN:          fqcn,
		Category:      category,
		Extends:       extends,
		Methods:       sortedKeys(methodSet),
		StaticMethods: sortedKeys(staticSet),
		Constants:     sortedKeys(constSet),
		Properties:    sortedKeys(propSet),
	}, true
}

func classifyPHPSymbol(fqcn, name, extends, kind, implements string) string {
	switch kind {
	case "enum":
		return "enum"
	case "interface":
		return "interface"
	case "trait":
		return "trait"
	}

	nsLower := `\` + strings.ToLower(strings.Trim(fqcn, `\`)) + `\`
	extShort := extends
	if idx := strings.LastIndexByte(extShort, '\\'); idx >= 0 {
		extShort = extShort[idx+1:]
	}
	implLower := strings.ToLower(implements)

	switch {
	case strings.Contains(nsLower, `\models\`) || oneOf(extShort, "Model", "Authenticatable", "Pivot", "MorphPivot"):
		return "model"
	case strings.Contains(nsLower, `\controllers\`) || extShort == "Controller" || strings.HasSuffix(name, "Controller"):
		return "controller"
	case strings.Contains(nsLower, `\requests\`) || extShort == "FormRequest" || strings.HasSuffix(name, "Request"):
		return "request"
	case strings.Contains(nsLower, `\resources\`) || oneOf(extShort, "JsonResource", "ResourceCollection") || strings.HasSuffix(name, "Resource"):
		return "resource"
	case strings.Contains(nsLower, `\services\`) || strings.HasSuffix(name, "Service"):
		return "service"
	case strings.Contains(nsLower, `\jobs\`) || strings.Contains(implLower, "shouldqueue"):
		return "job"
	case strings.Contains(nsLower, `\events\`):
		return "event"
	case strings.Contains(nsLower, `\listeners\`):
		return "listener"
	case strings.Contains(nsLower, `\policies\`) || strings.HasSuffix(name, "Policy"):
		return "policy"
	case strings.Contains(nsLower, `\mail\`) || extShort == "Mailable":
		return "mail"
	case strings.Contains(nsLower, `\notifications\`) || extShort == "Notification":
		return "notification"
	case strings.Contains(nsLower, `\console\commands\`) || extShort == "Command":
		return "command"
	case strings.Contains(nsLower, `\middleware\`) || strings.HasSuffix(name, "Middleware"):
		return "middleware"
	case strings.Contains(nsLower, `\rules\`):
		return "rule"
	case strings.Contains(nsLower, `\providers\`) || extShort == "ServiceProvider":
		return "provider"
	case strings.Contains(nsLower, `\facades\`) || extShort == "Facade":
		return "facade"
	default:
		return "class"
	}
}

func sortedKeys(m map[string]struct{}) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
