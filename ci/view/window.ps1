# The viewers in the window of the Windows app: starts it with a way in for tests and runs
# webview.mjs there. Leaves pictures (webview-*.png).
#   ci/view/window.ps1 C:\path\Netspline.exe
param([string]$exe)
$name = [IO.Path]::GetFileNameWithoutExtension($exe)
Get-Process $name, "$($name.ToLower())-node" -ErrorAction SilentlyContinue | Stop-Process -Force
Start-Sleep 2
npm install -g playwright@1.63.0 | Out-Null
$env:NODE_PATH = npm root -g
$see = "$env:USERPROFILE\See"
New-Item -ItemType Directory -Force $see | Out-Null
Copy-Item internal/media/testdata/*, internal/picture/testdata/*, internal/paper/testdata/* $see
Set-Content "$see\a note.log" 'a line'
$pdf = "%PDF-1.4`n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj`n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj`n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 300 200]/Contents 4 0 R/Resources<</Font<</F 5 0 R>>>>>>endobj`n4 0 obj<</Length 46>>stream`nBT /F 24 Tf 40 100 Td (A page of a PDF) Tj ET`nendstream endobj`n5 0 obj<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>endobj`ntrailer<</Root 1 0 R>>`n"
[IO.File]::WriteAllText("$see\plan.pdf", $pdf)
$key = 'HKLM:\Software\Policies\Microsoft\Edge\WebView2\AdditionalBrowserArguments'
New-Item -Force $key | Out-Null
Set-ItemProperty $key '*' '--remote-debugging-port=9222'
Start-Process $exe
$env:EXPECT = '1'
node ci/view/webview.mjs $see $PWD
$code = $LASTEXITCODE
Remove-Item $key
Get-Process notepad -ErrorAction SilentlyContinue | Stop-Process
if ($code -ne 0) { throw 'the window does not show what it has to' }
