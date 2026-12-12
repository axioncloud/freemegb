#!/usr/bin/env bash
set -euo pipefail

go version
go test -race -coverprofile=coverage-core.out ./core
go vet ./...
if [ "$(go env GOOS)" = linux ]; then
  xvfb-run -a env FREEMEGB_GUI_TEST=1 go test -race -coverprofile=coverage.out ./...
  bash scripts/check-coverage.sh coverage.out 80
else
  go test -race -coverprofile=coverage.out ./...
fi
bash scripts/check-coverage.sh coverage-core.out 95
go tool cover -html=coverage.out -o coverage.html
bash scripts/package.sh

name="freemegb-$(go env GOOS)-$(go env GOARCH)"
mkdir -p build/smoke
if [ "$(go env GOOS)" = windows ]; then
  unzip -qo "dist/$name.zip" -d build/smoke
else
  tar -xzf "dist/$name.tar.gz" -C build/smoke
fi
FREEMEGB_PACKAGE_TEST=1 go test -count=1 -run TestPackagedDiagnostic .
