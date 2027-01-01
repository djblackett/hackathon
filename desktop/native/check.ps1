# Uses the release build through UI Automation and window messages. No key or
# mouse event is sent. Start it with quiet.exe, and nothing appears on the screen.
# This is no test with a screen reader.
#   -Exe      full path of FileReview.exe
#   -Fixture  full path of fixture.exe, which compares the reviews after each stage
#   -Reviews  folder with full-10000, and without -Explore also with names-0,
#             names-32, names-10000, names-100000 and full-100000, see docs/m8b2b.md
#   -Previews looks into the files of "real", which fixture -sources makes, and ends
#             the program while it reads one. With -Kill it is ended by force.
param([string]$Exe, [string]$Fixture, [string]$Reviews, [switch]$Explore, [string]$Only, [switch]$Previews, [switch]$Kill)
$ErrorActionPreference = "Stop"
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
Add-Type -TypeDefinition 'using System;using System.Text;using System.Collections.Generic;using System.Runtime.InteropServices;public class K{public delegate bool F(IntPtr h,IntPtr l);
[DllImport("user32.dll")]public static extern bool EnumChildWindows(IntPtr p,F f,IntPtr l);[DllImport("user32.dll",CharSet=CharSet.Unicode)]public static extern int GetClassName(IntPtr h,StringBuilder s,int n);
[DllImport("user32.dll",CharSet=CharSet.Unicode)]public static extern IntPtr SendMessage(IntPtr h,int m,IntPtr w,string l);[DllImport("user32.dll")]public static extern bool PostMessage(IntPtr h,int m,IntPtr w,IntPtr l);
[DllImport("user32.dll")]public static extern int GetDlgCtrlID(IntPtr h);[DllImport("user32.dll")]public static extern bool IsWindowVisible(IntPtr h);
public static List<IntPtr> Of(IntPtr p,string c){var r=new List<IntPtr>();EnumChildWindows(p,(h,l)=>{var s=new StringBuilder(80);GetClassName(h,s,80);if(s.ToString()==c&&IsWindowVisible(h))r.Add(h);return true;},IntPtr.Zero);return r;}}'
$d = "$env:TEMP\file-review-check"
$A = [System.Windows.Automation.AutomationElement]; $Scope = [System.Windows.Automation.TreeScope]; $C = [System.Windows.Automation.ControlType]
function Cond($p, $v) { New-Object System.Windows.Automation.PropertyCondition($p, $v) }
function Find($root, $type, $name, $most = 15, [switch]$Like) {
  $end = (Get-Date).AddSeconds($most)
  while ((Get-Date) -lt $end) {
    foreach ($e in $root.FindAll($Scope::Descendants, (Cond $A::ControlTypeProperty $type))) {
      try { $n = $e.Current.Name } catch { continue }
      if (($Like -and $n -like $name) -or $n -eq $name) { return $e }
    }
    Start-Sleep -Milliseconds 100
  }
}
function Press($e) {
  $x = $null
  if ($e.TryGetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern, [ref]$x)) { $x.Invoke() }
  elseif ($e.TryGetCurrentPattern([System.Windows.Automation.ExpandCollapsePattern]::Pattern, [ref]$x)) { if ($x.Current.ExpandCollapseState -eq "Expanded") { $x.Collapse() } else { $x.Expand() } }
  else { $e.GetCurrentPattern([System.Windows.Automation.TogglePattern]::Pattern).Toggle() } # a button with a pressed state
}
function SetText($e, $v) { $e.GetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern).SetValue($v) }
function Say($what, $ok, $more = "") { "{0}  {1}  {2}" -f $(if ($ok) { "ok  " } else { "FAIL" }), $what, $more }
function Status($w, $like, $most = 15) {
  $end = (Get-Date).AddSeconds($most)
  while ((Get-Date) -lt $end) {
    foreach ($e in $w.FindAll($Scope::Descendants, (Cond $A::ControlTypeProperty $C::Text))) { try { if ($e.Current.Name -like $like) { return $e.Current.Name } } catch {} }
    Start-Sleep -Milliseconds 100
  }
}
function Named($w, $name, $most = 8) {
  $end = (Get-Date).AddSeconds($most)
  while ((Get-Date) -lt $end) { $e = $w.FindFirst($Scope::Descendants, (Cond $A::NameProperty $name)); if ($e) { return "$($e.Current.Name) ($($e.Current.LocalizedControlType))" }; Start-Sleep -Milliseconds 100 }
}
function Choose($w, $path) {
  Press (Find $w $C::Button "Open review folder*" -Like)
  $box = $null; $end = (Get-Date).AddSeconds(10)
  while (-not $box -and (Get-Date) -lt $end) {
    Start-Sleep -Milliseconds 100
    foreach ($r in @($w, $A::RootElement)) { $k = $r.FindFirst($Scope::Children, (Cond $A::ClassNameProperty "#32770")); if ($k -and $k.Current.ProcessId -eq $p.Id) { $box = $k } }
  }
  if (-not $box) { return "no dialog" }
  $title = $box.Current.Name
  $h = [IntPtr]$box.Current.NativeWindowHandle; Start-Sleep -Milliseconds 400
  $buttons = [K]::Of($h, "Button")
  if ($path -eq $null) { $hit = $buttons | ? { [K]::GetDlgCtrlID($_) -eq 2 } }
  else {
    $edit = [K]::Of($h, "Edit") | select -Last 1
    $null = [K]::SendMessage($edit, 0xC, [IntPtr]::Zero, $path)
    $hit = $buttons | ? { [K]::GetDlgCtrlID($_) -eq 1 }
  }
  $null = [K]::PostMessage(@($hit)[0], 0xF5, [IntPtr]::Zero, [IntPtr]::Zero)
  $title
}
# The listing of a folder can hold old times, so fixture asks each open file.
mkdir $d -Force | Out-Null
$unrest = & $Fixture -snapshot "$d\reviews.json" $Reviews
foreach ($x in $unrest) { "note  before the program started: $x" }
function Unchanged($stage) { $diff = & $Fixture -changes "$d\reviews.json" $Reviews; Say "reviews unchanged after $stage" ($LASTEXITCODE -eq 0 -and -not $diff) ($diff -join '; ') }
$p = Start-Process $Exe -PassThru; $null = $p.Handle
$end = (Get-Date).AddSeconds(15)
do { Start-Sleep -Milliseconds 100; $w = $A::RootElement.FindFirst($Scope::Children, (Cond $A::ProcessIdProperty $p.Id)) } while (-not $w -and (Get-Date) -lt $end)
Say "window appears" ($w -ne $null) $w.Current.Name
$open = Find $w $C::Button "Open review folder*" -Like
Say "WebView2 shows the page to UI Automation" ($open -ne $null) $open.Current.Name
$t = Choose $w $null
Say "native folder dialog opens and cancels" ($t -and $t -ne "no dialog") $t
if (-not $Explore -and -not $Previews) {
mkdir "$d\bad" -Force | Out-Null; "{" | Set-Content "$d\bad\names.json"; mkdir "$d\nothing" -Force | Out-Null
foreach ($x in @(@("$d\nothing", "Choose a readable*", "folder without a review"), @("$d\bad", "Choose a readable*", "broken names.json"))) {
  $null = Choose $w $x[0]; $m = Status $w $x[1]; Say $x[2] ($m -ne $null) $m
}
}
if ($Previews) { $list = @(,@("real", "1*50 of 74")) } elseif ($Explore) { $list = @(,@("full-10000", "1*50 of 10*000")) } else { $list = @(@("names-0", "Empty analysis"), @("names-32", "1*32 of 32"), @("full-100000", "1*50 of 100*000"), @("names-10000", "1*50 of 10*000"), @("names-32", "1*32 of 32"), @("names-100000", "1*50 of 100*000")) }
if ($Only) { $list = @($list | ? { $_[0] -eq $Only }) }
foreach ($x in $list) {
  $null = Choose $w "$Reviews\$($x[0])"; $m = Named $w "What was read" 20; Say "overview of $($x[0])" ($m -ne $null)
  Press (Find $w $C::Button "Files"); $m = Status $w $x[1] 20; Say "open $($x[0])" ($m -ne $null) $m
  if ($x[0] -eq "full-10000") {
    $edit = $w.FindAll($Scope::Descendants, (Cond $A::ControlTypeProperty $C::Edit)) | select -First 1
    SetText $edit "f0000123"; $m = Status $w "1*1 of 1"; Say "search" ($m -ne $null) $m
    $table = $w.FindFirst($Scope::Descendants, (Cond $A::ControlTypeProperty $C::Table)); if (-not $table) { $table = $w.FindFirst($Scope::Descendants, (Cond $A::ControlTypeProperty $C::DataGrid)) }
    Say "table is a table" ($table -ne $null) "$($table.Current.Name)"
    $row = Find $w $C::Button "*f0000123*" 5 -Like; Press $row
    $m = Status $w "Evidence loaded"; Say "select and read evidence" ($m -ne $null) $m
    SetText $edit "f0000415"; $null = Status $w "1*1 of 1"; Press (Find $w $C::Button "*f0000415*" 5 -Like)
    $b = Find $w $C::Button "a copy that was cut off" 8 -Like; if (-not $b) { $b = Find $w $C::Button "*cut off*" 3 -Like }; Say "borrowed name offers its relation" ($b -ne $null) "$($b.Current.Name)"
    Press $b; $m = Named $w "What this does not show"; Say "relation shows evidence and limits" ($m -ne $null) $m
    Press (Find $w $C::Button "Back to */*" 5 -Like); $b = Find $w $C::Button "*f0000414*" 8 -Like; Say "back at the file, with the source" ($b -ne $null) $b.Current.Name
    Press $b; $m = Named $w "Related files"; Say "source opens" ($m -ne $null) $m
    SetText $edit ""; $m = Status $w "1*50 of 10*000"
    Press (Find $w $C::Button "Next"); $m = Status $w "51*100 of 10*000"; Say "next page" ($m -ne $null) $m
    $go = Find $w $C::Edit "Go to*" 5 -Like; SetText $go "7777"; Press (Find $w $C::Button "Go"); $m = Status $w "7751*7800 of 10*000"; Say "go to a result" ($m -ne $null) $m
    Press (Find $w $C::Button "Type*" -Like); $m = Status $w "1*50 of 10*000"; Say "sort" ($m -ne $null) $m
    Press (Find $w $C::Button "Exact duplicates"); $m = Status $w "1*50 of 482 groups"; Say "duplicate groups" ($m -ne $null) $m
    $row = Find $w $C::Button "/recovered/*" 5 -Like; Press $row; $m = Status $w "*files have the same bytes*"; Say "members of the largest group" ($m -ne $null) $m
    $m = Status $w "*not space that is safe to free*" 3; Say "storage is not called free" ($m -ne $null) $m
    Unchanged "files and duplicates"
    Press (Find $w $C::Button "Versions"); $m = Status $w "1*50 of 386 families"; Say "families of versions" ($m -ne $null) $m
    Press (Find $w $C::Button "Documents*" -Like); Start-Sleep -Milliseconds 300; Press (Find $w $C::Button "Documents*" -Like); Start-Sleep -Milliseconds 300
    $row = Find $w $C::Button "subject-*" 5 -Like; Press $row; $m = Status $w "Nothing in the documents settles an order*"; Say "the largest family has no order" ($m -ne $null) $m
    Press (Find $w $C::Button "List them under Files"); $m = Status $w "1*50 of 100"; Say "its members under Files" ($m -ne $null) $m
    Press (Find $w $C::Button "Back to Versions"); $m = Status $w "Nothing in the documents settles an order*"; Say "back at the family" ($m -ne $null) $m
    Press (Find $w $C::Button "Collections"); $m = Status $w "1*50 of * collections"; Say "collections" ($m -ne $null) $m
    $row = Find $w $C::Button "No title*" 5 -Like; Press $row; $m = Status $w "The program proposes this group. Nobody has confirmed it*"; Say "a collection is a proposal" ($m -ne $null) $m
    Press (Find $w $C::Button "Overview"); Press (Find $w $C::Button "*without a proposal" 5 -Like); $m = Status $w "1*50 of *"; Say "a number leads to its files" ($m -ne $null) $m
    Unchanged "versions, collections and overview"
  }
  if ($x[0] -eq "real") {
    $edit = $w.FindAll($Scope::Descendants, (Cond $A::ControlTypeProperty $C::Edit)) | select -First 1
    function Look($name) { SetText $edit $name; $null = Status $w "1*1 of 1"; Press (Find $w $C::Button "*$name" 5 -Like); $null = Status $w "Evidence loaded" }
    function Workers { @(Get-CimInstance Win32_Process -Filter "ParentProcessId=$($p.Id)" | ? { $_.CommandLine -match "--internal" }) }
    foreach ($y in @(@("holiday.jpg", "picture", "Picture shown."), @("cut.png", "picture", "Picture shown, incomplete."), @("enormous.png", "picture", "No preview. The picture is too large*"), @("notes.txt", "text", "Text shown."), @("survey-cut.pdf", "text", "Text shown, incomplete."), @("bomb.docx", "text", "Text shown, incomplete."), @("survey.pdf", "page", "*"))) {
      if ($env:FILE_REVIEW_CONTAINED -eq "1" -and $y[0] -in @("survey-cut.pdf")) { $y[2] = "No preview. Recovery of fragments*" }
      Look $y[0]; Press (Find $w $C::Button "Show $($y[1])"); $m = if ($y[2] -eq "*") { Status $w "*Page 1 shown.*" 8 } else { Status $w $y[2] }
      Say "$($y[1]) of $($y[0])" ($m -ne $null) $m
      if ($y[0] -eq "holiday.jpg") { $m = Named $w "Preview of holiday.jpg. What it shows is not described."; Say "a picture with a name" ($m -ne $null) $m }
    }
    Say "no worker stays after its preview" (@(Workers).Count -eq 0)
    Unchanged "previews"
    $own = Get-NetTCPConnection -EA SilentlyContinue | ? { $_.OwningProcess -eq $p.Id }; Say "no connection of the program itself" (-not $own)
    Look "poster.jpg"; Press (Find $w $C::Button "Show picture"); $end = (Get-Date).AddSeconds(3)
    do { $at = @(Workers) } while (-not $at -and (Get-Date) -lt $end)
    Say "a worker reads the largest picture" ($at.Count -eq 1) "$(($at | % { "$($_.Name), $([math]::Round($_.WorkingSetSize / 1MB)) MB" }) -join ', ')"
    $sw = [Diagnostics.Stopwatch]::StartNew(); if ($Kill) { $p.Kill() } else { $null = $p.CloseMainWindow() }
    do { Start-Sleep -Milliseconds 5; $left = $at | ? { $q = Get-Process -Id $_.ProcessId -EA SilentlyContinue; $q -and -not $q.HasExited } } while ($left -and $sw.Elapsed.TotalSeconds -lt 10)
    Say "the worker ends with the program" (-not $left) ("after {0:n0} ms" -f $sw.Elapsed.TotalMilliseconds)
    $null = $p.WaitForExit(10000); Say "the program ends" $p.HasExited "exit $($p.ExitCode)"
    Unchanged "ending during a preview"
    Remove-Item "$d\reviews.json", $d -Recurse -EA SilentlyContinue
    exit
  }
  Press (Find $w $C::Button "Close review")
}
$tree = @($p.Id); do { $n = $tree.Count; $tree += Get-CimInstance Win32_Process | ? { $tree -contains $_.ParentProcessId -and $tree -notcontains $_.ProcessId } | % ProcessId } while ($tree.Count -gt $n)
$net = Get-NetTCPConnection -EA SilentlyContinue | ? { $tree -contains $_.OwningProcess }
$udp = Get-NetUDPEndpoint -EA SilentlyContinue | ? { $tree -contains $_.OwningProcess }
$net = $net | ? { $_.State -ne "Bound" }; $own = $net | ? { $_.OwningProcess -eq $p.Id }
Say "no connection of the program itself" (-not $own) ""
$talk = ($net | % { "$((Get-Process -Id $_.OwningProcess).ProcessName) $($_.RemoteAddress):$($_.RemotePort) $($_.State)" }) -join ', '
if ($net) { "known WebView2 is connected, see docs/privacy-architecture.md  $talk" } else { Say "no connection or listener in all $($tree.Count) processes" $true }
Say "no UDP endpoint" (-not $udp) (($udp | % { "$($_.LocalAddress):$($_.LocalPort)" }) -join ' ')
$null = $p.CloseMainWindow(); $null = $p.WaitForExit(10000); $sw = [Diagnostics.Stopwatch]::StartNew()
Say "normal shutdown" ($p.HasExited -and $p.ExitCode -eq 0) "exit $($p.ExitCode)"
do { Start-Sleep -Milliseconds 50; $left = $tree | ? { Get-Process -Id $_ -EA SilentlyContinue } } while ($left -and $sw.Elapsed.TotalSeconds -lt 15)
if (-not $left) { Say "no process left" $true ("after {0:n1} s" -f $sw.Elapsed.TotalSeconds) } else { Say "our own process is gone" ($left -notcontains $p.Id); "known helpers of WebView2 are still listed after 15 s, see docs/m8b2b.md" }
foreach ($x in $left) { $q = Get-CimInstance Win32_Process -Filter "ProcessId=$x"; $t = if ($q.CommandLine -match "--type=(\S+)") { $Matches[1] } else { "browser" }; "      left: $($q.Name) $t, started $([math]::Round(($q.CreationDate - $p.StartTime).TotalSeconds, 1)) s after the program, parent $(if ($q.ParentProcessId -eq $p.Id) { 'the program' } else { $q.ParentProcessId })" }
  foreach ($x in $left) { # at work, waiting, or already ending
    $q = Get-Process -Id $x -EA SilentlyContinue; if (-not $q) { continue }
    $cpu = $q.TotalProcessorTime.TotalMilliseconds; Start-Sleep -Milliseconds 300; $q.Refresh()
    "      process ${x}: exited $($q.HasExited), $($q.Threads.Count) threads ($(($q.Threads | % { "$($_.ThreadState)/$($_.WaitReason)" } | group | % { "$($_.Count) $($_.Name)" }) -join ', ')), $($q.HandleCount) handles, $([math]::Round($q.TotalProcessorTime.TotalMilliseconds - $cpu)) ms of work in 300 ms"
  }
Unchanged "closing and the end of the program"
Remove-Item "$d\bad", "$d\nothing", "$d\reviews.json", $d -Recurse -EA SilentlyContinue
