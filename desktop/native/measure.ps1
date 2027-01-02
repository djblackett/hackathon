# One run of the measurement build. Start it with quiet.exe, and nothing appears
# on the screen. Run one at a time: two at once distort each other.
#   measure.ps1 C:\...\FileReview-measure.exe times C:\...\result.json "C:\...\full-10000" f0000100
# Modes: times, memory, cycles (12), many (60 cycles), previews (of fixture -sources). Word is the name of the
# file with the most relations: f and the number of files in the large group.
param($Exe, $Mode, $Out, $Reviews, [string]$Word = "")
$env:LOCALAPPDATA = "$env:TEMP\file-review-measure"; mkdir $env:LOCALAPPDATA -Force | Out-Null
$env:REVIEW_MEASURE_DIRS = $Reviews
$env:REVIEW_MEASURE_OUT = $Out
$env:REVIEW_MEASURE_MODE = $Mode
$env:REVIEW_MEASURE_WORD = $Word
$p = Start-Process $Exe -PassThru; $null = $p.Handle
if (-not $p.WaitForExit(80000)) { "took too long"; $p.Kill() }
"exit $($p.ExitCode)"
