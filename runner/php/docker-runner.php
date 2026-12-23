<?php
$__workbenchPayload = json_decode(stream_get_contents(STDIN), true, 512, JSON_THROW_ON_ERROR);
if (!function_exists('proc_open') || !is_readable('/proc/self/environ')
    || (!function_exists('posix_kill') && !is_executable('/bin/sh'))) {
    fwrite(STDERR, "Docker実行にはLinuxコンテナのPHP CLI、proc_open、および /proc が必要です。\n"); exit(1);
}
$__workbenchPid = getmypid();
if (function_exists('posix_setsid')) @posix_setsid();
$__workbenchSend = function (array $metadata) use ($__workbenchPayload) {
    fwrite(STDERR, $__workbenchPayload['protocolMarker'] . json_encode($metadata, JSON_THROW_ON_ERROR) . "\n");
};
$__workbenchStop = preg_replace('/^<\?php\s*/', '', $__workbenchPayload['stopSource']);
$__workbenchSleep = is_executable('/bin/sleep') ? '/bin/sleep'
    : (is_executable('/usr/bin/sleep') ? '/usr/bin/sleep' : null);
$__workbenchUseShWatchdog = is_executable('/bin/sh') && $__workbenchSleep !== null;
$__workbenchWatchdogCmd = $__workbenchUseShWatchdog
    ? ['/bin/sh', '-c',
        'child=""; trap \'if [ -n "$child" ]; then kill -9 "$child" 2>/dev/null; fi; exit 0\' TERM INT; "$1" "$2" & child=$!; wait "$child" 2>/dev/null || exit 0; exec "$3" -r "$4" "$5" "$6"',
        'php-workbench-watchdog',
        $__workbenchSleep,
        (string) $__workbenchPayload['timeout'],
        PHP_BINARY,
        $__workbenchStop,
        (string) $__workbenchPid,
        $__workbenchPayload['runId']]
    : [PHP_BINARY, '-r', 'sleep((int)$argv[3]);' . $__workbenchStop, (string) $__workbenchPid,
        $__workbenchPayload['runId'], (string) $__workbenchPayload['timeout']];
$__workbenchWatchdog = @proc_open(
    $__workbenchWatchdogCmd,
    [0=>['file','/dev/null','r'],1=>['file','/dev/null','w'],2=>['file','/dev/null','w']], $__workbenchPipes
);
if (!is_resource($__workbenchWatchdog)) { fwrite(STDERR, "実行時間を監視するPHPを起動できません。\n"); exit(1); }
register_shutdown_function(function () use ($__workbenchWatchdog, $__workbenchUseShWatchdog) {
    $running = true;
    if ($__workbenchUseShWatchdog) {
        @proc_terminate($__workbenchWatchdog, 15);
        $deadline = microtime(true) + 0.05;
        while (true) {
            $st = @proc_get_status($__workbenchWatchdog);
            if (!is_array($st) || !$st['running']) {
                $running = false;
                break;
            }
            if (microtime(true) >= $deadline) break;
            usleep(1000);
        }
    }
    if ($running) {
        @proc_terminate($__workbenchWatchdog, 9);
    }
    @proc_close($__workbenchWatchdog);
});
$__workbenchSend(['group'=>$__workbenchPid, 'runId'=>$__workbenchPayload['runId']]);
if (!is_dir($__workbenchPayload['project']) || !chdir($__workbenchPayload['project'])) {
    fwrite(STDERR, "コンテナ内のプロジェクトフォルダーが見つかりません。\n"); exit(1);
}
$__workbenchLaravel = is_file('artisan') && is_file('bootstrap/app.php');
$__workbenchRuntime = $__workbenchPayload['runtime'] === 'auto'
    ? ($__workbenchLaravel ? 'laravel' : 'php') : $__workbenchPayload['runtime'];
$__workbenchSend(['runtime'=>$__workbenchRuntime]);
if ($__workbenchRuntime === 'laravel' && (!$__workbenchLaravel || !is_file('vendor/autoload.php'))) {
    fwrite(STDERR, "artisan・bootstrap/app.php・vendor/autoload.php があるコンテナ内のLaravelルートを指定してください。\n"); exit(1);
}
if ($__workbenchPayload['bootstrap'] !== '' && !is_file($__workbenchPayload['bootstrap'])) {
    fwrite(STDERR, "コンテナ内の初期化ファイルが見つかりません。\n"); exit(1);
}
eval(preg_replace('/^<\?php\s*/', '', $__workbenchPayload['sources'][$__workbenchRuntime]));
