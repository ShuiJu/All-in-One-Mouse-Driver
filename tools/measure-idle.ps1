param(
    [int]$Seconds = 30,
    [string]$Output = 'research/idle-performance.json',
    [string]$Phase = 'idle',
    [string]$GoMetricsPath = '',
    [ValidateRange(1, [int]::MaxValue)]
    [int]$ProcessId
)
$ErrorActionPreference = 'Stop'
if ($Seconds -lt 5 -or $Seconds -gt 60) { throw 'Use a 5-60 second sample.' }
if (-not ('MouseHubIdleNative' -as [type])) {
    Add-Type @'
using System;
using System.Runtime.InteropServices;
public static class MouseHubIdleNative {
    [DllImport("user32.dll")]
    public static extern uint GetGuiResources(IntPtr hProcess, uint flags);
}
'@
}
$process = if ($ProcessId) { Get-Process -Id $ProcessId } else { Get-Process -Name MouseHub }
if (@($process).Count -ne 1) { throw 'Expected one MouseHub process.' }
function Get-Attribution([System.Diagnostics.Process]$Process) {
    $Process.Refresh()
    if ($Process.HasExited) { throw "Sampled process $($Process.Id) has exited." }
    $go = $null
    if ($GoMetricsPath) {
        # A read can coincide with the diagnostic writer replacing the JSON.
        for ($attempt = 1; $attempt -le 3; $attempt++) {
            try {
                $go = Get-Content -LiteralPath $GoMetricsPath -Raw | ConvertFrom-Json
                if ($null -eq $go.heapAlloc) { throw "Missing Go heap data in $GoMetricsPath." }
                break
            } catch {
                if ($attempt -eq 3) { throw }
                Start-Sleep -Milliseconds 30
            }
        }
    }
    [pscustomobject]@{
        Timestamp = (Get-Date).ToUniversalTime().ToString('o')
        Handles = $Process.HandleCount
        GdiObjects = [MouseHubIdleNative]::GetGuiResources($Process.Handle, 0)
        UserObjects = [MouseHubIdleNative]::GetGuiResources($Process.Handle, 1)
        Threads = $Process.Threads.Count
        WorkingSetMiB = $Process.WorkingSet64 / 1MB
        PrivateMiB = $Process.PrivateMemorySize64 / 1MB
        PagedMemoryMiB = $Process.PagedMemorySize64 / 1MB
        GoMetrics = $go
    }
}
try {
    $before = Get-Attribution $process
    $cpuBefore = $process.TotalProcessorTime
    $timer = [System.Diagnostics.Stopwatch]::StartNew()
    Start-Sleep -Seconds $Seconds
    $process.Refresh()
    $cpu = ($process.TotalProcessorTime - $cpuBefore).TotalSeconds
    $timer.Stop()
    $result = [pscustomobject]@{
        Phase = $Phase
        Process = $process.ProcessName
        ProcessId = $process.Id
        DurationSeconds = $timer.Elapsed.TotalSeconds
        CpuSeconds = $cpu
        SingleCorePercent = 100 * $cpu / $timer.Elapsed.TotalSeconds
        Before = $before
        After = Get-Attribution $process
    }
} finally {
    $process.Dispose()
}
$result | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath $Output -Encoding UTF8
$result
