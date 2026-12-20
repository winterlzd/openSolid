# Exercise the actual NSIS setup under a separate, non-administrator token.
# The hosted runner itself is elevated, even for an asInvoker executable.
param([switch]$AsUser)
$ErrorActionPreference = 'Stop'
if ($AsUser) {
    Start-Transcript -Path "$PSScriptRoot\results\install.log"
    try {
        $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
        $principal = [Security.Principal.WindowsPrincipal]::new($identity)
        if ($principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'Unexpected elevated token' }
        $key = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\dev.opensolid.desktop'
        # Secondary Logon can inherit the runner's environment on first use.
        # Resolve this account's profile by SID before expanding shell folders.
        $sid = $identity.User.Value
        $profiles = 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList'
        $env:USERPROFILE = Get-ItemPropertyValue "$profiles\$sid" ProfileImagePath
        $env:LOCALAPPDATA = Join-Path $env:USERPROFILE 'AppData\Local'
        $env:APPDATA = Join-Path $env:USERPROFILE 'AppData\Roaming'
        $env:TEMP = $env:TMP = Join-Path $env:LOCALAPPDATA 'Temp'
        foreach ($folder in $env:APPDATA, $env:TEMP) {
            [IO.Directory]::CreateDirectory($folder) | Out-Null
        }
        $root = Join-Path $env:LOCALAPPDATA 'Programs\openSolid'
        function Test-SetupInstall([string]$scenario) {
            Write-Host "$scenario as $($identity.Name) in $root"
            $proc = Start-Process "$PSScriptRoot\setup.exe" -ArgumentList '/S' -Wait -PassThru
            if ($proc.ExitCode -ne 0) { throw "Setup exited with $($proc.ExitCode)" }
            $actual = Get-ItemPropertyValue $key InstallLocation
            if ($actual -ne $root) { throw "Expected $root, installed to $actual" }
            foreach ($name in 'openSolid.exe','Uninstall.exe') {
                if ((Get-Item "$root\$name").Length -le 0) { throw "Invalid $name" }
            }
            $worker = Get-ChildItem $root -Recurse -Filter 'opensolid-occt.exe'
            if (!$worker) { throw 'Missing OCCT worker' }
            & $worker.FullName --version
            if ($LASTEXITCODE -ne 0) { throw 'Installed OCCT failed to load' }
        }
        Test-SetupInstall 'Clean installation'
        Test-SetupInstall 'In-place upgrade'
        Set-ItemProperty $key InstallLocation "${env:ProgramFiles(x86)}\openSolid"
        Test-SetupInstall 'Recovery from protected InstallLocation'
        Set-Content "$PSScriptRoot\results\root.txt" $root -Encoding ascii
    } catch {
        Write-Host $_.Exception.Message $_.ScriptStackTrace
        throw
    } finally { Stop-Transcript }
    exit 0
}

$version = (Get-Content package.json -Raw | ConvertFrom-Json).version
$stage = (Resolve-Path 'build\windows-amd64').Path
$dir = Join-Path $env:PUBLIC ('setup-' + [guid]::NewGuid())
$name = 'osd' + [guid]::NewGuid().ToString('N').Substring(0,10)
$password = ConvertTo-SecureString ([guid]::NewGuid().ToString() + 'aA9!') -AsPlainText -Force
$user = New-LocalUser -Name $name -Password $password
try {
    Add-LocalGroupMember -SID 'S-1-5-32-545' -Member $user
    New-Item "$dir\results" -ItemType Directory -Force | Out-Null
    Copy-Item $PSCommandPath "$dir\test.ps1"
    Copy-Item "$stage\opensolid-setup-$version-amd64.exe" "$dir\setup.exe"
    icacls "$dir\results" /grant "${name}:(OI)(CI)M"
    if ($LASTEXITCODE -ne 0) { throw 'Could not prepare results directory' }
    Start-Service seclogon
    $cred = [pscredential]::new("$env:COMPUTERNAME\$name", $password)
    $p = Start-Process powershell.exe -LoadUserProfile -Credential $cred -WorkingDirectory $dir `
        -ArgumentList '-NoProfile -NonInteractive -ExecutionPolicy Bypass -File test.ps1 -AsUser' -Wait -PassThru
    if ($p.ExitCode -ne 0) { throw "Standard user test exited with $($p.ExitCode)" }
    $root = Get-Content "$dir\results\root.txt"
    if ((Get-FileHash "$root\openSolid.exe").Hash -ne (Get-FileHash "$stage\openSolid.exe").Hash) { throw 'Installed executable mismatch' }
    # Launch the installed copy in the following interactive desktop smoke test.
    "OPEN_SOLID_TEST_ROOT=$root" >> $env:GITHUB_ENV
} finally {
    if (Test-Path "$dir\results\install.log") { Get-Content "$dir\results\install.log" }
    Remove-LocalUser -Name $name
    Remove-Item $dir -Recurse -Force
}
