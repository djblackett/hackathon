# Which process of the app talks to whom, over 25 seconds. Addresses only.
# A first start differs from all later ones, so Profile names a folder that takes
# the place of %LOCALAPPDATA% for this program. With Reviews the measurement build
# browses by itself meanwhile, to tell a program at rest from one in use. Then
# the profile is searched for Words that only reports hold.
param([string]$Exe, [int]$Seconds = 25, [string]$Profile = "", [string]$Reviews = "", [string[]]$Words = @("recovered/disk", "folder-000/", "subject-"))
if ($Profile) { mkdir $Profile -Force | Out-Null; $env:LOCALAPPDATA = $Profile }
if ($Reviews) { $env:REVIEW_MEASURE_DIRS = $Reviews; $env:REVIEW_MEASURE_OUT = "$env:TEMP\network-run.json"; $env:REVIEW_MEASURE_MODE = "memory" }
$p = Start-Process $Exe -PassThru; $null = $p.Handle
$sw = [Diagnostics.Stopwatch]::StartNew(); $seen = @{}; $oneauth = $false
while ($sw.Elapsed.TotalSeconds -lt $Seconds) {
  $own = @{ $p.Id = "program" }; $all = Get-CimInstance Win32_Process -Property ProcessId, ParentProcessId, CommandLine, CreationDate
  do { $n = $own.Count; foreach ($x in $all) {
    if ($own.ContainsKey([int]$x.ParentProcessId) -and -not $own.ContainsKey([int]$x.ProcessId) -and $x.CreationDate -ge $p.StartTime) {
      $own[[int]$x.ProcessId] = if ($x.CommandLine -match "--utility-sub-type=(\S+)" -or $x.CommandLine -match "--type=(\S+)") { "WebView2 $($Matches[1])" } else { "WebView2 browser" }
    } } } while ($own.Count -gt $n)
  foreach ($c in Get-NetTCPConnection -EA SilentlyContinue | ? { $own.ContainsKey([int]$_.OwningProcess) -and $_.State -ne "Bound" }) {
    $k = "$($own[[int]$c.OwningProcess]) -> $($c.RemoteAddress):$($c.RemotePort)"
    if (-not $seen[$k]) { $seen[$k] = "{0:n0} s" -f $sw.Elapsed.TotalSeconds }
  }
  Start-Sleep -Milliseconds 200
}
foreach ($i in $own.Keys) { if ($own[$i] -eq "WebView2 browser") { $oneauth = [bool]((Get-Process -Id $i).Modules | ? { $_.ModuleName -eq "oneauth.dll" }) } }
"$($own.Count) processes, oneauth.dll in the browser process: $oneauth"
foreach ($k in $seen.Keys) { "after $($seen[$k])  $k" }
if (-not $seen.Count) { "no connection" }
$null = $p.CloseMainWindow(); $null = $p.WaitForExit(8000)
if ($Profile) {
  Start-Sleep 1
  $files = Get-ChildItem $Profile -Recurse -File -Force -EA SilentlyContinue
  "profile: $($files.Count) files, $([math]::Round(($files | measure Length -Sum).Sum / 1MB, 1)) MB"
  foreach ($w in $Words) {
    $hit = foreach ($f in $files) { try { $b = [IO.File]::ReadAllBytes($f.FullName) } catch { continue }
      if ([Text.Encoding]::GetEncoding(28591).GetString($b).Contains($w) -or [Text.Encoding]::Unicode.GetString($b).Contains($w)) { $f.FullName.Substring($Profile.Length) } }
    "profile holds '$w': $(if ($hit) { $hit -join ', ' } else { 'no' })"
  }
}
