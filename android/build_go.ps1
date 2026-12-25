param(
    [string[]]$Abis = @('arm64-v8a', 'x86_64')
)
$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path -Parent $PSScriptRoot
$ndk = "C:\Users\$env:USERNAME\AppData\Local\Android\Sdk\ndk\29.0.14206865\toolchains\llvm\prebuilt\windows-x86_64\bin"
$jniDir = Join-Path $PSScriptRoot 'app\src\main\jniLibs'

Push-Location $repoRoot
try {
    $env:CGO_ENABLED = '1'
    $env:GOOS = 'android'
    foreach ($abi in $Abis) {
        $outDir = Join-Path $jniDir $abi
        New-Item -ItemType Directory -Force -Path $outDir | Out-Null
        if ($abi -eq 'arm64-v8a') {
            $env:GOARCH = 'arm64'
            $env:CC = Join-Path $ndk 'aarch64-linux-android26-clang.cmd'
        } elseif ($abi -eq 'x86_64') {
            $env:GOARCH = 'amd64'
            $env:CC = Join-Path $ndk 'x86_64-linux-android26-clang.cmd'
        } else {
            throw "Unsupported ABI: $abi"
        }
        $outSo = Join-Path $outDir 'libnanodesk_core.so'
        $env:CGO_LDFLAGS = '-Wl,-soname,libnanodesk_core.so'
        & go build -trimpath -buildvcs=false -ldflags='-s -w' -buildmode=c-shared -o $outSo ./app/androidabi
        if ($LASTEXITCODE -ne 0) { throw "Go build failed for $abi" }
        Write-Host ("Built {0}: {1} bytes" -f $abi, (Get-Item $outSo).Length)
    }
} finally {
    Remove-Item Env:GOOS -ErrorAction SilentlyContinue
    Remove-Item Env:GOARCH -ErrorAction SilentlyContinue
    Remove-Item Env:CC -ErrorAction SilentlyContinue
    Pop-Location
}
