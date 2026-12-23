package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"phpgo/runner"
	"phpgo/wiredrawing/inputter"
)

func createFakeLaravelProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write("artisan", "#!/usr/bin/env php\n")
	write("bootstrap/app.php", "<?php return new stdClass();\n")
	write("composer.json", `{"autoload":{"psr-4":{"App\\":"app/"}}}`)

	write("app/Models/User.php", `<?php
namespace App\Models;

use Illuminate\Database\Eloquent\Model;

class User extends Model
{
    public const STATUS_ACTIVE = 1;
    protected $fillable = ['name', 'email'];
    public function posts() {}
    public function scopeActive($q) {}
    public static function findByEmail(string $email) {}
}
`)
	write("app/Http/Controllers/UserController.php", `<?php
namespace App\Http\Controllers;

class UserController extends Controller
{
    public function index() {}
    public function store() {}
}
`)
	write("app/Http/Requests/StoreUserRequest.php", `<?php
namespace App\Http\Requests;

use Illuminate\Foundation\Http\FormRequest;

class StoreUserRequest extends FormRequest
{
    public function authorize(): bool { return true; }
    public function rules(): array { return []; }
}
`)
	write("app/Services/UserService.php", `<?php
namespace App\Services;

class UserService
{
    public function syncProfile() {}
}
`)
	return dir
}

func newLaravelTestApp(t *testing.T) *App {
	t.Helper()
	dir := createFakeLaravelProject(t)
	s := runner.DefaultSettings()
	s.Project = dir
	norm, err := s.Normalized()
	if err != nil {
		t.Fatal(err)
	}
	sess := &inputter.Session{Settings: norm, Mode: "once", Eval: "code"}
	if err := sess.Validate(); err != nil {
		t.Fatal(err)
	}
	app := New(sess, Options{})
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 32})
	return app
}

