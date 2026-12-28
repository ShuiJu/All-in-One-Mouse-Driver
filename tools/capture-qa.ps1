[CmdletBinding()]
param(
    [ValidateRange(1, 60)]
    [int]$SampleSeconds = 5,
    [string]$ExePath
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$exe = if ($ExePath) {
    $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($ExePath)
} else {
    Join-Path $root 'build\MouseHub.exe'
}
$qaDir = Join-Path $root 'build\qa-phase3'
if (-not (Test-Path -LiteralPath $exe -PathType Leaf)) {
    throw "Build MouseHub first: $exe"
}

Add-Type -AssemblyName System.Drawing
if (-not ('MouseHubQACapture' -as [type])) {
    Add-Type -TypeDefinition @'
using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
using System.Text;

public static class MouseHubQACapture {
    [StructLayout(LayoutKind.Sequential)]
    public struct Rect { public int Left, Top, Right, Bottom; }

    [DllImport("user32.dll", CharSet = CharSet.Unicode)]
    private static extern IntPtr FindWindow(string className, string title);
    public static IntPtr FindByClass(string className) { return FindWindow(className, null); }
    [DllImport("user32.dll")]
    public static extern uint GetWindowThreadProcessId(IntPtr window, out uint pid);
    [DllImport("user32.dll")]
    public static extern bool IsWindowVisible(IntPtr window);
    [DllImport("user32.dll")]
    public static extern bool GetWindowRect(IntPtr window, out Rect rect);
    [DllImport("user32.dll")]
    public static extern IntPtr GetForegroundWindow();
    [DllImport("user32.dll")]
    public static extern bool SetForegroundWindow(IntPtr window);
    [DllImport("user32.dll")]
    public static extern bool SetProcessDPIAware();
    [DllImport("user32.dll")]
    public static extern bool PrintWindow(IntPtr window, IntPtr dc, uint flags);
    [DllImport("user32.dll")]
    public static extern uint GetGuiResources(IntPtr process, uint kind);
    [DllImport("user32.dll", SetLastError = true)]
    public static extern IntPtr SendMessageTimeoutW(IntPtr window, uint message,
        UIntPtr wParam, IntPtr lParam, uint flags, uint timeout, out UIntPtr result);
    private delegate bool EnumWindow(IntPtr window, IntPtr param);
    [DllImport("user32.dll")]
    private static extern bool EnumChildWindows(IntPtr window, EnumWindow callback, IntPtr param);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)]
    private static extern int GetClassName(IntPtr window, StringBuilder name, int capacity);

    public static string[] ChildClasses(IntPtr window, bool visibleOnly) {
        var classes = new List<string>();
        EnumChildWindows(window, delegate (IntPtr child, IntPtr unused) {
            if (visibleOnly && !IsWindowVisible(child)) return true;
            var name = new StringBuilder(256);
            if (GetClassName(child, name, name.Capacity) > 0) classes.Add(name.ToString());
            return true;
        }, IntPtr.Zero);
        classes.Sort(StringComparer.Ordinal);
        return classes.ToArray();
    }
}
'@
}

function Send-QAMessage([uint32]$Message, [uint32]$WParam = 0, [int]$LParam = 0, [switch]$RequireAck) {
    $result = [UIntPtr]::Zero
    # SMTO_ABORTIFHUNG | SMTO_ERRORONEXIT; zero is a send failure, not the app's reply.
    if ([MouseHubQACapture]::SendMessageTimeoutW($window, $Message, [UIntPtr]::new($WParam),
            [IntPtr]::new($LParam), 0x22, 3000, [ref]$result) -eq [IntPtr]::Zero) {
        throw ('QA message 0x{0:X} failed or timed out.' -f $Message)
    }
    if ($RequireAck -and $result.ToUInt64() -ne 1) {
        throw ('QA message 0x{0:X} rejected (wParam={1}, lParam={2}).' -f $Message, $WParam, $LParam)
    }
}

