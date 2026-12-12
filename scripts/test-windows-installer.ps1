# Exercise the same scriptblock invocation as the public installer, offline.
# Use the actual packaged GUI-subsystem executable, without installing anything.
$ErrorActionPreference = 'Stop'
$version = (Get-Content ui/VERSION -Raw).Trim()
$zip = Get-Item -LiteralPath "dist/fastpeer-$version-windows-x86_64.zip"
$sha = (Get-FileHash -LiteralPath $zip.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
$script = (Get-Content -LiteralPath scripts/install.ps1.in -Raw).Replace('@UIVERSION@', $version)
$script = $script.Replace('@TAG@', "fastpeer-v$version").Replace('@SHA256@', $sha).Replace('@BASE@', 'https://invalid.example')
& ([scriptblock]::Create($script)) -DryRun -NoPrompt -Package $zip.FullName

# Exercise the installed-core decision without touching Program Files.
$probeFunctions = $script.Substring($script.IndexOf('function Fail('))
$probeFunctions = $probeFunctions.Substring(0, $probeFunctions.IndexOf('$tag = '))
& {
    . ([scriptblock]::Create($probeFunctions))
    $same = 'scripts/install.ps1.in'
    $other = 'scripts/test-windows-installer.ps1'
    $packageVersion = 'fastp2p 2.0.204 ABI 1'
    $target = 'fastpeer-v0.1.2'
    function Invoke-Core([string]$Path, [string]$Command, [switch]$ProbeInstalledTag) {
        if ($Path -ne $other) { throw 'Unexpected probe for identical core' }
        if ($Command -eq '--release-tag' -and $ProbeInstalledTag) { return $fixtureTag }
        if ($Command -eq '--version') { return $fixtureVersion }
        throw 'Unexpected probe'
    }
    $fixtureTag = 'fastpeer-v0.1.3'
    if ((Get-InstalledTag $same $same $target $packageVersion) -ne $target) { throw 'Identical core not recognized' }
    if ((Get-InstalledTag $other $same $target $packageVersion) -ne $fixtureTag) { throw 'Newer tag lost' }
    $fixtureTag = $null
    $fixtureVersion = 'fastp2p 2.0.203 ABI 1'
    if ($null -ne (Get-InstalledTag $other $same $target $packageVersion)) { throw 'Legacy core not recognized' }
    foreach ($fixtureVersion in @('fastp2p 2.1.0 ABI 1', 'fastp2p 2.0.203 ABI 2', 'unknown')) {
        $rejected = $false
        try { Get-InstalledTag $other $same $target $packageVersion } catch { $rejected = $_.Exception.Message -like 'FastPeer: Cannot*' }
        if (-not $rejected) { throw "Unexpected legacy version accepted: $fixtureVersion" }
    }
}

# DryRun stops before login migration. Exercise the actual function with
# temporary HKCU keys, never the user's Run or StartupApproved settings.
$fn = [regex]::Match($script, '(?ms)^function Update-LoginEntry \{.*?^\}').Value
if (-not $fn) { throw 'Login migration function missing' }
. ([scriptblock]::Create($fn))
$root = 'HKCU:\Software\FastPeer-Installer-Test-' + [guid]::NewGuid().ToString('N')
$run = "$root\Run"
$approved = "$root\Flags"
$legacyTray = 'C:\Program Files\fastpeer\fastp2p-ui.exe'
$tray = 'C:\Program Files\fastpeer\fastpeer.exe'
$old = '"' + $legacyTray + '" --nsgo-launched-at-login'
$new = '"' + $tray + '" --nsgo-launched-at-login'
New-Item -Path $root | Out-Null
try {
    Update-LoginEntry $run $approved
    New-Item -Path $run | Out-Null
    Update-LoginEntry $run $approved
    if ((Get-Item -LiteralPath $run).ValueCount) { throw 'Enabled startup unexpectedly' }
    Set-ItemProperty -LiteralPath $run -Name 'top.fastp2p.control' -Value 'unrelated.exe'
    Set-ItemProperty -LiteralPath $run -Name 'fastp2p-ui' -Value $old
    Update-LoginEntry $run $approved
    $key = Get-Item -LiteralPath $run
    if ($key.GetValue('top.fastp2p.control') -ne 'unrelated.exe' -or
        $key.GetValue('fastpeer') -ne $new -or $null -ne $key.GetValue('fastp2p-ui')) {
        throw 'Incorrect migration without approval key'
    }
    New-Item -Path $approved | Out-Null
    Set-ItemProperty -LiteralPath $run -Name 'top.fastp2p.control' -Value $old
    Set-ItemProperty -LiteralPath $run -Name 'fastp2p-ui' -Value "$legacyTray --nsgo-launched-at-login"
    Update-LoginEntry $run $approved
    if ($key.GetValue('top.fastp2p.control') -ne $new -or (Get-Item -LiteralPath $approved).ValueCount) {
        throw 'Incorrect migration without approval value'
    }
    $flags = [byte[]](3,0,0,0,1,2,3,4,0,0,0,0)
    New-ItemProperty -LiteralPath $approved -Name 'fastp2p-ui' -PropertyType Binary -Value $flags | Out-Null
    Set-ItemProperty -LiteralPath $run -Name 'fastp2p-ui' -Value $old
    Update-LoginEntry $run $approved
    Update-LoginEntry $run $approved
    $actual = (Get-Item -LiteralPath $approved).GetValue('fastpeer')
    if ($actual -isnot [byte[]] -or ($actual -join ',') -ne ($flags -join ',')) {
        throw 'Lost startup approval flags'
    }
} finally {
    Remove-Item -LiteralPath $root -Recurse -Force
}

# Shortcuts go to temporary folders here, never the real Start menu or desktop.
$dir = 'C:\Program Files\fastpeer'
foreach ($name in 'Set-Shortcuts', 'Remove-Shortcuts') {
    $fn = [regex]::Match($script, "(?ms)^function $name \{.*?^\}").Value
    if (-not $fn) { throw "$name missing" }
    . ([scriptblock]::Create($fn))
}
$folders = @(1, 2) | ForEach-Object { Join-Path ([IO.Path]::GetTempPath()) ('fastpeer-shortcut-' + [guid]::NewGuid().ToString('N')) }
$folders | ForEach-Object { New-Item -ItemType Directory -Path $_ | Out-Null }
try {
    Set-Shortcuts $folders
    Set-Shortcuts $folders
    $shell = New-Object -ComObject WScript.Shell
    foreach ($folder in $folders) {
        $link = $shell.CreateShortcut((Join-Path $folder 'FastPeer.lnk'))
        if ($link.TargetPath -ne $tray -or $link.WorkingDirectory -ne $dir -or $link.IconLocation -ne "$tray,0") {
            throw "Wrong shortcut in $folder"
        }
    }
    Remove-Shortcuts $folders
    if ($folders | Where-Object { Test-Path -LiteralPath (Join-Path $_ 'FastPeer.lnk') }) { throw 'Shortcut left after uninstall' }
} finally {
    $folders | ForEach-Object { Remove-Item -LiteralPath $_ -Recurse -Force -ErrorAction SilentlyContinue }
}