func typeString(app *App, s string) {
	for _, r := range s {
		app.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func findItem(items []completionItem, label string) (completionItem, bool) {
	for _, it := range items {
		if it.Label == label {
			return it, true
		}
	}
	return completionItem{}, false
}

func TestLaravelTinkerCompletionModelsControllersRequests(t *testing.T) {
	app := newLaravelTestApp(t)

	if !app.isLaravelMode() {
		t.Fatal("expected Laravel mode to be detected")
	}
	if len(app.ProjectSymbols().Classes) < 4 {
		t.Fatalf("expected >= 4 scanned Laravel classes, got %d", len(app.ProjectSymbols().Classes))
	}

	// "User" 入力で Model / Controller / Request / Service がすべて候補に出ること
	typeString(app, "User")
	if !app.comp.open {
		t.Fatal("expected completion popup to open automatically on 'User'")
	}
	uModel, ok := findItem(app.comp.items, "User")
	if !ok || uModel.Kind != compModel || uModel.InsertText != `App\Models\User` {
		t.Fatalf("expected User model candidate, got %+v (found=%v)", uModel, ok)
	}
	uCtrl, ok := findItem(app.comp.items, "UserController")
	if !ok || uCtrl.Kind != compController || uCtrl.InsertText != `App\Http\Controllers\UserController` {
		t.Fatalf("expected UserController candidate, got %+v (found=%v)", uCtrl, ok)
	}
	uReq, ok := findItem(app.comp.items, "StoreUserRequest")
	if !ok || uReq.Kind != compRequest || uReq.InsertText != `App\Http\Requests\StoreUserRequest` {
		t.Fatalf("expected StoreUserRequest candidate, got %+v (found=%v)", uReq, ok)
	}
	if _, ok := findItem(app.comp.items, "UserService"); !ok {
		t.Fatalf("expected UserService candidate, got %+v", app.comp.items)
	}

	// 先頭候補（User Model）を Tab で確定すると FQCN が挿入され、Ctrl+Z で元に戻せること
	app.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if app.comp.open {
		t.Fatal("expected completion popup to close after accepting class")
	}
	if app.EditorText() != `App\Models\User` {
		t.Fatalf("editor text = %q, want %q", app.EditorText(), `App\Models\User`)
	}
	app.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	if app.EditorText() != "User" {
		t.Fatalf("after undo: editor text = %q, want %q", app.EditorText(), "User")
	}

	// すでに use App\Models\User; がある場合は短縮名 User が挿入されること
	app.SetEditorText("use App\\Models\\User;\nUs")
	app.refreshCompletion(false)
	uImported, ok := findItem(app.comp.items, "User")
	if !ok || uImported.InsertText != "User" {
		t.Fatalf("expected short name InsertText when imported via use, got %+v (found=%v)", uImported, ok)
	}

	// "Request" で FormRequest が候補に出ること
	app.SetEditorText("")
	typeString(app, "Request")
	if !app.comp.open {
		t.Fatal("expected completion popup for 'Request'")
	}
	if _, ok := findItem(app.comp.items, "StoreUserRequest"); !ok {
		t.Fatalf("expected StoreUserRequest when typing 'Request', got %+v", app.comp.items)
	}
}

func TestLaravelStaticAndInstanceMemberCompletion(t *testing.T) {
	app := newLaravelTestApp(t)

	// Model:: で自前静的メソッド・スコープ・定数＋Eloquent 静的メソッドが出ること
	app.SetEditorText(`App\Models\User`)
	typeString(app, "::")
	if !app.comp.open {
		t.Fatal("expected completion popup immediately after '::'")
	}
	for _, want := range []string{"findByEmail(", "active(", "STATUS_ACTIVE", "all()", "where(", "find("} {
		if _, ok := findItem(app.comp.items, want); !ok {
			t.Fatalf("expected %q in User:: completions, got %+v", want, app.comp.items)
		}
	}

	// 型推論された $user-> で自前メソッド・$fillable プロパティ・Eloquent メソッドが出ること
	app.SetEditorText("$user = App\\Models\\User::first();\n$user")
	typeString(app, "->")
	if !app.comp.open {
		t.Fatal("expected completion popup immediately after '->'")
	}
	for _, want := range []string{"posts(", "email", "name", "save()", "toArray()"} {
		if _, ok := findItem(app.comp.items, want); !ok {
			t.Fatalf("expected %q in $user-> completions, got %+v", want, app.comp.items)
		}
	}

	// FormRequest 型推論: $req-> で rules / authorize / Laravel Request メソッドが出ること
	app.SetEditorText("$req = new App\\Http\\Requests\\StoreUserRequest();\n$req")
	typeString(app, "->")
	if !app.comp.open {
		t.Fatal("expected completion popup for $req->")
	}
	for _, want := range []string{"rules(", "authorize(", "validated()", "input("} {
		if _, ok := findItem(app.comp.items, want); !ok {
			t.Fatalf("expected %q in $req-> completions, got %+v", want, app.comp.items)
		}
	}

	// Laravel Facade (DB::) 補完
	app.SetEditorText("DB")
	typeString(app, "::")
	if !app.comp.open {
		t.Fatal("expected completion popup for DB::")
	}
	if _, ok := findItem(app.comp.items, "table("); !ok {
		t.Fatalf("expected table( in DB:: completions, got %+v", app.comp.items)
	}
}

func TestCompletionVariableCommentSuppressionNavigationAndPopupLayout(t *testing.T) {
	app := newLaravelTestApp(t)

	// バッファ内変数補完（$us -> $userData）
	app.SetEditorText("$userData = [1, 2];\n")
	typeString(app, "$us")
	if !app.comp.open {
		t.Fatal("expected variable completion popup for '$us'")
	}
	if _, ok := findItem(app.comp.items, "$userData"); !ok {
		t.Fatalf("expected $userData in variable completions, got %+v", app.comp.items)
	}

	// コメント内・通常文字列内では自動補完が開かないこと
	app.SetEditorText("// ")
	typeString(app, "User")
	if app.comp.open {
		t.Fatal("auto completion must not open inside comments")
	}
	app.SetEditorText(`echo "`)
	typeString(app, "User")
	if app.comp.open {
		t.Fatal("auto completion must not open inside plain string literals")
	}

	// ダブルクォート文字列内の $変数補間では補完が開くこと
	app.SetEditorText("$userName = 'a';\necho \"Hello ")
	typeString(app, "$us")
	if !app.comp.open {
		t.Fatal("expected variable completion inside interpolated double-quoted string")
	}

	// Esc で閉じること・Ctrl+Space で空行からでも手動起動できること
	app.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if app.comp.open {
		t.Fatal("expected Esc to close completion popup")
	}
	app.SetEditorText("")
	app.Update(tea.KeyPressMsg{Code: tea.KeySpace, Mod: tea.ModCtrl})
	if !app.comp.open || len(app.comp.items) == 0 {
		t.Fatal("expected Ctrl+Space to open completion manually even on empty editor")
	}

	// Down / Up ナビゲーションと Enter 確定
	firstLabel := app.comp.items[0].Label
	if len(app.comp.items) >= 2 {
		second := app.comp.items[1]
		app.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		if app.comp.selected != 1 {
			t.Fatalf("selected = %d, want 1", app.comp.selected)
		}
		app.Update(tea.KeyPressMsg{Code: tea.KeyUp})
		if app.comp.selected != 0 {
			t.Fatalf("selected = %d, want 0", app.comp.selected)
		}
		app.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if app.EditorText() != second.InsertText {
			t.Fatalf("after Enter accept: got %q, want %q (first=%q)", app.EditorText(), second.InsertText, firstLabel)
		}
	}

	// ポップアップ表示中の画面全体寸法（全角文字上・下端反転・狭い端末）を検証
	for _, tc := range []struct {
		name string
		w, h int
		code string
	}{
		{name: "wide_over_japanese", w: 120, h: 32, code: "// 日本語のコメント行の上にポップアップを重ねるテスト\nUser"},
		{name: "bottom_flip_above", w: 100, h: 16, code: strings.Repeat("// 行\n", 10) + "User"},
		{name: "narrow_right_clamp", w: 50, h: 20, code: "                    User"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app.Update(tea.WindowSizeMsg{Width: tc.w, Height: tc.h})
			app.SetEditorText(tc.code)
			app.refreshCompletion(true)
			if !app.comp.open {
				t.Fatal("expected popup open")
			}
			screen := app.RenderContent()
			lines := strings.Split(screen, "\n")
			if len(lines) != tc.h {
				t.Fatalf("line count = %d, want %d", len(lines), tc.h)
			}
			plain := ansi.Strip(screen)
			if !strings.Contains(plain, "候補") || !strings.Contains(plain, "User") {
				t.Fatalf("expected popup content in rendered screen")
			}
			for i, line := range lines {
				if w := lipgloss.Width(line); w != tc.w {
					t.Fatalf("line %d: width = %d, want %d (line=%q)", i, w, tc.w, ansi.Strip(line))
				}
			}
		})
	}

	// :symbols コマンドと非同期 symbolsLoadedMsg の動作確認
	app.handleCommand(":symbols")
	plainOut := ansi.Strip(app.OutputText())
	if !strings.Contains(plainOut, "Models") || !strings.Contains(plainOut, "Controllers") || !strings.Contains(plainOut, "Requests") {
		t.Fatalf("expected Models/Controllers/Requests in :symbols output, got:\n%s", plainOut)
	}
}

func TestSpliceOverlayLineWideCharBoundaries(t *testing.T) {
	base := styleCyan.Render("あいうえおかきくけこさしすせそたちつてと") // 20 full-width chars = 40 cols
	overlay := stylePopupBorder.Render("[POPUP]")                      // 7 cols
	const totalW = 40
	const overlayW = 7

	for x := 0; x <= totalW-overlayW; x++ {
		got := spliceOverlayLine(base, overlay, x, overlayW, totalW)
		if w := lipgloss.Width(got); w != totalW {
			t.Fatalf("x=%d: width = %d, want %d (plain=%q)", x, w, totalW, ansi.Strip(got))
		}
		if !strings.Contains(ansi.Strip(got), "[POPUP]") {
			t.Fatalf("x=%d: overlay missing in %q", x, ansi.Strip(got))
		}
	}
}
