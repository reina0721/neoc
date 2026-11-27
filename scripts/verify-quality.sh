#!/usr/bin/env bash
set -euo pipefail

repository_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${repository_root}"

unformatted="$(gofmt -l . | grep -v '^old-backend/' || true)"
if [[ -n "${unformatted}" ]]; then
  printf '%s\n' "${unformatted}" | xargs gofmt -d
  exit 1
fi
go run ./internal/tools/extension-gen --check
go test ./internal/tools/contract-gen -run '^TestGeneratorMatchesCommittedArtifacts$' -count=1
go mod tidy -diff
go run ./internal/tools/project-layout --check-identity
go generate ./...
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
CGO_ENABLED=0 go build -trimpath -buildvcs=false ./...
go run ./internal/tools/project-layout --check-webui
bash scripts/verify-artifacts.sh
