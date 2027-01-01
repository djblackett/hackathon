# Which process of the app talks to whom, over 25 seconds. Addresses only.
# A first start, without %APPDATA%\FileReview.exe, differs from all later ones.
param([string]$Exe, [int]$Seconds = 25)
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
