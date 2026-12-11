# Exercise the same scriptblock invocation as the public installer, offline.
# Use the actual packaged GUI-subsystem executable, without installing anything.
$ErrorActionPreference = 'Stop'
$version = (Get-Content ui/VERSION -Raw).Trim()
$zip = Get-Item -LiteralPath "dist/fastpeer-$version-windows-x86_64.zip"
$sha = (Get-FileHash -LiteralPath $zip.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
$script = (Get-Content -LiteralPath scripts/install.ps1.in -Raw).Replace('@UIVERSION@', $version)
$script = $script.Replace('@TAG@', "fastpeer-v$version").Replace('@SHA256@', $sha).Replace('@BASE@', 'https://invalid.example')
& ([scriptblock]::Create($script)) -DryRun -NoPrompt -Package $zip.FullName
