package runner

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeProjectFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanProjectSymbolsLaravel(t *testing.T) {
	dir := t.TempDir()

	writeProjectFile(t, dir, "artisan", "#!/usr/bin/env php\n")
	writeProjectFile(t, dir, "bootstrap/app.php", "<?php return new stdClass();\n")
	writeProjectFile(t, dir, "composer.json", `{
		"autoload": {
			"psr-4": {
				"App\\": "app/",
				"Domain\\": "domain/"
			}
		}
	}`)

	writeProjectFile(t, dir, "app/Models/User.php", `<?php
namespace App\Models;

use Illuminate\Foundation\Auth\User as Authenticatable;

class User extends Authenticatable
{
    public const ROLE_ADMIN = 'admin';
    private const SECRET = 'x';

    protected $fillable = [
        'name',
        'email',
        'password',
    ];

    public function posts() {}
    public function scopeActive($query) {}
    public static function findByEmail(string $email) {}
    protected function hiddenHelper() {}
}
`)

	writeProjectFile(t, dir, "app/Http/Controllers/UserController.php", `<?php
namespace App\Http\Controllers;

class UserController extends Controller
{
    public function index() {}
    public function store(StoreUserRequest $request) {}
}
`)

	writeProjectFile(t, dir, "app/Http/Requests/StoreUserRequest.php", `<?php
namespace App\Http\Requests;

use Illuminate\Foundation\Http\FormRequest;

class StoreUserRequest extends FormRequest
{
    public function authorize(): bool { return true; }
    public function rules(): array { return []; }
}
`)

	writeProjectFile(t, dir, "app/Http/Resources/UserResource.php", `<?php
namespace App\Http\Resources;

use Illuminate\Http\Resources\Json\JsonResource;

class UserResource extends JsonResource
{
    public function toArray($request): array { return []; }
}
`)

	writeProjectFile(t, dir, "app/Services/BillingService.php", `<?php
namespace App\Services;

class BillingService
{
    public function charge(int $amount): void {}
}
`)

	writeProjectFile(t, dir, "domain/Orders/Enums/OrderStatus.php", `<?php
namespace Domain\Orders\Enums;

enum OrderStatus: string
{
    case Pending = 'pending';
    case Paid = 'paid';
}
`)

	s := DefaultSettings()
	s.Project = dir
	s, err := s.Normalized()
	if err != nil {
		t.Fatal(err)
	}

	sym, err := ScanProjectSymbols(s)
	if err != nil {
		t.Fatal(err)
	}
	if !sym.IsLaravel {
		t.Fatal("expected IsLaravel == true")
	}

	byFQCN := make(map[string]SymbolClass)
	for _, c := range sym.Classes {
		byFQCN[c.FQCN] = c
	}

	user, ok := byFQCN[`App\Models\User`]
	if !ok {
		t.Fatalf("App\\Models\\User not found in %+v", sym.Classes)
	}
	if user.Category != "model" {
		t.Fatalf("User category = %q, want model", user.Category)
	}
	if !slices.Contains(user.Methods, "posts") || !slices.Contains(user.Methods, "active") {
		t.Fatalf("expected posts and active scope in User.Methods, got %v", user.Methods)
	}
	if slices.Contains(user.Methods, "hiddenHelper") {
		t.Fatalf("protected method should not be included: %v", user.Methods)
	}
	if !slices.Contains(user.StaticMethods, "findByEmail") || !slices.Contains(user.StaticMethods, "active") {
		t.Fatalf("expected findByEmail and active scope in User.StaticMethods, got %v", user.StaticMethods)
	}
	if !slices.Contains(user.Constants, "ROLE_ADMIN") || slices.Contains(user.Constants, "SECRET") {
		t.Fatalf("unexpected User.Constants: %v", user.Constants)
	}
	if !slices.Contains(user.Properties, "email") || !slices.Contains(user.Properties, "name") {
		t.Fatalf("expected fillable properties in User.Properties, got %v", user.Properties)
	}

	ctrl, ok := byFQCN[`App\Http\Controllers\UserController`]
	if !ok || ctrl.Category != "controller" || !slices.Contains(ctrl.Methods, "store") {
		t.Fatalf("unexpected UserController: %+v (found=%v)", ctrl, ok)
	}

	req, ok := byFQCN[`App\Http\Requests\StoreUserRequest`]
	if !ok || req.Category != "request" || !slices.Contains(req.Methods, "rules") {
		t.Fatalf("unexpected StoreUserRequest: %+v (found=%v)", req, ok)
	}

	res, ok := byFQCN[`App\Http\Resources\UserResource`]
	if !ok || res.Category != "resource" {
		t.Fatalf("unexpected UserResource: %+v (found=%v)", res, ok)
	}

	svc, ok := byFQCN[`App\Services\BillingService`]
	if !ok || svc.Category != "service" {
		t.Fatalf("unexpected BillingService: %+v (found=%v)", svc, ok)
	}

	st, ok := byFQCN[`Domain\Orders\Enums\OrderStatus`]
	if !ok || st.Category != "enum" || !slices.Contains(st.Constants, "Pending") || !slices.Contains(st.Constants, "Paid") {
		t.Fatalf("unexpected OrderStatus: %+v (found=%v)", st, ok)
	}
}

func TestParseSymbolsJSONWithLeadingNoise(t *testing.T) {
	raw := "PHP Notice: ignored\n{\"isLaravel\":true,\"classes\":[{\"name\":\"Order\",\"fqcn\":\"App\\\\Models\\\\Order\",\"category\":\"model\"}]}"
	sym, err := parseSymbolsJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !sym.IsLaravel || len(sym.Classes) != 1 || sym.Classes[0].Name != "Order" {
		t.Fatalf("unexpected parsed symbols: %+v", sym)
	}
}
