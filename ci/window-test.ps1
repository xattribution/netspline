# The window of the installed Windows app: opened, made full and small again, with a picture
# of each (window-*.png). The page has to go up to the window's top edge, and stay on the screen.
#   ci/window-test.ps1 C:\path\Netspline.exe Netspline
param([string]$exe, [string]$name)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing, System.Windows.Forms
Add-Type @'
using System; using System.Text; using System.Runtime.InteropServices;
public struct R { public int L, T, Right, B; } public struct P { public int X, Y; }
public static class W {
  delegate bool Each(IntPtr h, IntPtr p);
  [DllImport("user32.dll")] static extern bool EnumWindows(Each e, IntPtr p);
  [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h, out uint pid);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int GetWindowText(IntPtr h, StringBuilder s, int n);
  [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int GetClassName(IntPtr h, StringBuilder s, int n);
  // the program has hidden windows with the same name: for the tray, and to be found by a second start
  public static IntPtr Find(uint[] pids, StringBuilder all) {
    IntPtr got = IntPtr.Zero;
    EnumWindows((h, p) => {
      uint pid; GetWindowThreadProcessId(h, out pid);
      if (Array.IndexOf(pids, pid) < 0) return true;
      var t = new StringBuilder(200); var c = new StringBuilder(200); GetWindowText(h, t, 200); GetClassName(h, c, 200);
      R r; GetWindowRect(h, out r);
      all.AppendLine(c + " '" + t + "' visible " + IsWindowVisible(h) + " " + (r.Right - r.L) + " x " + (r.B - r.T));
      if (IsWindowVisible(h) && r.Right - r.L > 300 && r.B - r.T > 300) got = h;
      return true;
    }, IntPtr.Zero);
    return got;
  }
  [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
  [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr h);
  [DllImport("user32.dll")] public static extern bool IsZoomed(IntPtr h);
  [DllImport("user32.dll")] public static extern bool IsIconic(IntPtr h);
  [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out R r);
  [DllImport("user32.dll")] public static extern bool GetClientRect(IntPtr h, out R r);
  [DllImport("user32.dll")] public static extern bool ClientToScreen(IntPtr h, ref P p);
  [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
  [DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
  [DllImport("user32.dll")] public static extern void mouse_event(uint f, int x, int y, uint d, UIntPtr e);
}
'@
[void][W]::SetProcessDPIAware()
function Shot($what) {
  $s = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
  $b = New-Object System.Drawing.Bitmap $s.Width, $s.Height
  [System.Drawing.Graphics]::FromImage($b).CopyFromScreen(0, 0, 0, 0, $b.Size)
  $b.Save("$PWD/window-$what.png")
}
Start-Process $exe # the one that runs already opens its window
$h = [IntPtr]::Zero
foreach ($i in 1..60) {
  Start-Sleep -Milliseconds 500
  $all = New-Object System.Text.StringBuilder
  $h = [W]::Find([uint32[]]@(Get-Process $name -ErrorAction SilentlyContinue | ForEach-Object Id), $all)
  if ($h -ne [IntPtr]::Zero) { break }
}
Write-Host $all
if ($h -eq [IntPtr]::Zero) { Shot 'none'; throw 'no window' }
[void][W]::SetForegroundWindow($h)
Start-Sleep 8

function Look($what) {
  $w = New-Object R; $c = New-Object R; $p = New-Object P
  [void][W]::GetWindowRect($h, [ref]$w); [void][W]::GetClientRect($h, [ref]$c); [void][W]::ClientToScreen($h, [ref]$p)
  Shot $what
  $s = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
  Write-Host "$what`: window $($w.L),$($w.T) to $($w.Right),$($w.B); page at $($p.X),$($p.Y), $($c.Right) x $($c.B); screen $($s.Width) x $($s.Height)"
  @{ w = $w; c = $c; p = $p }
}
function Click($x, $y) { [void][W]::SetCursorPos($x, $y); Start-Sleep -Milliseconds 300; [W]::mouse_event(2, 0, 0, 0, [UIntPtr]::Zero); [W]::mouse_event(4, 0, 0, 0, [UIntPtr]::Zero); Start-Sleep 2 }

$a = Look 'open'
if ($a.p.Y -ne $a.w.T) { throw "there is a title bar of $($a.p.Y - $a.w.T) px over the page" }
Click ($a.p.X + $a.c.Right - 69) ($a.p.Y + 20)
$f = Look 'full'
if (-not [W]::IsZoomed($h)) { throw 'the button in the page did not make the window full' }
if ($f.p.Y -ne 0 -or $f.p.X -ne 0) { throw 'a full window has its page partly outside the screen' }
Click ($f.p.X + $f.c.Right - 69) 20
if ([W]::IsZoomed($h)) { throw 'the button did not make it small again' }
# dragged by the empty part of its top row, left of the buttons
$y = $a.p.Y + 20; $x = $a.p.X + $a.c.Right - 200
[void][W]::SetCursorPos($x, $y); [W]::mouse_event(2, 0, 0, 0, [UIntPtr]::Zero)
foreach ($i in 1..10) { Start-Sleep -Milliseconds 40; [void][W]::SetCursorPos($x - 3 * $i, $y + 2 * $i) }
[W]::mouse_event(4, 0, 0, 0, [UIntPtr]::Zero); Start-Sleep 1
$d = Look 'dragged'
if ($d.w.L -eq $a.w.L -and $d.w.T -eq $a.w.T) { throw 'the window can not be dragged by its top row' }
Click ($d.p.X + $d.c.Right - 115) ($d.p.Y + 20)
if (-not [W]::IsIconic($h)) { throw 'the button did not minimize it' }
