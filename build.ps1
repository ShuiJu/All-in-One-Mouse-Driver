$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
New-Item -ItemType Directory -Force -Path build | Out-Null
go test ./...
if ($LASTEXITCODE -ne 0) { throw 'Tests failed' }
go build -trimpath -ldflags '-s -w -H=windowsgui' -o build/MouseHub.exe .
if ($LASTEXITCODE -ne 0) { throw 'Build failed' }

# Use the version baked into the executable as the release name.
$version = (& .\build\MouseHub.exe --version | Out-String).Trim()
if ($LASTEXITCODE -ne 0 -or $version -cnotmatch '^V[0-9]+\.[0-9]+\.[0-9]+$') {
    throw "Unable to read a valid Mouse Hub version: '$version'"
}
$release = "build/MouseHub.$version.exe"
Copy-Item -LiteralPath 'build/MouseHub.exe' -Destination $release -Force
Write-Output 'Built build/MouseHub.exe'
Write-Output "Built $release"
