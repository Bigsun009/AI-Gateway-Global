@echo off
setlocal
pushd "%~dp0"
set "GOTOOLCHAIN=local"
set "GOPROXY=off"
set "GOSUMDB=off"
set "GOWORK=off"
set "GOFLAGS="
set "CGO_ENABLED=0"
set "GOOS="
set "GOARCH="
set "GOAMD64="
if not defined GO_EXE set "GO_EXE=go.exe"
"%GO_EXE%" version | findstr /C:"go1.27.4 " >nul
if errorlevel 1 goto failed
set "GO111MODULE=off"
"%GO_EXE%" run tools/sdkcheck/main.go "%FAIRY_SDK%" vendor
if errorlevel 1 goto failed
set "GO111MODULE=on"
set "GOOS=windows"
set "GOARCH=amd64"
set "GOAMD64=v1"
if not exist dist mkdir dist
"%GO_EXE%" build -mod=vendor -trimpath -buildvcs=false -ldflags="-H=windowsgui -buildid=" -o "dist\AI Gateway.exe" ./cmd/gateway
if errorlevel 1 goto failed
popd
exit /b 0
:failed
popd
exit /b 1
