<?php
$pid = (int) ($argv[1] ?? 0);
$token = (string) ($argv[2] ?? '');
if ($pid <= 1 || $token === '' || !is_readable("/proc/$pid/environ")) exit(0);
$owns = function ($id) use ($token) {
    return $id > 1 && strpos((string) @file_get_contents("/proc/$id/environ"), "PHP_WORKBENCH_RUN_ID=$token\0") !== false;
};
if (!$owns($pid)) exit(0);
$kill = function ($id) {
    if (function_exists('posix_kill')) { @posix_kill($id, 9); return; }
    $p = @proc_open(['/bin/sh', '-c', 'kill -9 "$1"', 'workbench-stop', (string) $id],
        [0=>['file','/dev/null','r'],1=>['file','/dev/null','w'],2=>['file','/dev/null','w']], $pipes);
    if (is_resource($p)) proc_close($p);
};
$stat = (string) @file_get_contents("/proc/$pid/stat");
$parts = preg_split('/\s+/', trim(substr($stat, strrpos($stat, ')') + 1)));
$group = (int) ($parts[2] ?? 0);
if ($group === $pid) { $kill(-$pid); exit(0); }
$visit = function ($id) use (&$visit, $owns, $kill) {
    foreach (preg_split('/\s+/', trim((string) @file_get_contents("/proc/$id/task/$id/children"))) as $child) {
        $child = (int) $child;
        if ($owns($child) && $child !== getmypid()) $visit($child);
    }
    if ($id !== getmypid() && $owns($id)) $kill($id);
};
$visit($pid);
