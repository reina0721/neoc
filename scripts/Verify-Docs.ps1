[CmdletBinding()]
param()

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location -LiteralPath $root

go run ./internal/tools/docs-guard --config docs/documentation.yaml
if ($LASTEXITCODE -ne 0) {
    exit $LASTEXITCODE
}
