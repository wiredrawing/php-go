<?php
// Read-only project symbol scanner for WSL / Docker environments.
// Never executes project code; scans composer.json + PSR-4 directories and prints JSON.
$maxFiles = 2000;
$maxBytes = 262144;

$root = getcwd();
$isLaravel = is_file($root . '/artisan') && is_file($root . '/bootstrap/app.php');

$psr4 = [];
$composerPath = $root . '/composer.json';
if (is_file($composerPath)) {
    $raw = @file_get_contents($composerPath);
    if ($raw !== false) {
        $data = @json_decode($raw, true);
        if (is_array($data)) {
            foreach (['autoload', 'autoload-dev'] as $section) {
                if (isset($data[$section]['psr-4']) && is_array($data[$section]['psr-4'])) {
                    foreach ($data[$section]['psr-4'] as $ns => $paths) {
                        foreach ((array) $paths as $p) {
                            $p = trim((string) $p, "/\\");
                            if ($p !== '') {
                                $psr4[] = $p;
                            }
                        }
                    }
                }
            }
        }
    }
}
if ($isLaravel && is_dir($root . '/app')) {
    $psr4[] = 'app';
}
if (empty($psr4)) {
    foreach (['app', 'src'] as $fallback) {
        if (is_dir($root . '/' . $fallback)) {
            $psr4[] = $fallback;
        }
    }
}
$psr4 = array_values(array_unique($psr4));

$classify = function (string $fqcn, string $name, string $extends, string $kind, string $implements): string {
    if ($kind === 'enum') return 'enum';
    if ($kind === 'interface') return 'interface';
    if ($kind === 'trait') return 'trait';
    $ns = '\\' . trim($fqcn, '\\') . '\\';
    $extShort = $extends;
    if (($pos = strrpos($extShort, '\\')) !== false) {
        $extShort = substr($extShort, $pos + 1);
    }
    if (stripos($ns, '\\Models\\') !== false || in_array($extShort, ['Model', 'Authenticatable', 'Pivot', 'MorphPivot'], true)) {
        return 'model';
    }
    if (stripos($ns, '\\Controllers\\') !== false || $extShort === 'Controller' || substr($name, -10) === 'Controller') {
        return 'controller';
    }
    if (stripos($ns, '\\Requests\\') !== false || $extShort === 'FormRequest' || substr($name, -7) === 'Request') {
        return 'request';
    }
    if (stripos($ns, '\\Resources\\') !== false || in_array($extShort, ['JsonResource', 'ResourceCollection'], true) || substr($name, -8) === 'Resource') {
        return 'resource';
    }
    if (stripos($ns, '\\Services\\') !== false || substr($name, -7) === 'Service') {
        return 'service';
    }
    if (stripos($ns, '\\Jobs\\') !== false || stripos($implements, 'ShouldQueue') !== false) {
        return 'job';
    }
    if (stripos($ns, '\\Events\\') !== false) {
        return 'event';
    }
    if (stripos($ns, '\\Listeners\\') !== false) {
        return 'listener';
    }
    if (stripos($ns, '\\Policies\\') !== false || substr($name, -6) === 'Policy') {
        return 'policy';
    }
    if (stripos($ns, '\\Mail\\') !== false || $extShort === 'Mailable') {
        return 'mail';
    }
    if (stripos($ns, '\\Notifications\\') !== false || $extShort === 'Notification') {
        return 'notification';
    }
    if (stripos($ns, '\\Console\\Commands\\') !== false || $extShort === 'Command') {
        return 'command';
    }
    if (stripos($ns, '\\Middleware\\') !== false || substr($name, -10) === 'Middleware') {
        return 'middleware';
    }
    if (stripos($ns, '\\Rules\\') !== false) {
        return 'rule';
    }
    if (stripos($ns, '\\Providers\\') !== false || $extShort === 'ServiceProvider') {
        return 'provider';
    }
    if (stripos($ns, '\\Facades\\') !== false || $extShort === 'Facade') {
        return 'facade';
    }
    return 'class';
};

$classes = [];
$seen = [];
$fileCount = 0;

