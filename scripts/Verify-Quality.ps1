[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'
$repositoryRoot = Split-Path -Parent $PSScriptRoot
Push-Location $repositoryRoot
try {
    $unformatted = @(gofmt -l . | Where-Object { $_ -notmatch '^(old-backend[\\/])' })
    if ($unformatted.Count -gt 0) {
        throw "gofmt failed:`n$($unformatted -join "`n")"
    }
    go run ./internal/tools/extension-gen --check
    if ($LASTEXITCODE -ne 0) { throw 'generated extension wiring is stale' }
    go test ./internal/tools/contract-gen -run '^TestGeneratorMatchesCommittedArtifacts$' -count=1
    if ($LASTEXITCODE -ne 0) { throw 'generated API artifacts are stale' }
    go mod tidy -diff
    if ($LASTEXITCODE -ne 0) { throw 'go mod tidy -diff failed' }
    go run ./internal/tools/project-layout --check-identity
    if ($LASTEXITCODE -ne 0) { throw 'project layout identity check failed' }
    go generate ./...
    if ($LASTEXITCODE -ne 0) { throw 'go generate failed' }
    go test ./... -count=1
    if ($LASTEXITCODE -ne 0) { throw 'go test failed' }
    go test -race ./... -count=1
    if ($LASTEXITCODE -ne 0) { throw 'go test -race failed' }
    go vet ./...
    if ($LASTEXITCODE -ne 0) { throw 'go vet failed' }
    $previousCGO = $env:CGO_ENABLED
    try {
        $env:CGO_ENABLED = '0'
        go build -trimpath -buildvcs=false ./...
        if ($LASTEXITCODE -ne 0) { throw 'CGO-free build failed' }
    } finally {
        $env:CGO_ENABLED = $previousCGO
    }
    go run ./internal/tools/project-layout --check-webui
    if ($LASTEXITCODE -ne 0) { throw 'project layout webui consistency check failed' }
    & (Join-Path $PSScriptRoot 'Verify-Artifacts.ps1')
} finally {
    Pop-Location
}
