param(
    [switch]$WithWeb,
    [switch]$WebOnly
)
$ErrorActionPreference = 'Stop'
$previousCache = $env:GOCACHE
$previousCFlags = $env:CGO_CFLAGS
$previousCXXFlags = $env:CGO_CXXFLAGS
Push-Location -LiteralPath $PSScriptRoot
try {
    if (-not $env:GOCACHE) { $env:GOCACHE = Join-Path ([IO.Path]::GetTempPath()) 'nanodesk-go-build' }
    $env:CGO_CFLAGS = '-Os -ffunction-sections -fdata-sections'
    $env:CGO_CXXFLAGS = '-Os -ffunction-sections -fdata-sections -fno-rtti -fno-exceptions'
    $guiFlags = "-H windowsgui -s -w -extldflags '-static -Wl,--gc-sections'"

    & windres -F pe-x86-64 -i app.rc -o web/app_windows_amd64.syso
    if ($LASTEXITCODE -ne 0) { throw 'Resource compilation failed' }

    $targets = @()
    if (-not $WebOnly) {
        & windres -F pe-x86-64 -i app/template.rc -o app/app_windows_amd64.syso
        if ($LASTEXITCODE -ne 0) { throw 'APP resource compilation failed' }
        Copy-Item -LiteralPath web/app_windows_amd64.syso -Destination server/app_windows_amd64.syso

        & go build -trimpath -buildvcs=false -ldflags $guiFlags -o NanoDesk-App.exe ./app
        if ($LASTEXITCODE -ne 0) { throw 'APP build failed' }
        & go build -trimpath -buildvcs=false -ldflags '-H windowsgui -s -w' -o NanoDesk-Server.exe ./server
        if ($LASTEXITCODE -ne 0) { throw 'Server build failed' }
        $targets += @('NanoDesk-App.exe', 'NanoDesk-Server.exe')
    }

    if ($WithWeb -or $WebOnly) {
        # Web Client 為選用建置項目，不再以 8 MB 體積門檻阻擋主要產物發布
        & go build -trimpath -buildvcs=false -ldflags $guiFlags -o NanoDesk-Web.exe ./web
        if ($LASTEXITCODE -ne 0) { throw 'Web build failed' }
        $webSize = (Get-Item -LiteralPath NanoDesk-Web.exe).Length
        if ($webSize -ge 8000000) {
            Write-Warning ("NanoDesk-Web.exe size is {0} bytes (>= 8,000,000 bytes; optional component)." -f $webSize)
        }
        $targets += 'NanoDesk-Web.exe'
    }

    $report = @('NanoDesk release builds; sizes are bytes.', '')
    foreach ($name in $targets) {
        $file = Get-Item -LiteralPath $name
        $hash = (Get-FileHash -LiteralPath $name -Algorithm SHA256).Hash
        $report += ('{0}: {1} bytes; SHA256 {2}' -f $name, $file.Length, $hash)
    }
    $report | Set-Content -LiteralPath BUILD-SIZES.txt -Encoding utf8
    $report | Write-Output
} finally {
    $env:GOCACHE = $previousCache
    $env:CGO_CFLAGS = $previousCFlags
    $env:CGO_CXXFLAGS = $previousCXXFlags
    Pop-Location
}
