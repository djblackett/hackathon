# The whole way through the real window on Windows, with made-up files: first
# start, choosing with the dialog of the system, checking, starting, closing
# during the work, stopping, a program that is ended by force, going on, and two
# windows at once. Start it with quiet.exe, and nothing appears on the screen.
#   -Part 1 ends with the forced end, -Part 2 goes on from there
param([string]$Exe, [string]$Fixture, [int]$Part = 1, [int]$Sets = 60)
$ErrorActionPreference = "Stop"
. "$PSScriptRoot\window.ps1"
$d = "$env:TEMP\file-review-flow"
if ($Part -eq 1 -and (Test-Path $d)) { Remove-Item $d -Recurse -Force }
OwnProfile "$d\local"
$results = "$d\local\File review\Analyses"
function Workers { @(Get-CimInstance Win32_Process | ? { $_.CommandLine -match "--internal" -and $_.ExecutablePath -eq $Exe }) }
function State { (Get-ChildItem $results -Directory | sort Name | select -First 1 | % { (Get-Content "$($_.FullName)\job.json" -Raw | ConvertFrom-Json).status.state }) }
function Unchanged($stage) { $diff = & $Fixture -changes "$d\files.json" "$d\files"; Say "files unchanged after $stage" ($LASTEXITCODE -eq 0 -and -not $diff) ($diff -join '; ') }
function Gone($most = 10) { $sw = [Diagnostics.Stopwatch]::StartNew(); while ((Workers) -and $sw.Elapsed.TotalSeconds -lt $most) { Start-Sleep -Milliseconds 50 }; Say "no worker is left" (-not (Workers)) ("after {0:n1} s" -f $sw.Elapsed.TotalSeconds) }
function Start-One { $script:p = Start-Process $Exe -PassThru; $null = $p.Handle; $script:w = Window $p }
function GoOn { Press (Find $w $C::Button "Go on*: *" -Like); Press (Find $w $C::Button "Go on"); $m = Named $w "Analysis is running"; Say "it goes on" ($m -ne $null) $m }
if ($Part -eq 1) {
  $null = & $Fixture -sources "$d\files" -files-only -collection $Sets -out "$d\none"
  $null = & $Fixture -snapshot "$d\files.json" "$d\files"
  Start-One; Say "window appears" ($w -ne $null) $w.Current.Name
  $m = Named $w "What would you like to do?"; Say "first start" ($m -ne $null) $m
  $m = Status $w "None yet.*"; Say "no earlier analyses" ($m -ne $null)
  Say "nothing written for results" (-not (Test-Path $results))
  $t = Choose $w $null "Choose a folder to analyse*"; Say "dialog opens and cancels" ($t -like "Choose a folder to analyse*") $t
  $null = Choose $w "$d\files" "Choose a folder to analyse*"; $m = Named $w "New analysis"; Say "a folder is chosen" ($m -ne $null) $m
  Press (Find $w $C::Button "Check before starting"); $m = Status $w "* folders*"; Say "counted" ($m -ne $null) $m
  Say "nothing written before the start" (-not (Test-Path $results))
  Press (Find $w $C::Button "Start analysis"); $m = Named $w "Analysis is running"; Say "it starts" ($m -ne $null) $m
  $end = (Get-Date).AddSeconds(5); do { $n = @(Workers).Count } while (-not $n -and (Get-Date) -lt $end); Say "workers read files" ($n -gt 0) $n
  $null = $p.CloseMainWindow(); $b = Find $w $C::Button "Keep the window open" 4; Say "closing asks first" ($b -ne $null -and -not $p.HasExited)
  if ($b) { Press $b }; Start-Sleep -Milliseconds 500; Say "the window stays" (-not $p.HasExited) (State)
  $sw = [Diagnostics.Stopwatch]::StartNew(); Press (Find $w $C::Button "Stop analysis"); $m = Named $w "Analysis stopped before its end"; Say "it stops" ($m -ne $null) ("{0:n1} s" -f $sw.Elapsed.TotalSeconds)
  Gone; Say "stored as stopped" ((State) -eq "cancelled") (State); Unchanged "stopping"
  Press (Find $w $C::Button "Start page"); GoOn
  $end = (Get-Date).AddSeconds(5); do { $n = @(Workers).Count } while (-not $n -and (Get-Date) -lt $end)
  $p.Kill(); $null = $p.WaitForExit(5000); Say "ended by force during the work" ($n -gt 0) "$n workers"
  Gone; Unchanged "a forced end"
} else {
  Start-One; $m = Status $w "Interrupted: the program ended*"; Say "the interrupted analysis is found" ($m -ne $null) $m
  GoOn
  $first = $p; $one = $w; Start-One
  $m = Status $w "Another window is working on it*" 8; Say "a second window leaves it alone" ($m -ne $null) $m
  $b = Find $w $C::Button "Go on*: *" 1 -Like; Say "and doesn't offer to go on" ($b -eq $null)
  $null = $p.CloseMainWindow(); $null = $p.WaitForExit(8000); Say "the second window closes at once" $p.HasExited
  $p = $first; $w = $one
  $m = Status $w "What was found in * files" 60; Say "complete, and its results open" ($m -ne $null) $m
  Gone; Say "stored as finished" ((State) -like "completed*") (State)
  Press (Find $w $C::Button "*groups of exact duplicates" -Like); $m = Status $w "1*of * groups"; Say "a number leads to its list" ($m -ne $null) $m
  Press (Find $w $C::Button "Close review"); Press (Find $w $C::Button "Open results: *" -Like); $m = Named $w "What was read"; Say "opened again from the list" ($m -ne $null)
  Unchanged "the analysis"
  $own = Get-NetTCPConnection -EA SilentlyContinue | ? { $_.OwningProcess -eq $p.Id }; Say "no connection of the program itself" (-not $own)
  # Closing with the question answered by stopping.
  Press (Find $w $C::Button "Start page"); Press (Find $w $C::Button "New analysis of the same folders*" -Like); Press (Find $w $C::Button "Check before starting"); $null = Status $w "* folders*"
  Press (Find $w $C::Button "Start analysis"); $null = Named $w "Analysis is running"; $null = $p.CloseMainWindow()
  $sw = [Diagnostics.Stopwatch]::StartNew(); Press (Find $w $C::Button "Stop, save and close"); $null = $p.WaitForExit(20000); Say "stopped, saved and closed" ($p.HasExited -and $p.ExitCode -eq 0) ("{0:n1} s" -f $sw.Elapsed.TotalSeconds)
  Gone; $all = @(Get-ChildItem $results -Directory); Say "the second analysis has its own folder" ($all.Count -eq 2)
  $s = ($all | sort Name | select -Last 1 | % { (Get-Content "$($_.FullName)\job.json" -Raw | ConvertFrom-Json).status.state }); Say "and is stored as stopped" ($s -eq "cancelled") $s
  Unchanged "everything"
  Start-Sleep 2; Remove-Item $d -Recurse -Force -EA SilentlyContinue
}