function Save-QAImage([string]$Name) {
    $rect = New-Object MouseHubQACapture+Rect
    if (-not [MouseHubQACapture]::GetWindowRect($window, [ref]$rect)) {
        throw "Cannot read the QA window bounds for $Name."
    }
    $width = $rect.Right - $rect.Left
    $height = $rect.Bottom - $rect.Top
    $bitmap = [System.Drawing.Bitmap]::new($width, $height, [System.Drawing.Imaging.PixelFormat]::Format24bppRgb)
    try {
        $graphics = [System.Drawing.Graphics]::FromImage($bitmap)
        try {
            $sentinel = [System.Drawing.Color]::Magenta
            $graphics.Clear($sentinel)
            $dc = $graphics.GetHdc()
            try {
                # PW_RENDERFULLCONTENT captures the composed native canvas and EDIT children.
                $printed = [MouseHubQACapture]::PrintWindow($window, $dc, 2)
            } finally {
                $graphics.ReleaseHdc($dc)
            }
            # A blank bitmap is not evidence, even if PrintWindow reported success.
            $center = $bitmap.GetPixel([int]($width / 2), [int]($height / 2))
            $quarter = $bitmap.GetPixel([int]($width / 4), [int]($height / 4))
            $flatBlank = $center.ToArgb() -eq $quarter.ToArgb() -and
                ($center.ToArgb() -eq $sentinel.ToArgb() -or
                 ($center.R -eq 0 -and $center.G -eq 0 -and $center.B -eq 0))
            if (-not $printed -or $flatBlank) {
                [MouseHubQACapture]::SetForegroundWindow($window) | Out-Null
                Start-Sleep -Milliseconds 200
                if ([MouseHubQACapture]::GetForegroundWindow() -ne $window) {
                    throw "PrintWindow failed for $Name and the QA window could not be brought to the foreground."
                }
                Write-Warning "PrintWindow failed for $Name; using the foreground QA window."
                $graphics.CopyFromScreen($rect.Left, $rect.Top, 0, 0, $bitmap.Size)
            }
        } finally {
            $graphics.Dispose()
        }
        $bitmap.Save((Join-Path $qaDir $Name), [System.Drawing.Imaging.ImageFormat]::Png)
        Write-Host "Saved $Name"
    } finally {
        $bitmap.Dispose()
    }
}

function Get-QASnapshot {
    $process.Refresh()
    [pscustomobject]@{
        CpuMs = $process.TotalProcessorTime.TotalMilliseconds
        WorkingSetBytes = $process.WorkingSet64
        PrivateBytes = $process.PrivateMemorySize64
        ProcessHandles = $process.HandleCount
        GdiObjects = [MouseHubQACapture]::GetGuiResources($process.Handle, 0)
        UserObjects = [MouseHubQACapture]::GetGuiResources($process.Handle, 1)
        ChildClasses = @([MouseHubQACapture]::ChildClasses($window, $false))
    }
}

function Measure-QAIdle([bool]$Visible) {
    if ([MouseHubQACapture]::IsWindowVisible($window) -ne $Visible) {
        throw "QA window visibility did not match the requested idle state: $Visible."
    }
    $start = Get-QASnapshot
    $timer = [System.Diagnostics.Stopwatch]::StartNew()
    Start-Sleep -Seconds $SampleSeconds
    $end = Get-QASnapshot
    $timer.Stop()
    if ([MouseHubQACapture]::IsWindowVisible($window) -ne $Visible) {
        throw 'QA window visibility changed during idle sampling.'
    }
    $cpuMs = $end.CpuMs - $start.CpuMs
    [pscustomobject]@{
        Visible = $Visible
        ElapsedMs = $timer.Elapsed.TotalMilliseconds
        CpuMs = $cpuMs
        CpuPercentOfOneLogicalCore = [Math]::Round(100 * $cpuMs / $timer.Elapsed.TotalMilliseconds, 3)
        Start = $start
        End = $end
    }
}

# Use a desktop session (no clicking or global input injection). DPI-aware bounds
# also keep the screen-copy fallback in physical pixels on scaled displays.
[MouseHubQACapture]::SetProcessDPIAware() | Out-Null
$qaClass = 'MouseHub.Native.QA.Window'
if ([MouseHubQACapture]::FindByClass($qaClass) -ne [IntPtr]::Zero) {
    throw 'A MouseHub QA window is already open. Close that QA instance before capturing.'
}

