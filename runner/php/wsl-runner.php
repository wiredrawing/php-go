<?php
$__workbenchPayload = json_decode(stream_get_contents(STDIN), true, 512, JSON_THROW_ON_ERROR);
$__workbenchGroup = function_exists('posix_getpgrp') ? posix_getpgrp() : (int) getenv('PHP_WORKBENCH_GROUP');
$__workbenchDistribution = (string) getenv('WSL_DISTRO_NAME');
$__workbenchSend = function (array $metadata) use ($__workbenchPayload) {
    fwrite(STDERR, $__workbenchPayload['protocolMarker'] . json_encode($metadata, JSON_THROW_ON_ERROR) . "\n");
};
if ($__workbenchGroup <= 1 || $__workbenchDistribution === '' || preg_match('/[\x00\r\n]/', $__workbenchDistribution)) {
    fwrite(STDERR, "WSLの実行プロセスを識別できません。setsid / timeout を確認してください。\n");
    exit(1);
}
// Send the group before loading user code so a queued stop can be delivered.
$__workbenchSend(['group' => $__workbenchGroup, 'distribution' => $__workbenchDistribution]);
if (!is_dir($__workbenchPayload['project']) || !chdir($__workbenchPayload['project'])) {
    fwrite(STDERR, "WSL内に指定したプロジェクトフォルダーが見つかりません。\n");
    exit(1);
}
$__workbenchLaravel = is_file('artisan') && is_file('bootstrap/app.php');
$__workbenchRuntime = $__workbenchPayload['runtime'] === 'auto'
    ? ($__workbenchLaravel ? 'laravel' : 'php') : $__workbenchPayload['runtime'];
$__workbenchSend(['runtime' => $__workbenchRuntime]);
if ($__workbenchRuntime === 'laravel' && !$__workbenchLaravel) {
    fwrite(STDERR, "Laravelプロジェクトのルート（artisan と bootstrap/app.php があるフォルダー）を選択してください。\n");
    exit(1);
}
if ($__workbenchRuntime === 'laravel' && !is_file('vendor/autoload.php')) {
    fwrite(STDERR, "Laravelの依存パッケージが見つかりません。WSL内の対象プロジェクトで composer install を実行してください。\n");
    exit(1);
}
if ($__workbenchPayload['bootstrap'] !== '' && !is_file($__workbenchPayload['bootstrap'])) {
    fwrite(STDERR, "WSL内に指定した初期化ファイルが見つかりません。\n");
    exit(1);
}
$__workbenchSource = $__workbenchPayload['sources'][$__workbenchRuntime];
eval(preg_replace('/^<\?php\s*/', '', $__workbenchSource));
