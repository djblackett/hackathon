# What check.ps1 and flow.ps1 share: UI Automation and window messages, without
# any key or mouse event.
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
Add-Type -TypeDefinition 'using System;using System.Text;using System.Collections.Generic;using System.Runtime.InteropServices;public class K{public delegate bool F(IntPtr h,IntPtr l);
[DllImport("user32.dll")]public static extern bool EnumChildWindows(IntPtr p,F f,IntPtr l);[DllImport("user32.dll",CharSet=CharSet.Unicode)]public static extern int GetClassName(IntPtr h,StringBuilder s,int n);
[DllImport("user32.dll",CharSet=CharSet.Unicode)]public static extern IntPtr SendMessage(IntPtr h,int m,IntPtr w,string l);[DllImport("user32.dll")]public static extern bool PostMessage(IntPtr h,int m,IntPtr w,IntPtr l);
[DllImport("user32.dll")]public static extern int GetDlgCtrlID(IntPtr h);[DllImport("user32.dll")]public static extern bool IsWindowVisible(IntPtr h);
public static List<IntPtr> Of(IntPtr p,string c){var r=new List<IntPtr>();EnumChildWindows(p,(h,l)=>{var s=new StringBuilder(80);GetClassName(h,s,80);if(s.ToString()==c&&IsWindowVisible(h))r.Add(h);return true;},IntPtr.Zero);return r;}}'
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
function Choose($w, $path, $button = "Open review folder*") {
  Press (Find $w $C::Button $button -Like)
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
# A profile and a list of analyses of its own, so that nothing of the person who
# uses this computer is read or changed.
function OwnProfile($dir) { mkdir $dir -Force | Out-Null; $env:LOCALAPPDATA = $dir }
# Windows itself sometimes adds small windows to the process, so the class counts.
function Window($p, $most = 15) {
  $own = New-Object System.Windows.Automation.AndCondition((Cond $A::ProcessIdProperty $p.Id), (Cond $A::ClassNameProperty "WailsWebviewWindow"))
  $end = (Get-Date).AddSeconds($most)
  do { Start-Sleep -Milliseconds 100; $w = $A::RootElement.FindFirst($Scope::Children, $own) } while (-not $w -and (Get-Date) -lt $end)
  $w
}