[void][IO.Directory]::CreateDirectory($qaDir)
# A fresh data directory avoids reusing a previous run's config, UI state or log.
$data = Join-Path $qaDir ('data-' + [Guid]::NewGuid().ToString('N'))
[void][IO.Directory]::CreateDirectory($data)
# Daily and Game presets, with scoped and global QA-only bindings.
# Keep this fixture ASCII for Windows PowerShell 5.1 and write JSON without a BOM.
$config = @'
{
  "version": 2,
  "active": "daily",
  "autoEnabled": true,
  "intervalMS": 1000,
  "profiles": [
    { "id": "daily", "name": "\u65e5\u5e38\u914d\u7f6e", "settings": {
      "lamzu": { "mode": "office", "poll": 1000, "sleep": 30, "lod": 7, "trajectory": "stable" },
      "vaxee": { "mode": "standard", "poll": 1000, "trajectory": "stable" },
      "endgame": { "mode": "standard", "poll": 1000, "lod": 10, "powerSaving": 1, "deepSleep": 2 },
      "moondrop": { "micEnc": false, "micGainEnabled": true, "micGain": 15 }
    } },
    { "id": "game", "name": "\u6e38\u620f\u914d\u7f6e", "settings": {
      "lamzu": { "mode": "20000fps", "poll": 2000, "sleep": 600 },
      "vaxee": { "mode": "competitive", "poll": 1000, "trajectory": "smooth" },
      "endgame": { "mode": "competitive", "poll": 4000, "lod": 10, "deepSleep": 3 },
      "moondrop": { "micEnc": false, "micGainEnabled": true, "micGain": 15 }
    } }
  ],
  "bindings": [
    { "process": "cs2.exe", "profileID": "game" },
    { "process": "cs2.exe", "brand": "lamzu", "profileID": "daily" },
    { "process": "cs2.exe", "brand": "vaxee", "profileID": "game" },
    { "process": "cs2.exe", "brand": "endgame", "profileID": "game" },
    { "process": "valorant.exe", "profileID": "game" },
    { "process": "apex.exe", "profileID": "daily" }
  ],
  "deviceOpticalMod": {
    "rapoo-qa-vt3s": true
  }
}
'@
[IO.File]::WriteAllText((Join-Path $data 'config.json'), $config)

