<?php
// Read the snippet over stdin rather than putting user code on the command line.
if (!isset($__workbenchPayload)) {
    $__workbenchPayload = json_decode(stream_get_contents(STDIN), true, 512, JSON_THROW_ON_ERROR);
}
require_once getcwd() . '/vendor/autoload.php';
if (!class_exists('Laravel\\Tinker\\Console\\TinkerCommand')) {
    fwrite(STDERR, "Laravel Tinkerが見つかりません。対象プロジェクトで composer require laravel/tinker を実行してください。\n");
    exit(1);
}
if (($__workbenchPayload['trustProject'] ?? false) === true) {
    // Scope this override to the current PHP process, including Tinker versions
    // that do not accept --trust-project as an Artisan option.
    putenv('PSYSH_TRUST_PROJECT=1');
    $_SERVER['PSYSH_TRUST_PROJECT'] = '1';
    $_ENV['PSYSH_TRUST_PROJECT'] = '1';
    if (class_exists('Illuminate\\Console\\Application')) {
        Illuminate\Console\Application::starting(function ($artisan) {
            $artisan->getLaravel()->make('config')->set('tinker.trust_project', 'always');
        });
    }
}
$__workbenchCode = preg_replace('/^\s*<\?php\b\s*/', '', $__workbenchPayload['code']);
$__workbenchCode = preg_replace('/\?>\s*$/', '', $__workbenchCode);
if ($__workbenchPayload['mode'] === 'expression') {
    $__workbenchCode = 'dump((' . rtrim(rtrim($__workbenchCode), ';') . '));';
}
// Some PsySH releases ignore positional includes with --execute. Load explicitly
// inside the Tinker execution scope, after Laravel has booted.
if ($__workbenchPayload['bootstrap'] !== '') {
    $__workbenchCode = 'require_once ' . var_export(realpath($__workbenchPayload['bootstrap']), true) . ";\n" . $__workbenchCode;
}
// Prefix also makes values such as "0" truthy for Tinker's --execute option.
$argv = ['artisan', 'tinker', '--execute=/* PHP Workbench */' . "\n" . $__workbenchCode, '--no-ansi', '--no-interaction'];
$argc = count($argv);
$_SERVER['argv'] = $argv;
$_SERVER['argc'] = $argc;
// Use the project's actual Artisan entry point, including its normal boot process.
require getcwd() . '/artisan';
