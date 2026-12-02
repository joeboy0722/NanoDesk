param()
$ErrorActionPreference = 'Stop'
Push-Location -LiteralPath (Split-Path -Parent $PSScriptRoot)
$previousGUI = $env:NANODESK_TEST_WORKSPACE_GUI
try {
    # Layered child windows require the same Windows compatibility manifest as
    # the shipping app. go test does not inherit resources from package main.
    $outputDirectory = Join-Path (Get-Location) '.trace-cache'
    New-Item -ItemType Directory -Path $outputDirectory -Force | Out-Null
    $testExecutable = Join-Path $outputDirectory 'native-ui.test.exe'
    & go test -c -buildvcs=false -o $testExecutable ./app/native
    if ($LASTEXITCODE -ne 0) { throw 'Native UI test compilation failed' }
    if (-not ('NanoDeskTestResources' -as [type])) {
        Add-Type @'
using System;
using System.Runtime.InteropServices;
public static class NanoDeskTestResources {
    [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    public static extern IntPtr BeginUpdateResource(string path, bool deleteExisting);
    [DllImport("kernel32.dll", SetLastError = true)]
    public static extern bool UpdateResource(IntPtr handle, IntPtr type, IntPtr name,
        ushort language, byte[] data, uint size);
    [DllImport("kernel32.dll", SetLastError = true)]
    public static extern bool EndUpdateResource(IntPtr handle, bool discard);
}
'@
    }
    # Tests use synthetic sessions and need no administrator privileges.
    $manifest = (Get-Content -LiteralPath 'app/app.manifest' -Raw).Replace('requireAdministrator', 'asInvoker')
    $bytes = [Text.Encoding]::UTF8.GetBytes($manifest)
    $resourceHandle = [NanoDeskTestResources]::BeginUpdateResource($testExecutable, $false)
    if ($resourceHandle -eq [IntPtr]::Zero) { throw 'Cannot open test manifest resources' }
    $updated = [NanoDeskTestResources]::UpdateResource($resourceHandle, [IntPtr]24, [IntPtr]1, 0, $bytes, $bytes.Length)
    $committed = [NanoDeskTestResources]::EndUpdateResource($resourceHandle, -not $updated)
    if (-not $updated -or -not $committed) { throw 'Cannot embed test compatibility manifest' }
    $env:NANODESK_TEST_WORKSPACE_GUI = '1'
    & $testExecutable '-test.run=^TestWorkspaceWindows$' '-test.v' '-test.count=1' '-test.timeout=60s'
    if ($LASTEXITCODE -ne 0) { throw 'Native UI workspace tests failed' }
} finally {
    $env:NANODESK_TEST_WORKSPACE_GUI = $previousGUI
    Pop-Location
}
