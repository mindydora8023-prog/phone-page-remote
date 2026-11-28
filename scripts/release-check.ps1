[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$dist = Join-Path $root 'dist'
$stage = Join-Path $dist ('.release-check-' + [guid]::NewGuid().ToString('N'))
$exe = 'PhonePageRemote.exe'
$apk = 'PhonePageReceiver-Android.apk'
$sums = 'SHA256SUMS.txt'

function Read-Version([string] $RelativePath, [string] $Pattern) {
    $content = Get-Content -LiteralPath (Join-Path $root $RelativePath) -Raw -Encoding UTF8
    $version = [regex]::Match($content, $Pattern)
    if (-not $version.Success) { throw "Version missing in $RelativePath." }
    return $version.Groups[1].Value
}

function Confirm-Artifact([string] $Path) {
    if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) { throw "Artifact missing: $Path" }
    if ((Get-Item -LiteralPath $Path).Length -eq 0) { throw "Artifact is empty: $Path" }
}

$step = 'Version consistency'
try {
    $version = Read-Version 'windows\main_windows.go' '(?m)^const appVersion = "(\d+\.\d+\.\d+)"'
    [xml] $manifest = Get-Content -LiteralPath (Join-Path $root 'android\src\main\AndroidManifest.xml') -Raw -Encoding UTF8
    $androidVersion = $manifest.DocumentElement.GetAttribute('versionName', 'http://schemas.android.com/apk/res/android')
    $versions = [ordered] @{
        'Android manifest' = $androidVersion
        'README.md' = Read-Version 'README.md' '(?m)^## v(\d+\.\d+\.\d+) '
        'README.en.md' = Read-Version 'README.en.md' "(?m)^## What's new in v(\d+\.\d+\.\d+)\b"
        'docs/index.html' = Read-Version 'docs\index.html' '<meta name="app-version" content="(\d+\.\d+\.\d+)">'
    }
    foreach ($target in $versions.Keys) {
        if ($versions[$target] -ne $version) {
            throw "$target has version '$($versions[$target])', expected '$version'."
        }
    }
    Write-Host "PASS  Version v$version matches Windows, Android, and docs"

    $step = 'Windows build and tests'
    New-Item -ItemType Directory -Path $stage -Force | Out-Null
    & (Join-Path $root 'windows\build.ps1') -OutputDirectory $stage
    Confirm-Artifact (Join-Path $stage $exe)
    Write-Host 'PASS  Windows tests, vet, and EXE'

    $step = 'Android build and tests'
    $androidBuild = Join-Path $root 'android\build.ps1'
    & $androidBuild
    $builtApk = Join-Path $root 'android\build\outputs\apk\debug\phone-page-remote-android-debug.apk'
    Confirm-Artifact $builtApk
    $step = 'Release APK verification'
    $stagedApk = Join-Path $stage $apk
    Copy-Item -LiteralPath $builtApk -Destination $stagedApk
    & $androidBuild -VerifyApk $stagedApk -ExpectedVersion $version
    Write-Host 'PASS  Android tests, APK alignment, signature, and package version'

    $step = 'Release artifacts and SHA-256'
    $shaLines = foreach ($name in @($exe, $apk)) {
        Copy-Item -LiteralPath (Join-Path $stage $name) -Destination (Join-Path $dist $name) -Force
        $hash = (Get-FileHash -LiteralPath (Join-Path $dist $name) -Algorithm SHA256).Hash.ToLowerInvariant()
        "$hash  $name"
    }
    [IO.File]::WriteAllText((Join-Path $stage $sums), ($shaLines -join "`n") + "`n", [Text.Encoding]::ASCII)
    Move-Item -LiteralPath (Join-Path $stage $sums) -Destination (Join-Path $dist $sums) -Force
    Write-Host 'PASS  Release files and SHA256SUMS.txt in dist'
    Write-Host "PASS  v$version release readiness"
} catch {
    throw "FAIL  $step. $($_.Exception.Message)"
} finally {
    if (Test-Path -LiteralPath $stage -PathType Container) {
        $resolvedStage = (Resolve-Path -LiteralPath $stage).ProviderPath
        $resolvedDist = (Resolve-Path -LiteralPath $dist).ProviderPath
        if ((Split-Path -Parent $resolvedStage) -eq $resolvedDist) {
            Remove-Item -LiteralPath $resolvedStage -Recurse -Force
        }
    }
}
