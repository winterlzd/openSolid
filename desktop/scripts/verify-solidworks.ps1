# Run explicitly in Windows PowerShell with an empty SOLIDWORKS session.
# The input directory contains only the staged files to be checked.
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$Directory,
    [string]$ReferenceList
)

$ErrorActionPreference = 'Stop'
$files = @(Get-ChildItem -LiteralPath $Directory -File |
    Where-Object { $_.Extension -match '^\.sld(prt|asm|drw)$' } | Sort-Object Name)
if (!$files.Count) { throw 'No SOLIDWORKS documents to verify' }
$hostApp = @(Get-Process -Name SLDWORKS)
if ($hostApp.Count -ne 1) { throw 'Start one SOLIDWORKS session and close its documents.' }
$install = Split-Path -LiteralPath $hostApp[0].Path
$csc = Join-Path $env:WINDIR 'Microsoft.NET\Framework64\v4.0.30319\csc.exe'
$library = Join-Path $install 'SolidWorks.Interop.sldworks.dll'
$constants = Join-Path $install 'SolidWorks.Interop.swconst.dll'
$source = Join-Path $PSScriptRoot 'VerifySolidWorks.cs'
$integral = Join-Path $PSScriptRoot 'SurfaceIntegral.cs'
$checker = Join-Path ([IO.Path]::GetTempPath()) ("OpenSolidVerify-" + [guid]::NewGuid().ToString('N') + ".exe")
try {
    & $csc /nologo /target:exe /platform:x64 /r:System.Web.Extensions.dll /r:System.Windows.Forms.dll "/link:$library" "/link:$constants" "/out:$checker" $source $integral
    if ($LASTEXITCODE) { throw 'Could not build the read-only verifier' }
    if ($ReferenceList) {
        & $checker --references (Resolve-Path -LiteralPath $ReferenceList).Path $files.FullName
    } else {
        & $checker $files.FullName
    }
    if ($LASTEXITCODE) { throw 'SOLIDWORKS verification failed. Review the JSON lines above.' }
    # A deferred close error can outlive the verifier's COM connection.
    if ($hostApp[0].WaitForExit(5000)) { throw 'SOLIDWORKS exited after the last document was closed.' }
    $hostApp[0].Refresh()
    if (!$hostApp[0].Responding) { throw 'SOLIDWORKS is not responding after verification.' }
} finally {
    if (Test-Path -LiteralPath $checker) { Remove-Item -LiteralPath $checker }
}
