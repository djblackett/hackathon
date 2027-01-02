# Opens the program again at once after it was closed, and while it is open.
param([string]$Exe, [int]$Rounds = 5)
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
$env:LOCALAPPDATA = "$env:TEMP\file-review-again"; mkdir $env:LOCALAPPDATA -Force | Out-Null
$A = [System.Windows.Automation.AutomationElement]; $S = [System.Windows.Automation.TreeScope]
function Ready($p) { # seconds until the page shows its button, or the exit status
  $sw = [Diagnostics.Stopwatch]::StartNew()
  while ($sw.Elapsed.TotalSeconds -lt 15) {
    if ($p.HasExited) { return "ended with $($p.ExitCode)" }
    $w = $A::RootElement.FindFirst($S::Children, (New-Object System.Windows.Automation.AndCondition((New-Object System.Windows.Automation.PropertyCondition($A::ProcessIdProperty, $p.Id)), (New-Object System.Windows.Automation.PropertyCondition($A::ClassNameProperty, "WailsWebviewWindow")))))
    if ($w) { foreach ($b in $w.FindAll($S::Descendants, (New-Object System.Windows.Automation.PropertyCondition($A::ControlTypeProperty, [System.Windows.Automation.ControlType]::Button)))) { try { if ($b.Current.Name -like "Open review*") { return "ready after {0:n1} s" -f $sw.Elapsed.TotalSeconds } } catch {} } }
    Start-Sleep -Milliseconds 50
  }
  "no page after 15 s"
}
$p = Start-Process $Exe -PassThru; $null = $p.Handle; "first start: $(Ready $p)"
for ($i = 1; $i -le $Rounds; $i++) {
  Start-Sleep 1; $null = $p.CloseMainWindow(); $null = $p.WaitForExit(8000)
  $p = Start-Process $Exe -PassThru; $null = $p.Handle; "opened again at once: $(Ready $p)"
}
$q = Start-Process $Exe -PassThru; $null = $q.Handle; "a second window beside it: $(Ready $q)"
$null = $p.CloseMainWindow(); $null = $p.WaitForExit(8000); Start-Sleep 1
"the second one after the first was closed: $(Ready $q)"
$null = $q.CloseMainWindow(); $null = $q.WaitForExit(8000); "ended with $($q.ExitCode)"
