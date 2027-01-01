# Starts and closes the program again and again, each time after another while,
# and says how long its processes stay and which they are.
param([string]$Exe, [string]$After = "0.3 1 2 3 4 5 6 7 8", [int]$Most = 12, [switch]$Fresh)
# Fresh gives each start a new copy of the program, as after an update.
foreach ($wait in $After.Split(" ") | % { [double]$_ }) {
  if ($Fresh) { $copy = Join-Path (Split-Path $Exe) "fresh\FileReview.exe"; mkdir (Split-Path $copy) -Force | Out-Null; Copy-Item $Exe $copy -Force; $run = $copy } else { $run = $Exe }
  $p = Start-Process $run -PassThru; $null = $p.Handle
  $start = Get-Date; while (-not $p.MainWindowHandle -or $p.MainWindowHandle -eq 0) { Start-Sleep -Milliseconds 20; $p.Refresh(); if ($p.HasExited) { break } }
  Start-Sleep -Milliseconds ([int]($wait * 1000))
  $own = @{ $p.Id = "program" }; $all = Get-CimInstance Win32_Process -Property ProcessId, ParentProcessId, Name, CommandLine, CreationDate
  do { $n = $own.Count; foreach ($x in $all) { if ($own.ContainsKey([int]$x.ParentProcessId) -and -not $own.ContainsKey([int]$x.ProcessId) -and $x.CreationDate -ge $p.StartTime) { $own[[int]$x.ProcessId] = "$($x.Name) $(if ($x.CommandLine -match '--type=(\S+)') { $Matches[1] } else { 'browser' })" } } } while ($own.Count -gt $n)
  $null = $p.CloseMainWindow(); $null = $p.WaitForExit(8000); $code = if ($p.HasExited) { $p.ExitCode } else { "still running" }
  $sw = [Diagnostics.Stopwatch]::StartNew()
  do { Start-Sleep -Milliseconds 50; $left = @($own.Keys | ? { Get-Process -Id $_ -EA SilentlyContinue }) } while ($left -and $sw.Elapsed.TotalSeconds -lt $Most)
  "closed {0:n1} s after the window: exit {1}, {2} processes, gone after {3:n1} s{4}" -f $wait, $code, $own.Count, $sw.Elapsed.TotalSeconds, $(if ($left) { ", LEFT: " + (($left | % { $own[$_] }) -join ', ') })
  foreach ($x in $left) { # at work, waiting, or already ending
    $q = Get-Process -Id $x -EA SilentlyContinue; if (-not $q) { continue }
    $cpu = $q.TotalProcessorTime.TotalMilliseconds; Start-Sleep -Milliseconds 300; $q.Refresh()
    "    $($own[$x]): exited $($q.HasExited), $($q.Threads.Count) threads ($(($q.Threads | % { "$($_.ThreadState)/$($_.WaitReason)" } | group | % { "$($_.Count) $($_.Name)" }) -join ', ')), $($q.HandleCount) handles, $([math]::Round($q.TotalProcessorTime.TotalMilliseconds - $cpu)) ms of work in 300 ms"
  }
  foreach ($x in $left) { Stop-Process -Id $x -Force -EA SilentlyContinue }
}
