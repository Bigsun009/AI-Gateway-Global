#!/bin/sh
set -eu
cd "$(dirname "$0")"
GO_EXE=${GO_EXE:-go}
export GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOWORK=off GOFLAGS='' CGO_ENABLED=0
unset GOOS GOARCH GOAMD64
"$GO_EXE" version | grep -q 'go1\.27\.4 '
GO111MODULE=off "$GO_EXE" run tools/sdkcheck/main.go "${FAIRY_SDK:-}" vendor
export GOOS=windows GOARCH=amd64 GOAMD64=v1 GO111MODULE=on
mkdir -p dist
"$GO_EXE" build -mod=vendor -trimpath -buildvcs=false -ldflags='-H=windowsgui -buildid=' -o "dist/AI Gateway.exe" ./cmd/gateway