foreach ($psr4 as $relDir) {
    $dir = $root . '/' . $relDir;
    if (!is_dir($dir)) {
        continue;
    }
    $it = new RecursiveIteratorIterator(
        new RecursiveCallbackFilterIterator(
            new RecursiveDirectoryIterator($dir, FilesystemIterator::SKIP_DOTS),
            function ($current) {
                if ($current->isDir()) {
                    $base = $current->getFilename();
                    return !in_array($base, ['vendor', 'node_modules', 'storage', '.git', 'cache', 'tests'], true);
                }
                return substr($current->getFilename(), -4) === '.php';
            }
        )
    );
    foreach ($it as $file) {
        if ($fileCount >= $maxFiles) {
            break 2;
        }
        $fileCount++;
        if ($file->getSize() > $maxBytes) {
            continue;
        }
        $src = @file_get_contents($file->getPathname());
        if ($src === false || $src === '') {
            continue;
        }
        $namespace = '';
        if (preg_match('/^\s*namespace\s+([A-Za-z0-9_\\\\]+)\s*[;{]/m', $src, $m)) {
            $namespace = trim($m[1], '\\');
        }
        if (!preg_match('/^\s*(?:(?:final|abstract|readonly)\s+)*(class|interface|trait|enum)\s+([A-Za-z_][A-Za-z0-9_]*)(?:\s*:\s*[A-Za-z_]+)?(?:\s+extends\s+([A-Za-z0-9_\\\\]+))?(?:\s+implements\s+([A-Za-z0-9_\\\\,\s]+))?/m', $src, $cm)) {
            continue;
        }
        $kind = strtolower($cm[1]);
        $name = $cm[2];
        $extends = isset($cm[3]) ? trim($cm[3], '\\') : '';
        $implements = isset($cm[4]) ? trim($cm[4]) : '';
        $fqcn = $namespace !== '' ? ($namespace . '\\' . $name) : $name;
        if (isset($seen[$fqcn])) {
            continue;
        }
        $seen[$fqcn] = true;

        $methods = [];
        $staticMethods = [];
        if (preg_match_all('/^\s*(?:(?:public|final|abstract)\s+)*(static\s+)?function\s+&?\s*([A-Za-z_][A-Za-z0-9_]*)\s*\(/m', $src, $mm, PREG_SET_ORDER)) {
            foreach ($mm as $row) {
                $mName = $row[2];
                if (strpos($mName, '__') === 0) {
                    continue;
                }
                if (trim($row[1]) !== '') {
                    $staticMethods[$mName] = true;
                } else {
                    $methods[$mName] = true;
                }
            }
        }
        // Check for "public static function" or "static public function"
        if (preg_match_all('/^\s*static\s+public\s+function\s+&?\s*([A-Za-z_][A-Za-z0-9_]*)\s*\(/m', $src, $sm)) {
            foreach ($sm[1] as $mName) {
                if (strpos($mName, '__') !== 0) {
                    $staticMethods[$mName] = true;
                    unset($methods[$mName]);
                }
            }
        }
        // Remove private / protected methods accidentally matched without visibility keyword
        if (preg_match_all('/^\s*(?:(?:final|abstract)\s+)*(?:private|protected)\s+(?:static\s+)?function\s+&?\s*([A-Za-z_][A-Za-z0-9_]*)\s*\(/m', $src, $pm)) {
            foreach ($pm[1] as $mName) {
                unset($methods[$mName], $staticMethods[$mName]);
            }
        }

        $constants = [];
        if (preg_match_all('/^\s*(?:public\s+)?const\s+(?:[A-Za-z0-9_\\\\|?]+\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=/m', $src, $cn)) {
            foreach ($cn[1] as $cName) {
                $constants[$cName] = true;
            }
        }
        if ($kind === 'enum' && preg_match_all('/^\s*case\s+([A-Za-z_][A-Za-z0-9_]*)\b/m', $src, $ec)) {
            foreach ($ec[1] as $cName) {
                $constants[$cName] = true;
            }
        }

        $props = [];
        if (preg_match_all('/^\s*public\s+(?:readonly\s+)?(?:[?A-Za-z0-9_\\\\|]+\s+)?\$([A-Za-z_][A-Za-z0-9_]*)\b/m', $src, $pr)) {
            foreach ($pr[1] as $pName) {
                $props[$pName] = true;
            }
        }
        if (preg_match('/\$fillable\s*=\s*\[([^\]]*)\]/s', $src, $fm)) {
            if (preg_match_all('/[\'"]([A-Za-z_][A-Za-z0-9_]*)[\'"]/', $fm[1], $fn)) {
                foreach ($fn[1] as $fName) {
                    $props[$fName] = true;
                }
            }
        }

        $category = $classify($fqcn, $name, $extends, $kind, $implements);
        // Laravel Eloquent scopes: scopeActive() -> active()
        if ($category === 'model') {
            foreach (array_keys($methods) as $mName) {
                if (strlen($mName) > 5 && strpos($mName, 'scope') === 0 && ctype_upper($mName[5])) {
                    $scopeName = lcfirst(substr($mName, 5));
                    $staticMethods[$scopeName] = true;
                    $methods[$scopeName] = true;
                }
            }
        }

        $entry = [
            'name'     => $name,
            'fqcn'     => $fqcn,
            'category' => $category,
        ];
        if ($extends !== '') {
            $entry['extends'] = $extends;
        }
        if (!empty($methods)) {
            $list = array_keys($methods);
            sort($list);
            $entry['methods'] = $list;
        }
        if (!empty($staticMethods)) {
            $list = array_keys($staticMethods);
            sort($list);
            $entry['staticMethods'] = $list;
        }
        if (!empty($constants)) {
            $list = array_keys($constants);
            sort($list);
            $entry['constants'] = $list;
        }
        if (!empty($props)) {
            $list = array_keys($props);
            sort($list);
            $entry['properties'] = $list;
        }
        $classes[] = $entry;
    }
}

usort($classes, function ($a, $b) {
    return strcmp($a['fqcn'], $b['fqcn']);
});

echo json_encode([
    'isLaravel' => $isLaravel,
    'classes'   => $classes,
], JSON_UNESCAPED_UNICODE);
