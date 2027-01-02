# Answers the folder dialog of a running window for native/window.mjs, and takes
# a picture of the whole window with its frame. No key or mouse event is sent.
#   -Id     process of FileReview.exe
#   -Path   folder for the dialog that is open
#   -Frame  file for the picture
param([int]$Id, [string]$Path, [string]$Frame)
$ErrorActionPreference = "Stop"
. "$PSScriptRoot\window.ps1"
$p = Get-Process -Id $Id
if ($Path) {
  $w = Window $p; $box = $null; $end = (Get-Date).AddSeconds(10)
  while (-not $box -and (Get-Date) -lt $end) {
    foreach ($r in @($w, $A::RootElement)) { $k = $r.FindFirst($Scope::Children, (Cond $A::ClassNameProperty "#32770")); if ($k -and $k.Current.ProcessId -eq $Id) { $box = $k } }
    Start-Sleep -Milliseconds 100
  }
  if (-not $box) { "no dialog"; exit 1 }
  $h = [IntPtr]$box.Current.NativeWindowHandle; Start-Sleep -Milliseconds 400
  $null = [K]::SendMessage(([K]::Of($h, "Edit") | select -Last 1), 0xC, [IntPtr]::Zero, $Path)
  $null = [K]::PostMessage(@([K]::Of($h, "Button") | ? { [K]::GetDlgCtrlID($_) -eq 1 })[0], 0xF5, [IntPtr]::Zero, [IntPtr]::Zero)
}
if ($Frame) {
  Add-Type -AssemblyName System.Drawing
  Add-Type -TypeDefinition 'using System;using System.Runtime.InteropServices;public class P{[DllImport("user32.dll")]public static extern bool PrintWindow(IntPtr h,IntPtr dc,uint f);[DllImport("user32.dll")]public static extern bool GetWindowRect(IntPtr h,out R r);public struct R{public int l,t,r,b;}}'
  $h = [IntPtr](Window $p).Current.NativeWindowHandle; $r = New-Object P+R; $null = [P]::GetWindowRect($h, [ref]$r)
  $b = New-Object Drawing.Bitmap(($r.r - $r.l), ($r.b - $r.t)); $g = [Drawing.Graphics]::FromImage($b); $dc = $g.GetHdc()
  $ok = [P]::PrintWindow($h, $dc, 2); $g.ReleaseHdc($dc); $b.Save($Frame); "$ok $($b.Width)x$($b.Height)"
}