$process = $null
try {
    # Start-Process joins ArgumentList into a command line; quote the absolute data path.
    $process = Start-Process -FilePath $exe -ArgumentList ('--qa --qa-all-brands --data "{0}"' -f $data) `
        -WorkingDirectory $data -PassThru
    $window = [IntPtr]::Zero
    $startup = [System.Diagnostics.Stopwatch]::StartNew()
    while ($startup.Elapsed.TotalSeconds -lt 15 -and -not $process.HasExited) {
        $candidate = [MouseHubQACapture]::FindByClass($qaClass)
        [uint32]$ownerPid = 0
        if ($candidate -ne [IntPtr]::Zero) {
            [void][MouseHubQACapture]::GetWindowThreadProcessId($candidate, [ref]$ownerPid)
            if ($ownerPid -eq $process.Id -and [MouseHubQACapture]::IsWindowVisible($candidate)) {
                $window = $candidate
                break
            }
        }
        Start-Sleep -Milliseconds 100
    }
    if ($window -eq [IntPtr]::Zero) {
        throw "No visible QA window found for launched PID $($process.Id). See $data."
    }
    Start-Sleep -Milliseconds 1000 # Allow the isolated engine's first device update to land.

    # appQAView addresses pages and popup IDs, independent of geometry or registration order.
    $appQAView = 0x8006
    $appQASelect = 0x8007
    $appQADevice = 0x8008
    $appQATab = 0x8009
    $wmMouseWheel = 0x020A
    $wmClose = 0x0010
    $noPopup = 0
    $lodPopup = 1
    $profilePopup = 2
    $micGainPopup = 3
    $parametersPage = 2
    $profilesPage = 3
    $rtPage = 6
    $pages = @(
        @{ Index = 0; Popup = $noPopup; File = '00-home.png' }
        @{ Index = 1; Popup = $noPopup; File = '01-performance.png' }
        @{ Index = $parametersPage; Popup = $noPopup; File = '02-parameters.png' }
        @{ Index = $profilesPage; Popup = $noPopup; File = '03-profiles.png' }
        @{ Index = 4; Popup = $noPopup; File = '04-overview.png' }
        @{ Index = 5; Popup = $noPopup; File = '05-settings.png' }
        @{ Index = $parametersPage; Popup = $lodPopup; File = '06-lod-popup.png' }
    )
    foreach ($page in $pages) {
        Send-QAMessage $appQAView $page.Index $page.Popup -RequireAck
        Start-Sleep -Milliseconds 250
        Save-QAImage $page.File
    }
    # One downward notch on the open LOD popup; the app ignores cursor position.
    Send-QAMessage $wmMouseWheel 4287102976 # 0xFF880000: signed -120 in the high word
    Start-Sleep -Milliseconds 250
    Save-QAImage '07-lod-popup-scrolled.png'

    # Switch the edited profile using its normal dropdown. The QA-only Game
    # preset runs at 4000 Hz; no UI state is persisted or hardware accessed.
    Send-QAMessage $appQAView $parametersPage $profilePopup -RequireAck
    Send-QAMessage $appQASelect 1 -RequireAck # Game (zero-based fixture row)
    Start-Sleep -Milliseconds 250
    Save-QAImage '08-parameters-4000hz.png'
    Send-QAMessage $appQAView $parametersPage $profilePopup -RequireAck
    Send-QAMessage $appQASelect 0 -RequireAck # Daily

    $overviewPage = 4
    foreach ($fixture in @(@{ Device = 1; Brand = 'lamzu' }, @{ Device = 2; Brand = 'vaxee' }, @{ Device = 3; Brand = 'moondrop' })) {
        Send-QAMessage $appQADevice $fixture.Device -RequireAck
        $devicePages = @(@{ Index = 0; Name = 'home' }, @{ Index = 1; Name = 'performance' }, @{ Index = $parametersPage; Name = 'parameters' })
        if ($fixture.Brand -eq 'moondrop') {
            $devicePages += @{ Index = $overviewPage; Name = 'overview' }
            $devicePages += @{ Index = 5; Name = 'settings' }
        }
        foreach ($page in $devicePages) {
            Send-QAMessage $appQAView $page.Index $noPopup -RequireAck
            Start-Sleep -Milliseconds 250
            if ($fixture.Brand -eq 'moondrop' -and $page.Name -eq 'parameters' -and
                [MouseHubQACapture]::ChildClasses($window, $true) -notcontains 'Edit') {
                throw 'Expected a visible native EDIT for MOONDROP gain.'
            }
            Save-QAImage ('{0}-{1}.png' -f $fixture.Brand, $page.Name)
        }
        if ($fixture.Brand -eq 'moondrop') {
            Send-QAMessage $appQAView $parametersPage $micGainPopup -RequireAck
            # +15 dB opens on the final page. Require an actual scroll toward 0 dB.
            Send-QAMessage $wmMouseWheel 7864320 -RequireAck # 0x00780000: signed +120 in the high word
            Start-Sleep -Milliseconds 250
            Save-QAImage 'moondrop-mic-gain-popup.png'
            Send-QAMessage $appQAView $parametersPage $profilePopup -RequireAck
            Start-Sleep -Milliseconds 250
            if ([MouseHubQACapture]::ChildClasses($window, $true) -contains 'Edit') {
                throw 'The profile menu did not hide the overlapping MOONDROP gain EDIT.'
            }
            Save-QAImage 'moondrop-profile-popup.png'
        }
    }
    # Rapoo VT3s and VT2 RT QA views (devices 4 and 5 in --qa-all-brands).
    Send-QAMessage $appQADevice 4 -RequireAck
    Send-QAMessage $appQAView $parametersPage $noPopup -RequireAck
    Start-Sleep -Milliseconds 250
    Save-QAImage 'rapoo-vt3s-parameters.png'
    Send-QAMessage $appQAView $rtPage $noPopup -RequireAck
    Start-Sleep -Milliseconds 250
    Save-QAImage 'rapoo-vt3s-optical.png'

    Send-QAMessage $appQADevice 5 -RequireAck
    foreach ($page in @(
        @{ Index = 0; Name = 'home' },
        @{ Index = 1; Name = 'performance' },
        @{ Index = $parametersPage; Name = 'parameters' }
    )) {
        Send-QAMessage $appQAView $page.Index $noPopup -RequireAck
        Start-Sleep -Milliseconds 250
        Save-QAImage ('rapoo-vt2rt-{0}.png' -f $page.Name)
    }
    Send-QAMessage $appQAView $rtPage $noPopup -RequireAck
    foreach ($rtTab in @(
        @{ Index = 0; Name = 'travel' },
        @{ Index = 1; Name = 'rapid' },
        @{ Index = 2; Name = 'vibration' },
        @{ Index = 3; Name = 'sound' }
    )) {
        Send-QAMessage $appQATab $rtTab.Index -RequireAck
        Start-Sleep -Milliseconds 250
        Save-QAImage ('rapoo-vt2rt-rt-{0}.png' -f $rtTab.Name)
    }

    Send-QAMessage $appQADevice 0 -RequireAck

    # Sample the same Profiles page with no popup before and after the normal tray hide.
    # Let paint/visibility changes settle before taking either idle interval.
    Send-QAMessage $appQAView $profilesPage $noPopup -RequireAck
    Start-Sleep -Milliseconds 500
    $visibleIdle = Measure-QAIdle $true
    Send-QAMessage $wmClose
    Start-Sleep -Milliseconds 500
    $hiddenIdle = Measure-QAIdle $false
    $metricsPath = Join-Path $qaDir 'idle-metrics.json'
    [pscustomobject]@{
        Binary = $exe
        DataDirectory = $data
        Pid = $process.Id
        VisiblePage = 'profiles'
        Samples = @($visibleIdle, $hiddenIdle)
    } | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath $metricsPath -Encoding UTF8

    foreach ($sample in @($visibleIdle.Start, $visibleIdle.End)) {
        if ($sample.ChildClasses -notcontains 'Edit') {
            throw "Visible Profiles idle sample had no native EDIT child. See $metricsPath."
        }
    }
    foreach ($sample in @($hiddenIdle.Start, $hiddenIdle.End)) {
        if ($sample.ChildClasses.Count -ne 0) {
            throw "Hidden QA window retained child windows: $($sample.ChildClasses -join ', '). See $metricsPath."
        }
    }
    # Require the reduction at both ends of the idle intervals, not a transient reading.
    $visibleGdiMin = [Math]::Min($visibleIdle.Start.GdiObjects, $visibleIdle.End.GdiObjects)
    $hiddenGdiMax = [Math]::Max($hiddenIdle.Start.GdiObjects, $hiddenIdle.End.GdiObjects)
    if ($hiddenGdiMax -ge $visibleGdiMin) {
        throw "Hidden GDI objects (max $hiddenGdiMax) did not fall below visible (min $visibleGdiMin). See $metricsPath."
    }
    # Private commit and kernel handles should not grow when hiding. Unlike
    # private commit, the resident working set can fluctuate with OS paging.
    if ($hiddenIdle.End.PrivateBytes -gt $visibleIdle.End.PrivateBytes) {
        throw "Private bytes increased after tray hide. See $metricsPath."
    }
    if ($hiddenIdle.End.WorkingSetBytes -gt ($visibleIdle.End.WorkingSetBytes + 1MB)) {
        throw "Working set grew by more than 1 MiB after tray hide. See $metricsPath."
    }
    if ($hiddenIdle.End.ProcessHandles -gt $visibleIdle.End.ProcessHandles) {
        throw "Process handle count increased after tray hide. See $metricsPath."
    }
    Write-Host "QA screenshots and idle-metrics.json: $qaDir"
} finally {
    if ($null -ne $process) {
        try {
            if (-not $process.HasExited) {
                # The retained Process object refers only to the instance we launched.
                $process.Kill()
            }
            if (-not $process.WaitForExit(5000)) {
                throw "QA process $($process.Id) did not exit after termination."
            }
        } finally {
            $process.Dispose()
        }
    }
}
