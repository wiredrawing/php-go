<?php
// Loaded via php -r so that __DIR__ and relative paths refer to the chosen project.
if (!isset($__workbenchPayload)) {
    $__workbenchPayload = json_decode(stream_get_contents(STDIN), true, 512, JSON_THROW_ON_ERROR);
}
if ($__workbenchPayload['autoload'] && is_file(getcwd() . '/vendor/autoload.php')) {
    require_once getcwd() . '/vendor/autoload.php';
}
if ($__workbenchPayload['bootstrap'] !== '') {
    require_once $__workbenchPayload['bootstrap'];
}
if (!function_exists('dump')) {
    function dump(...$values) {
        foreach ($values as $value) { var_dump($value); }
        return count($values) === 1 ? $values[0] : $values;
    }
}
if (!function_exists('dd')) {
    function dd(...$values) { dump(...$values); exit(0); }
}
$__workbenchCode = preg_replace('/^\s*<\?php\b\s*/', '', $__workbenchPayload['code']);
$__workbenchCode = preg_replace('/\?>\s*$/', '', $__workbenchCode);
if ($__workbenchPayload['mode'] === 'expression') {
    $__workbenchCode = 'return (' . rtrim(rtrim($__workbenchCode), ';') . ');';
}
$__workbenchSentinel = new stdClass();
$__workbenchResult = eval($__workbenchCode . "\n;return \$__workbenchSentinel;");
if ($__workbenchResult !== $__workbenchSentinel) { dump($__workbenchResult); }
