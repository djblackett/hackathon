# Analyses a folder in the real window and prints times and memory, to compare
# with fixture -time on the same folder. Start it with quiet.exe. It prints no
# names and no paths.
param([string]$Exe, [string]$Files)
$ErrorActionPreference = "Stop"
. "$PSScriptRoot\window.ps1"
$d = "$env:TEMP\file-review-time"
if (Test-Path $d) { Remove-Item $d -Recurse -Force }
OwnProfile "$d\local"
$sw = [Diagnostics.Stopwatch]::StartNew()
$p = Start-Process $Exe -PassThru; $null = $p.Handle; $w = Window $p
$null = Named $w "What would you like to do?"; "start to first page: {0:n0} ms" -f $sw.Elapsed.TotalMilliseconds
$null = Choose $w $Files "Choose a folder to analyse*"; $null = Named $w "New analysis"
$sw.Restart(); Press (Find $w $C::Button "Check before starting"); $null = Status $w "* folders*"; "check and count: {0:n0} ms" -f $sw.Elapsed.TotalMilliseconds
Press (Find $w $C::Button "Start analysis"); $null = Named $w "Analysis is running"
$own = 0; $workers = 0; $one = 0; $many = 0; $web = 0
$job = { Get-ChildItem "$d\local\File review\Analyses\*\job.json" | select -First 1 | % { Get-Content $_ -Raw | ConvertFrom-Json } }
do {
  Start-Sleep -Milliseconds 700
  $all = Get-CimInstance Win32_Process
  $mine = @($all | ? { $_.ExecutablePath -eq $Exe -and $_.ProcessId -ne $p.Id })
  $tree = @($p.Id); do { $n = $tree.Count; $tree += $all | ? { $tree -contains $_.ParentProcessId -and $tree -notcontains $_.ProcessId } | % ProcessId } while ($tree.Count -gt $n)
  $x = ($all | ? ProcessId -eq $p.Id).PrivatePageCount / 1MB; $own = [math]::Max($own, $x)
  $x = ($mine | measure PrivatePageCount -Sum).Sum / 1MB; $workers = [math]::Max($workers, $x)
  $x = ($mine | measure PrivatePageCount -Maximum).Maximum / 1MB; $one = [math]::Max($one, $x); $many = [math]::Max($many, $mine.Count)
  $x = ($all | ? { $tree -contains $_.ProcessId -and $_.Name -eq "msedgewebview2.exe" } | measure PrivatePageCount -Sum).Sum / 1MB; $web = [math]::Max($web, $x)
  $s = (& $job).status
} while ($s.state -notin "completed", "completed-with-warnings", "failed", "cancelled" -and -not $p.HasExited)
$t = ([datetime]$s.ended - [datetime]$s.began).TotalMilliseconds
"analysis: {0:n0} ms, {1}, steps {2}" -f $t, $s.state, (($s.steps | % { "$($_.name) $($_.millis)" }) -join ', ')
"largest memory seen, every 0.7 s: program {0:n0} MB, WebView2 {1:n0} MB, readers {2:n0} MB in up to {3} processes, one reader {4:n0} MB" -f $own, $web, $workers, $many, $one
$m = Status $w "What was found in * files" 20; "results shown {0:n0} ms after the end" -f ((Get-Date).ToUniversalTime() - ([datetime]$s.ended).ToUniversalTime()).TotalMilliseconds
$null = $p.CloseMainWindow(); $null = $p.WaitForExit(8000)
Start-Sleep 2; Remove-Item $d -Recurse -Force -EA SilentlyContinue
